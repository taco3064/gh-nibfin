package setup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// acceptLocal makes workerOwnerOf accept the local Worker as owned by id.
func (e *env) acceptLocal(id int64) {
	old := workerOwnerOf
	e.t.Cleanup(func() { workerOwnerOf = old })
	workerOwnerOf = func(raw string) (int64, bool) {
		if raw == e.workerSrv.URL {
			return id, true
		}
		return old(raw)
	}
}

// orgMember lets the caller read the organization acme as a member.
func (e *env) orgMember(state string) {
	e.gh.routes["GET orgs/acme"] = ghAnswer{body: map[string]any{"login": "acme", "id": orgID}}
	e.gh.routes["GET user/memberships/orgs/acme"] = ghAnswer{body: map[string]any{"state": state, "role": "member"}}
}

// orgRecorded adds the organization's record to the caller's record gist.
func (e *env) orgRecorded() {
	o := owner{Login: "acme", ID: orgID, Type: typeOrg}
	g := e.gh.recordGists()[0]
	g.files[recordFile(orgID)] = e.testRecord(o).encode()
}

func TestHostSideCaller(t *testing.T) {
	e := newEnv(t)
	e.installed()
	c, err := HostSide{}.Caller(context.Background())
	if err != nil || c.ID != userID || c.Login != "Octo" || !c.SetupAccount {
		t.Errorf("Caller = %+v, %v", c, err)
	}
	e.gh.routes["GET user"] = ghAnswer{status: 500}
	if _, err := (HostSide{}).Caller(context.Background()); op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("failing GitHub: %v", err)
	}
	newGitHub = func() (restClient, error) { return nil, op.Errorf(op.CodeAuthUnavailable, "no") }
	if _, err := (HostSide{}).Caller(context.Background()); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("no login: %v", err)
	}
	latestImage = func(context.Context) (string, error) { return testRef, nil }
	if ref, _ := (HostSide{}).Image(context.Background()); ref != testRef {
		t.Error(ref)
	}
}

