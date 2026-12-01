package setup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// Tests replace these.
var (
	cfBase = "https://api.cloudflare.com/client/v4"
	cfHTTP = &http.Client{Timeout: 60 * time.Second}
	getenv = os.Getenv
)

// accountEnv is wrangler's own variable that picks a Cloudflare account.
const accountEnv = "CLOUDFLARE_ACCOUNT_ID"

var accountPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// cloudflare calls Cloudflare's API with the token of this run's wrangler
// login, or with the API token from gh's environment. The token is never
// printed or logged.
type cloudflare struct {
	token   string
	account string
	// fromEnv is true when the token is CLOUDFLARE_API_TOKEN from gh's
	// environment rather than a device login's.
	fromEnv bool
}

type cfMessage struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// cfFailure is a Cloudflare answer that is not a success; it keeps
// Cloudflare's own codes.
type cfFailure struct {
	method, path string
	status       int
	errs         []cfMessage
}

func (e *cfFailure) Error() string {
	parts := make([]string, 0, len(e.errs))
	for _, m := range e.errs {
		parts = append(parts, fmt.Sprintf("code %d: %s", m.Code, m.Message))
	}
	msg := fmt.Sprintf("Cloudflare API %s %s: HTTP %d", e.method, e.path, e.status)
	if len(parts) > 0 {
		msg += ": " + strings.Join(parts, "; ")
	}
	return msg
}

func (e *cfFailure) text() string {
	var b strings.Builder
	for _, m := range e.errs {
		b.WriteString(strings.ToLower(m.Message))
		b.WriteByte(' ')
	}
	return b.String()
}

