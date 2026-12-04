package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// noLeak fails when a credential appears in the steps, the events or the
// container's arguments.
func (e *env) noLeak(shown ...string) {
	e.t.Helper()
	sb, _ := json.Marshal(e.ia.steps)
	shown = append(shown, string(sb))
	for _, c := range e.box.cmds {
		shown = append(shown, strings.Join(c.argv, " "), strings.Join(c.env, " "))
	}
	for _, a := range e.host.calls {
		shown = append(shown, strings.Join(a, " "))
	}
	all := strings.Join(shown, "\n")
	for _, secret := range []string{cfTok, ghTok, "PEMKEY", "worker-secret"} {
		if strings.Contains(all, secret) {
			e.t.Errorf("%q appears in output, arguments or steps", secret)
		}
	}
}

func TestSetupAccount(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.installed()
	a, ok, err := SetupAccount(ctx, e.gh)
	if err != nil || !ok || a.Login() != "Octo" || a.ID() != userID || a.WorkerName() != "nibfin-42" {
		t.Errorf("installed: %+v %v %v", a, ok, err)
	}
	if !strings.HasSuffix(e.gh.calls[len(e.gh.calls)-1], "apps/nibfin-octo") {
		t.Errorf("calls %q", e.gh.calls)
	}

	// Another owner's App under the slug, or none, is not a setup account.
	e.app.ownerID = 1
	if _, ok, err := SetupAccount(ctx, e.gh); ok || err != nil {
		t.Errorf("other owner: %v %v", ok, err)
	}
	e.app.exists = false
	if _, ok, err := SetupAccount(ctx, e.gh); ok || err != nil {
		t.Errorf("no App: %v %v", ok, err)
	}
	e.gh.routes["GET apps/nibfin-octo"] = ghAnswer{status: 403}
	if _, ok, err := SetupAccount(ctx, e.gh); ok || err != nil {
		t.Errorf("403: %v %v", ok, err)
	}
	e.gh.routes["GET apps/nibfin-octo"] = ghAnswer{status: 502}
	if _, ok, err := SetupAccount(ctx, e.gh); ok || op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("502: %v %v", ok, err)
	}
	e.gh.routes["GET user"] = ghAnswer{status: 401}
	if _, _, err := SetupAccount(ctx, e.gh); op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("user: %v", err)
	}
	if InstallURL("nibfin-octo") != "https://github.com/apps/nibfin-octo/installations/new" {
		t.Error(InstallURL("nibfin-octo"))
	}
}

func TestAppStatusReportsTheApp(t *testing.T) {
	yes := true
	s := appStatus{Key: keyUsable, Installed: &yes}
	s.Hook = &struct {
		URL        string `json:"url"`
		URLMatches bool   `json:"url_matches"`
		Secret     string `json:"secret"`
	}{Secret: secretMatch}
	if err := s.valid(); err != nil {
		t.Errorf("without app: %v", err)
	}
	for _, bad := range []struct {
		slug string
		id   int64
	}{{"Bad Slug", 9}, {"nibfin-octo", 0}} {
		s.App = &struct {
			Slug string `json:"slug"`
			ID   int64  `json:"id"`
		}{bad.slug, bad.id}
		if err := s.valid(); err == nil {
			t.Errorf("app %+v accepted", bad)
		}
	}
}

// finder is the lookup as init uses it, for the user Octo.
func (e *env) finder() *Finder {
	return &Finder{Account: Account{owner{Login: "Octo", ID: userID, Type: typeUser}}}
}

