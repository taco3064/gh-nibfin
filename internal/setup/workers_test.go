package setup

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

const commitA = "0123456789abcdef0123456789abcdef01234567"

func TestListRecords(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	if r, err := ListRecords(ctx, e.gh); err != nil || len(r.Workers)+len(r.Invalid) > 0 {
		t.Errorf("no gist: %+v, %v", r, err)
	}
	e.installed()
	e.orgRecorded()
	g := e.gh.recordGists()[0]
	g.files["nibfin-worker-5.json"] = "{"
	g.files["nibfin-worker-6.json"] = `{"owner":{"type":"Bot"}}`
	g.files["notes.txt"] = "kept"
	r, err := ListRecords(ctx, e.gh)
	if err != nil || len(r.Workers) != 2 || len(r.Invalid) != 2 {
		t.Fatalf("records = %+v, %v", r, err)
	}
	// The file names sort the records: 5, 6, 42, 77.
	user, org := r.Workers[0], r.Workers[1]
	if user.OwnerID() != userID || user.Org() || user.OwnerLogin() != "Octo" || user.URL() != e.workerSrv.URL || org.OwnerID() != orgID || !org.Org() {
		t.Errorf("workers %+v %+v", user, org)
	}
	if !strings.Contains(r.Invalid[0], "nibfin-worker-5.json") || !strings.Contains(r.Invalid[1], `"Bot"`) {
		t.Errorf("invalid %v", r.Invalid)
	}
	none := "repo"
	e.gh.scopes = &none
	if _, err := ListRecords(ctx, e.gh); op.Code(err) != op.CodeScopeMissing {
		t.Errorf("no gist scope: %v", err)
	}
	e.gh.scopes = nil
	e.gh.routes["GET gists/rec1"] = ghAnswer{status: 500}
	if _, err := ListRecords(ctx, e.gh); op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("failing gist read: %v", err)
	}
	e.gh.routes["GET gists/rec1"] = ghAnswer{status: 404}
	if r, err := ListRecords(ctx, e.gh); err != nil || len(r.Workers)+len(r.Invalid) > 0 {
		t.Errorf("gone gist: %+v %v", r, err)
	}
	delete(e.gh.routes, "GET gists/rec1")
	ghToken = func() (string, error) { return "", op.Errorf(op.CodeAuthUnavailable, "no") }
	if _, err := ListRecords(ctx, e.gh); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("no token: %v", err)
	}
}

func TestWorkerAt(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.acceptLocal(orgID)
	e.gh.routes["GET user/77"] = ghAnswer{body: map[string]any{"login": "acme", "id": orgID, "type": "Organization"}}
	w, err := WorkerAt(ctx, e.gh, e.workerSrv.URL)
	if err != nil || w.OwnerLogin() != "acme" || !w.Org() {
		t.Fatalf("WorkerAt = %+v, %v", w, err)
	}
	if _, err := WorkerAt(ctx, e.gh, "https://evil.example"); op.Code(err) != op.CodeWorkerMissing {
		t.Errorf("bad URL: %v", err)
	}
	e.gh.routes["GET user/77"] = ghAnswer{body: map[string]any{"login": "acme", "id": 1, "type": "Organization"}}
	if _, err := WorkerAt(ctx, e.gh, e.workerSrv.URL); op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("other account: %v", err)
	}
	e.gh.routes["GET user/77"] = ghAnswer{status: 500}
	if _, err := WorkerAt(ctx, e.gh, e.workerSrv.URL); op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("failing GitHub: %v", err)
	}
	e.gh.routes["GET user/77"] = ghAnswer{body: map[string]any{"login": "acme", "id": orgID, "type": "Organization"}}
	ghToken = func() (string, error) { return "", op.Errorf(op.CodeAuthUnavailable, "no") }
	if _, err := WorkerAt(ctx, e.gh, e.workerSrv.URL); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("no token: %v", err)
	}
}

// recorded is the user's recorded Worker.
func (e *env) recordedWorker() RecordedWorker {
	e.t.Helper()
	r, err := ListRecords(context.Background(), e.gh)
	if err != nil || len(r.Workers) == 0 {
		e.t.Fatalf("records: %+v %v", r, err)
	}
	return r.Workers[0]
}

