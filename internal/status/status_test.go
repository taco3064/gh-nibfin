package status

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/repair"
	ws "github.com/taco3064/gh-nibfin/internal/setup"
)

const imgA = "ghcr.io/taco3064/nibfin@sha256:aaaaaaaaaaaa0000000000000000000000000000000000000000000000000000"

// fakeGH answers GET requests from a map of path (with query) to a JSON
// value; an error value is returned as the error. Any other method fails.
type fakeGH struct {
	t      *testing.T
	routes map[string]any
	mu     sync.Mutex
	gets   []string
	// flight counts the requests in flight on both fake clients.
	flight *inFlight
}

// inFlight fails the test when status has two of its own GitHub requests
// in flight at once: they stay serial.
type inFlight struct {
	t *testing.T
	n atomic.Int32
}

func (f *inFlight) enter() func() {
	if f == nil {
		return func() {}
	}
	if f.n.Add(1) > 1 {
		f.t.Error("status has two GitHub requests in flight")
	}
	return func() { f.n.Add(-1) }
}

func (f *fakeGH) DoWithContext(_ context.Context, method, p string, body io.Reader, out any) error {
	defer f.flight.enter()()
	if method != http.MethodGet || body != nil {
		f.t.Errorf("status sent %s %s", method, p)
		return fmt.Errorf("write")
	}
	f.mu.Lock()
	f.gets = append(f.gets, p)
	f.mu.Unlock()
	v, ok := f.routes[p]
	if !ok {
		return &api.HTTPError{StatusCode: http.StatusNotFound, Message: "Not Found"}
	}
	if err, ok := v.(error); ok {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		f.t.Fatal(err)
	}
	return json.Unmarshal(b, out)
}

type fixture struct {
	gh    *fakeGH
	graph *fakeGraph
	hosts []string
	// route is what routing reads: a set-up account on a host without its
	// nibfin-host and without Worker records, unless a test replaces it.
	route *routeFixture
}

func setup(t *testing.T, routes map[string]any) *fixture {
	t.Helper()
	flight := &inFlight{t: t}
	fx := &fixture{gh: &fakeGH{t: t, routes: routes, flight: flight}, graph: newFakeGraph(t)}
	fx.graph.flight = flight
	oldImage, oldREST, oldDefault, oldGraph := latestImage, newREST, defaultHost, newGraphQL
	t.Cleanup(func() {
		latestImage, newREST, defaultHost, newGraphQL = oldImage, oldREST, oldDefault, oldGraph
	})
	newGraphQL = func(host string) (graphQL, error) {
		fx.graph.hosts = append(fx.graph.hosts, host)
		return fx.graph, nil
	}
	fx.route = useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42},
		probe: &fakeProbe{state: op.HostAbsent, report: op.HostReport{Host: op.HostInfo{Describe: "fake", Running: true}}}})
	latestImage = func(context.Context) (string, error) { return imgA, nil }
	newREST = func(host string) (ws.RESTClient, error) { fx.hosts = append(fx.hosts, host); return fx.gh, nil }
	defaultHost = func() (string, string) { return "github.com", "default" }
	return fx
}

// noEarlierReads fails the test when status read a repository's workflow
// files or Actions.
func noEarlierReads(t *testing.T, fx *fixture) {
	t.Helper()
	for _, g := range fx.gh.gets {
		if strings.Contains(g, "/actions/") || strings.Contains(g, "/contents/") || strings.Contains(g, "/commits") {
			t.Errorf("status read %s", g)
		}
	}
}

func run(t *testing.T, repo string) op.Result {
	t.Helper()
	p, res, err := op.ReadBack(context.Background(), New(op.RepoParams{Repo: repo}))
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if !p.ReadOnly || p.Operation != "status" || len(p.Steps) != 0 {
		t.Errorf("plan = %+v", p)
	}
	return res
}

func q(path string, kv ...string) string {
	v := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return path + "?" + v.Encode()
}

func searchPath(page int) string {
	return q("search/issues", "q", "is:issue is:open label:scope,request assignee:@me", "per_page", "100", "page", fmt.Sprint(page))
}