// call sends one request and decodes the result into out. A failure is a
// *cfFailure, or the transport's error.
func (c *cloudflare) call(ctx context.Context, method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, cfBase+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := cfHTTP.Do(req)
	if err != nil {
		return fmt.Errorf("Cloudflare API %s %s: no answer: %w", method, path, err)
	}
	defer resp.Body.Close()
	var answer struct {
		Success bool            `json:"success"`
		Errors  []cfMessage     `json:"errors"`
		Result  json.RawMessage `json:"result"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	decodeErr := json.Unmarshal(raw, &answer)
	if resp.StatusCode < 200 || resp.StatusCode > 299 || decodeErr != nil || !answer.Success {
		return &cfFailure{method: method, path: path, status: resp.StatusCode, errs: answer.Errors}
	}
	if out != nil && len(answer.Result) > 0 && string(answer.Result) != "null" {
		if err := json.Unmarshal(answer.Result, out); err != nil {
			return fmt.Errorf("Cloudflare API %s %s: unexpected result: %w", method, path, err)
		}
	}
	return nil
}

// cfError is err as cloudflare_api_failed, or cancelled.
func cfError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return op.Errorf(op.CodeCancelled, "cancelled")
	}
	return op.Wrap(op.CodeCloudflareAPIFailed, err)
}

func notFound(err error) bool {
	f, ok := err.(*cfFailure)
	return ok && f.status == http.StatusNotFound
}

type cfAccount struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// pickAccount chooses the account the login sees: the only one, or the one
// CLOUDFLARE_ACCOUNT_ID names. Anything else stops before a write.
func (c *cloudflare) pickAccount(ctx context.Context) error {
	var list []cfAccount
	if err := c.call(ctx, http.MethodGet, "/accounts?per_page=50", nil, &list); err != nil {
		return cfError(ctx, err)
	}
	want := strings.TrimSpace(getenv(accountEnv))
	var chosen []cfAccount
	for _, a := range list {
		if len(list) == 1 || a.ID == want {
			chosen = append(chosen, a)
		}
	}
	if len(chosen) == 1 && accountPattern.MatchString(chosen[0].ID) {
		c.account = chosen[0].ID
		return nil
	}
	if len(list) == 0 {
		return op.Errorf(op.CodeCloudflareAccountAmbiguous, "the Cloudflare login sees no account")
	}
	names := make([]string, 0, len(list))
	for _, a := range list {
		names = append(names, fmt.Sprintf("%s (%s)", a.Name, a.ID))
	}
	sort.Strings(names)
	return op.Errorf(op.CodeCloudflareAccountAmbiguous, "the Cloudflare login sees several accounts: %s; set %s to the one the Nibfin Worker goes to and run gh nibfin setup again", strings.Join(names, ", "), accountEnv)
}

func (c *cloudflare) accountPath() string { return "/accounts/" + c.account }

// subdomain returns the account's workers.dev subdomain, "" when it has
// none.
func (c *cloudflare) subdomain(ctx context.Context) (string, error) {
	var r struct {
		Subdomain string `json:"subdomain"`
	}
	err := c.call(ctx, http.MethodGet, c.accountPath()+"/workers/subdomain", nil, &r)
	if err != nil && !notFound(err) {
		return "", cfError(ctx, err)
	}
	return r.Subdomain, nil
}

var subdomainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// subdomainCandidates are the names setup tries for a new subdomain, from
// the owner's login.
func subdomainCandidates(login string) []string {
	base := strings.ToLower(login)
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	var out []string
	for _, c := range []string{base, base + "-nibfin", base + "-" + hex.EncodeToString(b)} {
		if subdomainPattern.MatchString(c) {
			out = append(out, c)
		}
	}
	return out
}

// taken reports whether a refused subdomain PUT names a conflict: the name
// is in use.
func taken(err error) bool {
	f, ok := err.(*cfFailure)
	if !ok || f.status < 400 || f.status > 499 {
		return false
	}
	if f.status == http.StatusConflict {
		return true
	}
	t := f.text()
	for _, w := range []string{"already", "taken", "in use", "unavailable", "exists"} {
		if strings.Contains(t, w) {
			return true
		}
	}
	return false
}

// createSubdomain creates the account's subdomain from the candidates; a
// taken name moves on to the next one.
func (c *cloudflare) createSubdomain(ctx context.Context, candidates []string) (string, error) {
	var last error
	for _, name := range candidates {
		var r struct {
			Subdomain string `json:"subdomain"`
		}
		err := c.call(ctx, http.MethodPut, c.accountPath()+"/workers/subdomain", map[string]string{"subdomain": name}, &r)
		if err == nil {
			if r.Subdomain == "" {
				r.Subdomain = name
			}
			return r.Subdomain, nil
		}
		if !taken(err) {
			return "", cfError(ctx, err)
		}
		last = err
	}
	return "", op.Errorf(op.CodeCloudflareAPIFailed, "every workers.dev subdomain setup tried is taken (%s): %v", strings.Join(candidates, ", "), last)
}

// script is a Worker as Cloudflare reports it: its plain-text vars and the
// names of its secrets. Secret values cannot be read.
type script struct {
	exists  bool
	vars    map[string]string
	secrets map[string]bool
}

// readScript reads the Worker name; a 404 is a missing Worker.
func (c *cloudflare) readScript(ctx context.Context, name string) (script, error) {
	var settings struct {
		Bindings []struct {
			Type string `json:"type"`
			Name string `json:"name"`
			Text string `json:"text"`
		} `json:"bindings"`
	}
	base := c.accountPath() + "/workers/scripts/" + name
	if err := c.call(ctx, http.MethodGet, base+"/settings", nil, &settings); err != nil {
		if notFound(err) {
			return script{}, nil
		}
		return script{}, cfError(ctx, err)
	}
	s := script{exists: true, vars: map[string]string{}, secrets: map[string]bool{}}
	for _, b := range settings.Bindings {
		if b.Type == "plain_text" {
			s.vars[b.Name] = b.Text
		}
	}
	var secrets []struct {
		Name string `json:"name"`
	}
	if err := c.call(ctx, http.MethodGet, base+"/secrets", nil, &secrets); err != nil {
		if notFound(err) {
			return script{}, nil
		}
		return script{}, cfError(ctx, err)
	}
	for _, x := range secrets {
		s.secrets[x.Name] = true
	}
	return s, nil
}