func TestWorkerBuildAndAccess(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.installed()
	w := e.recordedWorker()
	for _, c := range []struct {
		live map[string]any
		want string
	}{{map[string]any{"build": commitA}, commitA}, {map[string]any{"build": nil}, ""}, {map[string]any{}, ""}, {map[string]any{"build": "main"}, ""}} {
		e.wk.live = c.live
		if b, err := w.Build(ctx); err != nil || b != c.want {
			t.Errorf("%v: %q %v", c.live, b, err)
		}
	}
	e.wk.reportApp = true
	e.wk.perms, e.wk.events = map[string]string{"issues": "write"}, []string{"push"}
	a, err := w.Access(ctx)
	if err != nil || !a.Owner || a.Key != keyUsable || a.Slug != "nibfin-octo" || !a.Installed || a.Permissions["issues"] != "write" || a.Events[0] != "push" {
		t.Errorf("owner: %+v %v", a, err)
	}
	// An older Worker does not report its App: the record's slug is used.
	e.wk.reportApp = false
	if a, _ := w.Access(ctx); a.Slug != "nibfin-octo" {
		t.Errorf("record slug: %+v", a)
	}
	e.wk.failCode = "NOT_ADMIN"
	if a, err := w.Access(ctx); err != nil || a.Owner {
		t.Errorf("member: %+v %v", a, err)
	}
	e.wk.failCode = "BOOM"
	if _, err := w.Access(ctx); op.Code(err) != op.CodeWorkerError {
		t.Errorf("refusal: %v", err)
	}
	e.wk.failCode, e.wk.key = "", "strange"
	if _, err := w.Access(ctx); op.Code(err) != op.CodeWorkerError {
		t.Errorf("bad answer: %v", err)
	}
	e.workerSrv.Close()
	if _, err := w.Build(ctx); op.Code(err) != op.CodeWorkerError {
		t.Errorf("no answer: %v", err)
	}
}

func TestGaps(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.installed()
	w := e.recordedWorker()
	full := map[string]any{}
	for k, v := range appPermissions {
		full[k] = v
	}
	full["administration"] = "write" // a higher level satisfies read
	app := func(perms map[string]any, events []string) {
		e.gh.routes["GET apps/nibfin-octo"] = ghAnswer{body: map[string]any{"id": 9, "slug": "nibfin-octo", "client_id": "Iv23old", "owner": map[string]any{"login": "Octo", "id": userID}, "permissions": perms, "events": events}}
	}
	inst := map[string]string{}
	for k, v := range appPermissions {
		inst[k] = v
	}
	a := Access{Owner: true, Slug: "nibfin-octo", Installed: true, Permissions: inst, Events: appEvents}

	app(full, appEvents)
	g, err := w.Gaps(ctx, e.gh, a)
	if err != nil || len(g.App) != 0 || len(g.Install) != 0 || g.Unknown != "" || g.Settings != "https://github.com/settings/apps/nibfin-octo/permissions" || g.Approve != "https://github.com/settings/installations" {
		t.Errorf("current: %+v %v", g, err)
	}
	// The App lacks one permission and one event; the installation lacks
	// one more that the App has.
	less := map[string]any{}
	for k, v := range full {
		less[k] = v
	}
	delete(less, "workflows")
	app(less, appEvents[1:])
	a.Permissions = map[string]string{}
	for k, v := range inst {
		a.Permissions[k] = v
	}
	a.Permissions["issues"] = "read"
	delete(a.Permissions, "workflows")
	g, _ = w.Gaps(ctx, e.gh, a)
	if strings.Join(g.App, ",") != "event "+appEvents[0]+",workflows: write" || strings.Join(g.Install, ",") != "issues: write" {
		t.Errorf("gaps: %+v", g)
	}
	// An App and installation from before the verification line still read
	// Actions and commit statuses: first the App lacks write, then, once the
	// owner has saved it there, only the installation does.
	old := map[string]any{}
	for k, v := range full {
		old[k] = v
	}
	old["actions"], old["statuses"] = "read", "read"
	a.Permissions = map[string]string{}
	for k, v := range inst {
		a.Permissions[k] = v
	}
	a.Permissions["actions"], a.Permissions["statuses"] = "read", "read"
	app(old, appEvents)
	g, err = w.Gaps(ctx, e.gh, a)
	if err != nil || strings.Join(g.App, ",") != "actions: write,statuses: write" || len(g.Install) != 0 || g.Settings != "https://github.com/settings/apps/nibfin-octo/permissions" {
		t.Errorf("read-only App: %+v %v", g, err)
	}
	app(full, appEvents)
	g, err = w.Gaps(ctx, e.gh, a)
	if err != nil || len(g.App) != 0 || strings.Join(g.Install, ",") != "actions: write,statuses: write" || g.Approve != "https://github.com/settings/installations" {
		t.Errorf("read-only installation: %+v %v", g, err)
	}
	// What is not reported is unknown.
	app(nil, nil)
	g, _ = w.Gaps(ctx, e.gh, Access{Owner: true, Slug: "nibfin-octo"})
	if !strings.Contains(g.Unknown, "does not report the App's permissions") || !strings.Contains(g.Unknown, "not installed") {
		t.Errorf("unknown: %+v", g)
	}
	g, _ = w.Gaps(ctx, e.gh, Access{Owner: true, Slug: "nibfin-octo", Installed: true})
	if !strings.Contains(g.Unknown, "installation's permissions") {
		t.Errorf("older Worker: %+v", g)
	}
	if g, _ := w.Gaps(ctx, e.gh, Access{Owner: true}); !strings.Contains(g.Unknown, "reports no App") {
		t.Errorf("no slug: %+v", g)
	}
	e.gh.routes["GET apps/nibfin-octo"] = ghAnswer{status: 500}
	if _, err := w.Gaps(ctx, e.gh, a); op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("failing GitHub: %v", err)
	}
	// An organization's pages.
	o := RecordedWorker{o: owner{Login: "acme", ID: orgID, Type: typeOrg}}
	if g, _ := o.Gaps(ctx, e.gh, Access{Owner: true}); !strings.Contains(g.Unknown, "setup --org acme") || g.Approve != "https://github.com/organizations/acme/settings/installations" {
		t.Errorf("org: %+v", g)
	}
}