func item(repo string, n int, labels ...string) map[string]any {
	ls := []map[string]string{}
	for _, l := range labels {
		ls = append(ls, map[string]string{"name": l})
	}
	return map[string]any{
		"number": n, "title": fmt.Sprintf("Issue %d", n),
		"html_url":       fmt.Sprintf("https://github.com/%s/issues/%d", repo, n),
		"repository_url": "https://api.github.com/repos/" + repo,
		"labels":         ls,
		"created_at":     fmt.Sprintf("2026-11-%02dT00:00:00Z", 1+n%20),
	}
}

func TestPersonView(t *testing.T) {
	page1 := []any{}
	for i := 1; i <= 100; i++ {
		page1 = append(page1, item("b/two", i))
	}
	routes := map[string]any{
		searchPath(1): map[string]any{"total_count": 102, "items": page1},
		searchPath(2): map[string]any{"total_count": 102, "items": []any{item("a/one", 5, "scope", "Pause"), item("a/one", 3, "request")}},
	}
	fx := setup(t, routes)
	res := run(t, "")
	if res["user"] != "me" || res["githubHost"] != "github.com" || res["truncated"] != false || res["issuesError"] != nil {
		t.Errorf("result = %v", res)
	}
	if _, ok := res["host"].(op.HostReport); !ok {
		t.Errorf("host = %#v", res["host"])
	}
	if res["latestImage"] != (LatestImage{Ref: imgA}) {
		t.Errorf("latest = %v", res["latestImage"])
	}
	repos := res["repos"].([]RepoIssues)
	if len(repos) != 2 || repos[0].Repo != "a/one" || repos[1].Repo != "b/two" || len(repos[1].Issues) != 100 {
		t.Fatalf("repos = %+v", repos)
	}
	one := repos[0]
	if one.Issues[0].Number != 3 || one.Issues[1].Number != 5 || !one.Issues[1].Pause || one.Issues[0].Pause {
		t.Errorf("issues = %+v", one.Issues)
	}
	if !reflect.DeepEqual(one.Issues[1].Labels, []string{"scope", "Pause"}) {
		t.Errorf("labels = %v", one.Issues[1].Labels)
	}
	if !reflect.DeepEqual(fx.hosts, []string{"github.com"}) {
		t.Errorf("hosts = %v", fx.hosts)
	}
	for _, g := range fx.gh.gets {
		// The user is the one routing read.
		if g == searchPath(3) || g == "user" {
			t.Errorf("unneeded read %s", g)
		}
	}
	noEarlierReads(t, fx)
}

func TestPersonViewTruncatedAndErrors(t *testing.T) {
	routes := map[string]any{
		"user":        &api.HTTPError{StatusCode: 401, Message: "Bad credentials"},
		searchPath(1): map[string]any{"total_count": 5000, "items": []any{item("a/one", 1)}},
	}
	fx := setup(t, routes)
	// Routing could not read the gh user, so the view reads it itself.
	fx.route.callerErr = op.Errorf(op.CodeGitHubAPIFailed, "boom")
	latestImage = func(context.Context) (string, error) { return "", op.Errorf(op.CodeImageUnverified, "bad") }
	res := run(t, "")
	if res["truncated"] != true || res["user"] != nil {
		t.Errorf("result = %v", res)
	}
	if e := res["userError"].(*op.Error); e.Code != op.CodeGitHubAPIFailed || !strings.Contains(e.Error(), "HTTP 401: Bad credentials") {
		t.Errorf("userError = %v", e)
	}
	if l := res["latestImage"].(LatestImage); l.Error.Code != op.CodeImageUnverified {
		t.Errorf("latest = %+v", l)
	}

	// A failed search is the issues part's error; the command still succeeds.
	routes[searchPath(1)] = &api.HTTPError{StatusCode: 422, Message: "Validation Failed"}
	res = run(t, "")
	if e := res["issuesError"].(*op.Error); e.Code != op.CodeGitHubAPIFailed || len(res["repos"].([]RepoIssues)) != 0 {
		t.Errorf("result = %v", res)
	}
}

func TestSearchStopsAtLimit(t *testing.T) {
	routes := map[string]any{}
	for p := 1; p <= 11; p++ {
		items := []any{}
		for i := 0; i < 100; i++ {
			items = append(items, map[string]any{"number": p*1000 + i, "repository_url": "bad"})
		}
		routes[searchPath(p)] = map[string]any{"total_count": 1500, "items": items}
	}
	fx := setup(t, routes)
	res := run(t, "")
	if res["truncated"] != true {
		t.Errorf("truncated = %v", res["truncated"])
	}
	n := 0
	for _, g := range fx.gh.gets {
		if strings.HasPrefix(g, "search/") {
			n++
		}
	}
	if n != 10 {
		t.Errorf("%d search requests", n)
	}
}

