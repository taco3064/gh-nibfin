package templates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// fakeRuns adds Actions runs, jobs and check runs to fakeREST. A workflow's
// id is its position in the list, from 1.
type fakeRuns struct {
	*fakeREST
	runs     map[string]int64   // workflow path -> its latest pull_request run
	jobs     map[int64][]string // run -> job names
	app      int64              // the app of every check run
	failJobs map[int64]error    // run -> jobs failure
}

func (f *fakeRuns) DoWithContext(ctx context.Context, method, p string, body io.Reader, response any) error {
	u, err := url.Parse(p)
	if err != nil {
		return err
	}
	var out any
	switch {
	case u.Path == "repos/o/r/actions/workflows":
		if f.failList != nil {
			return f.failList
		}
		var page int
		fmt.Sscan(u.Query().Get("page"), &page)
		items := []map[string]any{}
		for i, w := range f.workflows {
			if i >= (page-1)*100 && i < page*100 {
				items = append(items, map[string]any{"id": i + 1, "name": w.name, "path": w.path, "state": w.state})
			}
		}
		f.requests = append(f.requests, method+" "+p)
		out = map[string]any{"total_count": len(f.workflows), "workflows": items}
	case strings.HasPrefix(u.Path, "repos/o/r/actions/workflows/"):
		f.requests = append(f.requests, method+" "+p)
		var id int
		fmt.Sscanf(strings.TrimPrefix(u.Path, "repos/o/r/actions/workflows/"), "%d/runs", &id)
		if u.Query().Get("event") != "pull_request" || u.Query().Get("per_page") != "1" || id < 1 || id > len(f.workflows) {
			return fmt.Errorf("unexpected %s", p)
		}
		runs := []any{}
		if run := f.runs[f.workflows[id-1].path]; run != 0 {
			runs = append(runs, map[string]any{"id": run})
		}
		out = map[string]any{"total_count": len(runs), "workflow_runs": runs}
	case strings.HasPrefix(u.Path, "repos/o/r/actions/runs/"):
		f.requests = append(f.requests, method+" "+p)
		var run int64
		fmt.Sscanf(strings.TrimPrefix(u.Path, "repos/o/r/actions/runs/"), "%d/jobs", &run)
		if u.Query().Get("filter") != "latest" {
			return fmt.Errorf("unexpected %s", p)
		}
		if e := f.failJobs[run]; e != nil {
			return e
		}
		var page int
		fmt.Sscan(u.Query().Get("page"), &page)
		jobs := []any{}
		for i, name := range f.jobs[run] {
			if i >= (page-1)*100 && i < page*100 {
				jobs = append(jobs, map[string]any{"id": run*1000 + int64(i), "name": name})
			}
		}
		out = map[string]any{"total_count": len(f.jobs[run]), "jobs": jobs}
	case strings.HasPrefix(u.Path, "repos/o/r/check-runs/"):
		f.requests = append(f.requests, method+" "+p)
		out = map[string]any{"app": map[string]any{"id": f.app, "slug": "github-actions"}}
	default:
		return f.fakeREST.DoWithContext(ctx, method, p, body, response)
	}
	return roundTrip(out, response)
}

