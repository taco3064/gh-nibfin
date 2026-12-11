package setup

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

const (
	userID = 42
	orgID  = 77
	// ghTok is the gh login's token, which must reach no request this
	// package's own clients send.
	ghTok = "gho_the_gh_login"
)

// world is a fake GitHub (the gh login's client, github.com's device flow and
// api.github.com) and a fake Nibfin Worker.
type world struct {
	t *testing.T
	// member answers the membership read of the organization acme.
	member map[string]string
	// ghStatus fails the gh login's read of a path with that status, and
	// ghBody answers it in place of the usual account.
	ghStatus map[string]int
	ghBody   map[string]any

	installed bool
	// installAfter installs the App after that many reads, once the install
	// page is open.
	installAfter int
	selection    string
	pending      bool
	repos        []string
	total        int

	// refuseWorker and refuseAPI answer that many requests with 401.
	refuseWorker, refuseAPI int
	workerDown              bool

	authorizations int
	reads          int
	requests       []string
	opened         []string
	ia             *fakeIA
	events         []op.Event
	// api answers the requests under /installations.
	api http.Handler
}

func (w *world) DoWithContext(_ context.Context, method, path string, _ io.Reader, out any) error {
	if status := w.ghStatus[path]; status != 0 {
		return &api.HTTPError{StatusCode: status}
	}
	if body, ok := w.ghBody[path]; ok {
		b, _ := json.Marshal(body)
		return json.Unmarshal(b, out)
	}
	var body any
	switch method + " " + path {
	case "GET user":
		body = map[string]any{"login": "Octo", "id": userID}
	case "GET orgs/acme":
		body = map[string]any{"login": "acme", "id": orgID}
	case "GET user/memberships/orgs/acme":
		if w.member == nil {
			return &api.HTTPError{StatusCode: 404}
		}
		body = w.member
	default:
		w.t.Errorf("unexpected gh request %s %s", method, path)
		return &api.HTTPError{StatusCode: 404}
	}
	b, _ := json.Marshal(body)
	return json.Unmarshal(b, out)
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(status int, v any) (*http.Response, error) {
	b, _ := json.Marshal(v)
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
}

func (w *world) serve(r *http.Request) (*http.Response, error) {
	auth := r.Header.Get("Authorization")
	w.requests = append(w.requests, r.Method+" "+r.URL.String()+" "+auth)
	if strings.Contains(auth, ghTok) {
		w.t.Errorf("the gh token was sent to %s", r.URL)
	}
	switch {
	case r.URL.Path == "/login/device/code":
		w.authorizations++
		return reply(200, map[string]any{"device_code": "dev", "user_code": "ABCD-1234", "expires_in": 900, "interval": 1})
	case r.URL.Path == "/login/oauth/access_token":
		n := fmt.Sprint(w.authorizations)
		return reply(200, map[string]any{"access_token": "ghu_" + n, "expires_in": 28800, "refresh_token": "ghr_" + n, "refresh_token_expires_in": 15897600})
	case r.URL.Host == "api.github.com" && r.URL.Path == "/user":
		return reply(200, map[string]any{"login": "Octo", "id": userID})
	case r.URL.Host == "api.github.com" && r.URL.Path == "/user/installations/5/repositories":
		if w.refuseAPI > 0 {
			w.refuseAPI--
			return reply(401, map[string]string{"message": "Bad credentials"})
		}
		page := []map[string]string{}
		if r.URL.Query().Get("page") == "1" {
			for _, name := range w.repos {
				page = append(page, map[string]string{"full_name": name})
			}
		}
		return reply(200, map[string]any{"total_count": max(w.total, len(w.repos)), "repositories": page})
	case r.URL.Host == strings.TrimPrefix(nibfinapp.Current().WorkerURL, "https://") && r.URL.Path == "/installed":
		return w.installation(r)
	case w.api != nil && r.URL.Host == strings.TrimPrefix(nibfinapp.Current().WorkerURL, "https://") && (strings.HasPrefix(r.URL.Path, "/installations") || r.URL.Path == "/exclusion"):
		if r.Body == nil {
			r.Body = http.NoBody
		}
		rec := httptest.NewRecorder()
		w.api.ServeHTTP(rec, r)
		return rec.Result(), nil
	}
	w.t.Errorf("unexpected request %s %s", r.Method, r.URL)
	return reply(404, nil)
}

func (w *world) installation(r *http.Request) (*http.Response, error) {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ghu_") {
		w.t.Errorf("the Worker got %q", r.Header.Get("Authorization"))
	}
	if w.workerDown {
		return reply(502, map[string]string{"code": "GITHUB_UNAVAILABLE"})
	}
	if w.refuseWorker > 0 {
		w.refuseWorker--
		return reply(401, map[string]string{"code": "USER_TOKEN_INVALID"})
	}
	if len(w.installPages()) > 0 && w.installAfter > 0 {
		if w.reads++; w.reads >= w.installAfter {
			w.installed = true
		}
	}
	account := r.URL.Query().Get("account")
	if !w.installed {
		return reply(200, map[string]any{"account": account, "installed": false})
	}
	body := map[string]any{"account": account, "installed": true,
		"installation": map[string]any{"id": 5, "repository_selection": w.selection},
		"pending":      map[string]any{"permissions": map[string]string{}, "events": []string{}}}
	if w.pending {
		body["pending"] = map[string]any{"permissions": map[string]string{"actions": "write"}, "events": []string{"push"}}
		body["accept_url"] = "https://github.com/settings/installations/5/permissions/update"
	}
	return reply(200, body)
}

