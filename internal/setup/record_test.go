package setup

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// recordOf decodes o's file from the only record gist.
func (e *env) recordOf(ownerID int64) map[string]any {
	e.t.Helper()
	gs := e.gh.recordGists()
	if len(gs) != 1 {
		e.t.Fatalf("%d record gists", len(gs))
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(gs[0].files[recordFile(ownerID)]), &m); err != nil {
		e.t.Fatalf("record %q: %v", gs[0].files[recordFile(ownerID)], err)
	}
	return m
}

func keys(m any) []string {
	return slices.Sorted(maps.Keys(m.(map[string]any)))
}

func TestFirstRunRecordsTheWorkerInASecretGist(t *testing.T) {
	e := newEnv(t)
	e.app.hookSecret = testHookSec
	e.gh.scopes = strp("gist, repo, read:org")
	e.gh.gists = []*fakeGist{otherGist(1)}
	plan, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	st := plan.Steps[len(plan.Steps)-1]
	if st.ID != idRecord || st.Current != "absent" || !st.AfterStart || !strings.Contains(st.Detail, recordFile(userID)) || !strings.Contains(st.Detail, "no key or secret") {
		t.Errorf("record item %+v", st)
	}
	if !slices.ContainsFunc(plan.Notes, func(n string) bool {
		return strings.Contains(n, "secret gist") && strings.Contains(n, "no key, secret or token")
	}) {
		t.Errorf("notes %q", plan.Notes)
	}
	// One POST of a secret gist with the description and one file.
	if len(e.gh.gistWrites) != 1 || !strings.HasPrefix(e.gh.gistWrites[0], "POST gists ") {
		t.Fatalf("writes %q", e.gh.gistWrites)
	}
	g := e.gh.recordGists()
	if len(g) != 1 || g[0].public || len(g[0].files) != 1 {
		t.Fatalf("gists %+v", g)
	}
	// Exactly the allowed fields, and the values of this setup.
	m := e.recordOf(userID)
	if !slices.Equal(keys(m), []string{"app", "owner", "version", "workerUrl"}) ||
		!slices.Equal(keys(m["owner"]), []string{"id", "login", "type"}) ||
		!slices.Equal(keys(m["app"]), []string{"clientId", "id", "slug"}) {
		t.Errorf("record fields %v", m)
	}
	want := newRecord(owner{Login: "Octo", ID: userID, Type: typeUser}, e.workerSrv.URL, recordApp{Slug: "nibfin-octo", ID: 9, ClientID: "Iv23new"})
	if g[0].files[recordFile(userID)] != want.encode() {
		t.Errorf("record %s, want %s", g[0].files[recordFile(userID)], want.encode())
	}
	if c := items(t, r)[idRecord]; !c.Confirmed || c.State != stateCreated {
		t.Errorf("record = %+v", c)
	}
	if rec := r["record"].(map[string]string); rec["gist"] != "https://gist.github.com/g2" {
		t.Errorf("result record %v", rec)
	}
	e.leaks(r, err)

	// A run again finds the gist and writes nothing.
	e.gh.gistWrites = nil
	plan, r, err = e.run(Params{})
	if err != nil {
		t.Fatalf("again: %v", err)
	}
	if plan.Steps[len(plan.Steps)-1].Current != "present" || len(e.gh.gistWrites) != 0 || len(e.gh.recordGists()) != 1 {
		t.Errorf("again: %+v, writes %q", plan.Steps[len(plan.Steps)-1], e.gh.gistWrites)
	}
	if c := items(t, r)[idRecord]; !c.Confirmed || c.State != stateNoChange {
		t.Errorf("record again = %+v", c)
	}
}

func TestChangedWorkerURLIsUpdatedInPlace(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.setRecord(func(r *record) { r.WorkerURL = "https://nibfin-42.old.workers.dev" })
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(e.gh.gistWrites) != 1 || !strings.HasPrefix(e.gh.gistWrites[0], "PATCH gists/rec1 ") || strings.Contains(e.gh.gistWrites[0], "description") {
		t.Errorf("writes %q", e.gh.gistWrites)
	}
	if m := e.recordOf(userID); m["workerUrl"] != e.workerSrv.URL {
		t.Errorf("record %v", m)
	}
	if c := items(t, r)[idRecord]; !c.Confirmed || c.State != stateUpdated {
		t.Errorf("record = %+v", c)
	}
	e.leaks(r, err)
}

