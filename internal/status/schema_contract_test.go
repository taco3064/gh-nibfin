package status

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// compileSchema compiles the committed schema file, not Schema(), so the
// published bytes are what is tested, with an independent validator.
func compileSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	b, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	const loc = "https://github.com/taco3064/gh-nibfin/schema/status.schema.json"
	c := jsonschema.NewCompiler()
	if err := c.AddResource(loc, doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile(loc)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// outputOf prints res as status --json does.
func outputOf(t *testing.T, res any) []byte {
	t.Helper()
	b, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func validate(s *jsonschema.Schema, out []byte) error {
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(out))
	if err != nil {
		return err
	}
	return s.Validate(v)
}

func failedHost() op.HostReport {
	e := func(code string) *op.Error { return &op.Error{Code: code, Err: fmt.Errorf("%s happened", code)} }
	return op.HostReport{
		Host:       op.HostInfo{Error: e(op.CodePodmanMissing)},
		Memory:     op.MemoryReport{Error: e(op.CodePodmanMissing)},
		Providers:  []op.ProviderReport{{Provider: "claude", Error: e(op.CodePodmanFailed)}},
		Autostart:  op.AutostartReport{Kind: "task", Error: e(op.CodeAutostartFailed)},
		NibfinHost: &op.NibfinHostReport{Slots: []op.HostSlot{}, Jobs: []op.HostJobReport{}, Error: e(op.CodePodmanFailed)},
	}
}

// contractExclusion is a repair state with every field status prints.
func contractExclusion() map[string]op.Exclusion {
	e := exclusion(op.ExclusionWaitingForChoice)
	e.Category, e.Done, e.Advice = "E", "d", "a"
	e.Cause = &op.ExclusionCause{URL: "https://github.com/o/r/issues/7#issuecomment-5"}
	e.Record = &op.ExclusionRecord{ID: 6, URL: "https://github.com/o/r/issues/7#issuecomment-6", Ref: "6:x"}
	e.Options = []op.ExclusionOption{{Number: 1, Title: "t", Recommended: true}, {Number: 2, Title: "u"}}
	e.Steps = []op.ExclusionStep{{Text: "Read it.", Link: "https://example.com"}}
	e.BugReport = &op.ExclusionBugReport{URL: "u", Title: "t", Body: "b"}
	return map[string]op.Exclusion{"o/r#7": e}
}

// contractRoutes are the GitHub answers of both views of o/r, with a
// pending Issue that has a repair record and a choice comment.
func contractRoutes() map[string]any {
	routes := workerRoutes()
	pending := item("o/r", 7, "scope", "pending")
	pending["comments"] = 3
	routes[searchPath(1)] = map[string]any{"total_count": 1, "items": []any{pending}}
	routes["repos/o/r/issues?state=open&per_page=100&page=1"] = []any{pending}
	routes["repos/o/r/issues/7/events?per_page=100&page=1"] = []any{labeled(7, "pending", "2026-11-20T00:00:00Z")}
	routes["repos/o/r/issues/7/comments?per_page=100&page=1"] = []any{comment(5, 7, marker+"x", "2026-11-20T00:00:01Z"),
		comment(8, 7, choiceBody("applied", "close the Issue"), "2026-11-20T00:00:03Z")}
	return routes
}

func TestSchemaContract(t *testing.T) {
	s := compileSchema(t)
	check := func(name string, res op.Result, keys ...string) {
		t.Helper()
		out := outputOf(t, res)
		if err := validate(s, out); err != nil {
			t.Errorf("%s: invalid against %s: %v\n%s", name, SchemaFile, err, out)
		}
		for _, k := range keys {
			if !bytes.Contains(out, []byte(`"`+k+`"`)) {
				t.Errorf("%s: the scenario lacks %q", name, k)
			}
		}
	}
	// hostSource is this host's nibfin-host and its Worker.
	hostSource := func(w *fakeWorker) *fixture {
		fx := setup(t, contractRoutes())
		report := presentHost()
		report.Memory = op.MemoryReport{TotalKB: 1, AvailableKB: 1}
		report.Autostart = op.AutostartReport{Kind: "task", Name: "n", Present: true}
		useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42}, at: map[string]*fakeWorker{hostWorkerURL: w},
			probe: &fakeProbe{state: op.HostPresent, report: report, keys: ownKey("hk")}})
		fx.graph.repo("o/r", "WRITE").blockers[7] = []map[string]any{blocker("o/r", 1, "OPEN"), blocker("x/y", 2, "CLOSED")}
		return fx
	}
	listed := func() *fakeWorker {
		w := hostWorker()
		w.exclusions = contractExclusion()
		w.status.Jobs = []nibfinapp.WorkerJob{{Repo: "o/r", Issue: 7, Stage: "deliver", State: "running", Host: "old", Online: boolp(false), Waiting: "HOST_OFFLINE"}}
		w.status.Diagnostics = []nibfinapp.WorkerDiagnostic{{Repo: "o/r", Code: "C", Message: "m"}}
		return w
	}

	hostSource(listed())
	check("person host source", run(t, ""), "user", "pendingComment", "repair", "needsPerson", "recommended", "bugReport", "link",
		"blockedBy", "CLOSED", "permission", "runs", "jobs", "nibfinHost", "slots", "link", "workers", "queue", "hosts", "records",
		"diagnostics", "waiting", "repos", "nibfinRepos", "visibility")

	hostSource(listed())
	check("repo host source", run(t, "github.com/o/r"), "registered", "registration", "lastJob", "permission", "blockedBy", "runs", "jobs", "nibfinRepos")

	// Invalid items and records of the Worker.
	w := hostWorker()
	w.status.Invalid, w.status.InvalidItems = 1, 1
	hostSource(w)
	check("invalid Worker items", run(t, "github.com/o/r"), "statusError", "jobsError", "lastJob")

	// The gist source of an unreadable host, with every part failed.
	failedGist := func(routes map[string]any) *fixture {
		fx := setup(t, routes)
		down := op.Errorf(op.CodeWorkerError, "down")
		stopped := op.AsError(op.Errorf(op.CodeMachineStopped, "stopped"))
		useRoute(t, &routeFixture{caller: op.Caller{Login: "me", ID: 42}, probe: &fakeProbe{state: op.HostUnknown, err: stopped, report: failedHost()},
			gist: []nibfinWorker{&fakeWorker{url: gistWorkerURL, listErr: down, buildErr: down, exclusionErr: down}}})
		latestImage = func(context.Context) (string, error) { return "", op.Errorf(op.CodeImageUnverified, "bad") }
		fx.graph.fail = fmt.Errorf("connection reset")
		return fx
	}
	var items []any
	for i := 1; i <= 100; i++ {
		items = append(items, item("a/one", i, "scope"))
	}
	items[0] = item("a/one", 1, "pending")
	failedGist(map[string]any{
		searchPath(1): map[string]any{"total_count": 300, "items": items},
		searchPath(2): &api.HTTPError{StatusCode: 502, Message: "Bad Gateway"},
		"repos/a/one/issues/1/events?per_page=100&page=1": &api.HTTPError{StatusCode: 500},
	})
	res := run(t, "")
	check("person failed", res, "issuesError", "error", "hostError", "note", "permissionError", "blockedByError",
		"jobsError", "pendingCommentError", "nibfinReposError", "queueError", "statusError", "reposError")
	if res["repos"].([]RepoIssues)[0].Permission != nil {
		t.Errorf("person failed: %v", res)
	}

	failedGist(nil)
	res = run(t, "github.com/o/r")
	check("repo failed", res, "issuesError", "permissionError", "nibfinReposError", "registeredError", "lastJobError", "error")
	if len(res["issues"].([]Issue)) != 0 {
		t.Errorf("repo failed: %v", res)
	}

	// The gh user cannot be read: the view reads it, and that fails too.
	fx := setup(t, map[string]any{"user": &api.HTTPError{StatusCode: 401, Message: "Bad credentials"}})
	fx.route.callerErr = op.Errorf(op.CodeAuthUnavailable, "no login")
	check("user unread", run(t, ""), "userError", "hostError")

	// The schema is strict.
	setup(t, personRoutes(item("a/one", 1)))
	person := run(t, "")
	for name, edit := range map[string]func(m map[string]any){
		"extra key":     func(m map[string]any) { m["extra"] = true },
		"without repos": func(m map[string]any) { delete(m, "repos") },
		"with issues":   func(m map[string]any) { m["issues"] = []any{} },
		"null user":     func(m map[string]any) { m["user"] = nil },
		"issue key": func(m map[string]any) {
			m["repos"].([]any)[0].(map[string]any)["issues"].([]any)[0].(map[string]any)["x"] = 1
		},
	} {
		var m map[string]any
		if err := json.Unmarshal(outputOf(t, person), &m); err != nil {
			t.Fatal(err)
		}
		edit(m)
		if err := validate(s, outputOf(t, m)); err == nil {
			t.Errorf("%s: valid against %s", name, SchemaFile)
		}
	}
}
