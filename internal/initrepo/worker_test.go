package initrepo

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/templates"
)

const workerURL = "https://nibfin-7.octo.workers.dev"

// fakeFinder is a lookup of the Worker. It records its reads in the fake GitHub's calls as "GET FIND", so their
// order against GitHub's writes can be checked.
type fakeFinder struct {
	gh      *fakeGitHub
	findErr error
	finds   int
	w       *fakeWorker
}

func (f *fakeFinder) Step() op.Step {
	return op.Step{ID: "worker", Action: "find", Target: "Nibfin Worker " + workerURL, Next: "found"}
}

func (f *fakeFinder) Find(context.Context) (worker, error) {
	f.gh.calls = append(f.gh.calls, "GET FIND")
	f.finds++
	if f.findErr != nil {
		return nil, f.findErr
	}
	return f.w, nil
}

// fakeWorker is the Nibfin Worker.
type fakeWorker struct {
	gh        *fakeGitHub
	statusErr error
	repos     []string
	puts      []string
	forget    bool // a registration that does not stay
}

func (w *fakeWorker) URL() string { return workerURL }

func (w *fakeWorker) Repos(context.Context) ([]string, error) {
	return slices.Clone(w.repos), w.statusErr
}

func (w *fakeWorker) Register(_ context.Context, owner, name string) error {
	w.gh.calls = append(w.gh.calls, "REGISTER "+owner+"/"+name)
	w.puts = append(w.puts, owner+"/"+name)
	if !w.forget {
		w.repos = append(w.repos, owner+"/"+name)
	}
	return nil
}

type workerFixture struct {
	finder  *fakeFinder
	worker  *fakeWorker
	finders int
}

// stubWorker is stub with a Worker that answers.
func stubWorker(t *testing.T, f *fakeGitHub) *workerFixture {
	t.Helper()
	stub(t, f)
	wf := &workerFixture{}
	wf.worker = &fakeWorker{gh: f}
	wf.finder = &fakeFinder{gh: f, w: wf.worker}
	old := newFinder
	t.Cleanup(func() { newFinder = old })
	newFinder = func() finder {
		wf.finders++
		return wf.finder
	}
	return wf
}

// ia is the Dashboard's or the CLI's interactor; init only hands it on.
type ia struct{}

func (ia) Step(op.LoginStep)                    {}
func (ia) Code(context.Context) (string, error) { return "", nil }

func runWorker(name string) (op.Plan, op.Result, error) {
	return op.Run(context.Background(), New(Params{Repo: "github.com/o/" + name, Interact: ia{}}), yes{})
}

func byID(steps []op.Step) map[string]op.Step {
	out := map[string]op.Step{}
	for _, s := range steps {
		out[s.ID] = s
	}
	return out
}

// noFileWrites fails on any use of the Actions settings (variables, Secrets,
// fork PR approval) and on any write of a file through the contents API.
func noFileWrites(t *testing.T, f *fakeGitHub) {
	t.Helper()
	for _, c := range f.calls {
		if strings.Contains(c, "/actions/") || strings.Contains(c, "/contents/") && !strings.HasPrefix(c, "GET ") {
			t.Errorf("unexpected call %q", c)
		}
	}
}

