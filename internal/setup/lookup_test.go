package setup

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// finder is the lookup as init uses it, on the fake world. startBox accepts
// init's container name.
func (e *env) finder(name string) *Finder {
	startBox = func(_ context.Context, _ podmanHost, ref, got string) (box, error) {
		e.boxes++
		if ref != testRef || got != name {
			e.t.Errorf("startBox(%s, %s)", ref, got)
		}
		return e.box, nil
	}
	return &Finder{Account: Account{owner{Login: "Octo", ID: userID, Type: typeUser}}, Interact: e.ia, Command: "init"}
}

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

func TestFinderFindsTheWorker(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.installed()
	f := e.finder("nibfin-init-42-99")
	img, err := f.Prepare(ctx)
	if err != nil || img.ID != idImage || !img.NoChange || img.Target != testRef {
		t.Fatalf("prepare: %+v %v", img, err)
	}
	steps := f.Steps()
	if len(steps) != 2 || steps[0].ID != idLogin || steps[1].ID != idWorker || !steps[1].AfterStart || !strings.Contains(steps[1].Target, "nibfin-42") {
		t.Errorf("steps %+v", steps)
	}
	if !f.ImagePresent(ctx) {
		t.Error("image not present")
	}
	w, err := f.Find(ctx, "nibfin-init-42-99")
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if w.URL() != e.workerSrv.URL || e.boxes != 1 || e.box.removed != 1 {
		t.Errorf("url %s, boxes %d, removed %d", w.URL(), e.boxes, e.box.removed)
	}
	if len(e.ia.steps) == 0 || e.ia.steps[0].Provider != providerCloudflare || e.ia.steps[0].Kind != op.StepOpenURL {
		t.Errorf("steps %+v", e.ia.steps)
	}
	// Nothing is created or deployed.
	if len(e.deploys()) != 0 || len(e.cf.puts) != 0 {
		t.Errorf("deploys %v, puts %v", e.deploys(), e.cf.puts)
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
	for _, a := range e.cf.auth {
		if a != "Bearer "+cfTok {
			t.Errorf("cf auth %q", a)
		}
	}
	e.noLeak()
}

func TestFinderWorkerMissing(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		set  func(e *env)
	}{
		{"no subdomain", func(e *env) { e.cf.subdomain = "" }},
		{"no script", func(e *env) { e.cf.exists = false }},
		{"no App", func(e *env) { delete(e.cf.vars, varClientID) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			e.installed()
			tc.set(e)
			f := e.finder("box")
			if _, err := f.Prepare(ctx); err != nil {
				t.Fatal(err)
			}
			_, err := f.Find(ctx, "box")
			if op.Code(err) != op.CodeWorkerMissing || !strings.Contains(err.Error(), "run gh nibfin setup first") || e.box.removed != 1 {
				t.Errorf("err %v, removed %d", err, e.box.removed)
			}
			e.noLeak(err.Error())
		})
	}
}

func TestFinderFailures(t *testing.T) {
	ctx := context.Background()

	e := newEnv(t)
	f := e.finder("box")
	f.Interact = nil
	if _, err := f.Prepare(ctx); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("no interactor: %v", err)
	}
	f.Interact = e.ia
	e.host.stopped = true
	if _, err := f.Prepare(ctx); op.Code(err) != op.CodeMachineStopped || !strings.Contains(err.Error(), "run gh nibfin init again") {
		t.Errorf("stopped: %v", err)
	}
	e.host.stopped = false
	latestImage = func(context.Context) (string, error) { return "", op.Errorf(op.CodeImageUnresolved, "no image") }
	if _, err := f.Prepare(ctx); op.Code(err) != op.CodeImageUnresolved {
		t.Errorf("image: %v", err)
	}
	latestImage = func(context.Context) (string, error) { return testRef, nil }
	detectHost = func(context.Context) (podmanHost, error) { return nil, op.Errorf(op.CodePodmanMissing, "no podman") }
	if _, err := f.Prepare(ctx); op.Code(err) != op.CodePodmanMissing {
		t.Errorf("host: %v", err)
	}

	// A missing image is pulled.
	e = newEnv(t)
	e.installed()
	e.host.present = false
	f = e.finder("box")
	img, err := f.Prepare(ctx)
	if err != nil || img.NoChange || img.Current != "absent" {
		t.Fatalf("prepare %+v %v", img, err)
	}
	if err := f.Pull(ctx, img); err != nil || !f.ImagePresent(ctx) {
		t.Errorf("pull: %v", err)
	}

	// A failed sign-in removes the container; so does a cancelled one.
	e.box.loginErr = exited(t, 1)
	if _, err := f.Find(ctx, "box"); op.Code(err) != op.CodeCloudflareLoginFailed || e.box.removed != 1 {
		t.Errorf("login: %v, removed %d", err, e.box.removed)
	}
	cctx, cancel := context.WithCancel(ctx)
	e.box.onLogin = cancel
	if _, err := f.Find(cctx, "box"); op.Code(err) != op.CodeCancelled || e.box.removed != 2 {
		t.Errorf("cancel: %v, removed %d", err, e.box.removed)
	}
	e.box.loginErr, e.box.onLogin = nil, nil

	// Several Cloudflare accounts without CLOUDFLARE_ACCOUNT_ID stop.
	e.cf.accounts = append(e.cf.accounts, cfAccount{ID: strings.Repeat("1", 32), Name: "other"})
	if _, err := f.Find(ctx, "box"); op.Code(err) != op.CodeCloudflareAccountAmbiguous {
		t.Errorf("accounts: %v", err)
	}
	e.cf.accounts = e.cf.accounts[:1]
	e.cf.failPath = "/workers/subdomain"
	if _, err := f.Find(ctx, "box"); op.Code(err) != op.CodeCloudflareAPIFailed {
		t.Errorf("subdomain: %v", err)
	}
	e.cf.failPath = "/settings"
	if _, err := f.Find(ctx, "box"); op.Code(err) != op.CodeCloudflareAPIFailed {
		t.Errorf("script: %v", err)
	}
	e.cf.failPath = ""
	e.cf.subdomain = "Bad_Name"
	if _, err := f.Find(ctx, "box"); op.Code(err) != op.CodeCloudflareAPIFailed {
		t.Errorf("bad subdomain: %v", err)
	}
	ghToken = func() (string, error) { return "", op.Errorf(op.CodeAuthUnavailable, "no login") }
	if _, err := f.Find(ctx, "box"); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("token: %v", err)
	}
	startBox = func(context.Context, podmanHost, string, string) (box, error) {
		return nil, op.Errorf(op.CodePodmanFailed, "no box")
	}
	ghToken = func() (string, error) { return ghTok, nil }
	if _, err := f.Find(ctx, "box"); op.Code(err) != op.CodePodmanFailed {
		t.Errorf("box: %v", err)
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
