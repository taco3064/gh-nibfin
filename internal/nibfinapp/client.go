package nibfinapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// HTTPClient calls the Worker with GitHub's retry rule, since most endpoints
// read GitHub. It never follows a redirect, so a credential goes only to the
// built-in Worker URL. Tests replace its Transport.
var HTTPClient = &http.Client{
	Transport: ghretry.Transport(nil),
	Timeout:   60 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// now is replaced by tests.
var now = time.Now

// Failure is a Worker answer that is not a success. It keeps the HTTP status
// and the Worker's own code, so a caller can tell an answer such as
// HOST_KEY_INVALID from a failure.
type Failure struct {
	Status int
	Code   string
	// Details is the answer's JSON object, whose further fields some codes
	// carry, such as the new plan of PLAN_CHANGED; nil when the answer is no
	// object.
	Details map[string]json.RawMessage
	msg     string
}

func (e *Failure) Error() string { return e.msg }

// WorkerCode is the Worker's code, for a caller that cannot import this
// package.
func (e *Failure) WorkerCode() string { return e.Code }

// FailureOf is the Worker answer in err, nil when err is not one.
func FailureOf(err error) *Failure {
	var f *Failure
	if errors.As(err, &f) {
		return f
	}
	return nil
}

// UserTokenRefused reports whether the Worker refused the App user token, so
// the token must be discarded and the account authorized again.
func UserTokenRefused(err error) bool {
	f := FailureOf(err)
	return f != nil && f.Status == http.StatusUnauthorized && (f.Code == "USER_TOKEN_INVALID" || f.Code == "USER_TOKEN_REQUIRED")
}

// Send sends one request to the built-in Worker with the bearer credential (a
// Nibfin App user token or a host key; none when empty, never the gh login's
// token) and the JSON body, when not nil, and decodes the answer into out. A
// refusal is worker_error around a *Failure; a used-up Cloudflare daily limit
// is worker_quota_exceeded around one.
func Send(ctx context.Context, method, path, credential string, body, out any) error {
	base := Current().WorkerURL
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, r)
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
	resp, err := HTTPClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return op.Errorf(op.CodeCancelled, "cancelled")
		}
		return op.Errorf(op.CodeWorkerError, "Nibfin Worker %s %s%s: no answer: %v", method, base, path, MaskCredential(err.Error(), credential))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return refusal(method, base+path, credential, resp, raw)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return op.Errorf(op.CodeWorkerError, "Nibfin Worker %s %s%s: unexpected answer: %v", method, base, path, err)
	}
	return nil
}

// codeQuota is the Worker's code of a used-up Durable Objects daily limit.
const codeQuota = "CLOUDFLARE_QUOTA_EXCEEDED"

// refusal is the error of an answer that is not a success. Cloudflare refuses
// a request over the Workers daily limit before the Worker runs, with an
// answer that is not the Worker's JSON and names error 1027.
func refusal(method, url, credential string, resp *http.Response, raw []byte) error {
	var e struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		ResetAt string `json:"reset_at"`
	}
	_ = json.Unmarshal(raw, &e)
	var details map[string]json.RawMessage
	_ = json.Unmarshal(raw, &details)
	if !json.Valid(raw) && bytes.Contains(raw, []byte("1027")) {
		midnight := now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
		return op.Wrap(op.CodeWorkerQuotaExceeded, &Failure{Status: resp.StatusCode, Code: "CLOUDFLARE_1027",
			msg: "the Nibfin Worker's Cloudflare daily request limit is used up; it recovers at 00:00 UTC (" + midnight.Format(time.RFC3339) + ")"})
	}
	if resp.StatusCode == http.StatusServiceUnavailable && e.Code == codeQuota {
		return op.Wrap(op.CodeWorkerQuotaExceeded, &Failure{Status: resp.StatusCode, Code: e.Code,
			msg: "the Nibfin Worker's Cloudflare daily limit is used up; it recovers " + recovery(e.ResetAt, resp.Header.Get("Retry-After"))})
	}
	if e.Code == "" {
		e.Code = "HTTP_" + fmt.Sprint(resp.StatusCode)
	}
	msg := fmt.Sprintf("%s: Nibfin Worker %s %s answered HTTP %d", e.Code, method, url, resp.StatusCode)
	if e.Message != "" {
		msg += ": " + e.Message
	}
	return op.Wrap(op.CodeWorkerError, &Failure{Status: resp.StatusCode, Code: e.Code, Details: details, msg: MaskCredential(msg, credential)})
}

