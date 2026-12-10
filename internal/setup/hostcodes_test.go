package setup

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
)

const (
	regCode = "nibfinreg_SECRETCODE"
	expires = "2026-12-08T12:00:00.000Z"
	userTok = "ghu_owner"
)

// codeAPI is the Worker's registration code and owner host endpoints.
type codeAPI struct {
	t     *testing.T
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
	a.calls = append(a.calls, strings.TrimSpace(r.Method+" "+r.URL.EscapedPath()+" "+string(body)))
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
	case r.Method == http.MethodPost && r.URL.Path == "/hosts/codes":
		reply(201, map[string]string{"code": regCode, "expires_at": expires})
	case r.Method == http.MethodGet && r.URL.Path == "/hosts":
		reply(200, map[string]any{"hosts": a.hosts})
	case r.Method == http.MethodDelete:
		i := slices.IndexFunc(a.hosts, func(h map[string]any) bool { return "/hosts/42/"+h["name"].(string) == r.URL.Path })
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

// useOwnedWorker lets the host commands reach a Worker that answers with a
// codeAPI, as they will once they have moved to the shared Worker.
func useOwnedWorker(t *testing.T) *codeAPI {
	t.Helper()
	api := &codeAPI{t: t, hosts: []map[string]any{listedHost("box-1", false), listedHost("rented", true)}}
	oldHTTP, oldOwned := nibfinapp.HTTPClient.Transport, ownedWorker
	t.Cleanup(func() { nibfinapp.HTTPClient.Transport, ownedWorker = oldHTTP, oldOwned })
	nibfinapp.HTTPClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Body == nil {
			r.Body = http.NoBody
		}
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, r)
		return rec.Result(), nil
	})
	ownedWorker = func(context.Context, string, string) (ownerWorker, error) {
		return ownerWorker{base: nibfinapp.Current().WorkerURL, token: userTok}, nil
	}
	return api
}

func TestHostCodeOperation(t *testing.T) {
	api := useOwnedWorker(t)
	base := nibfinapp.Current().WorkerURL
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
	if r["code"] != regCode || r["expiresAt"] != expires || r["worker"] != base {
		t.Errorf("result %v", r)
	}
	notes := strings.Join(r[op.ResultNotes].([]string), "\n")
	for _, want := range []string{regCode, expires, "gh nibfin runner add --worker " + base + " --code " + regCode} {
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
	}{{403, "NOT_OWNER", "NOT_OWNER"}, {404, "NOT_FOUND", "gh nibfin upgrade"}} {
		api.status, api.code = refusal.status, refusal.code
		if _, _, err := op.Run(context.Background(), HostCode(HostCodeParams{}), yes{}); op.Code(err) != op.CodeWorkerError || !strings.Contains(err.Error(), refusal.want) {
			t.Errorf("%s: %v", refusal.code, err)
		}
	}
	if _, err := HostCode(HostCodeParams{}).ReadBack(context.Background(), p); op.Code(err) != op.CodeNotApplied {
		t.Errorf("read back without apply: %v", err)
	}
}

// The host commands have not moved to the shared Worker: each stops in Plan,
// naming itself, without a request.
func TestHostCommandsNotMoved(t *testing.T) {
	w := newWorld(t)
	for name, o := range map[string]op.Operation{
		"host code":   HostCode(HostCodeParams{}),
		"host list":   HostList(HostListParams{Org: "acme"}),
		"host revoke": HostRevoke(HostRevokeParams{Host: "42:box"}),
	} {
		_, err := o.Plan(context.Background())
		if op.Code(err) != op.CodeWorkerMissing || !strings.Contains(err.Error(), name+" does not work") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(w.requests) != 0 {
		t.Errorf("requests %v", w.requests)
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
	if notes := r[op.ResultNotes].([]string); err != nil || len(notes) != 1 || !strings.Contains(notes[0], "No host") {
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
	w := ownerWorker{token: userTok}
	if err := w.revokeHost(ctx, 42, "gone"); err != nil || len(api.calls) != 1 {
		t.Errorf("HOST_NOT_FOUND: %v, calls %v", err, api.calls)
	}
	api.status, api.code = 403, "NOT_OWNER"
	if err := w.revokeHost(ctx, 42, "box"); op.Code(err) != op.CodeWorkerError || !strings.Contains(err.Error(), "NOT_OWNER") {
		t.Errorf("NOT_OWNER: %v", err)
	}
}
