package nibfinapp

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/op"
)

type answer struct {
	status int
	body   string
	header map[string]string
}

// serve answers every request with *a and records each request's method, path
// and Authorization.
func serveAll(t *testing.T, a *answer) *[]string {
	t.Helper()
	calls := &[]string{}
	oldT, oldSleep, oldLog, oldNow := HTTPClient.Transport, ghretry.Sleep, ghretry.Log, now
	t.Cleanup(func() { HTTPClient.Transport, ghretry.Sleep, ghretry.Log, now = oldT, oldSleep, oldLog, oldNow })
	ghretry.Sleep, ghretry.Log = func(context.Context, time.Duration) error { return nil }, io.Discard
	now = func() time.Time { return time.Date(2026, 12, 11, 15, 30, 0, 0, time.UTC) }
	HTTPClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		*calls = append(*calls, strings.TrimSpace(r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("Authorization")))
		h := http.Header{}
		for k, v := range a.header {
			h.Set(k, v)
		}
		return &http.Response{StatusCode: a.status, Header: h, Body: io.NopCloser(strings.NewReader(a.body))}, nil
	})
	return calls
}

func TestUserCalls(t *testing.T) {
	ctx := context.Background()
	a := &answer{status: 200}
	calls := serveAll(t, a)

	a.body = `{"installations":[{"id":5,"account":{"login":"acme","type":"Organization"},"repos":["acme/app","bad"],"hosts":["box"]}],"complete":true}`
	list, complete, err := Installations(ctx, "ghu_a")
	if err != nil || !complete || len(list) != 1 || list[0].ID != 5 || list[0].Login != "acme" || !slices.Equal(list[0].Repos, []string{"acme/app"}) {
		t.Errorf("installations %+v %v %v", list, complete, err)
	}
	a.body = `{"installed":true,"installation":{"id":5},"repos":["ACME/app"]}`
	if id, ok, err := InstalledRepo(ctx, "ghu_a", "acme/app"); id != 5 || !ok || err != nil {
		t.Errorf("covered %d %v %v", id, ok, err)
	}
	if id, ok, err := InstalledRepo(ctx, "ghu_a", "acme/other"); id != 0 || ok || err != nil {
		t.Errorf("not covered %d %v %v", id, ok, err)
	}
	a.body = `{"installed":false}`
	if _, ok, err := InstalledRepo(ctx, "ghu_a", "acme/app"); ok || err != nil {
		t.Errorf("not installed %v %v", ok, err)
	}
	a.status, a.body = 201, `{"host":"box","key":"hk_new"}`
	if key, err := RegisterHost(ctx, "ghu_a", 5, "box"); key != "hk_new" || err != nil {
		t.Errorf("register %q %v", key, err)
	}
	if key, err := RegisterHostWithCode(ctx, 5, "box", "code1"); key != "hk_new" || err != nil {
		t.Errorf("register with code %q %v", key, err)
	}
	want := []string{
		"GET /installations Bearer ghu_a",
		"GET /installed?repo=acme%2Fapp Bearer ghu_a",
		"GET /installed?repo=acme%2Fother Bearer ghu_a",
		"GET /installed?repo=acme%2Fapp Bearer ghu_a",
		"POST /installations/5/hosts Bearer ghu_a",
		"POST /installations/5/hosts",
	}
	if !slices.Equal(*calls, want) {
		t.Errorf("calls %q", *calls)
	}
}

