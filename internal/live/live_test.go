package live

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/status"
)

var t0 = time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

// fakeGH is GitHub for the probes: each path has a body whose hash is its
// ETag; a matching If-None-Match is a 304.
type fakeGH struct {
	mu      sync.Mutex
	bodies  map[string]any
	errs    map[string]error
	polls   map[string]int
	reqs    []string
	headers []string // path + " " + If-None-Match
}

func (g *fakeGH) get(_ context.Context, path, etag string) (answer, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reqs = append(g.reqs, path)
	g.headers = append(g.headers, path+" "+etag)
	if err := g.errs[path]; err != nil {
		return answer{}, err
	}
	v, ok := g.bodies[path]
	if !ok {
		return answer{}, &api.HTTPError{StatusCode: http.StatusNotFound, Message: "Not Found"}
	}
	b, _ := json.Marshal(v)
	tag := fmt.Sprintf(`"%x"`, sha256.Sum256(b))
	a := answer{status: 200, etag: tag, poll: time.Duration(g.polls[path]) * time.Second, body: b}
	if etag == tag {
		a.status, a.body = 304, nil
	}
	return a, nil
}

func (g *fakeGH) set(path string, v any) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.bodies[path] = v
}

func (g *fakeGH) count(path string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, r := range g.reqs {
		if r == path {
			n++
		}
	}
	return n
}

type statusOp struct{ fx *fixture }

func (s statusOp) Plan(context.Context) (op.Plan, error) {
	return op.Plan{Operation: "status", Steps: []op.Step{}, ReadOnly: true}, nil
}
func (s statusOp) Apply(context.Context, op.Plan) error { return nil }
func (s statusOp) ReadBack(ctx context.Context, _ op.Plan) (op.Result, error) {
	s.fx.mu.Lock()
	defer s.fx.mu.Unlock()
	s.fx.reads++
	if sink := status.PartialFrom(ctx); sink != nil {
		s.fx.sinks++
		if s.fx.partials {
			sink(op.Result{"user": json.RawMessage(`"me"`)}, []string{"repos", "host"})
			sink(op.Result{"user": json.RawMessage(`"me"`), "repos": json.RawMessage(`[]`)}, []string{"host"})
		}
	}
	if s.fx.readErr != nil {
		return nil, s.fx.readErr
	}
	return s.fx.result(), nil
}

type fixture struct {
	t  *testing.T
	gh *fakeGH

	mu    sync.Mutex
	now   time.Time
	reads int
	// sinks counts the reads given a partial sink; partials makes them
	// send two.
	sinks    int
	partials bool
	readErr  error
	repos    []status.RepoIssues
	issues   [][]string // ReadIssue keys, one slice per batch call order
	calls    []string
	unlisted map[string]bool
	block    chan struct{}
	// nr and nh are the routing and nibfin-host the read reports; feed is
	// the nibfin-host feed FollowHost sends, and feedErr how it ends.
	// followEnded is set once a feed was ended by Watch.
	nr          *status.NibfinReport
	nh          *op.NibfinHostReport
	feed        chan op.NibfinHostReport
	feedErr     error
	follows     int
	followEnded bool
	nibfinReads int

	ticks  chan time.Time
	events chan Event
	cancel context.CancelFunc
	done   chan error
}

func (fx *fixture) clock() time.Time {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	return fx.now
}

func (fx *fixture) advance(d time.Duration) {
	fx.mu.Lock()
	fx.now = fx.now.Add(d)
	fx.mu.Unlock()
}

func (fx *fixture) result() op.Result {
	res := op.Result{
		"githubHost": "github.com",
		"user":       "me",
		"host":       op.HostReport{NibfinHost: fx.nh},
		"repos":      fx.repos,
	}
	if fx.nr != nil {
		res["nibfin"] = *fx.nr
	}
	return res
}

func issues(ns ...int) []status.Issue {
	var out []status.Issue
	for _, n := range ns {
		out = append(out, status.Issue{Number: n, Labels: []string{}, BlockedBy: []status.Blocker{}, Runs: []status.Run{}})
	}
	return out
}

var (
	assignedPath = (&probe{label: "scope"}).path(1)
	requestPath  = (&probe{label: "request"}).path(1)
	assigned2    = (&probe{label: "scope"}).path(2)
)

func items(n int) []any {
	l := []any{}
	for i := range n {
		l = append(l, map[string]any{"number": i + 1})
	}
	return l
}