// recovery says when the quota recovers: the Worker's reset_at, else its
// Retry-After seconds, else the next 00:00 UTC.
func recovery(resetAt, retryAfter string) string {
	if t, err := time.Parse(time.RFC3339, resetAt); err == nil {
		return "at " + t.UTC().Format(time.RFC3339)
	}
	if s, err := strconv.ParseInt(retryAfter, 10, 64); err == nil && s >= 0 && s <= 7*24*3600 {
		return "at " + now().UTC().Add(time.Duration(s)*time.Second).Format(time.RFC3339)
	}
	return "at 00:00 UTC"
}

// MaskCredential keeps a credential out of an error text.
func MaskCredential(s, credential string) string {
	if credential == "" {
		return s
	}
	return strings.ReplaceAll(s, credential, "[credential]")
}

// Installation is the App's installation on one account as the Worker's
// GET /installed reads it back.
type Installation struct {
	Installed bool
	// The rest is set only when Installed.
	ID int64
	// Selection is all or selected.
	Selection string
	// Permissions and Events are what the App asks for and the installation
	// has not accepted yet; AcceptURL is where its admin accepts them, set
	// only when something is pending.
	Permissions map[string]string
	Events      []string
	AcceptURL   string
}

// Pending names what the installation has not accepted.
func (i Installation) Pending() []string {
	out := []string{}
	for k, v := range i.Permissions {
		out = append(out, k+": "+v)
	}
	slices.Sort(out)
	for _, e := range i.Events {
		out = append(out, "event "+e)
	}
	return out
}

// Installed reads the App's installation on account with the App user token.
// An answer of another shape is worker_error.
func Installed(ctx context.Context, token, account string) (Installation, error) {
	path := "/installed?account=" + url.QueryEscape(account)
	var r struct {
		Installed    *bool `json:"installed"`
		Installation *struct {
			ID        int64  `json:"id"`
			Selection string `json:"repository_selection"`
		} `json:"installation"`
		Pending *struct {
			Permissions map[string]string `json:"permissions"`
			Events      []string          `json:"events"`
		} `json:"pending"`
		AcceptURL string `json:"accept_url"`
	}
	if err := Send(ctx, http.MethodGet, path, token, nil, &r); err != nil {
		return Installation{}, err
	}
	bad := func(why string) (Installation, error) {
		return Installation{}, op.Errorf(op.CodeWorkerError, "Nibfin Worker %s%s: unexpected answer: %s", Current().WorkerURL, path, why)
	}
	switch {
	case r.Installed == nil:
		return bad("it does not say whether the App is installed")
	case !*r.Installed:
		return Installation{}, nil
	case r.Installation == nil || r.Installation.ID <= 0:
		return bad("it has no installation id")
	case r.Installation.Selection != "all" && r.Installation.Selection != "selected":
		return bad(fmt.Sprintf("repository_selection is %q", r.Installation.Selection))
	case r.Pending == nil:
		return bad("it has no pending list")
	}
	out := Installation{Installed: true, ID: r.Installation.ID, Selection: r.Installation.Selection,
		Permissions: r.Pending.Permissions, Events: r.Pending.Events}
	if len(out.Permissions)+len(out.Events) > 0 {
		if !strings.HasPrefix(r.AcceptURL, "https://github.com/") {
			return bad("something is pending without a GitHub link to accept it")
		}
		out.AcceptURL = r.AcceptURL
	}
	return out, nil
}