func TestHostSideWorker(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.installed()
	e.acceptLocal(orgID)
	hs := HostSide{}
	url := e.workerSrv.URL

	// The user's own Worker from their record.
	w, err := hs.Worker(ctx, op.WorkerQuery{})
	if err != nil || w.URL() != url {
		t.Fatalf("user: %v, %v", w, err)
	}
	// This host's settings name it.
	if w, err := hs.Worker(ctx, op.WorkerQuery{Saved: url}); err != nil || w.URL() != url {
		t.Errorf("saved: %v", err)
	}
	if _, err := hs.Worker(ctx, op.WorkerQuery{Saved: "https://evil.example"}); op.Code(err) != op.CodeWorkerMissing {
		t.Errorf("bad saved: %v", err)
	}
	for _, q := range []op.WorkerQuery{{URL: url}, {Org: "acme", URL: "https://evil.example"}} {
		if _, err := hs.Worker(ctx, q); op.Code(err) != op.CodeInvalidArgument {
			t.Errorf("%+v: %v", q, err)
		}
	}

	// A member without a record needs --worker.
	e.orgMember("active")
	if _, err := hs.Worker(ctx, op.WorkerQuery{Org: "acme"}); op.Code(err) != op.CodeWorkerMissing || !strings.Contains(err.Error(), "ask an admin of acme") {
		t.Errorf("member without record: %v", err)
	}
	if w, err := hs.Worker(ctx, op.WorkerQuery{Org: "acme", URL: url}); err != nil || w.URL() != url {
		t.Errorf("member --worker: %v", err)
	}
	if w, err := hs.Worker(ctx, op.WorkerQuery{Org: "acme", Saved: url}); err != nil || w.URL() != url {
		t.Errorf("member saved: %v", err)
	}
	// --worker must be that organization's Worker.
	workerURLOK = isWorkerURL
	if _, err := hs.Worker(ctx, op.WorkerQuery{Org: "acme", URL: url}); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("other Worker: %v", err)
	}
	workerURLOK = func(raw string, o owner) bool { return raw == url || isWorkerURL(raw, o) }

	// An admin finds it in their own record.
	e.orgRecorded()
	if w, err := hs.Worker(ctx, op.WorkerQuery{Org: "acme"}); err != nil || w.URL() != url {
		t.Errorf("admin: %v", err)
	}
	// A record that cannot be used is worker_missing, unless --worker is
	// given.
	g := e.gh.recordGists()[0]
	g.files[recordFile(orgID)] = "{"
	if _, err := hs.Worker(ctx, op.WorkerQuery{Org: "acme"}); op.Code(err) != op.CodeWorkerMissing {
		t.Errorf("bad record: %v", err)
	}
	if _, err := hs.Worker(ctx, op.WorkerQuery{Org: "acme", URL: url}); err != nil {
		t.Errorf("bad record with --worker: %v", err)
	}
	// A login without the gist scope can still give --worker.
	none := "repo, read:org"
	e.gh.scopes = &none
	if _, err := hs.Worker(ctx, op.WorkerQuery{Org: "acme", URL: url}); err != nil {
		t.Errorf("no gist scope with --worker: %v", err)
	}
	if _, err := hs.Worker(ctx, op.WorkerQuery{Org: "acme"}); op.Code(err) != op.CodeScopeMissing {
		t.Errorf("no gist scope: %v", err)
	}
	if _, err := hs.Worker(ctx, op.WorkerQuery{}); op.Code(err) != op.CodeScopeMissing {
		t.Errorf("user without gist scope: %v", err)
	}
	e.gh.scopes = nil

	// Membership.
	e.orgMember("pending")
	if _, err := hs.Worker(ctx, op.WorkerQuery{Org: "acme", URL: url}); op.Code(err) != op.CodeNotOrgMember {
		t.Errorf("pending member: %v", err)
	}
	e.gh.routes["GET user/memberships/orgs/acme"] = ghAnswer{status: 404}
	if _, err := hs.Worker(ctx, op.WorkerQuery{Org: "acme", URL: url}); op.Code(err) != op.CodeNotOrgMember {
		t.Errorf("not a member: %v", err)
	}
	e.gh.routes["GET user"] = ghAnswer{status: 500}
	if _, err := hs.Worker(ctx, op.WorkerQuery{}); op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("failing GitHub: %v", err)
	}
	newGitHub = func() (restClient, error) { return nil, op.Errorf(op.CodeAuthUnavailable, "no") }
	if _, err := hs.Worker(ctx, op.WorkerQuery{}); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("no client: %v", err)
	}
	ghToken = func() (string, error) { return "", op.Errorf(op.CodeAuthUnavailable, "no") }
	if _, err := hs.Worker(ctx, op.WorkerQuery{Saved: url}); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("no token: %v", err)
	}
}

func TestWorkerOwnerOf(t *testing.T) {
	for raw, want := range map[string]int64{
		"https://nibfin-77.acme.workers.dev":      77,
		"https://nibfin-77.acme.workers.dev/x":    0,
		"http://nibfin-77.acme.workers.dev":       0,
		"https://nibfin-077.acme.workers.dev":     0,
		"https://nibfin-77.acme.workers.dev.evil": 0,
	} {
		if id, ok := workerOwnerOf(raw); id != want || ok != (want > 0) {
			t.Errorf("%s = %d, %v", raw, id, ok)
		}
	}
}

// hostAPI is the Worker's host endpoints.
type hostAPI struct {
	t       *testing.T
	key     string
	names   []string
	answer  map[string]any
	revoked int
	state   string
	fail    int
}