func TestInitRoute(t *testing.T) {
	f := newFake("app")
	wf := stubWorker(t, f)
	p, err := New(Params{Repo: "github.com/o/app", Interact: ia{}}).Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if wf.finders != 1 || !slices.ContainsFunc(p.Steps, func(s op.Step) bool { return s.ID == registerItem }) {
		t.Errorf("not registered: %v", allActions(p))
	}

	// Registering with the shared Worker does not work yet: init stops in
	// Plan, before any write.
	for _, admin := range []bool{true, false} {
		f = newFake("app")
		f.admin = admin
		stub(t, f)
		old := newFinder
		newFinder = func() finder { return pendingFinder{} }
		_, _, err = run(t)
		newFinder = old
		if op.Code(err) != op.CodeWorkerMissing || !strings.Contains(err.Error(), "init does not work with the shared Nibfin Worker") || len(f.writes()) != 0 {
			t.Errorf("admin %v: %v, writes %q", admin, err, f.writes())
		}
	}
	if st := (pendingFinder{}).Step(); st.ID != workerItem || !strings.Contains(st.Target, nibfinapp.Current().WorkerURL) {
		t.Errorf("worker item %+v", st)
	}

	// Another host stops before any write.
	f = newFake("app")
	stubWorker(t, f)
	newClient = func(string) (Client, error) { return f, nil }
	_, _, err = op.Run(context.Background(), New(Params{Repo: "ghe.example.com/o/app"}), yes{})
	if op.Code(err) != op.CodeInvalidArgument || !strings.Contains(err.Error(), "github.com") || len(f.writes()) != 0 {
		t.Errorf("other host: %v, %q", err, f.calls)
	}
}

func TestInitWorkerFirstRun(t *testing.T) {
	f := newFake("app")
	wf := stubWorker(t, f)
	p, r, err := runWorker("app")
	if err != nil {
		t.Fatalf("init: %v\n%v", err, r)
	}
	steps := byID(p.Steps)
	for _, id := range []string{"worker", registerItem, labelItem("scope"), settingItem("merge_method"), oldItem} {
		if _, ok := steps[id]; !ok {
			t.Errorf("no item %s in %v", id, allActions(p))
		}
	}
	for _, s := range p.Steps {
		if strings.HasPrefix(s.ID, "secret:") || strings.HasPrefix(s.ID, "variable:") || s.ID == "fork-approval" || strings.HasPrefix(s.ID, "file:") {
			t.Errorf("item %+v", s)
		}
	}
	if !p.Confirm || !steps[oldItem].NoChange || !steps[registerItem].AfterStart {
		t.Errorf("plan %+v", p)
	}
	// The Worker is found in Plan, read-only: no image, no sign-in and
	// nothing Cloudflare.
	if w := steps["worker"]; !w.NoChange || w.Current != "found: "+workerURL || w.AfterStart {
		t.Errorf("worker item %+v", w)
	}
	for _, s := range p.Steps {
		if s.ID == "image" || strings.HasPrefix(s.ID, "login:") {
			t.Errorf("item %+v", s)
		}
	}
	for _, n := range p.Notes {
		if strings.Contains(n, "Cloudflare") || strings.Contains(n, "sign-in") {
			t.Errorf("note %q", n)
		}
	}
	if wf.finder.finds != 1 {
		t.Errorf("finds %d", wf.finder.finds)
	}
	// The Worker comes first: nothing is written before it is found.
	order := []string{"GET FIND", "REGISTER o/app", "POST repos/o/app/labels", "PATCH repos/o/app", "POST repos/o/app/rulesets"}
	var got []string
	for _, c := range f.calls {
		if slices.Contains(order, c) && !slices.Contains(got, c) {
			got = append(got, c)
		}
	}
	if !reflect.DeepEqual(got, order) {
		t.Errorf("order %q", got)
	}
	noFileWrites(t, f)
	if *f.prPolicy != policyCollab || f.deleteOnMerge || len(f.labels) != len(labels) {
		t.Errorf("settings %v %v %v", *f.prPolicy, f.deleteOnMerge, f.labels)
	}
	if r["workerUrl"] != workerURL || r["registered"] != true || r["admin"] != true || r["repo"] != "github.com/o/app" {
		t.Errorf("result %v", r)
	}
	for _, k := range []string{"set", "executionRepo", "variables", "secret", "forkPrApproval", "files", "install", "cleanupPr"} {
		if _, ok := r[k]; ok {
			t.Errorf("result key %s: %v", k, r)
		}
	}
	checks := itemChecks(t, r)
	for id, c := range checks {
		if !c.Confirmed {
			t.Errorf("item %s not confirmed: %+v", id, c)
		}
	}
	if checks[registerItem].State != stateRegister || checks["worker"].State != "found: "+workerURL || checks[oldItem].State != "none on main" {
		t.Errorf("states %+v", checks)
	}
	// A run again changes nothing.
	f.calls = nil
	p, r, err = runWorker("app")
	if err != nil {
		t.Fatalf("again: %v", err)
	}
	if w := f.writes(); len(w) != 0 {
		t.Errorf("writes again %q", w)
	}
	if len(wf.worker.puts) != 1 {
		t.Errorf("registered again: %v", wf.worker.puts)
	}
	var changing []string
	for _, s := range p.Changes() {
		changing = append(changing, s.ID)
	}
	if !reflect.DeepEqual(changing, []string{registerItem}) {
		t.Errorf("changing again %q", changing)
	}
	if itemChecks(t, r)[registerItem].State != stateNoChange {
		t.Errorf("register again %+v", itemChecks(t, r)[registerItem])
	}
}

