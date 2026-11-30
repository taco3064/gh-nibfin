package initrepo

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/setup"
	"github.com/taco3064/gh-nibfin/internal/templates"
)

const workerURL = "https://nibfin-7.octo.workers.dev"

// fakeFinder is setup's lookup: the image, the Cloudflare sign-in and the
// Worker. It records its calls in the fake GitHub's calls, so their order
// against GitHub's writes can be checked.
type fakeFinder struct {
	gh      *fakeGitHub
	account setup.Account
	present bool
	prepErr error
	findErr error
	names   []string
	w       *fakeWorker
}

func (f *fakeFinder) Prepare(context.Context) (op.Step, error) {
	if f.prepErr != nil {
		return op.Step{}, f.prepErr
	}
	s := op.Step{ID: "image", Action: "pull image", Target: imageRef, Current: "absent", Next: "present"}
	if f.present {
		s.Current, s.NoChange = "present", true
	}
	return s, nil
}

func (f *fakeFinder) Steps() []op.Step {
	return []op.Step{
		{ID: "login:cloudflare", Action: "sign in to", Target: "Cloudflare", Next: "signed in for this run"},
		{ID: "worker", Action: "find", Target: "Nibfin Worker " + f.account.WorkerName(), Next: "found", AfterStart: true},
	}
}

func (f *fakeFinder) Pull(context.Context, op.Step) error {
	f.gh.calls = append(f.gh.calls, "PULL")
	f.present = true
	return nil
}

func (f *fakeFinder) ImagePresent(context.Context) bool { return f.present }

func (f *fakeFinder) Find(_ context.Context, name string) (worker, error) {
	f.gh.calls = append(f.gh.calls, "FIND "+name)
	f.names = append(f.names, name)
	if f.findErr != nil {
		return nil, f.findErr
	}
	return f.w, nil
}

// fakeWorker is the account's Nibfin Worker.
type fakeWorker struct {
	gh        *fakeGitHub
	slug, why string
	statusErr error
	repos     []string
	puts      []string
	forget    bool // a registration that does not stay
}

func (w *fakeWorker) URL() string { return workerURL }

func (w *fakeWorker) AppSlug(context.Context) (string, string, error) {
	return w.slug, w.why, w.statusErr
}

func (w *fakeWorker) Repos(context.Context) ([]string, error) { return slices.Clone(w.repos), nil }

func (w *fakeWorker) Register(_ context.Context, owner, name string) error {
	w.gh.calls = append(w.gh.calls, "REGISTER "+owner+"/"+name)
	w.puts = append(w.puts, owner+"/"+name)
	if !w.forget {
		w.repos = append(w.repos, owner+"/"+name)
	}
	return nil
}

type workerFixture struct {
	fixture
	finder  *fakeFinder
	worker  *fakeWorker
	finders int
}

