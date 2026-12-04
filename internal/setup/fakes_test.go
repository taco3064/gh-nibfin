package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

const (
	testRef     = "ghcr.io/taco3064/nibfin@sha256:" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testAccount = "0123456789abcdef0123456789abcdef"
	ghTok       = "gho_ghtoken"
	cfTok       = "cf-oauth-token"
	testPEM     = "-----BEGIN RSA PRIVATE KEY-----\nPEMKEY\n-----END RSA PRIVATE KEY-----\n"
	testHookSec = "github-issued-webhook-secret"
	testCode    = "thecode"
	userID      = int64(42)
	orgID       = int64(77)
)

// TestSetupHelper is the fake podman child: it exits with SETUP_EXIT.
func TestSetupHelper(t *testing.T) {
	if os.Getenv("GO_WANT_SETUP_HELPER") != "1" {
		return
	}
	fmt.Fprint(os.Stderr, os.Getenv("SETUP_STDERR"))
	var code int
	fmt.Sscan(os.Getenv("SETUP_EXIT"), &code)
	os.Exit(code)
}

// fakeHost runs the helper for every podman command and records the args.
type fakeHost struct {
	mu      sync.Mutex
	stopped bool
	present bool
	calls   [][]string
	// exit is the exit status of commands whose first argument is the key.
	exit map[string]int
}

func (h *fakeHost) NeedsStart() bool { return h.stopped }
func (h *fakeHost) Describe() string { return "the test host" }
func (h *fakeHost) Podman(ctx context.Context, args ...string) *exec.Cmd {
	h.mu.Lock()
	h.calls = append(h.calls, args)
	code := h.exit[args[0]]
	switch {
	case len(args) > 1 && args[0] == "image" && args[1] == "exists":
		if !h.present {
			code = 1
		}
	case args[0] == "pull":
		h.present = true
	}
	h.mu.Unlock()
	c := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSetupHelper$")
	c.Env = append(os.Environ(), "GO_WANT_SETUP_HELPER=1", fmt.Sprintf("SETUP_EXIT=%d", code), "SETUP_STDERR=podman says no")
	return c
}

// fakeApp is the GitHub App as the fake GitHub and Worker see it.
type fakeApp struct {
	exists     bool
	slug       string
	clientID   string
	ownerID    int64
	hookURL    string
	hookSecret string
	hidden     bool
	installed  bool
	selection  string
}

type ghAnswer struct {
	status int
	body   any
}

// fakeGH is GitHub's REST API.
type fakeGH struct {
	e      *env
	routes map[string]ghAnswer
	calls  []string
	// scopes is the X-OAuth-Scopes header of GET user; nil sends none.
	scopes *string
	// gists are the caller's gists; truncated marks their content as cut.
	gists      []*fakeGist
	truncated  bool
	gistWrites []string
}

func (f *fakeGH) DoWithContext(ctx context.Context, method, path string, body io.Reader, out any) error {
	key := method + " " + path
	f.calls = append(f.calls, key)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	a, ok := f.routes[key]
	if !ok {
		a, ok = f.gist(method, path, body)
	}
	if !ok && method == http.MethodGet && strings.HasPrefix(path, "apps/") {
		app := f.e.app
		if app.exists && path == "apps/"+app.slug {
			a = ghAnswer{body: map[string]any{"id": 9, "slug": app.slug, "client_id": app.clientID, "owner": map[string]any{"login": "x", "id": app.ownerID}}}
		} else {
			a = ghAnswer{status: 404}
		}
		ok = true
	}
	if !ok && key == "POST app-manifests/"+testCode+"/conversions" {
		app := f.e.app
		a = ghAnswer{body: map[string]any{"id": 9, "slug": app.slug, "client_id": app.clientID, "owner": map[string]any{"login": "x", "id": app.ownerID}, "pem": testPEM, "webhook_secret": app.hookSecret}}
		ok = true
	}
	if !ok {
		a = ghAnswer{status: 404}
	}
	if a.status >= 400 {
		return &api.HTTPError{StatusCode: a.status, Message: "fake " + key}
	}
	b, _ := json.Marshal(a.body)
	return json.Unmarshal(b, out)
}

