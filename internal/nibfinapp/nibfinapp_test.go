package nibfinapp

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

func TestValues(t *testing.T) {
	t.Setenv(profile.Env, "")
	if got := Current(); got != (Values{"https://mcp.nibfin.com", "nibfin", "Iv23liF4sfxzuBJwtGru"}) ||
		InstallURL() != "https://github.com/apps/nibfin/installations/new" {
		t.Errorf("production %+v %s", got, InstallURL())
	}
	if !runners.SameWorker("https://nibfin-worker.tabacotaco.workers.dev", Current().WorkerURL) {
		t.Error("the former production URL no longer names the built-in Worker")
	}
	t.Setenv(profile.Env, "e2e")
	if got := Current(); got != (Values{"https://nibfin-worker-staging.tabacotaco.workers.dev", "nibfin-staging", "Iv23likNwY8F0czSQXUJ"}) ||
		InstallURL() != "https://github.com/apps/nibfin-staging/installations/new" {
		t.Errorf("staging %+v %s", got, InstallURL())
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func serve(t *testing.T, status int, body string) *[]string {
	t.Helper()
	var sent []string
	old := HTTPClient.Transport
	t.Cleanup(func() { HTTPClient.Transport = old })
	HTTPClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		sent = append(sent, r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization"))
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return &sent
}

func TestInstalled(t *testing.T) {
	t.Setenv(profile.Env, "")
	ctx := context.Background()
	sent := serve(t, 200, `{"account":"acme","installed":true,"installation":{"id":5,"repository_selection":"selected"},
		"pending":{"permissions":{"issues":"write","actions":"read"},"events":["push"]},"accept_url":"https://github.com/x"}`)
	in, err := Installed(ctx, "ghu_x", "acme")
	if err != nil || !in.Installed || in.ID != 5 || in.Selection != "selected" || in.AcceptURL != "https://github.com/x" ||
		!reflect.DeepEqual(in.Pending(), []string{"actions: read", "issues: write", "event push"}) {
		t.Errorf("%+v %v", in, err)
	}
	if want := "GET https://mcp.nibfin.com/installed?account=acme Bearer ghu_x"; (*sent)[0] != want {
		t.Errorf("sent %q", *sent)
	}
	serve(t, 200, `{"account":"acme","installed":false}`)
	if in, err := Installed(ctx, "ghu_x", "acme"); err != nil || in.Installed {
		t.Errorf("not installed: %+v %v", in, err)
	}
	const ok = `"installation":{"id":5,"repository_selection":"all"}`
	for _, body := range []string{
		`{}`,
		`{"installed":true}`,
		`{"installed":true,"installation":{"id":0,"repository_selection":"all"},"pending":{}}`,
		`{"installed":true,"installation":{"id":5,"repository_selection":"some"},"pending":{}}`,
		`{"installed":true,` + ok + `}`,
		`{"installed":true,` + ok + `,"pending":{"events":["push"]},"accept_url":"https://evil.example"}`,
		`not json`,
	} {
		serve(t, 200, body)
		if _, err := Installed(ctx, "ghu_x", "acme"); op.Code(err) != op.CodeWorkerError {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestRefusals(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		status  int
		body    string
		refused bool
	}{
		{401, `{"code":"USER_TOKEN_INVALID","message":"bad ghu_secret"}`, true},
		{401, `{"code":"USER_TOKEN_REQUIRED"}`, true},
		{401, `{"code":"HOST_KEY_INVALID"}`, false},
		{302, ``, false},
	} {
		serve(t, tc.status, tc.body)
		var out any
		err := Send(ctx, http.MethodPost, "/x", "ghu_secret", map[string]string{"a": "b"}, &out)
		if op.Code(err) != op.CodeWorkerError || UserTokenRefused(err) != tc.refused || strings.Contains(err.Error(), "ghu_secret") || FailureOf(err).Status != tc.status {
			t.Errorf("%d %s: %v", tc.status, tc.body, err)
		}
	}
	if UserTokenRefused(nil) {
		t.Error("nil is refused")
	}
}