func TestAuthAndRepoErrors(t *testing.T) {
	setup(t, nil)
	newREST = func(string) (ws.RESTClient, error) {
		return nil, fmt.Errorf("authentication token not found for host github.com")
	}
	_, _, err := op.ReadBack(context.Background(), New(op.RepoParams{}))
	if op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("err = %v", err)
	}
	defaultHost = func() (string, string) { return "", "" }
	if _, _, err := op.ReadBack(context.Background(), New(op.RepoParams{})); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("err = %v", err)
	}
	for _, r := range []string{"o/r", "a/b/c/d", "h//r"} {
		if _, _, err := op.ReadBack(context.Background(), New(op.RepoParams{Repo: r})); op.Code(err) != op.CodeInvalidRepo {
			t.Errorf("%s: err = %v", r, err)
		}
	}
}

// repoRoutes is a repository with two Issues and one PR.
func repoRoutes() map[string]any {
	issues := []any{item("o/r", 1, "scope"), item("o/r", 2)}
	pr := item("o/r", 3)
	pr["pull_request"] = map[string]any{"url": "x"}
	issues = append(issues, pr)
	return map[string]any{"repos/o/r/issues?state=open&per_page=100&page=1": issues}
}

func TestRepoView(t *testing.T) {
	fx := setup(t, repoRoutes())
	res := run(t, "ghe.example/o/r")
	if res["repo"] != "ghe.example/o/r" || res["issuesError"] != nil {
		t.Errorf("result = %v", res)
	}
	issues := res["issues"].([]Issue)
	if len(issues) != 2 || issues[0].Number != 1 || issues[1].Number != 2 {
		t.Errorf("issues = %+v", issues)
	}
	if !reflect.DeepEqual(fx.hosts, []string{"ghe.example"}) {
		t.Errorf("hosts = %v", fx.hosts)
	}
	for _, g := range fx.gh.gets {
		if g == "user" || strings.HasPrefix(g, "search/") {
			t.Errorf("unneeded read %s", g)
		}
	}
	noEarlierReads(t, fx)
}

func labeled(actor int64, label, at string) map[string]any {
	return map[string]any{"event": "labeled", "created_at": at, "actor": map[string]any{"id": actor, "login": "x"}, "label": map[string]any{"name": label}}
}

func comment(id, user int64, body, at string) map[string]any {
	return map[string]any{"id": id, "user": map[string]any{"id": user}, "body": body, "created_at": at,
		"html_url": fmt.Sprintf("https://github.com/o/r/issues/1#issuecomment-%d", id)}
}

const (
	events1   = "repos/o/r/issues/1/events?per_page=100&page=1"
	events2   = "repos/o/r/issues/1/events?per_page=100&page=2"
	comments1 = "repos/o/r/issues/1/comments?per_page=100&page=1"
	comments2 = "repos/o/r/issues/1/comments?per_page=100&page=2"
	marker    = "<!-- nibfin:pending -->\n"
)

func TestRepoOfURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.github.com/repos/o/r":     "o/r",
		"https://ghe.example/api/v3/repos/o/r": "o/r",
		"https://api.github.com/users/o":       "",
		"https://api.github.com/repos/o":       "",
		"::":                                   "",
	} {
		got, ok := repoOfURL(in)
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q, %v", in, got, ok)
		}
	}
}

// choiceBody is a choice comment as Core's formatChoice writes it, with the
// marker line upsertMarkedComment adds.
func choiceBody(status string, notApplied ...string) string {
	b := repair.ChoiceMarker + "\n<!-- nibfin:choice-state for=0123456789abcdef comment=7 status=" + status + " -->\n" +
		"`alice` decided in their own words in [this comment](https://github.com/o/r/issues/1#issuecomment-7) on the repair record.\n\n" +
		"- Reason of the stop: Two merges conflict.\n- Status: applied."
	for _, p := range notApplied {
		b += "\n- Not applied: " + p
	}
	return b + "\n\n### Decision\n\nDrop it.\n- Not applied: from the decision text"
}

