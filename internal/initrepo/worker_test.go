package initrepo

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/templates"
)

const (
	installation = int64(5)
	joinKeyItem  = "host-key:5"
)

var workerURL = nibfinapp.Current().WorkerURL

// fakeWorker is the shared Worker. It records its reads and registrations in
// the fake GitHub calls, so their order against GitHub writes can be checked.
type fakeWorker struct {
	gh *fakeGitHub
	// needAuth refuses every call that cannot reach a person, until one does.
	needAuth  bool
	uncovered bool
	coverErr  error
	reposErr  error
	repos     []string
	puts      []string
	forget    bool // a registration that does not stay
}

func (w *fakeWorker) authorize(o appauth.IO) error {
	if !w.needAuth {
		return nil
	}
	if o.Terminal == nil && o.Interact == nil {
		return appauth.ErrNeeded
	}
	w.needAuth = false
	return nil
}

func (w *fakeWorker) Covered(_ context.Context, o appauth.IO, _ string) (int64, bool, error) {
	if err := w.authorize(o); err != nil {
		return 0, false, err
	}
	w.gh.calls = append(w.gh.calls, "GET INSTALLED")
	if w.uncovered {
		return 0, false, w.coverErr
	}
	return installation, true, w.coverErr
}

func (w *fakeWorker) Repos(_ context.Context, o appauth.IO, _ int64) ([]string, error) {
	if err := w.authorize(o); err != nil {
		return nil, err
	}
	return slices.Clone(w.repos), w.reposErr
}

func (w *fakeWorker) Register(_ context.Context, o appauth.IO, _ int64, owner, name string) error {
	if err := w.authorize(o); err != nil {
		return err
	}
	w.gh.calls = append(w.gh.calls, "REGISTER "+owner+"/"+name)
	w.puts = append(w.puts, owner+"/"+name)
	if !w.forget {
		w.repos = append(w.repos, owner+"/"+name)
	}
	return nil
}

// fakeStation is the station of this machine; absent, it has no items.
type fakeStation struct {
	gh      *fakeGitHub
	present bool
	joined  bool
	// installations are the installations it was asked to join.
	installations []int64
	installation  int64
	failReadBack  error
	notes         []string
	steps         []op.Step
}

func (j *fakeStation) Plan(context.Context) ([]op.Step, error) {
	j.steps = nil
	j.installations = append(j.installations, j.installation)
	switch {
	case !j.present:
	case j.installation == 0:
		j.steps = []op.Step{{ID: op.StationItem, Action: "serve the installation", Target: "nibfin-host", AfterStart: true}}
	default:
		j.steps = []op.Step{{ID: joinKeyItem, Action: "register host", Target: "box", NoChange: j.joined}}
	}
	return j.steps, nil
}

func (j *fakeStation) Apply(context.Context) error {
	if j.present && !j.joined {
		j.gh.calls = append(j.gh.calls, "JOIN")
		j.joined = true
	}
	return nil
}

func (j *fakeStation) ReadBack(_ context.Context, checks *op.Checks) error {
	checks.Expect(j.steps...)
	for _, s := range j.steps {
		checks.Set(s, j.joined && j.failReadBack == nil, "registered", "not registered")
	}
	return j.failReadBack
}

func (j *fakeStation) State() string {
	if j.present {
		return op.StationJoined
	}
	return op.StationNone
}

func (j *fakeStation) Notes() []string { return j.notes }

type workerFixture struct {
	worker  *fakeWorker
	station *fakeStation
}