func (h *hostAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	if h.fail != 0 {
		w.WriteHeader(h.fail)
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "POST /hosts":
		var b struct{ Name string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		if auth != "Bearer "+ghTok || r.Header.Get("Content-Type") != "application/json" {
			h.t.Errorf("check-in with %q", auth)
		}
		h.names = append(h.names, b.Name)
		ans := h.answer
		if ans == nil {
			ans = map[string]any{"host": "42:" + b.Name, "key": h.key}
		}
		w.WriteHeader(201)
		_ = json.NewEncoder(w).Encode(ans)
		return
	}
	if auth != "Bearer "+h.key || h.key == "" {
		w.WriteHeader(401)
		_ = json.NewEncoder(w).Encode(map[string]string{"code": "HOST_KEY_INVALID", "message": "unknown key"})
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /status":
		_ = json.NewEncoder(w).Encode(map[string]any{"host": "42:box"})
	case "DELETE /hosts/self":
		h.revoked++
		state := h.state
		if state == "" {
			state = "revoked"
			h.key = ""
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"state": state})
	default:
		w.WriteHeader(404)
	}
}

func TestHostWorkerEndpoints(t *testing.T) {
	ctx := context.Background()
	newEnv(t)
	api := &hostAPI{t: t, key: "hk-1"}
	srv := httptest.NewServer(api)
	defer srv.Close()
	hw := hostWorker{w: worker{base: srv.URL, token: ghTok}}
	if hw.URL() != srv.URL {
		t.Error(hw.URL())
	}
	key, err := hw.CheckIn(ctx, "box-1")
	if err != nil || key != "hk-1" || api.names[0] != "box-1" {
		t.Fatalf("CheckIn = %q, %v", key, err)
	}
	if ok, err := hw.KeyValid(ctx, key); !ok || err != nil {
		t.Errorf("valid key: %v %v", ok, err)
	}
	if ok, err := hw.KeyValid(ctx, "other"); ok || err != nil {
		t.Errorf("refused key: %v %v", ok, err)
	}
	if err := hw.Revoke(ctx, key); err != nil || api.revoked != 1 {
		t.Errorf("Revoke = %v", err)
	}
	// Revoking again: the Worker no longer knows the key.
	if err := hw.Revoke(ctx, key); err != nil || api.revoked != 1 {
		t.Errorf("Revoke again = %v", err)
	}
	api.key, api.state = "hk-2", "busy"
	if err := hw.Revoke(ctx, "hk-2"); op.Code(err) != op.CodeWorkerError {
		t.Errorf("odd state: %v", err)
	}
	for _, bad := range []map[string]any{{"key": ""}, {"key": "a b"}, {"key": strings.Repeat("k", maxHostKey+1)}} {
		api.answer = bad
		if _, err := hw.CheckIn(ctx, "box-1"); op.Code(err) != op.CodeWorkerError {
			t.Errorf("key %v: %v", bad, err)
		}
	}
	api.fail = 500
	if _, err := hw.KeyValid(ctx, "hk-2"); op.Code(err) != op.CodeWorkerError || strings.Contains(err.Error(), "hk-2") {
		t.Errorf("failing Worker: %v", err)
	}
	if err := hw.Revoke(ctx, "hk-2"); op.Code(err) != op.CodeWorkerError {
		t.Errorf("failing revoke: %v", err)
	}
	if _, err := hw.CheckIn(ctx, "box-1"); op.Code(err) != op.CodeWorkerError {
		t.Errorf("failing check-in: %v", err)
	}
	srv.Close()
	if _, err := hw.KeyValid(ctx, "hk-2"); op.Code(err) != op.CodeWorkerError || strings.Contains(err.Error(), "hk-2") {
		t.Errorf("no answer: %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := hw.KeyValid(cctx, "hk-2"); op.Code(err) != op.CodeCancelled {
		t.Errorf("cancelled: %v", err)
	}
	if err := (worker{base: "::"}).send(ctx, "GET", "/x", "", nil, nil); op.Code(err) != op.CodeWorkerError {
		t.Errorf("bad URL: %v", err)
	}
}