func TestNeedsPerson(t *testing.T) {
	choiceRoutes := func(body string, author int64) map[string]any {
		return map[string]any{
			events1: []any{labeled(7, "pending", "2026-11-27T00:00:00Z"),
				map[string]any{"event": "unlabeled", "created_at": "2026-11-27T02:00:00Z", "label": map[string]any{"name": "pending"}}},
			comments1: []any{comment(9, author, body, "2026-11-27T03:00:00Z")},
		}
	}
	read := func(routes map[string]any, is Issue) (Issue, []string) {
		fx := setup(t, routes)
		fx.route.at = map[string]*fakeWorker{hostWorkerURL: {url: hostWorkerURL, exclusions: map[string]op.Exclusion{"o/r#1": exclusion(op.ExclusionNeedsPerson)}}}
		r := &reader{c: fx.gh, host: "github.com"}
		return r.withPending(context.Background(), "o/r", is), fx.gh.gets
	}

	// A non-pending Issue with Core's applied choice and Not applied parts;
	// the decision's own text adds nothing.
	is, _ := read(choiceRoutes(choiceBody("applied", "add the `pause` label", "close the Issue"), 7), Issue{Number: 1, comments: 3})
	want := &NeedsPerson{Comment: "https://github.com/o/r/issues/1#issuecomment-9", Items: []string{"add the `pause` label", "close the Issue"}}
	if !reflect.DeepEqual(is.NeedsPerson, want) || is.Repair != nil || is.PendingCommentError != nil {
		t.Errorf("issue = %+v", is)
	}
	if is, _ := read(choiceRoutes(choiceBody("applying", "rerun CI"), 7), Issue{Number: 1, comments: 3}); is.NeedsPerson == nil {
		t.Errorf("applying = %+v", is)
	}

	// Nothing left, another status, someone else's look-alike comment.
	for name, routes := range map[string]map[string]any{
		"no parts":     choiceRoutes(choiceBody("applied"), 7),
		"chosen":       choiceRoutes(choiceBody("chosen", "close the Issue"), 7),
		"dropped":      choiceRoutes(choiceBody("dropped", "close the Issue"), 7),
		"another user": choiceRoutes(choiceBody("applied", "close the Issue"), 8),
	} {
		if is, _ := read(routes, Issue{Number: 1, comments: 3}); is.NeedsPerson != nil {
			t.Errorf("%s = %+v", name, is.NeedsPerson)
		}
	}

	// A pending Issue reports them along with its repair state.
	is, _ = read(choiceRoutes(choiceBody("applied", "close the Issue"), 7), Issue{Number: 1, Pending: true, comments: 3})
	if is.NeedsPerson == nil || is.Repair == nil {
		t.Errorf("pending = %+v", is)
	}

	// An Issue without comments reads nothing more.
	if is, gets := read(choiceRoutes(choiceBody("applied", "x"), 7), Issue{Number: 1}); is.NeedsPerson != nil || len(gets) != 0 {
		t.Errorf("no comments: %+v, reads %v", is, gets)
	}

	// A failed read of a non-pending Issue shows nothing.
	is, _ = read(map[string]any{events1: &api.HTTPError{StatusCode: 502}}, Issue{Number: 1, comments: 3})
	if is.NeedsPerson != nil || is.PendingCommentError != nil || is.Repair != nil {
		t.Errorf("failed read = %+v", is)
	}
}

func TestNeedsPersonInRepoView(t *testing.T) {
	routes := repoRoutes()
	it := item("o/r", 1, "scope")
	it["comments"] = 4
	routes["repos/o/r/issues?state=open&per_page=100&page=1"] = []any{it, item("o/r", 2, "scope")}
	routes[events1] = []any{labeled(7, "pending", "2026-11-27T00:00:00Z")}
	routes[comments1] = []any{comment(5, 7, choiceBody("applied", "close the Issue"), "2026-11-27T00:00:01Z")}
	fx := setup(t, routes)
	is := run(t, "github.com/o/r")["issues"].([]Issue)
	if len(is) != 2 || is[0].NeedsPerson == nil || is[0].NeedsPerson.Items[0] != "close the Issue" || is[1].NeedsPerson != nil {
		t.Errorf("issues = %+v", is)
	}
	for _, g := range fx.gh.gets {
		if strings.Contains(g, "issues/2/") {
			t.Errorf("read %s of an Issue without comments", g)
		}
	}
}