func TestRequiredChecks(t *testing.T) {
	f := &fakeRuns{
		fakeREST: &fakeREST{
			workflows: []wf{
				{"CI", ".github/workflows/ci.yml", "active"},
				{"Lint", ".github/workflows/lint.yml", "active"},
				{"Docs", ".github/workflows/docs.yml", "active"},
				{"Release", ".github/workflows/release.yml", "active"},
				{"Ignore", ".github/workflows/ignore.yml", "active"},
				{"Dev", ".github/workflows/dev.yml", "active"},
				{"Main", ".github/workflows/main.yml", "active"},
				{"Opened", ".github/workflows/opened.yml", "active"},
				{"Sync", ".github/workflows/sync.yml", "active"},
				{"New", ".github/workflows/new.yml", "active"},
				{"Target", ".github/workflows/target.yml", "active"},
				{"Push", ".github/workflows/push.yml", "active"},
				{"Old", ".github/workflows/old.yml", "disabled_manually"},
				{"Nibfin · Job", ".github/workflows/nibfin-job.yml", "active"},
				{"Gone", ".github/workflows/gone.yml", "active"},
			},
			files: map[string]string{
				".github/workflows/ci.yml":      "on:\n  pull_request:\n  push:\n    branches: [main]\n",
				".github/workflows/lint.yml":    "on: [pull_request]\n",
				".github/workflows/docs.yml":    "on:\n  pull_request:\n    paths: ['docs/**']\n",
				".github/workflows/release.yml": "on:\n  pull_request:\n    paths-ignore: ['docs/**']\n",
				".github/workflows/ignore.yml":  "on:\n  pull_request:\n    branches-ignore: [wip]\n",
				".github/workflows/dev.yml":     "on:\n  pull_request:\n    branches: [dev]\n",
				".github/workflows/main.yml":    "on:\n  pull_request:\n    branches: main\n",
				".github/workflows/opened.yml":  "on:\n  pull_request:\n    types: [opened, reopened]\n",
				".github/workflows/sync.yml":    "on:\n  pull_request:\n    types: [opened, synchronize]\n    branches: [main, dev]\n",
				".github/workflows/new.yml":     "on: pull_request\n",
				".github/workflows/target.yml":  "on: pull_request_target\n",
				".github/workflows/push.yml":    "on: push\n",
				".github/workflows/old.yml":     "on: pull_request\n",
			},
		},
		runs: map[string]int64{
			".github/workflows/ci.yml": 11, ".github/workflows/lint.yml": 12, ".github/workflows/main.yml": 13,
			".github/workflows/sync.yml": 14, ".github/workflows/docs.yml": 15, ".github/workflows/old.yml": 16,
		},
		jobs: map[int64][]string{
			11: {"verify (ubuntu-latest)", "verify (windows-latest)"},
			12: {"lint", "verify (ubuntu-latest)"},
			13: {"main"},
			14: {"sync"},
		},
		app: 15368,
	}
	got, err := RequiredChecks(context.Background(), f, "github.com/o/r", "main")
	if err != nil {
		t.Fatal(err)
	}
	want := CheckNames{
		Checks: []RequiredCheck{
			{"verify (ubuntu-latest)", 15368}, {"verify (windows-latest)", 15368}, {"lint", 15368}, {"main", 15368}, {"sync", 15368},
		},
		Skipped: []SkippedWorkflow{
			{"Docs", ".github/workflows/docs.yml", SkipFiltered},
			{"Release", ".github/workflows/release.yml", SkipFiltered},
			{"Ignore", ".github/workflows/ignore.yml", SkipFiltered},
			{"Dev", ".github/workflows/dev.yml", SkipFiltered},
			{"Opened", ".github/workflows/opened.yml", SkipFiltered},
			{"New", ".github/workflows/new.yml", SkipNoRun},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RequiredChecks =\n%+v\nwant\n%+v", got, want)
	}
	// The app id is read once per run.
	n := 0
	for _, r := range f.requests {
		if strings.Contains(r, "check-runs/") {
			n++
		}
		for _, skipped := range []string{"old.yml", "nibfin-", "workflows/3/runs", "workflows/16/runs"} {
			if strings.Contains(r, skipped) {
				t.Errorf("read an excluded workflow: %s", r)
			}
		}
	}
	if n != 4 {
		t.Errorf("check runs read %d times, want 4: %q", n, f.requests)
	}
}

func TestRequiredChecksPagesAndNone(t *testing.T) {
	f := &fakeRuns{
		fakeREST: &fakeREST{
			workflows: []wf{{"CI", ".github/workflows/ci.yml", "active"}},
			files:     map[string]string{".github/workflows/ci.yml": "on: pull_request\n"},
		},
		runs: map[string]int64{".github/workflows/ci.yml": 7},
		jobs: map[int64][]string{7: {}},
	}
	for i := 0; i < 150; i++ {
		f.jobs[7] = append(f.jobs[7], fmt.Sprintf("shard (%d)", i))
	}
	got, err := RequiredChecks(context.Background(), f, "github.com/o/r", "main")
	if err != nil || len(got.Checks) != 150 || got.Checks[149].Context != "shard (149)" || got.Checks[0].IntegrationID != 0 {
		t.Errorf("paged jobs: %v, %d checks", err, len(got.Checks))
	}

	// No CI at all.
	got, err = RequiredChecks(context.Background(), &fakeRuns{fakeREST: &fakeREST{}}, "github.com/o/r", "main")
	if err != nil || len(got.Checks) != 0 || len(got.Skipped) != 0 {
		t.Errorf("no CI: %+v, %v", got, err)
	}
}

func TestRequiredChecksErrors(t *testing.T) {
	cause := errors.New("HTTP 500")
	one := []wf{{"CI", ".github/workflows/ci.yml", "active"}}
	cases := map[string]*fakeRuns{
		"jobs fail": {fakeREST: &fakeREST{workflows: one, files: map[string]string{".github/workflows/ci.yml": "on: pull_request\n"}},
			runs: map[string]int64{".github/workflows/ci.yml": 7}, failJobs: map[int64]error{7: cause}},
		"file fails": {fakeREST: &fakeREST{workflows: one, failFile: map[string]error{".github/workflows/ci.yml": cause}}},
		"list fails": {fakeREST: &fakeREST{failList: cause}},
	}
	for name, f := range cases {
		if name == "list fails" {
			f.workflows = nil
		}
		_, err := RequiredChecks(context.Background(), f, "github.com/o/r", "main")
		if op.Code(err) != op.CodeWorkflowsUnreadable || !errors.Is(err, cause) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := RequiredChecks(context.Background(), &fakeRuns{fakeREST: &fakeREST{}}, "o/r", "main"); op.Code(err) != op.CodeInvalidRepo {
		t.Errorf("bad repo: %v", err)
	}
}

func roundTrip(v, response any) error {
	b, _ := json.Marshal(v)
	return json.Unmarshal(b, response)
}
