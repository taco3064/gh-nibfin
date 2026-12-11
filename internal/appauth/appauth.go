// Package appauth is how gh nibfin proves who the user is to the Nibfin
// Worker (Proposal R5.104): the Nibfin App's device flow, which gives a user
// access token limited to what the App may do. It is kept on this machine with
// mode 0600. An expiring token comes with a refresh token: the pair is
// refreshed when it expires, and replaced by a new device flow once its refresh
// token no longer works. A token GitHub issues without an expiry, from a device
// flow or placed in the token file (see the package README), is used until
// GitHub or the Worker refuses it. The authorized account must be the account
// gh is signed in as. The gh login's own token is never used for the Worker.
package appauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/browser"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

// Provider names the authorization's structured login steps and, with
// "login:" before it, a plan item.
const Provider = "nibfin"

const (
	deviceURL   = "https://github.com/login/device"
	deviceCode  = "https://github.com/login/device/code"
	tokenURL    = "https://github.com/login/oauth/access_token"
	apiURL      = "https://api.github.com/"
	deviceGrant = "urn:ietf:params:oauth:grant-type:device_code"

	// margin is how long an access token must still be valid to be used.
	margin = time.Minute
	// defaultInterval and slowDown are the device flow's polling rules.
	defaultInterval = 5 * time.Second
	slowDown        = 5 * time.Second
)