func TestFinderFindsTheWorker(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.installed()
	e.gh.scopes = strp("repo, read:org, gist")
	f := e.finder()
	st := f.Step()
	if st.ID != idWorker || !strings.Contains(st.Target, "nibfin-42") || !strings.Contains(st.Detail, "secret gist") || st.AfterStart {
		t.Errorf("step %+v", st)
	}
	w, err := f.Find(ctx, e.gh)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if w.URL() != e.workerSrv.URL {
		t.Errorf("url %s", w.URL())
	}
	// No image, container or Cloudflare, and GitHub is only read.
	if e.boxes != 0 || len(e.host.calls) != 0 || len(e.cf.auth) != 0 || len(e.ia.steps) != 0 {
		t.Errorf("boxes %d, podman %v, cloudflare %v, steps %v", e.boxes, e.host.calls, e.cf.auth, e.ia.steps)
	}
	for _, c := range e.gh.calls {
		if !strings.HasPrefix(c, "GET ") {
			t.Errorf("write %q", c)
		}
	}

	// An older Worker does not report its App.
	slug, why, err := w.AppSlug(ctx)
	if err != nil || slug != "" || !strings.Contains(why, "does not report its App") {
		t.Errorf("older Worker: %q %q %v", slug, why, err)
	}
	e.wk.reportApp = true
	if slug, why, err := w.AppSlug(ctx); err != nil || slug != "nibfin-octo" || why != "" {
		t.Errorf("app: %q %q %v", slug, why, err)
	}
	e.wk.key = keyRejected
	if slug, why, err := w.AppSlug(ctx); err != nil || slug != "" || !strings.Contains(why, "rejected") {
		t.Errorf("unusable key: %q %q %v", slug, why, err)
	}
	e.wk.failCode = "NOT_OWNER"
	if _, _, err := w.AppSlug(ctx); op.Code(err) != op.CodeWorkerError || !strings.Contains(err.Error(), "NOT_OWNER") {
		t.Errorf("not owner: %v", err)
	}
	if _, err := w.Repos(ctx); op.Code(err) != op.CodeWorkerError {
		t.Errorf("repos not owner: %v", err)
	}
	if err := w.Register(ctx, "o", "app"); op.Code(err) != op.CodeWorkerError {
		t.Errorf("register not owner: %v", err)
	}
	e.wk.failCode, e.wk.key = "", ""

	repos, err := w.Repos(ctx)
	if err != nil || len(repos) != 0 {
		t.Errorf("repos %v %v", repos, err)
	}
	if err := w.Register(ctx, "o", "my app"); err != nil {
		t.Fatalf("register: %v", err)
	}
	if repos, err := w.Repos(ctx); err != nil || len(repos) != 1 || repos[0] != "o/my app" {
		t.Errorf("repos %v %v", repos, err)
	}
	e.wk.regAnswer = map[string]string{"state": "registered", "repo": "o/other"}
	if err := w.Register(ctx, "o", "app"); op.Code(err) != op.CodeWorkerError {
		t.Errorf("wrong repo answer: %v", err)
	}
	for _, a := range e.wk.auth {
		if a != "Bearer "+ghTok {
			t.Errorf("auth %q", a)
		}
	}
	e.noLeak()
}

func strp(s string) *string { return &s }

// otherGist is a gist of the caller that is not the record.
func otherGist(i int) *fakeGist {
	return &fakeGist{id: fmt.Sprintf("other%d", i), desc: "notes", ownerID: userID, created: "2020-01-01T00:00:00Z", files: map[string]string{"a.txt": "a"}}
}

func TestFinderPagesAndPicksTheOldest(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.installed()
	rec := e.gh.gists[0]
	e.gh.gists = nil
	for i := range 150 {
		e.gh.gists = append(e.gh.gists, otherGist(i))
	}
	// A newer record gist with another URL comes first in the listing; the
	// oldest one is used.
	newer := &fakeGist{id: "rec2", desc: recordDescription(), ownerID: userID, created: "2026-12-01T00:00:00Z", files: map[string]string{recordFile(userID): strings.Replace(rec.files[recordFile(userID)], e.workerSrv.URL, "https://nibfin-42.other.workers.dev", 1)}}
	e.gh.gists = append(e.gh.gists, newer, rec)
	w, err := e.finder().Find(ctx, e.gh)
	if err != nil || w.URL() != e.workerSrv.URL {
		t.Fatalf("find: %v %v", w, err)
	}
	if !slices.Contains(e.gh.calls, "GET gists?per_page=100&page=2") || slices.Contains(e.gh.calls, "GET gists?per_page=100&page=3") || !slices.Contains(e.gh.calls, "GET gists/rec1") {
		t.Errorf("calls %q", e.gh.calls)
	}
	// Exactly 100 gists end with an empty second page.
	e.gh.gists = e.gh.gists[:99]
	e.gh.gists = append(e.gh.gists, rec)
	e.gh.calls = nil
	if _, err := e.finder().Find(ctx, e.gh); err != nil || !slices.Contains(e.gh.calls, "GET gists?per_page=100&page=2") {
		t.Errorf("100 gists: %v %q", err, e.gh.calls)
	}
}