// stubWorker is stub for an account that ran setup: the App under the
// default slug is the user's.
func stubWorker(t *testing.T, f *fakeGitHub) *workerFixture {
	t.Helper()
	f.appOwner = userID
	wf := &workerFixture{fixture: stub(t, f, &fakeRunners{})}
	wf.worker = &fakeWorker{gh: f, slug: "nibfin-o"}
	wf.finder = &fakeFinder{gh: f, present: true, w: wf.worker}
	old := newFinder
	t.Cleanup(func() { newFinder = old })
	newFinder = func(a setup.Account, term *op.Terminal, ia op.Interactor) finder {
		wf.finders++
		if a.ID() != userID || !strings.EqualFold(a.Login(), f.login()) || term != nil || ia == nil {
			t.Errorf("finder for %s %d, %v %v", a.Login(), a.ID(), term, ia)
		}
		wf.finder.account = a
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

// noOldWrites fails on any write of the earlier path: a file, a Secret, a
// variable, fork PR approval or the init PR.
func noOldWrites(t *testing.T, f *fakeGitHub, fx fixture) {
	t.Helper()
	for _, c := range f.calls {
		if strings.Contains(c, "/actions/") || strings.HasPrefix(c, "GH ") || strings.Contains(c, "/contents/") && !strings.HasPrefix(c, "GET ") {
			t.Errorf("earlier path write %q", c)
		}
	}
	if len(*fx.secrets) != 0 {
		t.Errorf("gh secret set %v", *fx.secrets)
	}
}

func TestInitRoute(t *testing.T) {
	// The default-slug App of the user: the Worker path.
	f := newFake("app")
	wf := stubWorker(t, f)
	p, err := New(Params{Repo: "github.com/o/app", Interact: ia{}}).Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if wf.finders != 1 || !slices.ContainsFunc(p.Steps, func(s op.Step) bool { return s.ID == registerItem }) {
		t.Errorf("worker path not taken: %v", allActions(p))
	}

	// No App, another owner's App, or a 403: the earlier path, unchanged,
	// with its refusals; no lookup.
	for _, tc := range []struct {
		name  string
		set   func(f *fakeGitHub)
		code  string
		inErr string
	}{
		{"no App, no Runners", func(f *fakeGitHub) {}, op.CodeNoRunners, "gh nibfin runner add"},
		{"other owner", func(f *fakeGitHub) { f.appOwner = 12 }, op.CodeNoRunners, "gh nibfin runner add"},
		{"403", func(f *fakeGitHub) { f.appStatus = 403 }, op.CodeNoRunners, "gh nibfin runner add"},
		{"no admin", func(f *fakeGitHub) { f.admin = false }, op.CodeRepoWriteFailed, "init needs admin access to github.com/o/app"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake("app")
			stub(t, f, &fakeRunners{})
			tc.set(f)
			old := newFinder
			t.Cleanup(func() { newFinder = old })
			newFinder = func(setup.Account, *op.Terminal, op.Interactor) finder {
				t.Error("lookup on the earlier path")
				return nil
			}
			_, _, err := run(t)
			if op.Code(err) != tc.code || !strings.Contains(err.Error(), tc.inErr) || len(f.writes()) != 0 {
				t.Errorf("%v, writes %q", err, f.writes())
			}
		})
	}

	// Another GitHub error stops before any write.
	f = newFake("app")
	f.appStatus = 502
	stubWorker(t, f)
	if _, _, err := runWorker("app"); op.Code(err) != op.CodeGitHubAPIFailed || len(f.writes()) != 0 {
		t.Errorf("502: %v, writes %q", err, f.writes())
	}

	// Another host: the earlier path without reading the App.
	f = newFake("app")
	stub(t, f, execRunners())
	newClient = func(string) (Client, error) { return f, nil }
	_, _, err = op.Run(context.Background(), New(Params{Repo: "ghe.example.com/o/app"}), yes{})
	if op.Code(err) != op.CodeRunnerRepoConflict || slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "GET apps/") }) {
		t.Errorf("other host: %v, %q", err, f.calls)
	}
}

