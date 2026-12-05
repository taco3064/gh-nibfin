package status

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

type partialCall struct {
	res     map[string]json.RawMessage
	loading []string
}

// recordPartials runs status with a sink and returns its calls.
func recordPartials(t *testing.T, repo string, each func(partialCall)) (op.Result, []partialCall) {
	t.Helper()
	var mu sync.Mutex
	var calls []partialCall
	ctx := WithPartial(context.Background(), func(res op.Result, loading []string) {
		c := partialCall{res: map[string]json.RawMessage{}, loading: loading}
		for k, v := range res {
			raw, ok := v.(json.RawMessage)
			if !ok {
				t.Errorf("partial %s is %T, not a copy", k, v)
			}
			c.res[k] = raw
		}
		mu.Lock()
		calls = append(calls, c)
		mu.Unlock()
		if each != nil {
			each(c)
		}
	})
	_, res, err := op.ReadBack(ctx, New(op.RepoParams{Repo: repo}))
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	return res, calls
}

// blockedProbe is a probe whose host report waits for release.
type blockedProbe struct {
	nibfinProbe
	release <-chan struct{}
}

func (p blockedProbe) Report(ctx context.Context) op.HostReport {
	<-p.release
	return p.nibfinProbe.Report(ctx)
}

// blockHost makes the host and latest-image reads wait for release.
func blockHost(release <-chan struct{}) {
	h, l := probeHost, latestImage
	probeHost = func(ctx context.Context, user int64) nibfinProbe { return blockedProbe{h(ctx, user), release} }
	latestImage = func(ctx context.Context) (string, error) { <-release; return l(ctx) }
}

// hostRoute is a setup over routes on a host with its nibfin-host and
// Worker.
func hostRoute(t *testing.T, routes map[string]any) *fixture {
	t.Helper()
	fx := setup(t, routes)
	probe := &fakeProbe{state: op.HostPresent, worker: hostWorkerURL, report: presentHost(), key: "hk"}
	fx.route = useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42}, probe: probe, at: map[string]*fakeWorker{hostWorkerURL: hostWorker()}})
	return fx
}

// untilJobs runs status with the host blocked until only the jobs and the
// host and latest image are left: the GitHub reads go on beside them.
func untilJobs(t *testing.T, repo string) (op.Result, []partialCall) {
	t.Helper()
	release := make(chan struct{})
	blockHost(release)
	var once sync.Once
	return recordPartials(t, repo, func(c partialCall) {
		if slices.Contains(c.loading, "jobs") && !slices.Contains(c.loading, "nibfinRepos") {
			once.Do(func() { close(release) })
		}
	})
}

func TestPartialRepoView(t *testing.T) {
	hostRoute(t, workerRoutes())
	without := run(t, "github.com/o/r")

	fx := hostRoute(t, workerRoutes())
	res, calls := untilJobs(t, "github.com/o/r")
	if len(calls) == 0 {
		t.Fatal("no partial")
	}
	first := calls[0]
	if want := []string{"host", "latestImage", "issues", "pendingComment", "blockedBy", "permission", "registered", "lastJob", "nibfinRepos", "jobs"}; !reflect.DeepEqual(first.loading, want) {
		t.Errorf("loading = %v", first.loading)
	}
	for _, k := range []string{"host", "latestImage", "issues", "permission", "nibfinRepos"} {
		if _, ok := first.res[k]; ok {
			t.Errorf("first partial has %s", k)
		}
	}
	for i, c := range calls {
		if len(c.loading) == 0 {
			t.Errorf("partial %d loads nothing", i)
		}
		if i > 0 && len(c.loading) >= len(calls[i-1].loading) {
			t.Errorf("partial %d: loading %v after %v", i, c.loading, calls[i-1].loading)
		}
	}
	// The same final Result as without a sink.
	for _, k := range []string{"repo", "nibfin", "host", "issues", "permission", "registered", "lastJob", "nibfinRepos", "latestImage"} {
		if !sameJSON(t, res[k], without[k]) {
			t.Errorf("%s = %#v, without a sink %#v", k, res[k], without[k])
		}
	}
	if len(fx.graph.queries) == 0 {
		t.Error("no blocker query")
	}
}

func TestPartialPersonView(t *testing.T) {
	routes := workerRoutes()
	routes[searchPath(1)] = map[string]any{"total_count": 2, "items": []any{item("o/r", 7, "scope"), item("b/two", 2, "scope", "pending")}}
	routes["repos/b/two/issues/2/events?per_page=100&page=1"] = []any{}
	hostRoute(t, routes)
	without := run(t, "")

	hostRoute(t, routes)
	res, calls := untilJobs(t, "")
	var listed *partialCall
	for i := range calls {
		if _, ok := calls[i].res["repos"]; ok {
			listed = &calls[i]
			break
		}
	}
	if listed == nil || !slices.Contains(listed.loading, "host") || !slices.Contains(listed.loading, "jobs") ||
		!slices.Contains(listed.loading, "blockedBy") || !strings.Contains(string(listed.res["repos"]), `"repo":"o/r"`) {
		t.Fatalf("partials = %+v", calls)
	}
	if want := []string{"host", "latestImage", "user", "repos", "pendingComment", "blockedBy", "permission", "nibfinRepos", "jobs"}; !reflect.DeepEqual(calls[0].loading, want) {
		t.Errorf("first partial = %v %v", calls[0].loading, keys(calls[0].res))
	}
	for _, k := range []string{"user", "nibfin", "host", "repos", "truncated", "githubHost", "nibfinRepos", "latestImage"} {
		if !sameJSON(t, res[k], without[k]) {
			t.Errorf("%s = %#v, without a sink %#v", k, res[k], without[k])
		}
	}
}

func TestPartialCancelled(t *testing.T) {
	setup(t, repoRoutes())
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	returned := false
	ctx = WithPartial(ctx, func(op.Result, []string) {
		mu.Lock()
		defer mu.Unlock()
		if returned {
			t.Error("a partial after ReadBack returned")
		}
		cancel()
	})
	_, _, err := op.ReadBack(ctx, New(op.RepoParams{Repo: "github.com/o/r"}))
	mu.Lock()
	returned = true
	mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
}

func keys(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func sameJSON(t *testing.T, a, b any) bool {
	t.Helper()
	x, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return string(x) == string(y)
}
