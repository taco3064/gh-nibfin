package appauth

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

const userID = 42

// world is a fake github.com and gh login.
type world struct {
	t   *testing.T
	dir string
	// polls and refreshes answer the token endpoint's calls in order.
	polls, refreshes []string
	device           string
	userLogin        string
	userAnswerID     int64
	onRefresh        func()
	forms            []url.Values
	opened           []string
	pauses           []time.Duration
	clock            time.Time
}

type fakeGH struct{ err error }

func (f fakeGH) DoWithContext(_ context.Context, _, path string, _ io.Reader, out any) error {
	if f.err != nil {
		return f.err
	}
	return json.Unmarshal([]byte(`{"login":"Octo","id":42}`), out)
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answer(status int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func pair(n string) string {
	return `{"access_token":"ghu_` + n + `","expires_in":28800,"refresh_token":"ghr_` + n + `","refresh_token_expires_in":15897600}`
}

const deviceAnswer = `{"device_code":"dev-1","user_code":"ABCD-1234","verification_uri":"https://github.com/login/device","expires_in":900,"interval":5}`

func newWorld(t *testing.T) *world {
	w := &world{t: t, dir: t.TempDir(), device: deviceAnswer, userLogin: "Octo", userAnswerID: userID, clock: time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)}
	t.Setenv(profile.Env, "")
	oldHTTP, oldDir, oldOpen, oldPause, oldNow := HTTPClient.Transport, ConfigDir, OpenBrowser, Pause, now
	t.Cleanup(func() {
		HTTPClient.Transport, ConfigDir, OpenBrowser, Pause, now = oldHTTP, oldDir, oldOpen, oldPause, oldNow
	})
	ConfigDir = func() (string, error) { return w.dir, nil }
	OpenBrowser = func(u string) error { w.opened = append(w.opened, u); return nil }
	Pause = func(_ context.Context, d time.Duration) error {
		w.pauses = append(w.pauses, d)
		w.clock = w.clock.Add(d)
		return nil
	}
	now = func() time.Time { return w.clock }
	HTTPClient.Transport = roundTrip(w.serve)
	return w
}

func (w *world) serve(r *http.Request) (*http.Response, error) {
	var form url.Values
	if r.Body != nil {
		b, _ := io.ReadAll(r.Body)
		form, _ = url.ParseQuery(string(b))
		w.forms = append(w.forms, form)
	}
	switch r.URL.String() {
	case deviceCode:
		return answer(200, w.device)
	case tokenURL:
		list := &w.polls
		if form.Get("grant_type") == "refresh_token" {
			list = &w.refreshes
			if w.onRefresh != nil {
				w.onRefresh()
			}
		}
		if len(*list) == 0 {
			w.t.Errorf("unexpected token request %v", form)
			return answer(500, "")
		}
		next := (*list)[0]
		*list = (*list)[1:]
		return answer(200, next)
	case apiURL + "user":
		b, _ := json.Marshal(map[string]any{"login": w.userLogin, "id": w.userAnswerID})
		return answer(200, string(b))
	}
	w.t.Errorf("unexpected request %s", r.URL)
	return answer(404, "")
}

func (w *world) path() string { return filepath.Join(w.dir, "nibfin", "auth", "42.json") }

func (w *world) put(s stored) {
	w.t.Helper()
	if err := save(w.path(), s); err != nil {
		w.t.Fatal(err)
	}
}

// expired is a stored pair whose access token has expired.
func (w *world) expired(refresh string) stored {
	return stored{ClientID: nibfinapp.Current().ClientID, UserID: userID, Login: "Octo",
		AccessToken: "ghu_old", AccessExpiresAt: w.clock.Add(30 * time.Second),
		RefreshToken: refresh, RefreshExpiresAt: w.clock.Add(time.Hour)}
}

type steps struct{ got []op.LoginStep }

func (s *steps) Step(x op.LoginStep)                  { s.got = append(s.got, x) }
func (s *steps) Code(context.Context) (string, error) { return "", nil }

func kinds(s []op.LoginStep) []string {
	var out []string
	for _, x := range s {
		out = append(out, x.Kind)
	}
	return out
}

func TestDeviceFlow(t *testing.T) {
	w := newWorld(t)
	w.polls = []string{`{"error":"authorization_pending"}`, `{"error":"slow_down"}`, pair("new")}
	ia := &steps{}
	s, err := Token(context.Background(), fakeGH{}, IO{Interact: ia})
	if err != nil || s.Token != "ghu_new" || s.Login != "Octo" {
		t.Fatalf("Token = %+v, %v", s, err)
	}
	if !slices.Equal(w.pauses, []time.Duration{5 * time.Second, 5 * time.Second, 10 * time.Second}) {
		t.Errorf("pauses %v", w.pauses)
	}
	if !slices.Equal(kinds(ia.got), []string{op.StepOpenURL, op.StepDeviceCode, op.StepSucceeded}) ||
		ia.got[0].Provider != "nibfin" || ia.got[0].URL != deviceURL || ia.got[1].Code != "ABCD-1234" {
		t.Errorf("steps %+v", ia.got)
	}
	if !slices.Equal(w.opened, []string{deviceURL}) {
		t.Errorf("opened %v", w.opened)
	}
	// Only the client id identifies the App: there is no client secret.
	for _, f := range w.forms {
		if f.Get("client_id") != nibfinapp.Current().ClientID || f.Has("client_secret") {
			t.Errorf("form %v", f)
		}
	}
	info, err := os.Stat(w.path())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
	entries, _ := os.ReadDir(filepath.Dir(w.path()))
	if len(entries) != 1 {
		t.Errorf("files left: %v", entries)
	}
	// The stored token serves the next run with no request.
	w.forms = nil
	if s, err := Token(context.Background(), fakeGH{}, IO{}); err != nil || s.Token != "ghu_new" || len(w.forms) != 0 {
		t.Errorf("stored: %+v %v", s, err)
	}
	if err := Invalidate(context.Background(), fakeGH{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.path()); !os.IsNotExist(err) {
		t.Errorf("not removed: %v", err)
	}
	if err := Invalidate(context.Background(), fakeGH{}); err != nil {
		t.Errorf("again: %v", err)
	}
}

func TestDeviceFlowOnATerminal(t *testing.T) {
	w := newWorld(t)
	w.polls = []string{"access_token=ghu_f&expires_in=28800&refresh_token=ghr_f&refresh_token_expires_in=15897600"}
	out, err := os.CreateTemp(t.TempDir(), "err")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	OpenBrowser = func(string) error { return fs.ErrNotExist }
	if s, err := Token(context.Background(), fakeGH{}, IO{Terminal: &op.Terminal{Err: out}}); err != nil || s.Token != "ghu_f" {
		t.Fatalf("form answer: %+v %v", s, err)
	}
	b, _ := os.ReadFile(out.Name())
	for _, want := range []string{"ABCD-1234", deviceURL, "cannot open a browser", "authorized as Octo"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("terminal lacks %q: %s", want, b)
		}
	}
	if strings.Contains(string(b), "ghu_") || strings.Contains(string(b), "ghr_") {
		t.Errorf("a token on the terminal: %s", b)
	}
}

func TestDeviceFlowFailures(t *testing.T) {
	for _, tc := range []struct {
		name  string
		set   func(*world)
		code  string
		says  string
		polls []string
	}{
		{"declined", nil, op.CodeAuthUnavailable, "authorization was declined", []string{`{"error":"access_denied"}`}},
		{"expired", nil, op.CodeAuthUnavailable, "the code expired", []string{`{"error":"expired_token"}`}},
		{"past expiry", func(w *world) { w.device = strings.Replace(w.device, "900", "4", 1) }, op.CodeAuthUnavailable, "the code expired", nil},
		{"device flow off", func(w *world) { w.device = `{"error":"device_flow_disabled"}` }, op.CodeAuthUnavailable, "nibfin: device_flow_disabled", nil},
		{"unknown client", nil, op.CodeAuthUnavailable, "incorrect_client_credentials", []string{`{"error":"incorrect_client_credentials"}`}},
		{"other error", nil, op.CodeGitHubAPIFailed, "incorrect_device_code", []string{`{"error":"incorrect_device_code"}`}},
		{"no device code", func(w *world) { w.device = `{}` }, op.CodeGitHubAPIFailed, "no device code", nil},
		{"expiry without refresh token", nil, op.CodeGitHubAPIFailed, "without an expiry", []string{`{"access_token":"ghu_x","expires_in":28800}`}},
		{"refresh token without expiry", nil, op.CodeGitHubAPIFailed, "without an expiry", []string{`{"access_token":"ghu_x","refresh_token":"ghr_x"}`}},
		{"refresh expiry alone", nil, op.CodeGitHubAPIFailed, "without an expiry", []string{`{"access_token":"ghu_x","refresh_token_expires_in":15897600}`}},
		{"other account", func(w *world) { w.userLogin, w.userAnswerID = "Eve", 7 }, op.CodeAuthUnavailable, "authorized by Eve, but gh is signed in as Octo", []string{pair("eve")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			w.polls = tc.polls
			if tc.set != nil {
				tc.set(w)
			}
			ia := &steps{}
			_, err := Token(context.Background(), fakeGH{}, IO{Interact: ia})
			if op.Code(err) != tc.code || !strings.Contains(err.Error(), tc.says) || strings.Contains(err.Error(), "ghu_") {
				t.Errorf("err = %v", err)
			}
			if ia.got[len(ia.got)-1].Kind != op.StepFailed {
				t.Errorf("steps %+v", ia.got)
			}
			if _, err := os.Stat(w.path()); !os.IsNotExist(err) {
				t.Errorf("something was stored: %v", err)
			}
		})
	}
}

// A token GitHub issues without an expiry is stored with no expiry and no
// refresh token, and used at any later time without another token request.
func TestNonExpiringToken(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	usedLater := func(name, token string) {
		t.Helper()
		w.forms, w.clock = nil, w.clock.AddDate(10, 0, 0)
		if s, err := Token(ctx, fakeGH{}, IO{}); err != nil || s.Token != token || len(w.forms) != 0 {
			t.Errorf("%s: %+v %v, requests %v", name, s, err, w.forms)
		}
	}
	lasting := func(name string) {
		t.Helper()
		s := load(w.path(), userID)
		if s == nil || !s.AccessExpiresAt.IsZero() || s.RefreshToken != "" || !s.RefreshExpiresAt.IsZero() {
			t.Errorf("%s: stored %+v", name, s)
		}
	}

	w.polls = []string{`{"access_token":"ghu_device"}`}
	if s, err := Token(ctx, fakeGH{}, IO{Interact: &steps{}}); err != nil || s.Token != "ghu_device" {
		t.Fatalf("device flow: %+v %v", s, err)
	}
	lasting("device flow")
	usedLater("device flow", "ghu_device")

	w.put(w.expired("ghr_1"))
	w.refreshes = []string{`{"access_token":"ghu_refreshed"}`}
	if s, err := Token(ctx, fakeGH{}, IO{}); err != nil || s.Token != "ghu_refreshed" {
		t.Fatalf("refresh: %+v %v", s, err)
	}
	lasting("refresh")
	usedLater("refresh", "ghu_refreshed")

	// A file placed by hand needs no expiry or refresh field.
	for name, expiry := range map[string]string{
		"omitted": "",
		"null":    `,"access_expires_at":null`,
		"zero":    `,"access_expires_at":"0001-01-01T00:00:00Z"`,
	} {
		file := `{"client_id":"` + nibfinapp.Current().ClientID + `","user_id":42,"access_token":"ghu_placed"` + expiry + `}`
		if err := os.WriteFile(w.path(), []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
		usedLater(name, "ghu_placed")
	}
}

// A refused non-expiring token is removed, and With authorizes once more when
// it can reach a person.
func TestRefusedNonExpiringToken(t *testing.T) {
	for name, refusal := range map[string]error{
		"worker": &nibfinapp.Failure{Status: http.StatusUnauthorized, Code: "USER_TOKEN_INVALID"},
		"github": errRefused,
	} {
		for _, person := range []bool{true, false} {
			w := newWorld(t)
			w.put(stored{ClientID: nibfinapp.Current().ClientID, UserID: userID, AccessToken: "ghu_placed"})
			o := IO{}
			if person {
				o.Interact, w.polls = &steps{}, []string{pair("new")}
			}
			var used []string
			_, err := With(context.Background(), fakeGH{}, o, func(token string) error {
				used = append(used, token)
				if token == "ghu_placed" {
					return refusal
				}
				return nil
			})
			if person {
				if err != nil || !slices.Equal(used, []string{"ghu_placed", "ghu_new"}) {
					t.Errorf("%s with a person: %v %v", name, used, err)
				}
				continue
			}
			if err != ErrNeeded || !slices.Equal(used, []string{"ghu_placed"}) {
				t.Errorf("%s without a person: %v %v", name, used, err)
			}
			if _, err := os.Stat(w.path()); !os.IsNotExist(err) {
				t.Errorf("%s: not removed: %v", name, err)
			}
		}
	}
}

func TestRefresh(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.put(w.expired("ghr_1"))
	w.refreshes = []string{pair("2")}
	if s, err := Token(ctx, fakeGH{}, IO{}); err != nil || s.Token != "ghu_2" {
		t.Fatalf("refresh: %+v %v", s, err)
	}
	if f := w.forms[0]; f.Get("refresh_token") != "ghr_1" || f.Has("client_secret") {
		t.Errorf("form %v", f)
	}
	if s := load(w.path(), userID); s == nil || s.RefreshToken != "ghr_2" {
		t.Errorf("stored %+v", s)
	}

	// Another process used the refresh token first and stored the new pair.
	w.put(w.expired("ghr_1"))
	other := w.expired("ghr_other")
	other.AccessToken, other.AccessExpiresAt = "ghu_other", w.clock.Add(time.Hour)
	w.onRefresh = func() { w.put(other) }
	w.refreshes = []string{`{"error":"bad_refresh_token"}`}
	if s, err := Token(ctx, fakeGH{}, IO{}); err != nil || s.Token != "ghu_other" {
		t.Fatalf("rotated by another: %+v %v", s, err)
	}

	// Without a rotation the device flow starts again.
	w.onRefresh = nil
	w.put(w.expired("ghr_1"))
	w.refreshes = []string{`{"error":"bad_refresh_token"}`}
	if _, err := Token(ctx, fakeGH{}, IO{}); err != ErrNeeded {
		t.Errorf("no person: %v", err)
	}
	w.refreshes, w.polls = []string{`{"error":"bad_refresh_token"}`}, []string{pair("3")}
	if s, err := Token(ctx, fakeGH{}, IO{Interact: &steps{}}); err != nil || s.Token != "ghu_3" {
		t.Errorf("again: %+v %v", s, err)
	}

	// Another refusal, and a server failure, keep their cause.
	w.put(w.expired("ghr_secret"))
	w.refreshes = []string{`{"error":"incorrect_client_credentials"}`}
	if _, err := Token(ctx, fakeGH{}, IO{}); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("refused: %v", err)
	}
	HTTPClient.Transport = roundTrip(func(*http.Request) (*http.Response, error) { return answer(502, "ghr_secret") })
	if _, err := Token(ctx, fakeGH{}, IO{}); op.Code(err) != op.CodeGitHubAPIFailed || strings.Contains(err.Error(), "ghr_secret") {
		t.Errorf("502: %v", err)
	}
}

// A token of another App or user, or a damaged file, is not used.
func TestIgnoredTokenFiles(t *testing.T) {
	w := newWorld(t)
	valid := w.expired("ghr_1")
	valid.AccessExpiresAt = w.clock.Add(time.Hour)
	for name, change := range map[string]func(*stored){
		"other app":  func(s *stored) { s.ClientID = "Iv1other" },
		"other user": func(s *stored) { s.UserID = 7 },
	} {
		s := valid
		change(&s)
		w.put(s)
		if _, err := Token(context.Background(), fakeGH{}, IO{}); err != ErrNeeded {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := os.WriteFile(w.path(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Token(context.Background(), fakeGH{}, IO{}); err != ErrNeeded {
		t.Errorf("damaged: %v", err)
	}
}

// A test profile uses the staging App and a file of its own.
func TestProfileToken(t *testing.T) {
	w := newWorld(t)
	production := nibfinapp.Current().ClientID
	t.Setenv(profile.Env, "e2e")
	w.polls = []string{pair("s")}
	if _, err := Token(context.Background(), fakeGH{}, IO{Interact: &steps{}}); err != nil {
		t.Fatal(err)
	}
	if got := w.forms[0].Get("client_id"); got != "Iv23likNwY8F0czSQXUJ" || got == production {
		t.Errorf("client id %s", got)
	}
	if _, err := os.Stat(filepath.Join(w.dir, "nibfin", "auth", "42-e2e.json")); err != nil {
		t.Error(err)
	}
}

func TestGet(t *testing.T) {
	newWorld(t)
	for status, refused := range map[int]bool{401: true, 403: false} {
		HTTPClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") != "Bearer ghu_x" {
				t.Errorf("auth %q", r.Header.Get("Authorization"))
			}
			return answer(status, "{}")
		})
		var out any
		err := Get(context.Background(), "ghu_x", "user", &out)
		if op.Code(err) != op.CodeGitHubAPIFailed || Refused(err) != refused || strings.Contains(err.Error(), "ghu_") {
			t.Errorf("%d: %v", status, err)
		}
	}
	if _, err := Token(context.Background(), fakeGH{err: fs.ErrPermission}, IO{}); op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("gh user: %v", err)
	}
}