func TestInitWorkerFirstRun(t *testing.T) {
	f := newFake("app")
	wf := stubWorker(t, f)
	wf.finder.present = false
	p, r, err := runWorker("app")
	if err != nil {
		t.Fatalf("init: %v\n%v", err, r)
	}
	steps := byID(p.Steps)
	for _, id := range []string{"image", "login:cloudflare", "worker", registerItem, labelItem("scope"), settingItem("merge_method"), oldItem} {
		if _, ok := steps[id]; !ok {
			t.Errorf("no item %s in %v", id, allActions(p))
		}
	}
	for _, s := range p.Steps {
		if strings.HasPrefix(s.ID, "secret:") || strings.HasPrefix(s.ID, "variable:") || s.ID == forkItem || strings.HasPrefix(s.ID, "file:") {
			t.Errorf("earlier path item %+v", s)
		}
	}
	if !p.Confirm || !steps[oldItem].NoChange || !steps[registerItem].AfterStart {
		t.Errorf("plan %+v", p)
	}
	if !slices.ContainsFunc(p.Notes, func(n string) bool { return strings.Contains(n, "Cloudflare device approval") }) {
		t.Errorf("notes %q", p.Notes)
	}
	// The Worker comes first: nothing is written before it is found.
	if wf.finder.names[0] != fmt.Sprintf("nibfin-init-%d-%d", userID, repoID) {
		t.Errorf("container %q", wf.finder.names)
	}
	order := []string{"PULL", "FIND nibfin-init-7-99", "REGISTER o/app", "POST repos/o/app/labels", "PATCH repos/o/app", "POST repos/o/app/rulesets"}
	var got []string
	for _, c := range f.calls {
		if slices.Contains(order, c) && !slices.Contains(got, c) {
			got = append(got, c)
		}
	}
	if !reflect.DeepEqual(got, order) {
		t.Errorf("order %q", got)
	}
	noOldWrites(t, f, wf.fixture)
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
	if checks[registerItem].State != stateRegister || checks["login:cloudflare"].State != stateSignedIn || checks[oldItem].State != "none on main" {
		t.Errorf("states %+v", checks)
	}
	if b, _ := json.Marshal(r); strings.Contains(string(b), token) {
		t.Error("token in the result")
	}

	// A run again changes nothing but signs in again.
	f.calls = nil
	p, r, err = runWorker("app")
	if err != nil {
		t.Fatalf("again: %v", err)
	}
	if w := f.writes(); len(w) != 1 || w[0] != "FIND nibfin-init-7-99" {
		t.Errorf("writes again %q", w)
	}
	if len(wf.worker.puts) != 1 {
		t.Errorf("registered again: %v", wf.worker.puts)
	}
	var changing []string
	for _, s := range p.Changes() {
		changing = append(changing, s.ID)
	}
	if !reflect.DeepEqual(changing, []string{"login:cloudflare", "worker", registerItem}) {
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
	wf := stubWorker(t, f)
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
	noOldWrites(t, wf.fixture.gh, wf.fixture)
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
	if w := f.writes(); len(w) != 1 {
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
	// written and the Worker is not looked up.
	f = newFake("app")
	f.commits["c0"] = map[string]string{"README.md": "hi", requestP: "old"}
	f.scopes = strp("repo")
	wf = stubWorker(t, f)
	if _, _, err := runWorker("app"); op.Code(err) != op.CodeScopeMissing || len(f.writes()) != 0 || len(wf.finder.names) != 0 {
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
	if !reflect.DeepEqual(ids, []string{"image", "login:cloudflare", "worker", registerItem}) {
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
	if w := f.writes(); !reflect.DeepEqual(w, []string{"FIND nibfin-init-7-99", "REGISTER o/app"}) {
		t.Errorf("writes %q", w)
	}
	link := "https://github.com/apps/nibfin-o/installations/new"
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

	// Without a slug the reason is shown, not a guessed link.
	f = newFake("app")
	f.admin = false
	wf := stubWorker(t, f)
	wf.worker.slug, wf.worker.why = "", "the Nibfin Worker does not report its App; run gh nibfin setup to update it"
	_, r, err = runWorker("app")
	if err != nil {
		t.Fatal(err)
	}
	notes = r[op.ResultNotes].([]string)
	if _, ok := r["install"]; ok || !slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "does not report its App") }) {
		t.Errorf("no slug: %v", r)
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
	if !slices.ContainsFunc(p.Notes, func(n string) bool { return strings.Contains(n, "follows after the sign-in") }) {
		t.Errorf("plan notes %q", p.Notes)
	}
	notes := r[op.ResultNotes].([]string)
	if r["install"] == nil || !slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, "install your Nibfin App on o/app") }) {
		t.Errorf("result %v", r)
	}
}

func TestInitWorkerFailures(t *testing.T) {
	// No Worker: nothing in the repository is written.
	f := newFake("app")
	wf := stubWorker(t, f)
	wf.finder.findErr = op.Errorf(op.CodeWorkerMissing, "no Worker")
	if _, _, err := runWorker("app"); op.Code(err) != op.CodeWorkerMissing || len(f.writes()) != 1 {
		t.Errorf("missing: %v, %q", err, f.writes())
	}

	f = newFake("app")
	wf = stubWorker(t, f)
	wf.worker.statusErr = op.Errorf(op.CodeWorkerError, "NOT_OWNER")
	if _, _, err := runWorker("app"); op.Code(err) != op.CodeWorkerError || len(f.writes()) != 1 {
		t.Errorf("status: %v, %q", err, f.writes())
	}

	f = newFake("app")
	wf = stubWorker(t, f)
	wf.finder.prepErr = op.Errorf(op.CodeMachineStopped, "stopped")
	if _, _, err := runWorker("app"); op.Code(err) != op.CodeMachineStopped || len(f.writes()) != 0 {
		t.Errorf("stopped: %v", err)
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
	f.commits["c0"][templates.Files(templates.Execution)[0]] = "old"
	if _, err := o.ReadBack(context.Background(), p); op.Code(err) != op.CodeNotApplied {
		t.Errorf("appeared: %v", err)
	}
}

func TestInitWorkerReportsItsItems(t *testing.T) {
	stubWorker(t, newFake("app"))
	var checked []op.Step
	ctx := op.WithPlanProgress(context.Background(), func(e op.PlanEvent) {
		if e.Kind != op.PlanChecking {
			checked = append(checked, e.Steps...)
		}
	})
	p, err := New(Params{Repo: "github.com/o/app", Interact: ia{}}).Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(checked, p.Steps) {
		t.Errorf("checked items differ from the plan:\nchecked %+v\nplan    %+v", checked, p.Steps)
	}
}