func TestFinderRecordMissingOrInvalid(t *testing.T) {
	ctx := context.Background()
	file := recordFile(userID)
	for _, tc := range []struct {
		name  string
		set   func(e *env)
		inErr string
	}{
		{"no gist", func(e *env) { e.gh.gists = nil }, "no Nibfin Worker record for Octo in your gists; run gh nibfin setup first"},
		{"no file", func(e *env) { e.gh.gists[0].files = map[string]string{recordFile(orgID): "{}"} }, "run gh nibfin setup first"},
		{"public gist", func(e *env) { e.gh.gists[0].public = true }, "run gh nibfin setup first"},
		{"another owner's gist", func(e *env) { e.gh.gists[0].ownerID = 5 }, "run gh nibfin setup first"},
		{"other description", func(e *env) { e.gh.gists[0].desc = "Nibfin" }, "run gh nibfin setup first"},
		{"gist gone", func(e *env) { e.gh.routes["GET gists/rec1"] = ghAnswer{status: 404} }, "run gh nibfin setup first"},
		{"not JSON", func(e *env) { e.gh.gists[0].files[file] = "nope" }, "not usable"},
		{"unknown field", func(e *env) {
			e.gh.gists[0].files[file] = strings.Replace(e.gh.gists[0].files[file], `"version"`, `"token": "x", "version"`, 1)
		}, "unknown field"},
		{"trailing data", func(e *env) { e.gh.gists[0].files[file] += "{}" }, "trailing data"},
		{"truncated", func(e *env) { e.gh.truncated = true }, "truncated"},
		{"version", func(e *env) { e.setRecord(func(r *record) { r.Version = 2 }) }, "version 2"},
		{"other owner", func(e *env) { e.setRecord(func(r *record) { r.Owner.ID = 5 }) }, "names the User 5"},
		{"owner type", func(e *env) { e.setRecord(func(r *record) { r.Owner.Type = typeOrg }) }, "names the Organization"},
		{"login", func(e *env) { e.setRecord(func(r *record) { r.Owner.Login = "-bad" }) }, "the login"},
		{"foreign host", func(e *env) { e.setRecord(func(r *record) { r.WorkerURL = "https://evil.example.com" }) }, "is not nibfin-42 on workers.dev"},
		{"another Worker", func(e *env) { e.setRecord(func(r *record) { r.WorkerURL = "https://nibfin-43.octo.workers.dev" }) }, "is not nibfin-42"},
		{"client id", func(e *env) { e.setRecord(func(r *record) { r.App.ClientID = "" }) }, "client id"},
		{"slug", func(e *env) { e.setRecord(func(r *record) { r.App.Slug = "Bad Slug" }) }, "slug"},
		{"app id", func(e *env) { e.setRecord(func(r *record) { r.App.ID = -1 }) }, "App id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			e.installed()
			tc.set(e)
			_, err := e.finder().Find(ctx, e.gh)
			if op.Code(err) != op.CodeWorkerMissing || !strings.Contains(err.Error(), tc.inErr) || !strings.Contains(err.Error(), "gh nibfin setup") {
				t.Errorf("err %v", err)
			}
			if len(e.wk.auth) != 0 {
				t.Errorf("the Worker was called: %v", e.wk.auth)
			}
			e.noLeak(err.Error())
		})
	}

	// An organization's members are sent to an admin.
	e := newEnv(t)
	f := &Finder{Account: Account{owner{Login: "acme", ID: orgID, Type: typeOrg}}}
	if _, err := f.Find(ctx, e.gh); op.Code(err) != op.CodeWorkerMissing || !strings.Contains(err.Error(), "ask an admin of acme for the Nibfin Worker URL") {
		t.Errorf("org: %v", err)
	}
}