// fakeCF is Cloudflare's API.
type fakeCF struct {
	mu        sync.Mutex
	accounts  []cfAccount
	subdomain string
	taken     map[string]bool
	takeAll   bool
	puts      []string
	exists    bool
	vars      map[string]string
	secrets   map[string]string
	auth      []string
	failPath  string
	paths     []string
}

func cfWrite(w http.ResponseWriter, status int, result any, errs ...cfMessage) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"success": status < 300, "errors": errs, "result": result})
}

func (f *fakeCF) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	p := r.URL.Path
	f.paths = append(f.paths, r.Method+" "+p)
	if f.failPath != "" && strings.HasSuffix(p, f.failPath) {
		cfWrite(w, 500, nil, cfMessage{Code: 10013, Message: "internal"})
		return
	}
	acct := "/accounts/" + testAccount
	script := acct + "/workers/scripts/"
	switch {
	case p == "/accounts":
		cfWrite(w, 200, f.accounts)
	case p == acct+"/workers/subdomain" && r.Method == http.MethodGet:
		if f.subdomain == "" {
			cfWrite(w, 404, nil, cfMessage{Code: 10007, Message: "no subdomain"})
			return
		}
		cfWrite(w, 200, map[string]string{"subdomain": f.subdomain})
	case p == acct+"/workers/subdomain" && r.Method == http.MethodPut:
		var body struct{ Subdomain string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.puts = append(f.puts, body.Subdomain)
		if f.takeAll || f.taken[body.Subdomain] {
			cfWrite(w, 400, nil, cfMessage{Code: 10032, Message: "Subdomain is already taken"})
			return
		}
		f.subdomain = body.Subdomain
		cfWrite(w, 200, map[string]string{"subdomain": body.Subdomain})
	case strings.HasPrefix(p, script) && strings.HasSuffix(p, "/settings"):
		if !f.exists {
			cfWrite(w, 404, nil, cfMessage{Code: 10007, Message: "script not found"})
			return
		}
		var b []map[string]string
		for k, v := range f.vars {
			b = append(b, map[string]string{"type": "plain_text", "name": k, "text": v})
		}
		b = append(b, map[string]string{"type": "durable_object_namespace", "name": "QUEUE"})
		cfWrite(w, 200, map[string]any{"bindings": b})
	case strings.HasPrefix(p, script) && strings.HasSuffix(p, "/secrets"):
		var s []map[string]string
		for k := range f.secrets {
			s = append(s, map[string]string{"name": k, "type": "secret_text"})
		}
		cfWrite(w, 200, s)
	default:
		cfWrite(w, 404, nil, cfMessage{Code: 7003, Message: "no route " + p})
	}
}

// fakeWorker is the Worker's owner endpoints over the fake App and the
// fake Cloudflare state.
type fakeWorker struct {
	e        *env
	syncs    int
	auth     []string
	key      string // overrides the key state when set
	failCode string
	// reportApp makes /app/status report the App, as a current Worker does.
	reportApp bool
	// repos are the registered repositories; regAnswer overrides the
	// registration's answer.
	repos     []string
	regAnswer map[string]string
	// live is the answer of /live; perms and events are the installation's
	// approved permissions, reported when set.
	live   map[string]any
	perms  map[string]string
	events []string
	// installAs, when set, installs the App with this repository selection
	// once installAfter more status reads saw it not installed, as a person
	// on the install page does. statusFails fails that many status reads
	// first. statusReads counts the reads.
	installAs    string
	installAfter int
	statusFails  int
	statusReads  int
	// onStatus, when set, is called with the count of each status read.
	onStatus func(int)
}