func TestUnusableRecordIsRewritten(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.gh.gists[0].files[recordFile(userID)] = "not json"
	plan, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if st := plan.Steps[len(plan.Steps)-1]; st.Current != "not usable; rewritten" {
		t.Errorf("item %+v", st)
	}
	if len(e.gh.gistWrites) != 1 || e.gh.gists[0].files[recordFile(userID)] != e.testRecord(owner{Login: "Octo", ID: userID, Type: typeUser}).encode() {
		t.Errorf("writes %q", e.gh.gistWrites)
	}
	if c := items(t, r)[idRecord]; !c.Confirmed || c.State != stateCreated {
		t.Errorf("record = %+v", c)
	}
}

func TestOrgRecordIsAddedBesideTheUsers(t *testing.T) {
	e := newEnv(t)
	e.recorded()
	userFile := e.gh.gists[0].files[recordFile(userID)]
	e.org = true
	e.gh.routes["GET orgs/acme"] = ghAnswer{body: map[string]any{"login": "acme", "id": orgID}}
	e.gh.routes["GET user/memberships/orgs/acme"] = ghAnswer{body: map[string]string{"state": "active", "role": "admin"}}
	_, r, err := e.run(Params{Org: "acme"})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	g := e.gh.recordGists()
	if len(g) != 1 || len(g[0].files) != 2 || g[0].files[recordFile(userID)] != userFile {
		t.Fatalf("gist %+v", g)
	}
	// The PATCH names only the organization's file.
	if len(e.gh.gistWrites) != 1 || strings.Contains(e.gh.gistWrites[0], recordFile(userID)) {
		t.Errorf("writes %q", e.gh.gistWrites)
	}
	m := e.recordOf(orgID)
	if o := m["owner"].(map[string]any); o["login"] != "acme" || o["type"] != typeOrg || o["id"] != float64(orgID) {
		t.Errorf("record %v", m)
	}
	if c := items(t, r)[idRecord]; !c.Confirmed || c.State != stateCreated {
		t.Errorf("record = %+v", c)
	}
}

