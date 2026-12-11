package setup

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
)

const (
	regCode = "nibfinreg_SECRETCODE"
	expires = "2026-12-08T12:00:00.000Z"
	userTok = "ghu_1"
)

// codeAPI is the Worker's registration code and owner host endpoints.
type codeAPI struct {
	t     *testing.T
	world *world
	calls []string
	hosts []map[string]any
	// refusal answers every request with status and code.
	status int
	code   string
}

func listedHost(name string, code bool) map[string]any {
	return map[string]any{"user_id": 42, "name": name, "login": "Octo", "code": code, "online": !code, "created_at": "2026-12-08T10:00:00.000Z"}
}

func (a *codeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path, ok := strings.CutPrefix(r.URL.Path, under)
	if !ok {
		a.t.Errorf("%s %s is not under the installation", r.Method, r.URL.Path)
	}
	a.calls = append(a.calls, strings.TrimSpace(r.Method+" "+strings.TrimPrefix(r.URL.EscapedPath(), under)+" "+string(body)))
	reply := func(status int, v any) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	if a.status != 0 {
		// The message repeats the body, as a careless Worker might.
		reply(a.status, map[string]string{"code": a.code, "message": "refused " + string(body)})
		return
	}
	if auth := r.Header.Get("Authorization"); auth != "Bearer "+userTok {
		a.t.Errorf("%s %s with %q", r.Method, r.URL.Path, auth)
	}
	switch {
	case r.Method == http.MethodPost && path == "/hosts/codes":
		reply(201, map[string]string{"code": regCode, "expires_at": expires})
	case r.Method == http.MethodGet && path == "/hosts":
		reply(200, map[string]any{"hosts": a.hosts})
	case r.Method == http.MethodDelete:
		i := slices.IndexFunc(a.hosts, func(h map[string]any) bool { return "/hosts/42/"+h["name"].(string) == path })
		if i < 0 {
			reply(404, map[string]string{"code": "HOST_NOT_FOUND"})
			return
		}
		a.hosts = slices.Delete(a.hosts, i, i+1)
		reply(200, map[string]string{"state": "revoked"})
	default:
		reply(404, map[string]string{"code": "NOT_FOUND"})
	}
}

// under is the prefix of the installation the commands act on.
const under = "/installations/5"

// useOwnedWorker is a world whose gh user has authorized and has the App
// installed, with a codeAPI as the installation endpoints.
func useOwnedWorker(t *testing.T) *codeAPI {
	t.Helper()
	w := newWorld(t)
	w.installed = true
	if _, err := appauth.Token(context.Background(), w, appauth.IO{Interact: w.ia}); err != nil {
		t.Fatal(err)
	}
	api := &codeAPI{t: t, world: w, hosts: []map[string]any{listedHost("box-1", false), listedHost("rented", true)}}
	w.api = api
	return api
}

func TestHostCodeOperation(t *testing.T) {
	api := useOwnedWorker(t)
	base := nibfinapp.Current().WorkerURL + under
	p, r, err := op.Run(context.Background(), HostCode(HostCodeParams{}), yes{})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Confirm || p.ReadOnly || len(p.Steps) != 1 || p.Steps[0].Target != base {
		t.Errorf("plan %+v", p)
	}
	if b, _ := json.Marshal(p); strings.Contains(string(b), regCode) {
		t.Error("the plan holds the code")
	}
	const code = "5." + regCode
	if r["code"] != code || r["expiresAt"] != expires || r["worker"] != base {
		t.Errorf("result %v", r)
	}
	notes := strings.Join(r[op.ResultNotes].([]string), "\n")
	for _, want := range []string{code, expires, "gh nibfin station add <claude|codex> --code " + code} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes lack %q: %s", want, notes)
		}
	}
	if c := items(t, r)[idHostCode]; !c.Confirmed || c.State != "created, expires "+expires {
		t.Errorf("item %+v", c)
	}
	if strings.Join(api.calls, ";") != "POST /hosts/codes" {
		t.Errorf("calls %v", api.calls)
	}

	for _, refusal := range []struct {
		status int
		code   string
		want   string
	}{{403, "NOT_ADMIN", "NOT_ADMIN"}, {502, "GITHUB_UNAVAILABLE", "GITHUB_UNAVAILABLE"}} {
		api.status, api.code = refusal.status, refusal.code
		if _, _, err := op.Run(context.Background(), HostCode(HostCodeParams{}), yes{}); op.Code(err) != op.CodeWorkerError || !strings.Contains(err.Error(), refusal.want) {
			t.Errorf("%s: %v", refusal.code, err)
		}
	}
	if _, err := HostCode(HostCodeParams{}).ReadBack(context.Background(), p); op.Code(err) != op.CodeNotApplied {
		t.Errorf("read back without apply: %v", err)
	}
}