// setRecord changes the installed record.
func (e *env) setRecord(change func(*record)) {
	r := e.testRecord(owner{Login: "Octo", ID: userID, Type: typeUser})
	change(&r)
	e.gh.gists[0].files[recordFile(userID)] = r.encode()
}

func TestFinderFailures(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		set  func(e *env)
		code string
		in   string
	}{
		{"no gist scope", func(e *env) { e.gh.scopes = strp("repo, read:org") }, op.CodeScopeMissing, "gh auth refresh -s gist"},
		{"user unreadable", func(e *env) { e.gh.routes["GET user"] = ghAnswer{status: 502} }, op.CodeGitHubAPIFailed, "read the gh login"},
		{"user without id", func(e *env) { e.gh.routes["GET user"] = ghAnswer{body: map[string]any{"login": "Octo"}} }, op.CodeGitHubAPIFailed, "no account"},
		{"no token", func(e *env) {
			ghToken = func() (string, error) { return "", op.Errorf(op.CodeAuthUnavailable, "no login") }
		}, op.CodeAuthUnavailable, "no login"},
		{"listing refused", func(e *env) { e.gh.routes["GET gists?per_page=100&page=1"] = ghAnswer{status: 403} }, op.CodeScopeMissing, "gh auth refresh -s gist"},
		{"listing fails", func(e *env) { e.gh.routes["GET gists?per_page=100&page=1"] = ghAnswer{status: 500} }, op.CodeGitHubAPIFailed, "list your gists"},
		{"gist refused", func(e *env) { e.gh.routes["GET gists/rec1"] = ghAnswer{status: 403} }, op.CodeScopeMissing, "gh auth refresh -s gist"},
		{"gist fails", func(e *env) { e.gh.routes["GET gists/rec1"] = ghAnswer{status: 500} }, op.CodeGitHubAPIFailed, "https://gist.github.com/rec1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			e.installed()
			tc.set(e)
			_, err := e.finder().Find(ctx, e.gh)
			if op.Code(err) != tc.code || !strings.Contains(err.Error(), tc.in) {
				t.Errorf("err %v", err)
			}
		})
	}

	// A login without a scope header continues.
	e := newEnv(t)
	e.installed()
	if _, err := e.finder().Find(ctx, e.gh); err != nil {
		t.Errorf("no scope header: %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := e.finder().Find(cctx, e.gh); op.Code(err) != op.CodeCancelled {
		t.Errorf("cancelled: %v", err)
	}
}

func TestIsWorkerURL(t *testing.T) {
	o := owner{Login: "Octo", ID: userID, Type: typeUser}
	if !isWorkerURL("https://nibfin-42.octo.workers.dev", o) {
		t.Error("the Worker URL is refused")
	}
	for _, bad := range []string{
		"http://nibfin-42.octo.workers.dev",
		"https://nibfin-42.octo.workers.dev/",
		"https://nibfin-42.octo.workers.dev:8443",
		"https://nibfin-42.octo.workers.dev?x=1",
		"https://nibfin-42.octo.workers.dev.evil.com",
		"https://nibfin-42.a.b.workers.dev",
		"https://nibfin-42..workers.dev",
		"https://nibfin-42.Octo.workers.dev",
		"https://user@nibfin-42.octo.workers.dev",
		"https://nibfin-420.octo.workers.dev",
		"https://nibfin-4.octo.workers.dev",
		"https://evil.com/https://nibfin-42.octo.workers.dev",
	} {
		if isWorkerURL(bad, o) {
			t.Errorf("%q accepted", bad)
		}
	}
}