func TestInitWorkerDeletesOldWorkflows(t *testing.T) {
	f := newFake("app")
	f.commits["c0"] = map[string]string{"README.md": "hi", issueP: "old issue", jobP: "old job"}
	f.prs = []*fakePR{{number: 3, head: Branch, state: "open"}}
	f.refs[Branch] = "c0"
	stubWorker(t, f)
	p, r, err := runWorker("app")
	if err != nil {
		t.Fatalf("init: %v\n%v", err, r)
	}
	steps := byID(p.Steps)
	for _, path := range []string{issueP, jobP} {
		s := steps["file:"+path]
		if s.Action != "delete" || s.Current != "present" || s.Next != "absent" || s.NoChange {
			t.Errorf("item %+v", s)
		}
	}
	if _, ok := steps["file:"+sharedP]; ok {
		t.Error("an absent file is in the plan")
	}
	if _, ok := steps[oldItem]; ok {
		t.Error("old-workflows item with files present")
	}
	if !slices.ContainsFunc(p.Notes, func(n string) bool { return strings.Contains(n, "earlier init PR #3") }) {
		t.Errorf("notes %q", p.Notes)
	}
	head := f.refs[CleanupBranch]
	files := f.commits[head]
	if len(files) != 1 || files["README.md"] != "hi" || !reflect.DeepEqual(f.parents[head], []string{"c0"}) {
		t.Errorf("branch %s holds %v, parents %v", head, files, f.parents[head])
	}
	if len(f.prs) != 2 || f.prs[1].head != CleanupBranch || r["cleanupPr"] != "https://github.com/o/app/pull/11" {
		t.Errorf("prs %+v, result %v", f.prs, r)
	}
	noFileWrites(t, f)
	for id, c := range itemChecks(t, r) {
		if !c.Confirmed {
			t.Errorf("item %s not confirmed: %+v", id, c)
		}
	}

	// A run again keeps the branch and the PR.
	f.calls = nil
	p, _, err = runWorker("app")
	if err != nil {
		t.Fatalf("again: %v", err)
	}
	if w := f.writes(); len(w) != 0 {
		t.Errorf("writes again %q", w)
	}
	for _, s := range p.Steps {
		if strings.HasPrefix(s.ID, "file:") || s.ID == "branch:"+CleanupBranch || s.ID == "pr" {
			if !s.NoChange {
				t.Errorf("again %+v", s)
			}
		}
	}

	// Deleting the files needs the workflow scope; without it nothing is
	// written.
	f = newFake("app")
	f.commits["c0"] = map[string]string{"README.md": "hi", requestP: "old"}
	f.scopes = strp("repo")
	stubWorker(t, f)
	if _, _, err := runWorker("app"); op.Code(err) != op.CodeScopeMissing || len(f.writes()) != 0 {
		t.Errorf("scope: %v, %q", err, f.writes())
	}
}