func newFixture(t *testing.T) *fixture {
	fx := &fixture{t: t, now: t0, repos: []status.RepoIssues{{Repo: "a/one", Issues: issues(3, 5)}},
		unlisted: map[string]bool{}, ticks: make(chan time.Time), events: make(chan Event, 100)}
	saved := &old{}
	saved.save()
	t.Cleanup(func() { saved.restore() })
	fx.gh = &fakeGH{bodies: map[string]any{
		assignedPath: items(2),
		requestPath:  items(1),
	}, errs: map[string]error{}, polls: map[string]int{}}
	newGetter = func(host string) (getter, error) {
		if host != "github.com" {
			t.Errorf("getter for %q", host)
		}
		return fx.gh, nil
	}
	now = fx.clock
	defaultHost = func() (string, string) { return "github.com", "default" }
	newTicker = func(time.Duration) (<-chan time.Time, func()) { return fx.ticks, func() {} }
	return fx
}

type old struct {
	g       func(string) (getter, error)
	n       func() time.Time
	h       func() (string, string)
	tk      func(time.Duration) (<-chan time.Time, func())
	restore func()
}

func (o *old) save() {
	o.g, o.n, o.h, o.tk = newGetter, now, defaultHost, newTicker
	o.restore = func() { newGetter, now, defaultHost, newTicker = o.g, o.n, o.h, o.tk }
}

// readIssue is the fake Issue re-read; it records each call as the Issue's
// key.
func (fx *fixture) readIssue(ctx context.Context, host, user, repo string, n int) (status.Issue, bool, *op.Error) {
	fx.mu.Lock()
	k := key(repo, n)
	fx.calls = append(fx.calls, k)
	block, unlisted := fx.block, fx.unlisted[k]
	fx.mu.Unlock()
	if host != "github.com" || user != "me" {
		fx.t.Errorf("ReadIssue(%s, %s)", host, user)
	}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
		}
	}
	is := issues(n)[0]
	is.Title = "re-read"
	return is, !unlisted, nil
}

func (fx *fixture) deps() Deps {
	return Deps{
		Status: func(p op.RepoParams) op.Operation {
			if p.Repo != "" {
				fx.t.Errorf("status of %q", p.Repo)
			}
			return statusOp{fx}
		},
		ReadIssue: fx.readIssue,
		FollowHost: func(ctx context.Context, send func(op.NibfinHostReport)) error {
			fx.mu.Lock()
			fx.follows++
			feed := fx.feed
			fx.mu.Unlock()
			for {
				select {
				case r, ok := <-feed:
					if !ok {
						return fx.feedErr
					}
					send(r)
				case <-ctx.Done():
					fx.mu.Lock()
					fx.followEnded = true
					fx.mu.Unlock()
					return nil
				}
			}
		},
		ReadNibfin: func(context.Context) status.NibfinReport {
			fx.mu.Lock()
			defer fx.mu.Unlock()
			fx.nibfinReads++
			n := *fx.nr
			w := n.Workers[0]
			w.Records = append([]status.WorkerRecord{{Repo: "a/one", Issue: 3, Stage: "deliver", Host: "box", StartedAt: "2026-11-25T10:01:00Z", EndedAt: "2026-11-25T10:09:00Z", Result: "success"}}, w.Records...)
			n.Workers = []status.WorkerReport{w}
			return n
		},
	}
}

func (fx *fixture) start() {
	ctx, cancel := context.WithCancel(context.Background())
	fx.cancel, fx.done = cancel, make(chan error, 1)
	go func() { fx.done <- Watch(ctx, fx.deps(), func(e Event) { fx.events <- e }) }()
	fx.t.Cleanup(func() { fx.stop() })
}

func (fx *fixture) stop() error {
	if fx.cancel == nil {
		return nil
	}
	fx.cancel()
	fx.cancel = nil
	select {
	case err := <-fx.done:
		return err
	case <-time.After(5 * time.Second):
		fx.t.Fatal("Watch did not return")
		return nil
	}
}

// next returns the next event.
func (fx *fixture) next() Event {
	fx.t.Helper()
	select {
	case e := <-fx.events:
		return e
	case <-time.After(5 * time.Second):
		fx.t.Fatal("no event")
		return Event{}
	}
}

// tick sends one tick and waits until the poll loop took it and the one
// before it (the loop takes the next only after handling the last).
func (fx *fixture) tick() {
	fx.advance(interval)
	fx.ticks <- fx.clock()
}

