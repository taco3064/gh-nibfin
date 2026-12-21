package relay

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
)

func (f *fixture) path(name string) string { return filepath.Join(f.dir, "commands", name) }

// started is the content of a command's start file, or "" when it has none.
func (f *fixture) started(id string) string {
	b, _ := os.ReadFile(f.path(id + ".started.json"))
	return string(b)
}

// onExec calls check before each process of the fixture's fake gh.
func (f *fixture) onExec(check func()) {
	run := f.r.Exec
	f.r.Exec = func(ctx context.Context, argv []string) (Run, error) {
		check()
		return run(ctx, argv)
	}
}

func TestStartFileIsThereWhenTheFirstProcessRuns(t *testing.T) {
	// The time of nibfin-core's file contract: RFC 3339 with seconds.
	contract := regexp.MustCompile(`^\{"started_at":"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{1,9})?(Z|[+-]\d\d:\d\d)"\}$`)
	for command, value := range map[string]string{"upgrade": `null`, "jobs": `3`, "remove_provider": `"claude"`, "serve_installation": `10`} {
		f := newFixture(t)
		f.now = time.Now().In(time.FixedZone("x", 8*3600))
		f.answers["extension upgrade nibfin --dry-run"] = Run{}
		for _, line := range []string{"nibfin upgrade --json", "nibfin station add claude --jobs 3 --no-prompt --json", "nibfin station remove claude --json", "nibfin station add claude --no-prompt --json"} {
			f.answers[line] = out(planDone)
		}
		want := `{"started_at":"` + f.now.UTC().Format(time.RFC3339Nano) + `"}`
		old := op.Nibfin
		op.Nibfin = workerOnly{"https://w.example"}
		t.Cleanup(func() { op.Nibfin = old })
		first := true
		f.onExec(func() {
			if got := f.started(id1); first && (got != want || !contract.MatchString(got)) {
				t.Errorf("%s: start file %q, want %q", command, got, want)
			}
			first = false
		})
		f.ask(id1, command, value, "plan")
		f.serve()
		if first {
			t.Errorf("%s ran nothing: %+v", command, f.result(id1))
		}
		if f.started(id1) != want {
			t.Errorf("%s: the start file is %q after the run", command, f.started(id1))
		}
	}
}

func TestAWaitingCommandHasNoStartFile(t *testing.T) {
	f := newFixture(t)
	f.answers["nibfin station remove claude --json"] = out(planDone)
	f.ask(id1, "remove_provider", `"claude"`, "plan")
	f.ask(id2, "remove_provider", `"claude"`, "plan")
	older := time.Now().Add(-time.Minute)
	if err := os.Chtimes(f.path(id1+".json"), older, older); err != nil {
		t.Fatal(err)
	}
	runs := 0
	f.onExec(func() {
		runs++
		if f.started(id1) == "" || (f.started(id2) != "") != (runs == 2) {
			t.Errorf("run %d: start files %q and %q", runs, f.started(id1), f.started(id2))
		}
	})
	f.serve()
	if runs != 2 {
		t.Errorf("%d runs", runs)
	}
}

func TestNoStartFileWhenNothingRuns(t *testing.T) {
	for name, setup := range map[string]func(f *fixture){
		"has a result": func(f *fixture) {
			f.ask(id1, "jobs", `3`, "plan")
			os.WriteFile(f.path(id1+".result.json"), []byte(`{"state":"done"}`), 0o600)
		},
		"invalid": func(f *fixture) { f.ask(id1, "jobs", `0`, "plan") },
		"expired": func(f *fixture) {
			f.ask(id1, "jobs", `3`, "plan")
			f.now = time.Now().Add(maxAge + time.Hour)
		},
		"not the owner": func(f *fixture) {
			f.ask(id1, "jobs", `3`, "plan")
			f.owner = func(context.Context) (string, int64, error) { return "other", user + 1, nil }
		},
		"jobs without claude": func(f *fixture) {
			os.Remove(filepath.Join(f.dir, "settings.json"))
			f.ask(id1, "jobs", `3`, "plan")
		},
		"serve without claude": func(f *fixture) {
			os.Remove(filepath.Join(f.dir, "settings.json"))
			f.ask(id1, "serve_installation", `10`, "apply")
		},
	} {
		f := newFixture(t)
		setup(f)
		f.serve()
		if _, err := os.Lstat(f.path(id1 + ".started.json")); err == nil || len(f.calls) != 0 {
			t.Errorf("%s: start file %v, ran %v", name, err == nil, f.calls)
		}
		f.result(id1)
	}
}

func TestAStartFileKeepsItsFirstTime(t *testing.T) {
	f := newFixture(t)
	f.answers["nibfin station remove claude --json"] = out(planDone)
	f.ask(id1, "remove_provider", `"claude"`, "plan")
	first := `{"started_at":"2020-01-02T03:04:05Z"}`
	os.WriteFile(f.path(id1+".started.json"), []byte(first), 0o600)
	f.serve()
	if f.started(id1) != first || len(f.calls) != 1 || f.result(id1).State != StateDone {
		t.Errorf("start file %q, ran %v", f.started(id1), f.calls)
	}
}

func TestAStartFileThatCannotBeWritten(t *testing.T) {
	f := newFixture(t)
	f.answers["nibfin station remove claude --json"] = out(planDone)
	f.ask(id1, "remove_provider", `"claude"`, "plan")
	// A directory where the temporary file goes makes the write fail.
	if err := os.Mkdir(f.path("."+id1+".started.json.tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.serve()
	if len(f.calls) != 1 || f.result(id1).State != StateDone || f.started(id1) != "" {
		t.Errorf("ran %v, start file %q", f.calls, f.started(id1))
	}
	if got := f.log.String(); !strings.Contains(got, id1) || !strings.Contains(got, ".started.json.tmp") || strings.Count(got, "\n") != 1 {
		t.Errorf("log %q", got)
	}
}

func TestAStartFileLeftBehindRunsNothing(t *testing.T) {
	f := newFixture(t)
	f.answers["nibfin station remove claude --json"] = out(planDone)
	f.ask(id1, "remove_provider", `"claude"`, "plan")
	request, _ := os.ReadFile(f.path(id1 + ".json"))
	f.serve()
	list := func() string {
		entries, err := os.ReadDir(filepath.Join(f.dir, "commands"))
		if err != nil {
			t.Fatal(err)
		}
		var s []string
		for _, e := range entries {
			info, _ := e.Info()
			s = append(s, e.Name()+" "+info.ModTime().String())
		}
		return strings.Join(s, "|")
	}
	before := list()
	if strings.Contains(before, ".tmp") {
		t.Errorf("a temporary file is left: %s", before)
	}
	if after, _ := os.ReadFile(f.path(id1 + ".json")); string(after) != string(request) {
		t.Errorf("the request changed: %s", after)
	}
	f.serve()
	if list() != before || len(f.calls) != 1 {
		t.Errorf("another run changed %s to %s, ran %v", before, list(), f.calls)
	}
}
