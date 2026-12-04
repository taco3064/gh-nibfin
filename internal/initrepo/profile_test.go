package initrepo

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

// With a test profile init only registers with the profile's Worker: the
// path that writes workflow files belongs to no profile.
func TestProfileInit(t *testing.T) {
	t.Setenv(profile.Env, "e2e")

	// Not set up: stop, naming the App looked for.
	f := newFake("app")
	stub(t, f, &fakeRunners{})
	_, _, err := run(t)
	if op.Code(err) != op.CodeWorkerMissing || !strings.Contains(err.Error(), `"Nibfin o e2e"`) || !strings.Contains(err.Error(), "gh nibfin setup") || len(f.writes()) != 0 {
		t.Errorf("not set up: %v, writes %q", err, f.writes())
	}

	// A repository on another host.
	f = newFake("app")
	stub(t, f, &fakeRunners{})
	newClient = func(string) (Client, error) { return f, nil }
	_, _, err = op.Run(context.Background(), New(Params{Repo: "ghe.example.com/o/app"}), yes{})
	if op.Code(err) != op.CodeInvalidArgument || !strings.Contains(err.Error(), "profile e2e") || len(f.writes()) != 0 {
		t.Errorf("other host: %v, writes %q", err, f.writes())
	}

	// Set up: registered and set, while old workflow files and an earlier
	// init PR are neither read nor touched.
	f = newFake("app")
	f.commits["c0"] = map[string]string{"README.md": "hi", issueP: "old issue", jobP: "old job"}
	f.prs = []*fakePR{{number: 3, head: Branch, state: "open"}}
	f.refs[Branch] = "c0"
	wf := stubWorker(t, f)
	p, r, err := runWorker("app")
	if err != nil {
		t.Fatalf("init: %v %v", err, r)
	}
	if !slices.Equal(wf.worker.puts, []string{"o/app"}) || len(f.labels) != len(labels) {
		t.Errorf("registered %v, labels %v", wf.worker.puts, f.labels)
	}
	for _, s := range p.Steps {
		if s.ID == oldItem || strings.HasPrefix(s.ID, "file:") {
			t.Errorf("item %+v", s)
		}
	}
	for _, c := range f.calls {
		if strings.Contains(c, "/contents") || strings.Contains(c, "/pulls") || strings.Contains(c, "/git/") {
			t.Errorf("call %s", c)
		}
	}
	for _, n := range p.Notes {
		if strings.Contains(n, "#3") {
			t.Errorf("note %q", n)
		}
	}
	for id, c := range itemChecks(t, r) {
		if !c.Confirmed {
			t.Errorf("item %s: %+v", id, c)
		}
	}
	noOldWrites(t, f, wf.fixture)
}