// An answer of another shape is worker_error.
func TestUnexpectedAnswers(t *testing.T) {
	ctx := context.Background()
	a := &answer{status: 200}
	serveAll(t, a)
	for body, call := range map[string]func() error{
		`{}`:                             func() error { _, _, err := Installations(ctx, "t"); return err },
		`{"installations":[{"id":0}]}`:   func() error { _, _, err := Installations(ctx, "t"); return err },
		`{"x":1}`:                        func() error { _, _, err := InstalledRepo(ctx, "t", "o/r"); return err },
		`{"installed":true}`:             func() error { _, _, err := InstalledRepo(ctx, "t", "o/r"); return err },
		`{"key":""}`:                     func() error { _, err := RegisterHost(ctx, "t", 5, "box"); return err },
		`{"key":"a b"}`:                  func() error { _, err := RegisterHostWithCode(ctx, 5, "box", "c"); return err },
		`{"build":"not-a-commit"}`:       func() error { _, err := Build(ctx); return err },
		`<html>an unrelated page</html>`: func() error { _, err := Build(ctx); return err },
	} {
		a.body = body
		if err := call(); op.Code(err) != op.CodeWorkerError {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestBuild(t *testing.T) {
	a := &answer{status: 200, body: `{"build":null}`}
	calls := serveAll(t, a)
	if b, err := Build(context.Background()); b != "" || err != nil {
		t.Errorf("no build %q %v", b, err)
	}
	const commit = "1111111111111111111111111111111111111111"
	a.body = `{"build":"` + commit + `"}`
	if b, err := Build(context.Background()); b != commit || err != nil {
		t.Errorf("build %q %v", b, err)
	}
	if !slices.Equal(*calls, []string{"GET /live", "GET /live"}) {
		t.Errorf("calls %q", *calls)
	}
}

func TestHostKeyCalls(t *testing.T) {
	ctx := context.Background()
	a := &answer{status: 200, body: `{"state":"revoked"}`}
	calls := serveAll(t, a)
	check := func(name string, status int, body string, valid bool, failed bool) {
		a.status, a.body = status, body
		ok, err := KeyValid(ctx, 5, "hk_a")
		if ok != valid || (err != nil) != failed {
			t.Errorf("%s: %v %v", name, ok, err)
		}
	}
	check("accepted", 200, `{}`, true, false)
	check("a code host", 403, `{"code":"HOST_NOT_ALLOWED"}`, true, false)
	check("revoked", 401, `{"code":"HOST_KEY_INVALID"}`, false, false)
	check("down", 502, `{"code":"GITHUB_UNAVAILABLE"}`, false, true)

	for _, tc := range []struct {
		status int
		body   string
		failed bool
	}{{200, `{"state":"revoked"}`, false}, {401, `{"code":"HOST_KEY_INVALID"}`, false}, {500, `{}`, true}} {
		a.status, a.body = tc.status, tc.body
		if err := RevokeSelf(ctx, 5, "hk_a"); (err != nil) != tc.failed {
			t.Errorf("revoke %d: %v", tc.status, err)
		}
	}
	if (*calls)[0] != "GET /installations/5/status Bearer hk_a" || !slices.Contains(*calls, "DELETE /installations/5/hosts/self Bearer hk_a") {
		t.Errorf("calls %q", *calls)
	}
}

// A used-up Cloudflare daily limit says when it recovers; other failures stay
// worker_error.
func TestQuota(t *testing.T) {
	ctx := context.Background()
	a := &answer{}
	serveAll(t, a)
	for _, tc := range []struct {
		name string
		answer
		code, says string
	}{
		{"reset time", answer{status: 503, body: `{"code":"CLOUDFLARE_QUOTA_EXCEEDED","reset_at":"2026-12-12T00:00:00.000Z"}`}, op.CodeWorkerQuotaExceeded, "2026-12-12T00:00:00Z"},
		{"retry after", answer{status: 503, body: `{"code":"CLOUDFLARE_QUOTA_EXCEEDED"}`, header: map[string]string{"Retry-After": "3600"}}, op.CodeWorkerQuotaExceeded, "2026-12-11T16:30:00Z"},
		{"neither", answer{status: 503, body: `{"code":"CLOUDFLARE_QUOTA_EXCEEDED"}`}, op.CodeWorkerQuotaExceeded, "00:00 UTC"},
		{"request limit", answer{status: 429, body: `<!DOCTYPE html><title>Error 1027</title>`}, op.CodeWorkerQuotaExceeded, "2026-12-12T00:00:00Z"},
		{"another 503", answer{status: 503, body: `{"code":"GITHUB_UNAVAILABLE"}`}, op.CodeWorkerError, "GITHUB_UNAVAILABLE"},
		{"another page", answer{status: 500, body: `<html>oops</html>`}, op.CodeWorkerError, "HTTP_500"},
	} {
		*a = tc.answer
		_, err := HostStatus(ctx, 5, "hk_a")
		if op.Code(err) != tc.code || !strings.Contains(err.Error(), tc.says) || FailureOf(err) == nil {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	*a = answer{status: 401, body: `{"code":"HOST_CODE_INVALID","message":"bad code1"}`}
	if _, err := RegisterHostWithCode(ctx, 5, "box", "code1"); err == nil || strings.Contains(err.Error(), "code1") {
		t.Errorf("code echoed: %v", err)
	}
}

func TestHostStatus(t *testing.T) {
	ctx := context.Background()
	a := &answer{status: 200, body: `{"queued":-1,"running":1,"verification":{"total":2,"busy":-1},
		"hosts":[{"name":"box","login":"octo","online":true,"slots":{"claude":2,"B D":1},"busy":1,"verification":-2,"shared":{"total":4,"busy":1}},{"name":"a/b"}],"shared":{"total":4,"busy":1},
		"records":[{"repo":"o/r","issue":1,"stage":"shape","host":"box","startedAt":1765000000000,"endedAt":1765000060000,"result":"success"},{"repo":"o/r"}],
		"jobs":[{"repo":"o/r","issue":1,"stage":"shape","state":"queued","waiting":"NO_HOST"},
			{"repo":"o/r","sha":"0123456789abcdef0123456789abcdef01234567","stage":"shape","state":"running","host":"box","online":true},
			{"repo":"o/r","issue":2,"stage":"shape","state":"queued"},{"repo":"o/r","issue":2,"stage":"shape","state":"running"},{"repo":"o/r","issue":2,"stage":"shape","state":"held"}],
		"diagnostics":[{"repo":"o/r","code":"C","message":"m"},{"repo":"o/r","code":"C","message":" "}]}`}
	serveAll(t, a)
	st, err := HostStatus(ctx, 5, "hk_a")
	if err != nil {
		t.Fatal(err)
	}
	if st.Queued != 0 || st.Running != 1 || st.Shared == nil || st.Shared.Total != 4 || st.Hosts[0].Shared == nil || st.Hosts[0].Shared.Busy != 1 || st.Verification.Total != 2 || st.Verification.Busy != 0 || len(st.Hosts) != 1 || len(st.Hosts[0].Slots) != 1 ||
		*st.Hosts[0].Verification != 0 || st.Invalid != 2 || len(st.Records) != 1 || st.Records[0].StartedAt != "2025-12-06T05:46:40Z" ||
		len(st.Jobs) != 2 || len(st.Diagnostics) != 1 || st.InvalidItems != 4 {
		t.Errorf("status %+v", st)
	}
	a.body = `{"jobs":{}}`
	if st, err = HostStatus(ctx, 5, "hk_a"); err != nil || st.Jobs != nil || st.Diagnostics != nil || st.InvalidItems != 1 || st.Verification != nil {
		t.Errorf("not a list %+v %v", st, err)
	}
	if _, err := HostStatus(ctx, 5, ""); op.Code(err) != op.CodeWorkerMissing {
		t.Errorf("no key: %v", err)
	}
}

// A verify job and its record are about a repository only, with no Issue or
// commit; no other stage may be, and no job may name both.
func TestHostStatusVerify(t *testing.T) {
	a := &answer{status: 200, body: `{"records":[{"repo":"o/r","stage":"verify","host":"box","startedAt":1765000000000,"endedAt":1765000060000,"result":"success"}],
		"jobs":[{"repo":"o/r","stage":"verify","state":"queued","waiting":"EARLIER_JOB"},
			{"repo":"o/r","stage":"verify","state":"running","host":"box","online":true},
			{"repo":"o/r","stage":"shape","state":"queued","waiting":"NO_HOST"},
			{"repo":"o/r","issue":1,"sha":"0123456789abcdef0123456789abcdef01234567","stage":"verify","state":"queued","waiting":"NO_HOST"}]}`}
	serveAll(t, a)
	st, err := HostStatus(context.Background(), 5, "hk_a")
	if err != nil {
		t.Fatal(err)
	}
	if st.Invalid != 0 || len(st.Records) != 1 || st.Records[0].Stage != "verify" || st.InvalidItems != 2 || len(st.Jobs) != 2 {
		t.Fatalf("status %+v", st)
	}
	for _, j := range st.Jobs {
		if j.Stage != "verify" || j.Repo != "o/r" || j.Issue != 0 || j.SHA != "" {
			t.Errorf("job %+v", j)
		}
	}
}

// A stage gh does not know is kept by its name in records and jobs; a
// malformed one is left out and counted.
func TestHostStatusStages(t *testing.T) {
	a := &answer{status: 200, body: `{"records":[
			{"repo":"o/r","issue":1,"stage":"later-stage","host":"box","startedAt":1765000000000,"endedAt":1765000060000,"result":"success"},
			{"repo":"o/r","issue":1,"stage":"na p","host":"box","startedAt":1765000000000,"endedAt":1765000060000,"result":"success"}],
		"jobs":[{"repo":"o/r","issue":1,"stage":"later-stage","state":"queued","waiting":"NO_HOST"},
			{"repo":"o/r","issue":1,"stage":"../x","state":"queued","waiting":"NO_HOST"},
			{"repo":"o/r","stage":"later-stage","state":"queued","waiting":"NO_HOST"}]}`}
	serveAll(t, a)
	st, err := HostStatus(context.Background(), 5, "hk_a")
	if err != nil {
		t.Fatal(err)
	}
	if st.Invalid != 1 || len(st.Records) != 1 || st.Records[0].Stage != "later-stage" ||
		st.InvalidItems != 2 || len(st.Jobs) != 1 || st.Jobs[0].Stage != "later-stage" {
		t.Errorf("status %+v", st)
	}
}

func TestUserStatus(t *testing.T) {
	ctx := context.Background()
	a := &answer{status: 200, body: `{"queued":2,"running":1,"hosts":[{"name":"box","online":true,"slots":{"claude":1},"busy":0}]}`}
	calls := serveAll(t, a)
	st, err := UserStatus(ctx, 5, "ghu_a")
	if err != nil || st.Queued != 2 || st.Running != 1 || len(st.Hosts) != 1 {
		t.Fatalf("status %+v %v", st, err)
	}
	if len(*calls) != 1 || !strings.HasPrefix((*calls)[0], "GET /installations/5/status Bearer ghu_a") {
		t.Errorf("calls %q", *calls)
	}
	if _, err := UserStatus(ctx, 5, ""); op.Code(err) != op.CodeWorkerMissing {
		t.Errorf("no token: %v", err)
	}
	*a = answer{status: 401, body: `{"code":"USER_TOKEN_INVALID","message":"bad ghu_a"}`}
	if _, err := UserStatus(ctx, 5, "ghu_a"); err == nil || strings.Contains(err.Error(), "ghu_a") {
		t.Errorf("token echoed or no error: %v", err)
	}
}