func TestRecordAppDataIsVerified(t *testing.T) {
	// The Worker reports its App: that slug and id are written.
	e := newEnv(t)
	e.installed()
	e.wk.reportApp = true
	e.gh.gists = nil
	if _, _, err := e.run(Params{}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if a := e.recordOf(userID)["app"].(map[string]any); a["slug"] != "nibfin-octo" || a["id"] != float64(9) {
		t.Errorf("app %v", a)
	}
	post := slices.Index(e.gh.calls, "POST gists")
	if post < 0 || slices.Contains(e.gh.calls[:post], "GET apps/nibfin-octo") {
		t.Errorf("slug read from GitHub although the Worker reported it: %q", e.gh.calls)
	}

	// A slug GitHub does not confirm for the client id is left out.
	e = newEnv(t)
	e.installed()
	e.gh.gists = nil
	e.app.clientID = "Iv23other"
	e.cf.vars[varClientID] = "Iv23other"
	e.app.slug = "renamed"
	e.wk.key = keyUsable
	if _, _, err := e.run(Params{}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if a := e.recordOf(userID)["app"].(map[string]any); !slices.Equal(keys(a), []string{"clientId"}) || a["clientId"] != "Iv23other" {
		t.Errorf("app %v", a)
	}
}

func TestDuplicateRecordGistsUseTheOldest(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.gh.gists = append([]*fakeGist{{id: "rec9", desc: recordDescription(), ownerID: userID, created: "2026-12-01T00:00:00Z", files: map[string]string{}}}, e.gh.gists...)
	_, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(e.gh.gistWrites) != 0 || r["record"].(map[string]string)["gist"] != "https://gist.github.com/rec1" {
		t.Errorf("writes %q, result %v", e.gh.gistWrites, r["record"])
	}
	notes := r[op.ResultNotes].([]string)
	if !slices.ContainsFunc(notes, func(n string) bool {
		return strings.Contains(n, "https://gist.github.com/rec9") && strings.Contains(n, "only the oldest")
	}) {
		t.Errorf("notes %q", notes)
	}
}

func TestRecordScopeAndWriteFailures(t *testing.T) {
	// Without the gist scope setup stops in Plan, before the image, the
	// container or any write.
	e := newEnv(t)
	e.gh.scopes = strp("repo, read:org")
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeScopeMissing || !strings.Contains(err.Error(), "gh auth refresh -s gist") {
		t.Errorf("scope: %v", err)
	}
	if e.boxes != 0 || len(e.host.calls) != 0 || len(e.gh.gistWrites) != 0 {
		t.Errorf("after the refusal: boxes %d, podman %v, writes %q", e.boxes, e.host.calls, e.gh.gistWrites)
	}
	e.gh.scopes = nil
	e.gh.routes["GET gists?per_page=100&page=1"] = ghAnswer{status: 500}
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeGitHubAPIFailed || e.boxes != 0 {
		t.Errorf("listing: %v", err)
	}
	e = newEnv(t)
	e.installed()
	e.gh.routes["GET gists/rec1"] = ghAnswer{status: 500}
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeGitHubAPIFailed || e.boxes != 0 {
		t.Errorf("gist: %v", err)
	}

	for _, tc := range []struct {
		name, route string
		status      int
		code        string
	}{
		{"post refused", "POST gists", 403, op.CodeScopeMissing},
		{"post fails", "POST gists", 502, op.CodeGitHubAPIFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			e.installed()
			e.gh.gists = nil
			e.gh.routes[tc.route] = ghAnswer{status: tc.status}
			_, r, err := e.run(Params{})
			if op.Code(err) != tc.code {
				t.Errorf("err %v", err)
			}
			if r != nil {
				if c := items(t, r)[idRecord]; c.Confirmed {
					t.Errorf("record %+v", c)
				}
			}
			if n := strings.Count(strings.Join(e.gh.calls, "\n"), "POST gists"); n != 1 {
				t.Errorf("posted %d times", n)
			}
		})
	}
	e = newEnv(t)
	e.installed()
	e.setRecord(func(r *record) { r.App.ClientID = "Iv23older" })
	e.gh.routes["PATCH gists/rec1"] = ghAnswer{status: 404}
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeScopeMissing {
		t.Errorf("patch: %v", err)
	}
	// A slug that cannot be checked stops before the write.
	e = newEnv(t)
	e.installed()
	e.gh.gists = nil
	e.gh.routes["GET apps/nibfin-octo"] = ghAnswer{status: 502}
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeGitHubAPIFailed || len(e.gh.gistWrites) != 0 {
		t.Errorf("slug: %v, writes %q", err, e.gh.gistWrites)
	}
	// A Worker that is not ready leaves the record unwritten.
	e = newEnv(t)
	e.installed()
	e.gh.gists = nil
	delete(e.cf.secrets, secretKey)
	if _, _, err := e.run(Params{}); op.Code(err) != op.CodeAppKeyLost || len(e.gh.gistWrites) != 0 {
		t.Errorf("key lost: %v, writes %q", err, e.gh.gistWrites)
	}
}

func TestRecordReadBack(t *testing.T) {
	// A record changed after Apply is not confirmed.
	e := newEnv(t)
	e.installed()
	o := New(Params{Interact: e.ia})
	p, err := o.Plan(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Apply(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	e.setRecord(func(r *record) { r.WorkerURL = "https://nibfin-42.moved.workers.dev" })
	r, err := o.ReadBack(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	if c := items(t, r)[idRecord]; c.Confirmed || c.State != "different" {
		t.Errorf("record %+v", c)
	}
	e.gh.gists = nil
	r, _ = o.ReadBack(t.Context(), p)
	if c := items(t, r)[idRecord]; c.Confirmed || c.State != "absent" {
		t.Errorf("record %+v", c)
	}
	e.gh.routes["GET gists?per_page=100&page=1"] = ghAnswer{status: 500}
	if _, err := o.ReadBack(t.Context(), p); op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("read back: %v", err)
	}
}
