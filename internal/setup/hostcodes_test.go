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

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
)

const (
	regCode = "nibfinreg_SECRETCODE"
	expires = "2026-12-08T12:00:00.000Z"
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
	auth := r.Header.Get("Authorization")
	if r.Method == http.MethodPost && r.URL.Path == "/hosts" {
		if auth != "" {
			a.t.Errorf("code check-in with a credential")
		}
		reply(201, map[string]string{"host": "box", "key": "ck-1"})
		return
	}
	if auth != "Bearer "+ghTok {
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

// ownerEnv is a setup account whose Worker answers with a codeAPI.
func ownerEnv(t *testing.T) (*env, *codeAPI) {
	e := newEnv(t)
	e.installed()
	api := &codeAPI{t: t, hosts: []map[string]any{listedHost("box-1", false), listedHost("rented", true)}}
	e.workerSrv.Config.Handler = api
	return e, api
}

func TestHostCodeOperation(t *testing.T) {
	e, api := ownerEnv(t)
	p, r, err := op.Run(context.Background(), HostCode(HostCodeParams{}), yes{})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Confirm || p.ReadOnly || len(p.Steps) != 1 || p.Steps[0].Target != e.workerSrv.URL {
		t.Errorf("plan %+v", p)
	}
	if b, _ := json.Marshal(p); strings.Contains(string(b), regCode) {
		t.Error("the plan holds the code")
	}
	if r["code"] != regCode || r["expiresAt"] != expires || r["worker"] != e.workerSrv.URL {
		t.Errorf("result %v", r)
	}
	notes := strings.Join(r[op.ResultNotes].([]string), "\n")
	for _, want := range []string{regCode, expires, "gh nibfin runner add --worker " + e.workerSrv.URL + " --code " + regCode} {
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

func TestHostOwnerOfAnOrganization(t *testing.T) {
	ctx := context.Background()
	e, _ := ownerEnv(t)
	e.orgMember("active")
	if _, err := HostList(HostListParams{Org: "acme"}).Plan(ctx); op.Code(err) != op.CodeNotOrgAdmin || strings.Contains(err.Error(), "setup") {
		t.Errorf("member: %v", err)
	}
	e.gh.routes["GET user/memberships/orgs/acme"] = ghAnswer{body: map[string]any{"state": "active", "role": "admin"}}
	if _, err := HostCode(HostCodeParams{Org: "acme"}).Plan(ctx); op.Code(err) != op.CodeWorkerMissing {
		t.Errorf("admin without a record: %v", err)
	}
	e.orgRecorded()
	p, err := HostCode(HostCodeParams{Org: "acme"}).Plan(ctx)
	if err != nil || p.Steps[0].Target != e.workerSrv.URL {
		t.Errorf("admin: %v %+v", err, p)
	}
}

func TestHostList(t *testing.T) {
	ctx := context.Background()
	_, api := ownerEnv(t)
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
	_, api := ownerEnv(t)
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
	newEnv(t)
	api := &codeAPI{t: t}
	srv := httptest.NewServer(api)
	defer srv.Close()
	w := worker{base: srv.URL, token: ghTok}
	if err := w.revokeHost(ctx, 42, "gone"); err != nil || len(api.calls) != 1 {
		t.Errorf("HOST_NOT_FOUND: %v, calls %v", err, api.calls)
	}
	api.status, api.code = 403, "NOT_OWNER"
	if err := w.revokeHost(ctx, 42, "box"); op.Code(err) != op.CodeWorkerError || !strings.Contains(err.Error(), "NOT_OWNER") {
		t.Errorf("NOT_OWNER: %v", err)
	}
}

func TestHostingWorker(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	ghToken = func() (string, error) {
		t.Error("the gh token was read for a hosting Worker")
		return ghTok, nil
	}
	for _, bad := range []string{"https://evil.example", regCode, "https://nibfin-77.acme.workers.dev/x"} {
		if _, err := (HostSide{}).HostingWorker(bad); op.Code(err) != op.CodeInvalidArgument || strings.Contains(err.Error(), regCode) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	api := &codeAPI{t: t}
	e.workerSrv.Config.Handler = api
	e.acceptLocal(orgID)
	// The retrying client, so a code check-in is seen to be sent once.
	workerHTTP = &http.Client{Transport: ghretry.Transport(nil)}
	w, err := (HostSide{}).HostingWorker(e.workerSrv.URL)
	if err != nil || w.URL() != e.workerSrv.URL || w.OwnerID() != orgID {
		t.Fatalf("HostingWorker: %v %v", w, err)
	}
	key, err := w.CheckInWithCode(ctx, "box", regCode)
	if err != nil || key != "ck-1" || api.calls[0] != `POST /hosts {"code":"`+regCode+`","name":"box"}` {
		t.Fatalf("check-in: %q %v %v", key, err, api.calls)
	}
	for _, refusal := range []struct {
		status int
		code   string
		want   string
	}{
		{401, "HOST_CODE_INVALID", "unknown, spent or expired"},
		{409, "HOST_NAME_TAKEN", "already has a host named box"},
		{401, "GH_TOKEN_MISSING", "does not accept registration codes yet"},
		{500, "BOOM", "BOOM"},
	} {
		api.status, api.code, api.calls = refusal.status, refusal.code, nil
		_, err := w.CheckInWithCode(ctx, "box", regCode)
		if op.Code(err) != op.CodeWorkerError || !strings.Contains(err.Error(), refusal.want) || strings.Contains(err.Error(), regCode) || len(api.calls) != 1 {
			t.Errorf("%s: %v, sent %d times", refusal.code, err, len(api.calls))
		}
	}
	// A code host's key is closed out of /status, yet accepted.
	for _, answer := range []struct {
		status int
		code   string
		valid  bool
		fails  bool
	}{{403, "HOST_NOT_ALLOWED", true, false}, {401, "HOST_KEY_INVALID", false, false}, {403, "OTHER", false, true}} {
		api.status, api.code = answer.status, answer.code
		ok, err := w.KeyValid(ctx, "ck-1")
		if ok != answer.valid || (err != nil) != answer.fails {
			t.Errorf("%s: %v %v", answer.code, ok, err)
		}
	}
}
