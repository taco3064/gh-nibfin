package templates

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/op"
)

type wf struct{ name, path, state string }

// fakeREST serves a workflow list in pages and file contents from memory.
type fakeREST struct {
	workflows []wf
	files     map[string]string
	failList  error
	failFile  map[string]error
	encoding  string
	requests  []string
}

func (f *fakeREST) DoWithContext(_ context.Context, method, p string, _ io.Reader, response any) error {
	f.requests = append(f.requests, method+" "+p)
	u, err := url.Parse(p)
	if err != nil {
		return err
	}
	var body any
	switch {
	case u.Path == "repos/o/r/actions/workflows":
		if f.failList != nil {
			return f.failList
		}
		if u.Query().Get("per_page") != "100" {
			return fmt.Errorf("per_page %q", u.Query().Get("per_page"))
		}
		var page int
		fmt.Sscan(u.Query().Get("page"), &page)
		size := 100
		lo, hi := min((page-1)*size, len(f.workflows)), min(page*size, len(f.workflows))
		items := []map[string]string{}
		for _, w := range f.workflows[lo:hi] {
			items = append(items, map[string]string{"name": w.name, "path": w.path, "state": w.state})
		}
		body = map[string]any{"total_count": len(f.workflows), "workflows": items}
	case strings.HasPrefix(u.Path, "repos/o/r/contents/"):
		name := strings.TrimPrefix(u.Path, "repos/o/r/contents/")
		if err := f.failFile[name]; err != nil {
			return err
		}
		content, ok := f.files[name]
		if !ok {
			return &api.HTTPError{StatusCode: 404, Message: "Not Found"}
		}
		enc := base64.StdEncoding.EncodeToString([]byte(content))
		// GitHub wraps the base64 content in lines.
		var wrapped []string
		for len(enc) > 60 {
			wrapped, enc = append(wrapped, enc[:60]), enc[60:]
		}
		wrapped = append(wrapped, enc)
		encoding := f.encoding
		if encoding == "" {
			encoding = "base64"
		}
		body = map[string]string{"encoding": encoding, "content": strings.Join(wrapped, "\n") + "\n"}
	default:
		return fmt.Errorf("unexpected request %s", p)
	}
	b, _ := json.Marshal(body)
	return json.Unmarshal(b, response)
}

func TestListWorkflows(t *testing.T) {
	f := &fakeREST{
		workflows: []wf{
			{"CI", ".github/workflows/ci.yml", "active"},
			{"Lint", ".github/workflows/lint.yml", "active"},
			{"Old", ".github/workflows/old.yml", "disabled_manually"},
			{"Nibfin · Issue events", ".github/workflows/nibfin-issue.yml", "active"},
			{"CodeQL", "dynamic/github-code-scanning/codeql", "active"},
		},
	}
	// Pad the list to three pages of 100, with a wanted workflow on the last.
	for i := len(f.workflows); i < 250; i++ {
		f.workflows = append(f.workflows, wf{fmt.Sprint("Off ", i), fmt.Sprintf(".github/workflows/off-%d.yml", i), "disabled_inactivity"})
	}
	f.workflows[249], f.workflows[1] = f.workflows[1], f.workflows[249]
	got, err := listWorkflows(context.Background(), f, "repos/o/r", "github.com/o/r")
	if err != nil {
		t.Fatalf("listWorkflows: %v", err)
	}
	var names []string
	for _, w := range got {
		names = append(names, w.Name)
	}
	if want := []string{"CI", "Lint"}; !slices.Equal(names, want) {
		t.Errorf("listWorkflows = %q, want %q", names, want)
	}
	if len(f.requests) != 3 {
		t.Errorf("listed %d pages, want 3 (250 workflows in pages of 100)", len(f.requests))
	}
}