func (f *fakeWorker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e := f.e
	e.cf.mu.Lock()
	defer e.cf.mu.Unlock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	if r.URL.Path == "/live" {
		_ = json.NewEncoder(w).Encode(f.live)
		return
	}
	if f.failCode != "" {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]string{"code": f.failCode, "message": "the caller is not the owner"})
		return
	}
	key := keyMissing
	if e.cf.secrets[secretKey] == testPEM && e.app.exists && e.cf.vars[varClientID] == e.app.clientID {
		key = keyUsable
	}
	if f.key != "" {
		key = f.key
	}
	hookURL := e.workerSrv.URL + "/webhook"
	switch r.URL.Path {
	case "/app/status":
		f.statusReads++
		if f.onStatus != nil {
			f.onStatus(f.statusReads)
		}
		if f.statusFails > 0 {
			f.statusFails--
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if f.installAs != "" && key == keyUsable && !e.app.installed {
			if f.installAfter <= 0 {
				e.app.installed, e.app.selection = true, f.installAs
			}
			f.installAfter--
		}
		ans := map[string]any{"key": key, "worker_url": e.workerSrv.URL}
		if key == keyUsable {
			secret := secretMismatch
			switch {
			case e.app.hookSecret == "":
				secret = secretAbsent
			case e.app.hidden:
				secret = secretHidden
			case e.app.hookSecret == e.cf.secrets[secretWebhook]:
				secret = secretMatch
			}
			ans["hook"] = map[string]any{"url": e.app.hookURL, "url_matches": e.app.hookURL == hookURL, "secret": secret}
			ans["installed"] = e.app.installed
			if f.reportApp {
				ans["app"] = map[string]any{"slug": e.app.slug, "id": 9}
			}
			if e.app.installed {
				ans["repository_selection"] = e.app.selection
				if f.perms != nil {
					ans["permissions"], ans["events"] = f.perms, f.events
				}
			}
		}
		_ = json.NewEncoder(w).Encode(ans)
	case "/repos":
		list := []map[string]string{}
		for _, r := range f.repos {
			list = append(list, map[string]string{"repo": r, "by": "Octo", "at": "2026-11-30T00:00:00Z"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"repos": list})
	case "/app/sync":
		f.syncs++
		e.app.hookURL, e.app.hookSecret = hookURL, e.cf.secrets[secretWebhook]
		_ = json.NewEncoder(w).Encode(map[string]string{"state": "synced", "url": hookURL, "secret": "match"})
	default:
		if repo, ok := strings.CutPrefix(r.URL.Path, "/repos/"); ok && r.Method == http.MethodPut {
			ans := f.regAnswer
			if ans == nil {
				f.repos = append(f.repos, repo)
				ans = map[string]string{"state": "registered", "repo": repo}
			}
			_ = json.NewEncoder(w).Encode(ans)
			return
		}
		w.WriteHeader(404)
	}
}

// fakeBox is the setup container.
type fakeBox struct {
	e         *env
	cmds      []command
	stdins    []string
	removed   int
	loginOut  string
	loginErr  error
	tokenOut  string
	deployErr error
	// keepErrs and secretsErrs fail the next deploys of that mode, one
	// error per deploy, before deployErr is used; deployStderr is the
	// text a failed deploy writes.
	keepErrs     []error
	secretsErrs  []error
	deployStderr string
	onLogin      func()
	// token is the API token stored in the container; wrapped counts the
	// wrangler steps run with it.
	token   string
	wrapped int
}

type exitErr struct{ code int }

func (exitErr) Error() string { return "exit" }

func (b *fakeBox) run(ctx context.Context, c command) error {
	if len(c.argv) > 4 && c.argv[0] == "sh" && c.argv[2] == tokenStoreScript {
		raw, _ := io.ReadAll(c.stdin)
		b.token = string(raw)
		return nil
	}
	if len(c.argv) > 5 && c.argv[0] == "sh" && c.argv[2] == tokenRunScript {
		b.wrapped++
		c.argv = c.argv[5:]
	}
	in := ""
	if c.stdin != nil {
		raw, _ := io.ReadAll(c.stdin)
		in = string(raw)
	}
	b.cmds = append(b.cmds, c)
	b.stdins = append(b.stdins, in)
	e := b.e
	a := c.argv
	switch {
	case len(a) > 1 && a[0] == "wrangler" && a[1] == "login":
		if b.onLogin != nil {
			b.onLogin()
		}
		if c.stdout != nil {
			_, _ = io.WriteString(c.stdout, b.loginOut)
		}
		return b.loginErr
	case len(a) > 2 && a[0] == "wrangler" && a[1] == "auth":
		_, _ = io.WriteString(c.stdout, b.tokenOut)
	case len(a) > 3 && a[0] == "wrangler" && a[1] == "secret":
		e.cf.mu.Lock()
		e.cf.secrets[a[3]] = in
		e.cf.mu.Unlock()
	case len(a) > 4 && a[0] == "sh":
		if err := b.nextDeployErr(a[4]); err != nil {
			msg := b.deployStderr
			if msg == "" {
				msg = "wrangler: deploy refused"
			}
			_, _ = io.WriteString(c.stderr, msg)
			return err
		}
		e.cf.mu.Lock()
		defer e.cf.mu.Unlock()
		e.cf.exists = true
		e.cf.vars = map[string]string{}
		for i := 0; i < len(a)-1; i++ {
			if a[i] == "--var" {
				k, v, _ := strings.Cut(a[i+1], ":")
				e.cf.vars[k] = v
			}
		}
		if a[4] == "secrets" {
			var s map[string]string
			if err := json.Unmarshal([]byte(in), &s); err != nil {
				e.t.Errorf("secrets stdin %q: %v", in, err)
			}
			for k, v := range s {
				e.cf.secrets[k] = v
			}
		}
	}
	return nil
}

func (b *fakeBox) remove(context.Context) { b.removed++ }

// fakeIA records the structured steps.
type fakeIA struct {
	mu    sync.Mutex
	steps []op.LoginStep
}

func (f *fakeIA) Step(s op.LoginStep) {
	f.mu.Lock()
	f.steps = append(f.steps, s)
	f.mu.Unlock()
}

func (f *fakeIA) Code(context.Context) (string, error) { return "", fmt.Errorf("no code") }

// env is one test's fake world.
type env struct {
	t         *testing.T
	app       *fakeApp
	gh        *fakeGH
	cf        *fakeCF
	cfSrv     *httptest.Server
	wk        *fakeWorker
	workerSrv *httptest.Server
	box       *fakeBox
	host      *fakeHost
	ia        *fakeIA
	opened    []string
	manifests []manifest
	actions   []string
	boxes     int
	events    []op.Event
	// github decides what the fake browser does on the create page; nil
	// creates the App.
	github func(e *env, start string)
	env    map[string]string
	// org is set when the run is for the organization acme.
	org bool
}

var actionPattern = regexp.MustCompile(`action="([^"]+)"`)
var manifestPattern = regexp.MustCompile(`name="manifest" value="([^"]+)"`)

// createOnGitHub is the person clicking Create: GitHub creates the App and
// redirects to the callback.
func createOnGitHub(e *env, start string) {
	state, m := e.visit(start)
	e.app.exists = true
	e.app.slug = strings.ToLower(strings.ReplaceAll(m.Name, " ", "-"))
	e.app.clientID = "Iv23new"
	e.app.hookURL = m.HookAttributes.URL
	e.app.ownerID = e.ownerID()
	e.callback(m.RedirectURL, state, testCode)
}

// visit opens the start page and returns the state and the manifest it
// posts.
func (e *env) visit(start string) (string, manifest) {
	e.t.Helper()
	resp, err := http.Get(start)
	if err != nil {
		e.t.Fatalf("GET %s: %v", start, err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	am := actionPattern.FindSubmatch(body)
	mm := manifestPattern.FindSubmatch(body)
	if am == nil || mm == nil {
		e.t.Fatalf("start page: %s", body)
	}
	action := html.UnescapeString(string(am[1]))
	e.actions = append(e.actions, action)
	u, _ := url.Parse(action)
	var m manifest
	if err := json.Unmarshal([]byte(html.UnescapeString(string(mm[1]))), &m); err != nil {
		e.t.Fatalf("manifest: %v", err)
	}
	e.manifests = append(e.manifests, m)
	return u.Query().Get("state"), m
}

func (e *env) callback(redirect, state, code string) int {
	e.t.Helper()
	u := strings.Replace(redirect, "localhost", "127.0.0.1", 1) + "?" + url.Values{"state": {state}, "code": {code}}.Encode()
	resp, err := http.Get(u)
	if err != nil {
		e.t.Fatalf("callback: %v", err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func newEnv(t *testing.T) *env {
	e := &env{t: t, app: &fakeApp{}, ia: &fakeIA{}, env: map[string]string{}}
	e.gh = &fakeGH{e: e, routes: map[string]ghAnswer{
		"GET user": {body: map[string]any{"login": "Octo", "id": userID}},
	}}
	e.cf = &fakeCF{accounts: []cfAccount{{ID: testAccount, Name: "Octo's account"}}, secrets: map[string]string{}, vars: map[string]string{}}
	e.cfSrv = httptest.NewServer(e.cf)
	e.wk = &fakeWorker{e: e}
	e.workerSrv = httptest.NewServer(e.wk)
	t.Cleanup(e.cfSrv.Close)
	t.Cleanup(e.workerSrv.Close)
	e.box = &fakeBox{e: e, tokenOut: `{"type":"oauth","token":"` + cfTok + `"}`, loginOut: wrangler4Login}
	e.host = &fakeHost{present: true}

	saved := struct {
		newGitHub   func() (restClient, error)
		ghToken     func() (string, error)
		cfBase      string
		cfHTTP      *http.Client
		getenv      func(string) string
		workerHTTP  *http.Client
		workerURL   func(string, string) string
		detectHost  func(context.Context) (podmanHost, error)
		startBox    func(context.Context, podmanHost, string, string) (box, error)
		openBrowser func(string) error
		latestImage func(context.Context) (string, error)
		sleep       func(context.Context, time.Duration) error
		log         io.Writer
		urlOK       func(string, owner) bool
		poll, wait  time.Duration
	}{newGitHub, ghToken, cfBase, cfHTTP, getenv, workerHTTP, workerURL, detectHost, startBox, openBrowser, latestImage, ghretry.Sleep, ghretry.Log, workerURLOK, installPoll, installWait}
	t.Cleanup(func() {
		newGitHub, ghToken, cfBase, cfHTTP, getenv = saved.newGitHub, saved.ghToken, saved.cfBase, saved.cfHTTP, saved.getenv
		workerHTTP, workerURL, detectHost, startBox = saved.workerHTTP, saved.workerURL, saved.detectHost, saved.startBox
		openBrowser, latestImage, ghretry.Sleep, ghretry.Log = saved.openBrowser, saved.latestImage, saved.sleep, saved.log
		workerURLOK = saved.urlOK
		installPoll, installWait = saved.poll, saved.wait
	})
	newGitHub = func() (restClient, error) { return e.gh, nil }
	ghToken = func() (string, error) { return ghTok, nil }
	cfBase, cfHTTP = e.cfSrv.URL, e.cfSrv.Client()
	getenv = func(k string) string { return e.env[k] }
	workerHTTP = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	workerURL = func(name, sub string) string { return e.workerSrv.URL }
	// The record holds the local Worker's URL; any other must pass the
	// real check.
	workerURLOK = func(raw string, o owner) bool { return raw == e.workerSrv.URL || isWorkerURL(raw, o) }
	detectHost = func(context.Context) (podmanHost, error) { return e.host, nil }
	startBox = func(_ context.Context, _ podmanHost, ref, name string) (box, error) {
		e.boxes++
		if ref != testRef || name != "nibfin-setup-"+fmt.Sprint(e.ownerID())+profile.Suffix() {
			t.Errorf("startBox(%s, %s)", ref, name)
		}
		return e.box, nil
	}
	openBrowser = func(u string) error {
		e.opened = append(e.opened, u)
		if strings.HasSuffix(u, "/start") {
			gh := e.github
			if gh == nil {
				gh = createOnGitHub
			}
			gh(e, u)
		}
		return nil
	}
	latestImage = func(context.Context) (string, error) { return testRef, nil }
	ghretry.Sleep = func(context.Context, time.Duration) error { return nil }
	// A wait for the installation ends at once unless a test installs.
	installPoll, installWait = time.Millisecond, 30*time.Millisecond
	ghretry.Log = io.Discard
	return e
}

func (e *env) ownerID() int64 {
	if e.org {
		return orgID
	}
	return userID
}

// yes confirms every plan.
type yes struct{}

func (yes) Confirm(op.Plan) (bool, error) { return true, nil }

func (e *env) run(p Params) (op.Plan, op.Result, error) {
	if p.Terminal == nil && p.Interact == nil {
		p.Interact = e.ia
	}
	ctx := op.WithProgress(context.Background(), func(ev op.Event) { e.events = append(e.events, ev) })
	return op.Run(ctx, New(p), yes{})
}

// installed is a complete setup from an earlier run.
func (e *env) installed() {
	e.cf.subdomain = "octo"
	e.cf.exists = true
	e.cf.vars = map[string]string{varOwner: "Octo", varOwnerID: "42", varOwnerType: typeUser, varClientID: "Iv23old", varSlug: "nibfin-octo"}
	e.cf.secrets = map[string]string{secretKey: testPEM, secretWebhook: "worker-secret"}
	*e.app = fakeApp{exists: true, slug: "nibfin-octo", clientID: "Iv23old", ownerID: userID, hookURL: e.workerSrv.URL + "/webhook", hookSecret: "worker-secret", installed: true, selection: "all"}
	e.recorded()
}

func items(t *testing.T, r op.Result) map[string]op.Check {
	t.Helper()
	list, ok := r[op.ResultItems].([]op.Check)
	if !ok {
		t.Fatalf("result without items: %v", r)
	}
	out := map[string]op.Check{}
	for _, c := range list {
		out[c.ID] = c
	}
	return out
}

func (e *env) deploys() []command {
	var out []command
	for _, c := range e.box.cmds {
		if c.argv[0] == "sh" {
			out = append(out, c)
		}
	}
	return out
}

// exited is a real *exec.ExitError with the given status.
func exited(t *testing.T, code int) error {
	t.Helper()
	c := exec.Command(os.Args[0], "-test.run=^TestSetupHelper$")
	c.Env = append(os.Environ(), "GO_WANT_SETUP_HELPER=1", fmt.Sprintf("SETUP_EXIT=%d", code))
	err := c.Run()
	if exitCode(err) != code {
		t.Fatalf("helper exited with %v", err)
	}
	return err
}

// fakeGist is one gist in the fake GitHub.
type fakeGist struct {
	id      string
	desc    string
	public  bool
	ownerID int64
	created string
	files   map[string]string
}

// RequestWithContext answers GET user with the login and the scopes.
func (f *fakeGH) RequestWithContext(ctx context.Context, method, path string, _ io.Reader) (*http.Response, error) {
	key := method + " " + path
	f.calls = append(f.calls, key)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	a := f.routes[key]
	if key != "GET user" || a.status >= 400 {
		return nil, &api.HTTPError{StatusCode: 404, Message: "fake " + key}
	}
	h := http.Header{}
	if f.scopes != nil {
		h.Set("X-OAuth-Scopes", *f.scopes)
	}
	b, _ := json.Marshal(a.body)
	return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
}

// gist answers the Gists API from f.gists. ok is false for other paths.
func (f *fakeGH) gist(method, path string, body io.Reader) (ghAnswer, bool) {
	u, _ := url.Parse(path)
	switch {
	case method == http.MethodGet && u.Path == "gists":
		var page int
		fmt.Sscan(u.Query().Get("page"), &page)
		if u.Query().Get("per_page") != "100" || page < 1 {
			f.e.t.Errorf("gist listing %s", path)
		}
		list := []map[string]any{}
		for i := (page - 1) * 100; i < len(f.gists) && i < page*100; i++ {
			g := f.gists[i]
			files := map[string]any{}
			for n := range g.files {
				files[n] = map[string]any{"filename": n}
			}
			list = append(list, map[string]any{"id": g.id, "html_url": "https://gist.github.com/" + g.id, "description": g.desc, "public": g.public, "created_at": g.created, "owner": map[string]any{"login": "Octo", "id": g.ownerID}, "files": files})
		}
		return ghAnswer{body: list}, true
	case method == http.MethodGet && strings.HasPrefix(u.Path, "gists/"):
		g := f.findGist(strings.TrimPrefix(u.Path, "gists/"))
		if g == nil {
			return ghAnswer{status: 404}, true
		}
		files := map[string]any{}
		for n, c := range g.files {
			files[n] = map[string]any{"filename": n, "content": c, "truncated": f.truncated}
		}
		return ghAnswer{body: map[string]any{"id": g.id, "files": files}}, true
	case method == http.MethodPost && u.Path == "gists" || method == http.MethodPatch && strings.HasPrefix(u.Path, "gists/"):
		raw, _ := io.ReadAll(body)
		f.gistWrites = append(f.gistWrites, method+" "+path+" "+string(raw))
		var in struct {
			Description *string `json:"description"`
			Public      *bool   `json:"public"`
			Files       map[string]struct {
				Content string `json:"content"`
			} `json:"files"`
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			f.e.t.Errorf("gist body %s: %v", raw, err)
		}
		var g *fakeGist
		if method == http.MethodPost {
			if in.Description == nil || in.Public == nil || *in.Public {
				f.e.t.Errorf("new gist %s", raw)
				return ghAnswer{status: 422}, true
			}
			g = &fakeGist{id: fmt.Sprintf("g%d", len(f.gists)+1), desc: *in.Description, ownerID: userID, created: fmt.Sprintf("2026-12-01T00:00:%02dZ", len(f.gists)), files: map[string]string{}}
			f.gists = append(f.gists, g)
		} else if g = f.findGist(strings.TrimPrefix(u.Path, "gists/")); g == nil {
			return ghAnswer{status: 404}, true
		}
		for n, c := range in.Files {
			g.files[n] = c.Content
		}
		return ghAnswer{body: map[string]any{"id": g.id, "html_url": "https://gist.github.com/" + g.id}}, true
	}
	return ghAnswer{}, false
}

func (f *fakeGH) findGist(id string) *fakeGist {
	for _, g := range f.gists {
		if g.id == id {
			return g
		}
	}
	return nil
}

// recordGists are the caller's gists with the record description.
func (f *fakeGH) recordGists() []*fakeGist {
	var out []*fakeGist
	for _, g := range f.gists {
		if g.desc == recordDescription() {
			out = append(out, g)
		}
	}
	return out
}

// testRecord is the record of the installed setup for the owner o.
func (e *env) testRecord(o owner) record {
	return newRecord(o, e.workerSrv.URL, recordApp{Slug: "nibfin-octo", ID: 9, ClientID: "Iv23old"})
}

// recorded puts the record gist of an earlier setup run.
func (e *env) recorded() {
	o := owner{Login: "Octo", ID: userID, Type: typeUser}
	e.gh.gists = append(e.gh.gists, &fakeGist{id: "rec1", desc: recordDescription(), ownerID: userID, created: "2026-11-30T00:00:00Z", files: map[string]string{recordFile(userID): e.testRecord(o).encode()}})
}

// nextDeployErr is the error of the next deploy in mode, "keep" or
// "secrets".
func (b *fakeBox) nextDeployErr(mode string) error {
	list := &b.keepErrs
	if mode == "secrets" {
		list = &b.secretsErrs
	}
	if len(*list) > 0 {
		err := (*list)[0]
		*list = (*list)[1:]
		return err
	}
	return b.deployErr
}