// drain returns the events available after the poll loop handled every
// tick sent, without waiting for more.
func (fx *fixture) drain() []Event {
	time.Sleep(20 * time.Millisecond)
	var out []Event
	for {
		select {
		case e := <-fx.events:
			out = append(out, e)
		default:
			return out
		}
	}
}

func names(es []Event) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Event)
	}
	return out
}

func (fx *fixture) started() {
	fx.t.Helper()
	fx.start()
	if e := fx.next(); e.Event != "snapshot" || e.At != stamp(t0) || e.Result["user"] != "me" {
		fx.t.Fatalf("first event = %+v", e)
	}
}

func (fx *fixture) readCount() int {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	return fx.reads
}

func TestStartAndQuietTicks(t *testing.T) {
	fx := newFixture(t)
	fx.started()
	gh := fx.gh
	gh.mu.Lock()
	// The assigned Issues' baselines (scope, then request) are taken before
	// the read, and nothing else is probed.
	if gh.reqs[0] != assignedPath {
		t.Errorf("first request %s", gh.reqs[0])
	}
	got := append([]string{}, gh.reqs...)
	gh.mu.Unlock()
	if !reflect.DeepEqual(got, []string{assignedPath, requestPath}) {
		t.Errorf("baselines = %v", got)
	}

	for i := 1; i <= 3; i++ {
		fx.tick()
		if e := fx.next(); e.Event != "checked" || e.At != stamp(t0.Add(time.Duration(i)*interval)) {
			t.Fatalf("tick %d: %+v", i, e)
		}
	}
	if n := fx.readCount(); n != 1 {
		t.Errorf("status reads = %d", n)
	}
	if len(fx.calls) != 0 {
		t.Errorf("ReadIssue calls %v", fx.calls)
	}
	// Every tick sent the last ETag of each probe.
	gh.mu.Lock()
	for _, h := range gh.headers[2:] {
		if strings.HasSuffix(h, " ") {
			t.Errorf("unconditional %q", h)
		}
	}
	if len(gh.reqs) != 2*4 {
		t.Errorf("requests = %d", len(gh.reqs))
	}
	gh.mu.Unlock()
}

func TestFullReadTriggers(t *testing.T) {
	for name, change := range map[string]func(*fixture){
		"assigned": func(fx *fixture) { fx.gh.set(assignedPath, items(3)) },
		"request":  func(fx *fixture) { fx.gh.set(requestPath, items(2)) },
		"pages": func(fx *fixture) {
			fx.gh.set(assignedPath, items(100))
			fx.gh.set(assigned2, items(1))
		},
	} {
		t.Run(name, func(t *testing.T) {
			fx := newFixture(t)
			fx.started()
			change(fx)
			fx.repos = []status.RepoIssues{{Repo: "a/one", Issues: issues(3)}, {Repo: "b/two", Issues: issues(1)}}
			fx.tick()
			if e := fx.next(); e.Event != "snapshot" || e.At != stamp(t0.Add(interval)) {
				t.Fatalf("event = %+v", e)
			}
			if n := fx.readCount(); n != 2 {
				t.Errorf("status reads = %d", n)
			}
			if name == "pages" && fx.gh.count(assigned2) != 1 {
				t.Errorf("page 2 read %d times", fx.gh.count(assigned2))
			}
			// A quiet tick checks every probe.
			fx.tick()
			if e := fx.next(); e.Event != "checked" {
				t.Fatalf("event = %+v", e)
			}
			if n := fx.readCount(); n != 2 {
				t.Errorf("status reads = %d", n)
			}
		})
	}
}

func TestPollIntervalAndNotFound(t *testing.T) {
	fx := newFixture(t)
	fx.gh.polls[assignedPath] = 120
	delete(fx.gh.bodies, requestPath) // a 404 stops its probe
	fx.started()
	for i := 1; i <= 4; i++ {
		fx.tick()
		fx.drain()
		if got, want := fx.gh.count(assignedPath), map[bool]int{true: 2, false: 1}[i == 4]; got != want {
			t.Errorf("tick %d: assigned checked %d times, want %d", i, got, want)
		}
	}
	// Its baseline before the first read, and once more after the snapshot,
	// which starts stopped probes again; no tick checks it.
	if n := fx.gh.count(requestPath); n != 2 {
		t.Errorf("a stopped probe was checked %d times", n)
	}
}