func TestInitWorkerNotAdmin(t *testing.T) {
	f := newFake("app")
	f.admin = false
	stubWorker(t, f)
	p, r, err := runWorker("app")
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	var ids []string
	for _, s := range p.Steps {
		ids = append(ids, s.ID)
	}
	if !reflect.DeepEqual(ids, []string{"worker", registerItem}) {
		t.Errorf("items %q", ids)
	}
	if !strings.Contains(p.Notes[0], noAdminSetting) {
		t.Errorf("notes %q", p.Notes)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "/labels") || strings.Contains(c, "/rules") || strings.Contains(c, "/contents/") || strings.Contains(c, "/pulls") {
			t.Errorf("read on a non-admin repository: %q", c)
		}
	}
	if w := f.writes(); !reflect.DeepEqual(w, []string{"REGISTER o/app"}) {
		t.Errorf("writes %q", w)
	}
	link := nibfinapp.InstallURL()
	if r["install"].(map[string]string)["url"] != link || r["admin"] != false {
		t.Errorf("result %v", r)
	}
	notes := r[op.ResultNotes].([]string)
	if !slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "ask an admin of o/app") && strings.Contains(n, link) }) {
		t.Errorf("notes %q", notes)
	}
	if _, ok := r["labels"]; ok {
		t.Errorf("settings read back: %v", r)
	}
}

func TestInitWorkerOtherOwner(t *testing.T) {
	f := newFake("app")
	f.user = "Collab"
	stubWorker(t, f)
	p, r, err := runWorker("app")
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	if !slices.ContainsFunc(p.Notes, func(n string) bool { return strings.Contains(n, "follows once init is applied") }) {
		t.Errorf("plan notes %q", p.Notes)
	}
	notes := r[op.ResultNotes].([]string)
	if r["install"] == nil || !slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "install the Nibfin App on o/app") }) {
		t.Errorf("result %v", r)
	}
}

func TestInitWorkerFailures(t *testing.T) {
	// A Worker that cannot be found: init stops in Plan, before
	// confirmation, and nothing is written.
	for _, code := range []string{op.CodeWorkerMissing, op.CodeWorkerError} {
		f := newFake("app")
		wf := stubWorker(t, f)
		wf.finder.findErr = op.Errorf(code, "no Worker record")
		if _, err := New(Params{Repo: "github.com/o/app", Interact: ia{}}).Plan(context.Background()); op.Code(err) != code {
			t.Errorf("plan: %v", err)
		}
		if _, _, err := runWorker("app"); op.Code(err) != code || len(f.writes()) != 0 || len(wf.worker.puts) != 0 {
			t.Errorf("missing: %v, %q", err, f.writes())
		}
	}

	f := newFake("app")
	wf := stubWorker(t, f)
	wf.worker.statusErr = op.Errorf(op.CodeWorkerError, "NOT_OWNER")
	if _, _, err := runWorker("app"); op.Code(err) != op.CodeWorkerError || len(f.writes()) != 0 {
		t.Errorf("status: %v, %q", err, f.writes())
	}

	// A registration that does not stay is not applied.
	f = newFake("app")
	wf = stubWorker(t, f)
	wf.worker.forget = true
	_, r, err := runWorker("app")
	if op.Code(err) != op.CodeNotApplied || itemChecks(t, r)[registerItem].Confirmed || r["registered"] != false {
		t.Errorf("forgotten: %v %v", err, r)
	}

	// Old files that appear after the plan are reported.
	f = newFake("app")
	stubWorker(t, f)
	o := New(Params{Repo: "github.com/o/app", Interact: ia{}})
	p, err := o.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Apply(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	f.commits["c0"][templates.OldWorkflows()[0]] = "old"
	if _, err := o.ReadBack(context.Background(), p); op.Code(err) != op.CodeNotApplied {
		t.Errorf("appeared: %v", err)
	}
}