func TestRequiredChecksWorkflowFiles(t *testing.T) {
	ctx := context.Background()
	one := []wf{{"CI", ".github/workflows/ci.yml", "active"}}
	for name, f := range map[string]*fakeREST{
		"bad yaml":   {workflows: one, files: map[string]string{".github/workflows/ci.yml": "on: [push\n"}},
		"bad on":     {workflows: one, files: map[string]string{".github/workflows/ci.yml": "on: [[push]]\n"}},
		"not base64": {workflows: one, files: map[string]string{".github/workflows/ci.yml": "on: push\n"}, encoding: "none"},
	} {
		if _, err := RequiredChecks(ctx, &fakeRuns{fakeREST: f}, "github.com/o/r", "main"); op.Code(err) != op.CodeWorkflowsUnreadable {
			t.Errorf("%s: %v", name, err)
		}
	}
	// GitHub keeps listing a workflow that once ran from a since-deleted
	// branch; its file is not on the default branch.
	f := &fakeREST{workflows: []wf{{"Probe", ".github/workflows/probe.yml", "active"}}}
	got, err := RequiredChecks(ctx, &fakeRuns{fakeREST: f}, "github.com/o/r", "main")
	if err != nil || len(got.Checks) != 0 || len(got.Skipped) != 0 {
		t.Errorf("missing workflow file: %+v, %v", got, err)
	}
	if !slices.Contains(f.requests, "GET repos/o/r/contents/.github/workflows/probe.yml") {
		t.Errorf("the missing file was not read: %q", f.requests)
	}
}

func TestTriggers(t *testing.T) {
	cases := map[string][]string{
		"on: push\n":                                 {"push"},
		"on: [push, pull_request]\n":                 {"push", "pull_request"},
		"on:\n  push:\n  schedule:\n    - cron: x\n": {"push", "schedule"},
		"name: no trigger\n":                         nil,
		"true: x\non: push\n":                        {"push"},
	}
	for in, want := range cases {
		got, err := triggers([]byte(in))
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("triggers(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestReadFile(t *testing.T) {
	ctx := context.Background()
	f := &fakeREST{files: map[string]string{".github/workflows/nibfin-issue.yml": "name: x\n"}}
	data, found, err := ReadFile(ctx, f, "github.com/o/r", ".github/workflows/nibfin-issue.yml", "nibfin/upgrade")
	if err != nil || !found || string(data) != "name: x\n" {
		t.Fatalf("ReadFile = %q, %v, %v", data, found, err)
	}
	if want := "GET repos/o/r/contents/.github/workflows/nibfin-issue.yml?ref=nibfin%2Fupgrade"; f.requests[0] != want {
		t.Errorf("request %q, want %q", f.requests[0], want)
	}
	// A 404 is a missing file, not an error.
	data, found, err = ReadFile(ctx, f, "github.com/o/r", ".github/workflows/nibfin-job.yml", "")
	if err != nil || found || data != nil {
		t.Errorf("missing file = %q, %v, %v", data, found, err)
	}
	if want := "GET repos/o/r/contents/.github/workflows/nibfin-job.yml"; f.requests[1] != want {
		t.Errorf("request %q, want %q", f.requests[1], want)
	}
	// Any other failure is returned as it is.
	cause := &api.HTTPError{StatusCode: 403, Message: "Forbidden"}
	f.failFile = map[string]error{".github/workflows/nibfin-issue.yml": cause}
	if _, found, err := ReadFile(ctx, f, "github.com/o/r", ".github/workflows/nibfin-issue.yml", ""); found || !errors.Is(err, cause) {
		t.Errorf("403 = %v, %v", found, err)
	}
	if _, _, err := ReadFile(ctx, f, "o/r", "x", ""); op.Code(err) != op.CodeInvalidRepo {
		t.Errorf("bad repo: %v", err)
	}
}

// The cleanup PR deletes exactly these, in this order.
func TestOldWorkflows(t *testing.T) {
	want := []string{
		".github/workflows/nibfin-issue.yml", ".github/workflows/nibfin-shared-runner.yml",
		".github/workflows/nibfin-job.yml", ".github/workflows/nibfin-runner-request.yml",
	}
	if got := OldWorkflows(); !slices.Equal(got, want) {
		t.Errorf("OldWorkflows = %q", got)
	}
}

func TestImageRefs(t *testing.T) {
	job := "env:\n  IMAGE_REF: a\n  OTHER: x\n  IMAGE_REF: b\n"
	if got := ImageRefs([]byte(job)); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("ImageRefs = %q", got)
	}
}