// stubWorker is stub with a shared Worker that covers the repository, on a
// machine without a station.
func stubWorker(t *testing.T, f *fakeGitHub) *workerFixture {
	t.Helper()
	stub(t, f)
	wf := &workerFixture{worker: &fakeWorker{gh: f}, station: &fakeStation{gh: f}}
	oldWorker, oldJoin := newWorker, newJoin
	t.Cleanup(func() { newWorker, newJoin = oldWorker, oldJoin })
	newWorker = func(appauth.GitHub) sharedWorker { return wf.worker }
	newJoin = func(_, installation int64, _ *op.Terminal, _ op.Interactor) stationJoin {
		wf.station.installation = installation
		return wf.station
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
	// The App does not cover the repository: init stops in Plan with the
	// install link, before any write.
	for _, admin := range []bool{true, false} {
		f := newFake("app")
		f.admin = admin
		wf := stubWorker(t, f)
		wf.worker.uncovered = true
		_, _, err := runWorker("app")
		if op.Code(err) != op.CodeAppNotInstalled || !strings.Contains(err.Error(), nibfinapp.InstallURL()) || len(f.writes()) != 0 || len(wf.worker.puts) != 0 {
			t.Errorf("admin %v: %v, writes %q", admin, err, f.writes())
		}
		if strings.Contains(err.Error(), "ask an admin") == admin {
			t.Errorf("admin %v: %v", admin, err)
		}
	}

	// Another host stops before any write.
	f := newFake("app")
	stubWorker(t, f)
	newClient = func(string) (Client, error) { return f, nil }
	_, _, err := op.Run(context.Background(), New(Params{Repo: "ghe.example.com/o/app"}), yes{})
	if op.Code(err) != op.CodeInvalidArgument || !strings.Contains(err.Error(), "github.com") || len(f.writes()) != 0 {
		t.Errorf("other host: %v, %q", err, f.calls)
	}
}

// Without a usable token the plan holds the authorization and the items that
// depend on the installation, which Apply reads once it has it.
func TestInitWorkerAuthorizes(t *testing.T) {
	f := newFake("app")
	wf := stubWorker(t, f)
	wf.worker.needAuth, wf.station.present = true, true
	p, r, err := runWorker("app")
	if err != nil {
		t.Fatalf("init: %v\n%v", err, r)
	}
	steps := byID(p.Steps)
	for _, id := range []string{loginItem, registerItem, op.StationItem} {
		if _, ok := steps[id]; !ok {
			t.Errorf("no item %s in %v", id, allActions(p))
		}
	}
	if !steps[registerItem].AfterStart || !slices.Equal(wf.station.installations, []int64{0, installation}) {
		t.Errorf("plan %+v, joins %v", p.Steps, wf.station.installations)
	}
	checks := itemChecks(t, r)
	for _, id := range []string{loginItem, registerItem, joinKeyItem} {
		if !checks[id].Confirmed {
			t.Errorf("item %s: %+v", id, checks)
		}
	}
	if _, ok := checks[op.StationItem]; ok {
		t.Errorf("placeholder read back: %+v", checks)
	}
}

// The repository is registered before the station joins its installation, and
// a station that does not serve it reads back as not applied.
func TestInitWorkerStation(t *testing.T) {
	f := newFake("app")
	wf := stubWorker(t, f)
	wf.station.present = true
	_, r, err := runWorker("app")
	if err != nil || r["station"] != op.StationJoined || r["installation"] != installation {
		t.Fatalf("init: %v %v", err, r)
	}
	if reg, join := slices.Index(f.calls, "REGISTER o/app"), slices.Index(f.calls, "JOIN"); reg < 0 || join < reg {
		t.Errorf("calls %q", f.calls)
	}
	wf.station.failReadBack = op.Errorf(op.CodeStationMissing, "the station does not serve installation 5")
	if _, _, err := runWorker("app"); op.Code(err) != op.CodeNotApplied {
		t.Errorf("not served: %v", err)
	}
	wf.station.failReadBack = op.Errorf(op.CodeWorkerQuotaExceeded, "quota")
	if _, _, err := runWorker("app"); op.Code(err) != op.CodeWorkerQuotaExceeded {
		t.Errorf("quota: %v", err)
	}
}

func TestInitWorkerFirstRun(t *testing.T) {
	f := newFake("app")
	wf := stubWorker(t, f)
	wf.station.notes = []string{"this machine has no station yet"}
	p, r, err := runWorker("app")
	if err != nil {
		t.Fatalf("init: %v\n%v", err, r)
	}
	steps := byID(p.Steps)
	for _, id := range []string{registerItem, labelItem("scope"), settingItem("merge_method"), oldItem} {
		if _, ok := steps[id]; !ok {
			t.Errorf("no item %s in %v", id, allActions(p))
		}
	}
	for _, s := range p.Steps {
		if strings.HasPrefix(s.ID, "secret:") || strings.HasPrefix(s.ID, "variable:") || s.ID == "fork-approval" || strings.HasPrefix(s.ID, "file:") {
			t.Errorf("item %+v", s)
		}
	}
	if !p.Confirm || !steps[oldItem].NoChange || steps[registerItem].AfterStart {
		t.Errorf("plan %+v", p)
	}
	// A usable token: no authorization and no sign-in item.
	for _, st := range p.Steps {
		if st.ID == "image" || strings.HasPrefix(st.ID, "login:") {
			t.Errorf("item %+v", st)
		}
	}
	for _, n := range p.Notes {
		if strings.Contains(n, "Cloudflare") || strings.Contains(n, "sign-in") {
			t.Errorf("note %q", n)
		}
	}
	if r["station"] != op.StationNone || !slices.ContainsFunc(p.Notes, func(n string) bool { return strings.Contains(n, "no station") }) {
		t.Errorf("station %v, notes %q", r["station"], p.Notes)
	}
	// The installation is checked first: nothing is written before it.
	order := []string{"GET INSTALLED", "REGISTER o/app", "POST repos/o/app/labels", "PATCH repos/o/app", "POST repos/o/app/rulesets"}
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
	if checks[registerItem].State != stateRegister || checks[oldItem].State != "none on main" {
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
	if len(changing) != 0 {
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
	if !reflect.DeepEqual(ids, []string{registerItem}) {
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
	if r["install"] != nil || r["admin"] != false {
		t.Errorf("result %v", r)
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
		t.Fatalf("init: %v %v", err, p.Notes)
	}
	notes := r[op.ResultNotes].([]string)
	link := nibfinapp.InstallURL()
	if r["install"] == nil || !slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, link) }) {
		t.Errorf("result %v", r)
	}
}

func TestInitWorkerFailures(t *testing.T) {
	// A Worker that cannot be read: init stops in Plan, before
	// confirmation, and nothing is written.
	for _, code := range []string{op.CodeWorkerError, op.CodeWorkerQuotaExceeded} {
		f := newFake("app")
		wf := stubWorker(t, f)
		wf.worker.coverErr = op.Errorf(code, "refused")
		if _, _, err := runWorker("app"); op.Code(err) != code || len(f.writes()) != 0 || len(wf.worker.puts) != 0 {
			t.Errorf("covered %s: %v, %q", code, err, f.writes())
		}
		wf.worker.coverErr, wf.worker.reposErr = nil, op.Errorf(code, "refused")
		if _, _, err := runWorker("app"); op.Code(err) != code || len(f.writes()) != 0 || len(wf.worker.puts) != 0 {
			t.Errorf("repos %s: %v, %q", code, err, f.writes())
		}
	}

	// A registration that does not stay is not applied.
	f := newFake("app")
	wf := stubWorker(t, f)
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