func TestProbeError(t *testing.T) {
	fx := newFixture(t)
	fx.started()
	fx.gh.mu.Lock()
	fx.gh.errs[requestPath] = &api.HTTPError{StatusCode: http.StatusForbidden, Message: "rate limited", Headers: http.Header{"Retry-After": {"90"}}}
	fx.gh.mu.Unlock()
	fx.tick()
	e := fx.next()
	if e.Event != "error" || e.Source != "github" || e.Error == nil || e.Error.Code != op.CodeGitHubAPIFailed || !strings.Contains(e.Error.Error(), "HTTP 403: rate limited") {
		t.Fatalf("event = %+v", e)
	}
	fx.gh.mu.Lock()
	delete(fx.gh.errs, requestPath)
	fx.gh.mu.Unlock()
	// Retry-After 90 s: three ticks after the failure; until then the oldest
	// check does not move, so nothing is sent.
	fx.tick()
	fx.tick()
	if n := fx.gh.count(requestPath); n != 2 {
		t.Errorf("request checked %d times during Retry-After", n)
	}
	fx.tick()
	if e := fx.next(); e.Event != "checked" || e.At != stamp(t0.Add(4*interval)) {
		t.Fatalf("event = %+v", e)
	}
	if n := fx.gh.count(requestPath); n != 3 {
		t.Errorf("request checked %d times", n)
	}
	if got := names(fx.drain()); len(got) != 0 {
		t.Errorf("extra events %v", got)
	}
}

// Job changes that arrive during a re-read run together in the next batch,
// and an Issue no longer listed turns its batch into a full read.
func TestCoalesceAndUnlisted(t *testing.T) {
	fx := workerFixture(t, op.HostPresent)
	fx.start()
	fx.until("snapshot")
	job := func(id string, n int) op.HostJobReport {
		return op.HostJobReport{ID: id, Repo: "A/One", Issue: n, Stage: "deliver", State: "running", StartedAt: "2026-11-25T10:01:00Z"}
	}
	push := func(jobs ...op.HostJobReport) {
		fx.feed <- hostWith(jobs...)
		fx.until("nibfinHost")
	}
	release := make(chan struct{})
	fx.mu.Lock()
	fx.block = release
	fx.mu.Unlock()
	push()
	push(job("a", 3))
	waitCalls(t, fx, 1)
	push(job("a", 3), job("b", 5))
	push(job("b", 5))
	push(job("b", 5), job("c", 5))
	time.Sleep(20 * time.Millisecond)
	fx.mu.Lock()
	fx.block = nil
	fx.mu.Unlock()
	close(release)
	for range 3 {
		fx.until("issue")
	}
	fx.mu.Lock()
	if !reflect.DeepEqual(fx.calls, []string{"a/one#3", "a/one#3", "a/one#5"}) {
		t.Errorf("calls %v", fx.calls)
	}
	fx.unlisted["a/one#5"] = true
	fx.repos = []status.RepoIssues{{Repo: "a/one", Issues: issues(3)}}
	fx.mu.Unlock()
	push(job("b", 5))
	fx.until("snapshot")
	// #5 is not listed any more: its jobs cause no Issue read. The first
	// report after a snapshot is the new baseline.
	push()
	push(job("d", 5))
	push()
	fx.until("nibfin")
	fx.tick()
	fx.until("checked")
	fx.mu.Lock()
	defer fx.mu.Unlock()
	if len(fx.calls) != 4 {
		t.Errorf("calls %v", fx.calls)
	}
}