// The commands act on the installation of the account named, and stop with the
// install link when the App is not there.
func TestHostCommandsInstallation(t *testing.T) {
	ctx := context.Background()
	api := useOwnedWorker(t)
	if _, _, err := op.ReadBack(ctx, HostList(HostListParams{Org: "acme"})); err != nil {
		t.Errorf("organization: %v", err)
	}
	if !slices.ContainsFunc(api.world.requests, func(r string) bool { return strings.Contains(r, "/installed?account=acme") }) {
		t.Errorf("requests %v", api.world.requests)
	}
	if _, err := HostList(HostListParams{Org: "a b"}).Plan(ctx); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("bad organization: %v", err)
	}
	api.world.installed, api.calls = false, nil
	for name, o := range map[string]op.Operation{
		"station code":   HostCode(HostCodeParams{}),
		"station list":   HostList(HostListParams{Org: "acme"}),
		"station revoke": HostRevoke(HostRevokeParams{Host: "42:box"}),
	} {
		_, err := o.Plan(ctx)
		if op.Code(err) != op.CodeAppNotInstalled || !strings.Contains(err.Error(), nibfinapp.InstallURL()) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(api.calls) != 0 {
		t.Errorf("calls %v", api.calls)
	}
}

func TestHostList(t *testing.T) {
	ctx := context.Background()
	api := useOwnedWorker(t)
	p, r, err := op.ReadBack(ctx, HostList(HostListParams{}))
	if err != nil || !p.ReadOnly || len(p.Steps) != 2 {
		t.Fatalf("list: %v %+v", err, p)
	}
	hosts := r["hosts"].([]RegisteredHost)
	if len(hosts) != 2 || hosts[1].ID() != "42:rented" || !hosts[1].Code {
		t.Errorf("hosts %+v", hosts)
	}
	if c := items(t, r)["host:42:rented"]; !c.Confirmed || c.State != "Octo, code, offline, created 2026-12-08T10:00:00.000Z" {
		t.Errorf("item %+v", c)
	}
	api.hosts = []map[string]any{}
	_, r, err = op.ReadBack(ctx, HostList(HostListParams{}))
	if notes := r[op.ResultNotes].([]string); err != nil || len(notes) != 1 || !strings.Contains(notes[0], "No station") {
		t.Errorf("empty: %v %v", err, r)
	}
	for _, bad := range []map[string]any{
		{"user_id": 0}, {"name": "a/b"}, {"login": "a\x1b[31m"}, {"code": nil}, {"online": nil}, {"created_at": "later"},
	} {
		h := listedHost("box-1", false)
		for k, v := range bad {
			h[k] = v
		}
		api.hosts = []map[string]any{h}
		if _, err := HostList(HostListParams{}).Plan(ctx); op.Code(err) != op.CodeWorkerError {
			t.Errorf("%v: %v", bad, err)
		}
	}
	api.hosts = nil
	if _, err := HostList(HostListParams{}).Plan(ctx); op.Code(err) != op.CodeWorkerError {
		t.Errorf("no list: %v", err)
	}
}

func TestHostRevoke(t *testing.T) {
	ctx := context.Background()
	api := useOwnedWorker(t)
	for _, bad := range []string{"", "box", "0:box", "042:box", "42:", "42:a/b", "x:box"} {
		if _, err := HostRevoke(HostRevokeParams{Host: bad}).Plan(ctx); op.Code(err) != op.CodeInvalidArgument {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if len(api.calls) != 0 {
		t.Errorf("calls %v", api.calls)
	}
	p, r, err := op.Run(ctx, HostRevoke(HostRevokeParams{Host: "42:rented"}), yes{})
	if err != nil || p.Steps[0].NoChange || !strings.Contains(p.Steps[0].Detail, "Octo, code, offline") || !items(t, r)[idHostRevoke].Confirmed {
		t.Fatalf("revoke: %v %+v %v", err, p, r)
	}
	if !slices.Contains(api.calls, "DELETE /hosts/42/rented") {
		t.Errorf("calls %v", api.calls)
	}
	api.calls = nil
	p, r, err = op.Run(ctx, HostRevoke(HostRevokeParams{Host: "42:rented"}), yes{})
	if err != nil || !p.Steps[0].NoChange || p.Steps[0].Current != "absent" || !items(t, r)[idHostRevoke].Confirmed {
		t.Errorf("again: %v %+v", err, p)
	}
	for _, c := range api.calls {
		if strings.HasPrefix(c, "DELETE") {
			t.Errorf("revoked an absent host: %s", c)
		}
	}
}

func TestRevokeHostAnswers(t *testing.T) {
	ctx := context.Background()
	api := useOwnedWorker(t)
	api.hosts = nil
	w, err := ownedInstallation(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.revokeHost(ctx, 42, "gone"); err != nil || len(api.calls) != 1 {
		t.Errorf("HOST_NOT_FOUND: %v, calls %v", err, api.calls)
	}
	api.status, api.code = 403, "NOT_ADMIN"
	if err := w.revokeHost(ctx, 42, "box"); op.Code(err) != op.CodeWorkerError || !strings.Contains(err.Error(), "NOT_ADMIN") {
		t.Errorf("NOT_ADMIN: %v", err)
	}
}