func TestRedeployer(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.installed()
	w := e.recordedWorker()
	startBox = func(_ context.Context, _ podmanHost, ref, name string) (box, error) {
		e.boxes++
		if ref != testRef || name != "nibfin-upgrade-42" {
			t.Errorf("startBox(%s, %s)", ref, name)
		}
		return e.box, nil
	}
	e.env[tokenEnv] = "cf-api-token"
	if s := LoginStep(); !strings.Contains(s.Detail, "API token") {
		t.Errorf("login item %+v", s)
	}
	r := &Redeployer{Ref: testRef, Name: "nibfin-upgrade-42", Interact: e.ia}
	if err := r.Deploy(ctx, w); op.Code(err) != op.CodeNotApplied {
		t.Errorf("deploy before sign-in: %v", err)
	}
	if ok, err := r.Present(ctx); !ok || err != nil {
		t.Errorf("Present = %v %v", ok, err)
	}
	if err := r.SignIn(ctx); err != nil {
		t.Fatal(err)
	}
	before := map[string]string{}
	for k, v := range e.cf.vars {
		before[k] = v
	}
	if err := r.Deploy(ctx, w); err != nil {
		t.Fatal(err)
	}
	r.Close(ctx)
	r.Close(ctx)
	for _, c := range e.box.cmds {
		if c.argv[0] == "wrangler" && c.argv[1] == "login" {
			t.Error("device login with an API token")
		}
		for _, a := range c.argv {
			if strings.Contains(a, "cf-api-token") {
				t.Errorf("token in argv %v", c.argv)
			}
		}
	}
	d := e.deploys()
	if e.box.token != "cf-api-token" || e.box.wrapped != 1 || len(d) != 1 || d[0].argv[4] != "keep" || e.box.removed != 1 || e.boxes != 1 {
		t.Fatalf("token %q wrapped %d deploys %v removed %d", e.box.token, e.box.wrapped, d, e.box.removed)
	}
	// The redeploy keeps the bundle and the vars, and has the Durable Object
	// move to the new code well before upgrade stops reading its build.
	argv := d[0].argv
	for _, want := range []string{"--durable-objects-code-update-mode=deferred 30s", "--no-bundle", "--name", varOwner + ":Octo", varSlug + ":nibfin-octo"} {
		if !slices.Contains(argv, want) {
			t.Errorf("deploy argv lacks %q: %v", want, argv)
		}
	}
	for k, v := range before {
		if e.cf.vars[k] != v {
			t.Errorf("var %s = %q, was %q", k, e.cf.vars[k], v)
		}
	}
	if e.cf.secrets[secretKey] != testPEM {
		t.Error("secrets changed")
	}
	for _, a := range e.cf.auth {
		if a != "Bearer cf-api-token" {
			t.Errorf("Cloudflare auth %q", a)
		}
	}
	steps := e.ia.steps
	if len(steps) == 0 || !strings.Contains(steps[len(steps)-1].Message, tokenEnv) {
		t.Errorf("steps %+v", steps)
	}

	// A Worker missing from the account is never created.
	e.cf.exists = false
	r2 := &Redeployer{Ref: testRef, Name: "nibfin-upgrade-42", Interact: e.ia}
	if err := r2.SignIn(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r2.Deploy(ctx, w); op.Code(err) != op.CodeWorkerMissing {
		t.Errorf("missing Worker: %v", err)
	}
	e.cf.failPath = "/settings"
	if err := r2.Deploy(ctx, w); op.Code(err) != op.CodeCloudflareAPIFailed {
		t.Errorf("failing Cloudflare: %v", err)
	}

	// Without the token: one device login.
	delete(e.env, tokenEnv)
	e.cf.failPath = ""
	if s := LoginStep(); !strings.Contains(s.Detail, "one device approval") {
		t.Errorf("login item %+v", s)
	}
	e.box.cmds = nil
	r3 := &Redeployer{Ref: testRef, Name: "nibfin-upgrade-42", Interact: e.ia}
	if err := r3.SignIn(ctx); err != nil {
		t.Fatal(err)
	}
	if c := e.box.cmds[0]; c.argv[0] != "wrangler" || c.argv[1] != "login" {
		t.Errorf("first command %v", c.argv)
	}

	// A stopped machine stops before any write.
	e.host.stopped = true
	if _, err := (&Redeployer{Ref: testRef}).Present(ctx); op.Code(err) != op.CodeMachineStopped {
		t.Errorf("stopped: %v", err)
	}
	if err := (&Redeployer{Ref: testRef}).SignIn(ctx); op.Code(err) != op.CodeMachineStopped {
		t.Errorf("stopped sign-in: %v", err)
	}
	e.host.stopped = false
	detectHost = func(context.Context) (podmanHost, error) { return nil, op.Errorf(op.CodePodmanMissing, "no") }
	if _, err := (&Redeployer{Ref: testRef}).Present(ctx); op.Code(err) != op.CodePodmanMissing {
		t.Errorf("no podman: %v", err)
	}
	detectHost = func(context.Context) (podmanHost, error) { return e.host, nil }
	startBox = func(context.Context, podmanHost, string, string) (box, error) {
		return nil, op.Errorf(op.CodePodmanFailed, "no box")
	}
	if err := (&Redeployer{Ref: testRef}).SignIn(ctx); op.Code(err) != op.CodePodmanFailed {
		t.Errorf("no box: %v", err)
	}
}

func TestSetupAgainWithToken(t *testing.T) {
	e := newEnv(t)
	e.installed()
	e.env[tokenEnv] = "cf-api-token"
	p, r, err := e.run(Params{})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if !strings.Contains(p.Notes[0], tokenEnv) {
		t.Errorf("notes %v", p.Notes)
	}
	for _, s := range p.Steps {
		if s.ID == idLogin && !strings.Contains(s.Detail, "no device approval") {
			t.Errorf("login item %+v", s)
		}
	}
	for _, c := range e.box.cmds {
		if c.argv[0] == "wrangler" && c.argv[1] == "login" {
			t.Error("device login with an API token")
		}
	}
	if items(t, r)[idLogin].Confirmed != true || e.box.token != "cf-api-token" {
		t.Errorf("result %v", r)
	}
	// A failing store of the token is a login failure.
	e.box.cmds = nil
	b := &failingBox{fakeBox: e.box}
	if _, err := signIn(context.Background(), b, nil, e.ia); op.Code(err) != op.CodePodmanFailed {
		t.Errorf("store failure: %v", err)
	}
}

// failingBox fails every command with podman's status 125.
type failingBox struct{ *fakeBox }

func (b *failingBox) run(context.Context, command) error { return exitErr{125} }
