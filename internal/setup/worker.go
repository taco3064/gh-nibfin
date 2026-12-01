package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// Tests replace these.
var (
	// workerHTTP calls the Worker's owner endpoints with GitHub's retry
	// rule, since each one reads GitHub. It never follows a redirect, so the
	// gh token goes only to the URL setup built.
	workerHTTP = &http.Client{
		Transport: ghretry.Transport(nil),
		Timeout:   60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	// workerURL is the workers.dev URL of the script name on subdomain.
	workerURL = func(name, subdomain string) string {
		return "https://" + name + "." + subdomain + ".workers.dev"
	}
)

// Worker settings setup writes (see nibfin-core's src/worker/README.md).
const (
	varOwner      = "NIBFIN_OWNER"
	varOwnerID    = "NIBFIN_OWNER_ID"
	varOwnerType  = "NIBFIN_OWNER_TYPE"
	varClientID   = "NIBFIN_APP_CLIENT_ID"
	varSlug       = "NIBFIN_APP_SLUG"
	secretKey     = "NIBFIN_APP_PRIVATE_KEY"
	secretWebhook = "NIBFIN_WEBHOOK_SECRET"
)

// Key states /app/status answers.
const (
	keyMissing  = "missing"
	keyInvalid  = "invalid"
	keyRejected = "rejected"
	keyUsable   = "usable"
)

// Webhook secret comparisons /app/status answers.
const (
	secretMatch    = "match"
	secretMismatch = "mismatch"
	secretAbsent   = "absent"
	secretHidden   = "hidden"
)

// appStatus is the answer of the Worker's GET /app/status. It never holds
// the key or a secret.
type appStatus struct {
	Key       string `json:"key"`
	WorkerURL string `json:"worker_url"`
	Hook      *struct {
		URL        string `json:"url"`
		URLMatches bool   `json:"url_matches"`
		Secret     string `json:"secret"`
	} `json:"hook"`
	Installed           *bool  `json:"installed"`
	RepositorySelection string `json:"repository_selection"`
	// App is the App's slug and id, which a Worker reports only with a
	// usable key; an older Worker never reports it.
	App *struct {
		Slug string `json:"slug"`
		ID   int64  `json:"id"`
	} `json:"app"`
	// Permissions and Events are what the installation has approved; a
	// Worker reports them only while the App is installed, and an older
	// Worker never does.
	Permissions map[string]string `json:"permissions"`
	Events      []string          `json:"events"`
}

// valid checks the answer's shape before it is used.
func (s appStatus) valid() error {
	if a := s.App; a != nil && (!slugPattern.MatchString(a.Slug) || a.ID <= 0) {
		return fmt.Errorf("the App is reported as %q (id %d)", a.Slug, a.ID)
	}
	switch s.Key {
	case keyMissing, keyInvalid, keyRejected:
		return nil
	case keyUsable:
	default:
		return fmt.Errorf("unknown key state %q", s.Key)
	}
	if s.Hook == nil || s.Installed == nil {
		return fmt.Errorf("a usable key comes without the webhook or the installation")
	}
	switch s.Hook.Secret {
	case secretMatch, secretMismatch, secretAbsent, secretHidden:
	default:
		return fmt.Errorf("unknown webhook secret state %q", s.Hook.Secret)
	}
	return nil
}

// worker calls one Nibfin Worker's owner-only endpoints with the gh token.
type worker struct {
	base  string
	token string
}

func (w worker) call(ctx context.Context, method, path string, out any) error {
	return w.send(ctx, method, path, w.token, nil, out)
}

// workerFailure is a Worker answer that is not a success. It keeps the HTTP
// status and the Worker's own code, so a caller can tell an answer such as
// HOST_KEY_INVALID or NOT_OWNER from a failure.
type workerFailure struct {
	status int
	code   string
	msg    string
}

func (e *workerFailure) Error() string { return e.msg }

// failureOf is the Worker answer in err, nil when err is not one.
func failureOf(err error) *workerFailure {
	var f *workerFailure
	if errors.As(err, &f) {
		return f
	}
	return nil
}

// send sends one request with the bearer credential (the gh token or a
// host key; none when empty) and the JSON body, when not nil, and decodes
// the answer into out. A refusal is worker_error around a *workerFailure.
func (w worker) send(ctx context.Context, method, path, credential string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, w.base+path, r)
	if err != nil {
		return op.Wrap(op.CodeWorkerError, err)
	}
	if credential != "" {
		req.Header.Set("Authorization", "Bearer "+credential)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := workerHTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return op.Errorf(op.CodeCancelled, "cancelled")
		}
		return op.Errorf(op.CodeWorkerError, "Nibfin Worker %s %s%s: no answer: %v", method, w.base, path, maskCredential(err.Error(), credential))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Code == "" {
			e.Code = "HTTP_" + fmt.Sprint(resp.StatusCode)
		}
		msg := fmt.Sprintf("%s: Nibfin Worker %s %s%s answered HTTP %d", e.Code, method, w.base, path, resp.StatusCode)
		if e.Message != "" {
			msg += ": " + e.Message
		}
		return op.Wrap(op.CodeWorkerError, &workerFailure{status: resp.StatusCode, code: e.Code, msg: maskCredential(msg, credential)})
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return op.Errorf(op.CodeWorkerError, "Nibfin Worker %s %s%s: unexpected answer: %v", method, w.base, path, err)
	}
	return nil
}

// status reads GET /app/status.
func (w worker) status(ctx context.Context) (appStatus, error) {
	var s appStatus
	if err := w.call(ctx, http.MethodGet, "/app/status", &s); err != nil {
		return appStatus{}, err
	}
	if err := s.valid(); err != nil {
		return appStatus{}, op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/app/status: %v", w.base, err)
	}
	return s, nil
}

// sync asks the Worker to set the App's webhook URL and secret to its own
// values (POST /app/sync); writing the same values again changes nothing.
func (w worker) sync(ctx context.Context) error {
	var r struct {
		State string `json:"state"`
	}
	if err := w.call(ctx, http.MethodPost, "/app/sync", &r); err != nil {
		return err
	}
	if r.State != "synced" {
		return op.Errorf(op.CodeWorkerError, "Nibfin Worker %s/app/sync answered the state %q", w.base, r.State)
	}
	return nil
}

// maskCredential keeps a credential out of an error text.
func maskCredential(s, credential string) string {
	if credential == "" {
		return s
	}
	return strings.ReplaceAll(s, credential, "[credential]")
}
