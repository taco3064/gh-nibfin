package setup

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/cli/go-gh/v2/pkg/browser"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// websiteURL is the App's homepage.
const websiteURL = "https://taco3064.github.io/gh-nibfin/"

// Tests replace these.
var (
	// openBrowser opens url with gh's browser launcher.
	openBrowser = func(url string) error { return browser.New("", io.Discard, io.Discard).Browse(url) }
	// listenLoopback listens on one free port of both loopback addresses,
	// since the callback URL names localhost. Only 127.0.0.1 is required.
	listenLoopback = func() ([]net.Listener, int, error) {
		l4, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, 0, err
		}
		port := l4.Addr().(*net.TCPAddr).Port
		ls := []net.Listener{l4}
		if l6, err := net.Listen("tcp", "[::1]:"+strconv.Itoa(port)); err == nil {
			ls = append(ls, l6)
		}
		return ls, port, nil
	}
)

// App permissions and events the manifest asks for.
var (
	appPermissions = map[string]string{
		"contents":       "write",
		"issues":         "write",
		"pull_requests":  "write",
		"workflows":      "write",
		"actions":        "read",
		"checks":         "read",
		"statuses":       "read",
		"metadata":       "read",
		"administration": "read",
	}
	appEvents = []string{
		"issues", "issue_comment", "pull_request", "pull_request_review", "push",
		"workflow_run", "check_suite", "status", "issue_dependencies",
	}
)

type hookAttributes struct {
	URL    string `json:"url"`
	Active bool   `json:"active"`
}

// manifest is the GitHub App manifest of the Nibfin App.
type manifest struct {
	Name               string            `json:"name"`
	URL                string            `json:"url"`
	HookAttributes     hookAttributes    `json:"hook_attributes"`
	RedirectURL        string            `json:"redirect_url"`
	Public             bool              `json:"public"`
	DefaultPermissions map[string]string `json:"default_permissions"`
	DefaultEvents      []string          `json:"default_events"`
}

func newManifest(o owner, hookURL, redirect string) manifest {
	return manifest{
		Name:               o.appName(),
		URL:                websiteURL,
		HookAttributes:     hookAttributes{URL: hookURL, Active: true},
		RedirectURL:        redirect,
		Public:             true,
		DefaultPermissions: appPermissions,
		DefaultEvents:      appEvents,
	}
}

// formPage posts the manifest to GitHub's create page as soon as it loads;
// the button is there when scripts are off.
var formPage = template.Must(template.New("form").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Create the Nibfin App</title></head>
<body>
<form id="create" action="{{.Action}}" method="post">
<input type="hidden" name="manifest" value="{{.Manifest}}">
<p>gh nibfin setup is sending you to GitHub to create the Nibfin App.</p>
<button type="submit">Continue to GitHub</button>
</form>
<script>document.getElementById("create").submit()</script>
</body></html>
`))

const donePage = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>Nibfin App created</title></head>
<body><p>The Nibfin App was created. You can close this tab and return to gh nibfin setup.</p></body></html>
`

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// show tells the person to open url: on the terminal, or as an open_url
// step, and opens it in the browser.
func (s *setup) show(provider, url, message string) {
	if t := s.p.Terminal; t != nil {
		fmt.Fprintf(t.Err, "%s:\n  %s\n", message, url)
	} else {
		s.p.Interact.Step(op.LoginStep{Provider: provider, Kind: op.StepOpenURL, URL: url, Message: message})
	}
	if err := openBrowser(url); err != nil && s.p.Terminal != nil {
		fmt.Fprintf(s.p.Terminal.Err, "cannot open a browser (%v); open the URL above\n", err)
	}
}

// say writes a notice for the person: on the terminal, or as a step of
// provider whose URL is url.
func (s *setup) say(provider, url, message string) {
	if t := s.p.Terminal; t != nil {
		fmt.Fprintf(t.Err, "%s\n  %s\n", message, url)
		return
	}
	s.p.Interact.Step(op.LoginStep{Provider: provider, Kind: op.StepOpenURL, URL: url, Message: message})
}

// createApp runs the manifest flow: a loopback page posts the manifest to
// GitHub, the person clicks Create, GitHub redirects to the callback with a
// code, and the code is converted at once. The wait ends on the callback
// or when ctx ends; there is no timer.
func (s *setup) createApp(ctx context.Context, hookURL string) (conversion, error) {
	ls, port, err := listenLoopback()
	if err != nil {
		return conversion{}, op.Errorf(op.CodeAppManifestFailed, "listen on localhost for GitHub's callback: %v", err)
	}
	base := "http://localhost:" + strconv.Itoa(port)
	state := randomHex(16)
	m, err := json.Marshal(newManifest(s.owner, hookURL, base+"/callback"))
	if err != nil {
		return conversion{}, op.Wrap(op.CodeAppManifestFailed, err)
	}
	codes := make(chan string, 1)
	var once sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc("GET /start", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = formPage.Execute(w, map[string]string{"Action": s.owner.newAppURL() + "?state=" + state, "Manifest": string(m)})
	})
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		got := r.URL.Query().Get("state")
		if subtle.ConstantTimeCompare([]byte(got), []byte(state)) != 1 {
			http.Error(w, "this callback does not belong to the running gh nibfin setup", http.StatusBadRequest)
			return
		}
		accepted := false
		once.Do(func() {
			accepted = true
			codes <- r.URL.Query().Get("code")
		})
		if !accepted {
			http.Error(w, "the callback was already used", http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, donePage)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	for _, l := range ls {
		go func(l net.Listener) { _ = srv.Serve(l) }(l)
	}
	defer srv.Close()

	s.show(providerGitHub, base+"/start", "Create the Nibfin App on GitHub: the page opens GitHub's create page; click Create GitHub App")
	var code string
	select {
	case code = <-codes:
	case <-ctx.Done():
		err := op.Errorf(op.CodeCancelled, "setup cancelled while waiting for the Nibfin App to be created")
		s.failed(providerGitHub, err)
		return conversion{}, err
	}
	c, err := convert(ctx, s.gh, code, s.owner)
	if err != nil {
		s.failed(providerGitHub, err)
		return conversion{}, err
	}
	if s.p.Interact != nil && s.p.Terminal == nil {
		s.p.Interact.Step(op.LoginStep{Provider: providerGitHub, Kind: op.StepSucceeded, Message: "the Nibfin App " + c.Slug + " was created"})
	}
	return c, nil
}

// failed reports a failed interactive step to an Interactor.
func (s *setup) failed(provider string, err error) {
	if s.p.Terminal == nil && s.p.Interact != nil {
		s.p.Interact.Step(op.LoginStep{Provider: provider, Kind: op.StepFailed, Message: err.Error()})
	}
}