// Tests replace these.
var (
	// HTTPClient calls github.com's login endpoints and api.github.com with
	// the App user token. It never follows a redirect.
	HTTPClient = &http.Client{
		Transport: ghretry.Transport(nil),
		Timeout:   60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	// ConfigDir is the user's configuration directory.
	ConfigDir = os.UserConfigDir
	// OpenBrowser opens url with gh's browser launcher.
	OpenBrowser = func(url string) error { return browser.New("", io.Discard, io.Discard).Browse(url) }
	// Pause waits d between two polls of the device flow.
	Pause = ghretry.Sleep
	now   = time.Now
)

// GitHub is the part of go-gh's api.RESTClient that reads the gh user.
type GitHub interface {
	DoWithContext(ctx context.Context, method, path string, body io.Reader, response any) error
}

// IO is how a device flow reaches the person: at most one of Terminal and
// Interact is set. With neither, no device flow starts.
type IO struct {
	Terminal *op.Terminal
	Interact op.Interactor
}

func (o IO) interactive() bool { return o.Terminal != nil || o.Interact != nil }

// Show tells the person to open link, on the terminal or as an open_url step
// of provider, and opens it in the browser.
func (o IO) Show(provider, link, message string) {
	if t := o.Terminal; t != nil {
		fmt.Fprintf(t.Err, "%s:\n  %s\n", message, link)
	} else {
		o.Interact.Step(op.LoginStep{Provider: provider, Kind: op.StepOpenURL, URL: link, Message: message})
	}
	if err := OpenBrowser(link); err != nil && o.Terminal != nil {
		fmt.Fprintf(o.Terminal.Err, "cannot open a browser (%v); open the URL above\n", err)
	}
}

// Report ends a step of provider: on the terminal as a line, else as a
// succeeded or failed step.
func (o IO) Report(provider, kind, message string) {
	if t := o.Terminal; t != nil {
		fmt.Fprintln(t.Err, message)
	} else if o.Interact != nil {
		o.Interact.Step(op.LoginStep{Provider: provider, Kind: kind, Message: message})
	}
}

// ErrNeeded says that a person has to authorize the App and that the caller
// gave no way to reach one.
var ErrNeeded = op.ErrAuthNeeded

// Session is a usable App user token and the gh account it belongs to.
type Session struct {
	Token string
	Login string
}

type user struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

// stored is the token file. A zero AccessExpiresAt means a token that does not
// expire.
type stored struct {
	ClientID         string    `json:"client_id"`
	UserID           int64     `json:"user_id"`
	Login            string    `json:"login"`
	AccessToken      string    `json:"access_token"`
	AccessExpiresAt  time.Time `json:"access_expires_at"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
}

func ghUser(ctx context.Context, gh GitHub) (user, error) {
	var u user
	if err := gh.DoWithContext(ctx, http.MethodGet, "user", nil, &u); err != nil {
		if ctx.Err() != nil {
			return u, op.Errorf(op.CodeCancelled, "cancelled")
		}
		return u, op.Errorf(op.CodeGitHubAPIFailed, "read the gh account: %v", err)
	}
	if u.ID <= 0 || u.Login == "" {
		return u, op.Errorf(op.CodeGitHubAPIFailed, "GitHub returned the gh account %q (id %d), which is not a valid login", u.Login, u.ID)
	}
	return u, nil
}

// tokenFile is one file per gh user and profile.
func tokenFile(userID int64) (string, error) {
	dir, err := ConfigDir()
	if err != nil {
		return "", op.Errorf(op.CodeAuthUnavailable, "no user configuration directory for the Nibfin App token: %v", err)
	}
	return filepath.Join(dir, "nibfin", "auth", strconv.FormatInt(userID, 10)+profile.Suffix()+".json"), nil
}

// load reads the token file. A missing or unreadable one, or one of another
// App or user, is nil: the account is authorized again.
func load(path string, userID int64) *stored {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var s stored
	if json.Unmarshal(b, &s) != nil || s.ClientID != nibfinapp.Current().ClientID || s.UserID != userID {
		return nil
	}
	return &s
}

// save replaces the token file as a whole: a temporary file in the same
// directory, renamed over the old one. The file is mode 0600.
func save(path string, s stored) error {
	fail := func(err error) error {
		return op.Errorf(op.CodeAuthUnavailable, "cannot store the Nibfin App token in %s: %v", path, err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fail(err)
	}
	f, err := os.CreateTemp(dir, ".token-*")
	if err != nil {
		return fail(err)
	}
	defer os.Remove(f.Name())
	b, _ := json.Marshal(s)
	err = f.Chmod(0o600)
	if err == nil {
		_, err = f.Write(b)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return fail(err)
	}
	return nil
}

// Token returns a usable App user token of the current gh user: the stored
// one, else a refreshed one, else, when io reaches a person, one from the
// device flow. Without a person it returns ErrNeeded.
func Token(ctx context.Context, gh GitHub, o IO) (Session, error) {
	u, err := ghUser(ctx, gh)
	if err != nil {
		return Session{}, err
	}
	path, err := tokenFile(u.ID)
	if err != nil {
		return Session{}, err
	}
	session := func(s stored) Session { return Session{Token: s.AccessToken, Login: u.Login} }
	valid := func(s *stored) bool {
		return s.AccessToken != "" && (s.AccessExpiresAt.IsZero() || s.AccessExpiresAt.Sub(now()) >= margin)
	}
	if s := load(path, u.ID); s != nil {
		if valid(s) {
			return session(*s), nil
		}
		if s.RefreshToken != "" && s.RefreshExpiresAt.After(now()) {
			next, err := refresh(ctx, *s)
			switch {
			case err == nil:
				if err := save(path, next); err != nil {
					return Session{}, err
				}
				return session(next), nil
			case !errors.Is(err, errBadRefreshToken):
				return Session{}, err
			}
			// A refresh token works once: another process may have used
			// this one and stored the new pair.
			if again := load(path, u.ID); again != nil && again.RefreshToken != s.RefreshToken && valid(again) {
				return session(*again), nil
			}
		}
	}
	if !o.interactive() {
		return Session{}, ErrNeeded
	}
	s, err := authorize(ctx, u, o)
	if err == nil {
		err = save(path, s)
	}
	if err != nil {
		o.Report(Provider, op.StepFailed, err.Error())
		return Session{}, err
	}
	o.Report(Provider, op.StepSucceeded, "the Nibfin App is authorized as "+u.Login)
	return session(s), nil
}

// Invalidate discards the stored token of the current gh user, after GitHub or
// the Worker refused it.
func Invalidate(ctx context.Context, gh GitHub) error {
	u, err := ghUser(ctx, gh)
	if err != nil {
		return err
	}
	path, err := tokenFile(u.ID)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return op.Errorf(op.CodeAuthUnavailable, "cannot remove the refused Nibfin App token %s: %v", path, err)
	}
	return nil
}

// tokenAnswer is an answer of the token endpoint. GitHub answers a refused or
// pending request with HTTP 200 and an error field.
type tokenAnswer struct {
	AccessToken      string `json:"access_token"`
	ExpiresIn        int64  `json:"expires_in"`
	RefreshToken     string `json:"refresh_token"`
	RefreshExpiresIn int64  `json:"refresh_token_expires_in"`
	Error            string `json:"error"`
}

// pair checks the tokens of a success answer: an expiring user token with its
// refresh token, or, from an App whose user tokens do not expire, a user token
// with no expiry and no refresh token.
func (a tokenAnswer) pair(userID int64, login string) (stored, error) {
	expiring := a.ExpiresIn > 0 && strings.HasPrefix(a.RefreshToken, "ghr_") && a.RefreshExpiresIn > 0
	lasting := a.ExpiresIn == 0 && a.RefreshToken == "" && a.RefreshExpiresIn == 0
	if !strings.HasPrefix(a.AccessToken, "ghu_") || !expiring && !lasting {
		return stored{}, op.Errorf(op.CodeGitHubAPIFailed, "GitHub answered with neither an expiring user token and its refresh token nor a user token without an expiry")
	}
	s := stored{ClientID: nibfinapp.Current().ClientID, UserID: userID, Login: login, AccessToken: a.AccessToken}
	if expiring {
		at := now().UTC()
		s.AccessExpiresAt = at.Add(time.Duration(a.ExpiresIn) * time.Second)
		s.RefreshToken, s.RefreshExpiresAt = a.RefreshToken, at.Add(time.Duration(a.RefreshExpiresIn)*time.Second)
	}
	return s, nil
}

// post sends form to a login endpoint, once, and decodes the answer, which
// is JSON or form-encoded. No error carries the form or the answer.
func post(ctx context.Context, endpoint string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ghretry.Once(ctx), http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return op.Wrap(op.CodeGitHubAPIFailed, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := HTTPClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return op.Errorf(op.CodeCancelled, "cancelled")
		}
		return op.Errorf(op.CodeGitHubAPIFailed, "%s: no answer: %v", endpoint, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if !json.Valid(raw) {
		raw = formJSON(raw)
	}
	err = json.Unmarshal(raw, out)
	var refused struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &refused)
	if resp.StatusCode >= 500 || resp.StatusCode >= 300 && refused.Error == "" {
		return op.Errorf(op.CodeGitHubAPIFailed, "%s answered HTTP %d", endpoint, resp.StatusCode)
	}
	if err != nil {
		return op.Errorf(op.CodeGitHubAPIFailed, "%s: unexpected answer", endpoint)
	}
	return nil
}

// formJSON is a form-encoded answer as JSON, with the numbers as numbers.
func formJSON(raw []byte) []byte {
	v, err := url.ParseQuery(string(raw))
	if err != nil {
		return raw
	}
	m := map[string]any{}
	for k := range v {
		if n, err := strconv.ParseInt(v.Get(k), 10, 64); err == nil {
			m[k] = n
		} else {
			m[k] = v.Get(k)
		}
	}
	b, _ := json.Marshal(m)
	return b
}

// refused is the error of an error field of the device flow or a refresh.
func refused(code string) error {
	app := "the Nibfin App " + nibfinapp.Current().AppSlug
	switch code {
	case "access_denied":
		return op.Errorf(op.CodeAuthUnavailable, "authorization was declined")
	case "expired_token":
		return errExpired
	case "device_flow_disabled", "incorrect_client_credentials":
		return op.Errorf(op.CodeAuthUnavailable, "GitHub refused to authorize %s: %s", app, code)
	}
	return op.Errorf(op.CodeGitHubAPIFailed, "GitHub refused to authorize %s: %q", app, code)
}

var (
	errExpired         = op.Errorf(op.CodeAuthUnavailable, "the code expired; run the command again")
	errBadRefreshToken = errors.New("bad_refresh_token")
)

// refresh exchanges the refresh token for a new pair.
func refresh(ctx context.Context, s stored) (stored, error) {
	var a tokenAnswer
	form := url.Values{"client_id": {s.ClientID}, "grant_type": {"refresh_token"}, "refresh_token": {s.RefreshToken}}
	if err := post(ctx, tokenURL, form, &a); err != nil {
		return stored{}, err
	}
	switch a.Error {
	case "":
		return a.pair(s.UserID, s.Login)
	case "bad_refresh_token":
		return stored{}, errBadRefreshToken
	}
	return stored{}, refused(a.Error)
}

// authorize runs the device flow and checks that the authorized account is u.
func authorize(ctx context.Context, u user, o IO) (stored, error) {
	client := nibfinapp.Current().ClientID
	var d struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		ExpiresIn  int64  `json:"expires_in"`
		Interval   int64  `json:"interval"`
		Error      string `json:"error"`
	}
	if err := post(ctx, deviceCode, url.Values{"client_id": {client}}, &d); err != nil {
		return stored{}, err
	}
	if d.Error != "" {
		return stored{}, refused(d.Error)
	}
	if d.DeviceCode == "" || d.UserCode == "" || d.ExpiresIn <= 0 {
		return stored{}, op.Errorf(op.CodeGitHubAPIFailed, "%s: no device code", deviceCode)
	}
	if o.Terminal != nil {
		o.Show(Provider, deviceURL, "Authorize gh nibfin for the Nibfin App: enter the code "+d.UserCode+" at")
	} else {
		o.Show(Provider, deviceURL, "Authorize gh nibfin for the Nibfin App")
		o.Interact.Step(op.LoginStep{Provider: Provider, Kind: op.StepDeviceCode, Code: d.UserCode})
	}
	interval := time.Duration(d.Interval) * time.Second
	if interval <= 0 {
		interval = defaultInterval
	}
	deadline := now().Add(time.Duration(d.ExpiresIn) * time.Second)
	form := url.Values{"client_id": {client}, "device_code": {d.DeviceCode}, "grant_type": {deviceGrant}}
	for {
		if err := Pause(ctx, interval); err != nil {
			return stored{}, op.Errorf(op.CodeCancelled, "cancelled while waiting for the authorization")
		}
		if !now().Before(deadline) {
			return stored{}, errExpired
		}
		var a tokenAnswer
		if err := post(ctx, tokenURL, form, &a); err != nil {
			return stored{}, err
		}
		switch a.Error {
		case "authorization_pending":
		case "slow_down":
			interval += slowDown
		case "":
			s, err := a.pair(u.ID, u.Login)
			if err != nil {
				return stored{}, err
			}
			return s, sameAccount(ctx, s.AccessToken, u)
		default:
			return stored{}, refused(a.Error)
		}
	}
}

// sameAccount checks that token belongs to the gh user u.
func sameAccount(ctx context.Context, token string, u user) error {
	var got user
	if err := Get(ctx, token, "user", &got); err != nil {
		return err
	}
	if got.ID != u.ID {
		return op.Errorf(op.CodeAuthUnavailable, "the Nibfin App was authorized by %s, but gh is signed in as %s; nothing is stored. Run the command again and authorize as %s", got.Login, u.Login, u.Login)
	}
	return nil
}

// Refused reports whether err is GitHub refusing the App user token in Get.
func Refused(err error) bool { return errors.Is(err, errRefused) }

var errRefused = errors.New("GitHub refused the Nibfin App token (HTTP 401)")

// Get reads path of api.github.com with the App user token, which no error
// carries.
func Get(ctx context.Context, token, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL+path, nil)
	if err != nil {
		return op.Wrap(op.CodeGitHubAPIFailed, err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := HTTPClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return op.Errorf(op.CodeCancelled, "cancelled")
		}
		return op.Errorf(op.CodeGitHubAPIFailed, "GET %s: no answer: %s", path, nibfinapp.MaskCredential(err.Error(), token))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return op.Wrap(op.CodeGitHubAPIFailed, fmt.Errorf("GET %s: %w", path, errRefused))
	}
	if resp.StatusCode != http.StatusOK {
		return op.Errorf(op.CodeGitHubAPIFailed, "GET %s with the Nibfin App token: HTTP %d", path, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
		return op.Errorf(op.CodeGitHubAPIFailed, "GET %s: unexpected answer: %v", path, err)
	}
	return nil
}

// With calls use with the App user token of the current gh user and returns the
// account's login. When the Worker or GitHub refuses the token, the token is
// discarded and the account authorized once more. Without a person to reach
// (an empty IO), a needed authorization is ErrNeeded.
func With(ctx context.Context, gh GitHub, o IO, use func(token string) error) (string, error) {
	session, err := Token(ctx, gh, o)
	if err != nil {
		return "", err
	}
	err = use(session.Token)
	if !nibfinapp.UserTokenRefused(err) && !Refused(err) {
		return session.Login, err
	}
	if err := Invalidate(ctx, gh); err != nil {
		return session.Login, err
	}
	if session, err = Token(ctx, gh, o); err != nil {
		return "", err
	}
	return session.Login, use(session.Token)
}