func waitCalls(t *testing.T, fx *fixture, n int) {
	t.Helper()
	for range 500 {
		fx.mu.Lock()
		got := len(fx.calls)
		fx.mu.Unlock()
		if got >= n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("ReadIssue called fewer than %d times", n)
}

func TestCancelEndsWatch(t *testing.T) {
	fx := workerFixture(t, op.HostPresent)
	fx.start()
	fx.until("snapshot")
	waitFollow(t, fx)
	if err := fx.stop(); err != nil {
		t.Errorf("Watch = %v", err)
	}
	fx.mu.Lock()
	defer fx.mu.Unlock()
	if !fx.followEnded {
		t.Error("nibfin-host's feed is still followed")
	}
}

func waitFollow(t *testing.T, fx *fixture) {
	t.Helper()
	for range 500 {
		fx.mu.Lock()
		n := fx.follows
		fx.mu.Unlock()
		if n > 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("nibfin-host's feed is not followed")
}

func TestFirstReadFails(t *testing.T) {
	fx := newFixture(t)
	fx.readErr = op.Errorf(op.CodeAuthUnavailable, "no login")
	fx.start()
	select {
	case err := <-fx.done:
		fx.cancel = nil
		if op.Code(err) != op.CodeAuthUnavailable {
			t.Errorf("Watch = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Watch did not return")
	}
}

func TestLaterReadFails(t *testing.T) {
	fx := newFixture(t)
	fx.started()
	fx.mu.Lock()
	fx.readErr = op.Errorf(op.CodeGitHubAPIFailed, "down")
	fx.mu.Unlock()
	fx.gh.set(assignedPath, items(5))
	fx.tick()
	if e := fx.next(); e.Event != "error" || e.Source != "status" || e.Error.Code != op.CodeGitHubAPIFailed {
		t.Fatalf("event = %+v", e)
	}
}

// TestConditionalClient sends a probe through go-gh's client: the request
// carries the login's Authorization and If-None-Match, and a 304 is an
// answer with its headers.
func TestConditionalClient(t *testing.T) {
	var got []http.Header
	rt := roundTrip(func(r *http.Request) (*http.Response, error) {
		got = append(got, r.Header.Clone())
		h := http.Header{"Etag": {`"b"`}, "Date": {t0.Format(http.TimeFormat)}, "X-Poll-Interval": {"60"}}
		code, body := http.StatusOK, "[]"
		if r.Header.Get("If-None-Match") == `"b"` {
			code, body = http.StatusNotModified, ""
		} else {
			h.Set("Content-Type", "application/json")
		}
		return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	g, err := restGetterFor(api.ClientOptions{Host: "github.com", AuthToken: "fake-token"}, rt)
	if err != nil {
		t.Fatal(err)
	}
	a, err := g.get(context.Background(), assignedPath, "")
	if err != nil || a.status != 200 || a.etag != `"b"` || string(a.body) != "[]" || a.poll != time.Minute {
		t.Fatalf("200 = %+v, %v", a, err)
	}
	a, err = g.get(context.Background(), assignedPath, `"b"`)
	if err != nil || a.status != 304 || a.etag != `"b"` || a.body != nil {
		t.Fatalf("304 = %+v, %v", a, err)
	}
	if got[0].Get("If-None-Match") != "" || got[1].Get("If-None-Match") != `"b"` {
		t.Errorf("If-None-Match = %q, %q", got[0].Get("If-None-Match"), got[1].Get("If-None-Match"))
	}
	for _, h := range got {
		if h.Get("Authorization") != "token fake-token" {
			t.Errorf("Authorization = %q", h.Get("Authorization"))
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRetryAfter(t *testing.T) {
	h := func(v string) error { return &api.HTTPError{StatusCode: 429, Headers: http.Header{"Retry-After": {v}}} }
	if d := retryAfter(h("90"), t0); d != 90*time.Second {
		t.Errorf("seconds = %v", d)
	}
	if d := retryAfter(h(t0.Add(time.Minute).Format(http.TimeFormat)), t0); d != time.Minute {
		t.Errorf("date = %v", d)
	}
	if d := retryAfter(errors.New("x"), t0); d != 0 {
		t.Errorf("other = %v", d)
	}
	if ticksFor(90*time.Second) != 3 || ticksFor(0) != 1 || ticksFor(120*time.Second) != 4 {
		t.Error("ticksFor")
	}
}

func TestPartialBeforeFirstSnapshot(t *testing.T) {
	fx := newFixture(t)
	fx.partials = true
	fx.start()
	for i, loading := range [][]string{{"repos", "host"}, {"host"}} {
		e := fx.next()
		if e.Event != "partial" || e.At != stamp(t0) || !reflect.DeepEqual(e.Loading, loading) || e.Result["user"] == nil {
			t.Fatalf("event %d = %+v", i, e)
		}
	}
	if e := fx.next(); e.Event != "snapshot" || e.Loading != nil {
		t.Fatalf("event = %+v", e)
	}
	b, err := json.Marshal(Event{Event: "partial", At: stamp(t0), Result: op.Result{"user": json.RawMessage(`"me"`)}, Loading: []string{"host"}})
	if err != nil || string(b) != `{"event":"partial","at":"2026-11-25T10:00:00Z","result":{"user":"me"},"loading":["host"]}` {
		t.Errorf("json = %s, %v", b, err)
	}

	// A later full read sends only its snapshot.
	fx.gh.set(assignedPath, items(3))
	fx.tick()
	if e := fx.next(); e.Event != "snapshot" {
		t.Fatalf("event = %+v", e)
	}
	fx.mu.Lock()
	defer fx.mu.Unlock()
	if fx.reads != 2 || fx.sinks != 1 {
		t.Errorf("reads %d, with a sink %d", fx.reads, fx.sinks)
	}
}