// fakeIA is the Dashboard's interactor.
type fakeIA struct{ steps []op.LoginStep }

func (f *fakeIA) Step(s op.LoginStep)                  { f.steps = append(f.steps, s) }
func (f *fakeIA) Code(context.Context) (string, error) { return "", nil }

func newWorld(t *testing.T) *world {
	t.Helper()
	t.Setenv(profile.Env, "")
	w := &world{t: t, selection: "all", ia: &fakeIA{}}
	dir := t.TempDir()
	oldGH, oldW, oldA, oldDir, oldOpen, oldPause, oldPoll, oldWait := newGitHub, nibfinapp.HTTPClient.Transport, appauth.HTTPClient.Transport, appauth.ConfigDir, appauth.OpenBrowser, appauth.Pause, installPoll, installWait
	t.Cleanup(func() {
		newGitHub, nibfinapp.HTTPClient.Transport, appauth.HTTPClient.Transport, appauth.ConfigDir, appauth.OpenBrowser, appauth.Pause, installPoll, installWait = oldGH, oldW, oldA, oldDir, oldOpen, oldPause, oldPoll, oldWait
	})
	newGitHub = func() (RESTClient, error) { return w, nil }
	nibfinapp.HTTPClient.Transport = roundTrip(w.serve)
	appauth.HTTPClient.Transport = roundTrip(w.serve)
	appauth.ConfigDir = func() (string, error) { return dir, nil }
	appauth.OpenBrowser = func(u string) error { w.opened = append(w.opened, u); return nil }
	appauth.Pause = func(context.Context, time.Duration) error { return nil }
	// A wait for the installation ends at once unless a test installs.
	installPoll, installWait = time.Millisecond, 30*time.Millisecond
	return w
}

// yes confirms every plan.
type yes struct{}

func (yes) Confirm(op.Plan) (bool, error) { return true, nil }

func (w *world) run(p Params) (op.Plan, op.Result, error) {
	if p.Terminal == nil && p.Interact == nil {
		p.Interact = w.ia
	}
	ctx := op.WithProgress(context.Background(), func(ev op.Event) { w.events = append(w.events, ev) })
	return op.Run(ctx, New(p), yes{})
}

// installPages are the install pages opened.
func (w *world) installPages() []string {
	var out []string
	for _, u := range w.opened {
		if strings.HasSuffix(u, "/installations/new") {
			out = append(out, u)
		}
	}
	return out
}

func (w *world) kinds(provider string) []string {
	var out []string
	for _, s := range w.ia.steps {
		if s.Provider == provider {
			out = append(out, s.Kind)
		}
	}
	return out
}

// waited reports whether setup showed the install wait as a progress event.
func (w *world) waited() bool {
	return slices.ContainsFunc(w.events, func(ev op.Event) bool {
		return ev.ID == idInstall && ev.Phase == op.PhaseStarted && strings.Contains(ev.Message, "waiting for you to install the App")
	})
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
