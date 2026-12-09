package upgrade

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/setup"
)

const (
	newRef       = "ghcr.io/taco3064/nibfin@sha256:new"
	latestCommit = "1111111111111111111111111111111111111111"
	behindCommit = "2222222222222222222222222222222222222222"
)

// fakeWorker is one Worker.
type fakeWorker struct {
	url    string
	id     int64
	login  string
	build  string
	builds []string // later answers of /live, in order
	access setup.Access
	err    error
	// late is how many reads after a deploy still answer the old build.
	late int
	// reads counts the reads of /live; reported is the last build it gave.
	reads    int
	reported string
	// onRead, when set, answers the read with this number instead.
	onRead func(ctx context.Context, n int) (string, error)
}

func (w *fakeWorker) URL() string        { return w.url }
func (w *fakeWorker) OwnerID() int64     { return w.id }
func (w *fakeWorker) OwnerLogin() string { return w.login }
func (w *fakeWorker) Build(ctx context.Context) (string, error) {
	w.reads++
	if w.onRead != nil {
		return w.onRead(ctx, w.reads)
	}
	b := w.build
	w.reported = b
	if len(w.builds) > 0 {
		w.build, w.builds = w.builds[0], w.builds[1:]
	}
	return b, w.err
}
func (w *fakeWorker) Access(context.Context) (setup.Access, error) { return w.access, nil }

// fakeNibfinHost is this host's nibfin-host.
type fakeNibfinHost struct {
	worker  string
	image   string
	present bool
	pulls   int
	applied []string
	failRB  error
	// removed is a nibfin-host runner remove took to 0 slots.
	removed bool
}

func (h *fakeNibfinHost) Worker() string   { return h.worker }
func (h *fakeNibfinHost) Describe() string { return "fake host" }
func (h *fakeNibfinHost) Installed() bool  { return !h.removed }
func (h *fakeNibfinHost) ImagePresent(context.Context, string) (bool, error) {
	return h.present, nil
}
func (h *fakeNibfinHost) Pull(context.Context, string) error { h.pulls++; h.present = true; return nil }
func (h *fakeNibfinHost) Plan(_ context.Context, ref string) ([]op.Step, error) {
	return []op.Step{{ID: "service", Action: "restart", Target: "nibfin-host-42.service", NoChange: h.image == ref}}, nil
}
func (h *fakeNibfinHost) Apply(_ context.Context, steps []op.Step) error {
	for _, s := range steps {
		h.applied = append(h.applied, s.ID)
	}
	h.image = newRef
	return nil
}
func (h *fakeNibfinHost) ReadBack(_ context.Context, checks *op.Checks, r op.Result) error {
	checks.Set(op.Step{ID: "service", Action: "restart", Target: "nibfin-host-42.service"}, h.image == newRef, h.image, "old image")
	return h.failRB
}

// fakeRedeployer redeploys by setting the Worker's build.
type fakeRedeployer struct {
	present bool
	pulls   int
	signIns int
	closed  int
	deploys []string
}

func (r *fakeRedeployer) Present(context.Context) (bool, error) { return r.present, nil }
func (r *fakeRedeployer) Pull(context.Context) error            { r.pulls++; r.present = true; return nil }
func (r *fakeRedeployer) SignIn(context.Context) error          { r.signIns++; return nil }
func (r *fakeRedeployer) Deploy(_ context.Context, w workerRef) error {
	r.deploys = append(r.deploys, w.URL())
	f := w.(*fakeWorker)
	answers := append(slices.Repeat([]string{f.build}, f.late), latestCommit)
	f.build, f.builds = answers[0], answers[1:]
	return nil
}
func (r *fakeRedeployer) Close(context.Context) { r.closed++ }

type fakeSide struct {
	setUp    bool
	accErr   error
	host     *fakeNibfinHost
	records  []workerRef
	invalid  []string
	recErr   error
	at       map[string]*fakeWorker
	gaps     map[string]setup.Gaps
	rd       *fakeRedeployer
	recReads int
	rdNames  []string
	rdRefs   []string // the image each redeployer deploys from
}

func (s *fakeSide) Account(context.Context) (caller, bool, error) {
	return caller{ID: 42, Login: "Octo"}, s.setUp, s.accErr
}
func (s *fakeSide) Host(context.Context, int64) (nibfinHost, error) {
	if s.host == nil {
		return nil, nil
	}
	return s.host, nil
}
func (s *fakeSide) Records(context.Context) ([]workerRef, []string, error) {
	s.recReads++
	return s.records, s.invalid, s.recErr
}
func (s *fakeSide) WorkerAt(_ context.Context, url string) (workerRef, error) {
	w, ok := s.at[url]
	if !ok {
		return nil, op.Errorf(op.CodeGitHubAPIFailed, "unknown %s", url)
	}
	return w, nil
}
func (s *fakeSide) Gaps(_ context.Context, w workerRef, _ setup.Access) (setup.Gaps, error) {
	return s.gaps[w.URL()], nil
}
func (s *fakeSide) Redeployer(ref, name string, _ Params) redeployer {
	s.rdRefs = append(s.rdRefs, ref)
	s.rdNames = append(s.rdNames, name)
	return s.rd
}

func useSide(t *testing.T, s *fakeSide) {
	t.Helper()
	if s.rd == nil {
		s.rd = &fakeRedeployer{present: true}
	}
	oldSide, oldLatest, oldPoll, oldWait := newSide, latestImage, buildPoll, buildWait
	buildPoll, buildWait = time.Millisecond, 100*time.Millisecond
	newSide = func() (side, error) { return s, nil }
	latestImage = func(context.Context) (string, string, error) { return newRef, latestCommit, nil }
	t.Cleanup(func() { newSide, latestImage, buildPoll, buildWait = oldSide, oldLatest, oldPoll, oldWait })
}

func ownerAccess() setup.Access {
	return setup.Access{Owner: true, Key: "usable", Slug: "nibfin-octo", Installed: true}
}

// confirm accepts every plan and records that it was asked.
type confirm struct {
	asked bool
	plan  op.Plan
}

func (c *confirm) Confirm(p op.Plan) (bool, error) { c.asked, c.plan = true, p; return true, nil }

func runHosted(t *testing.T, p Params) (*confirm, op.Plan, op.Result, error) {
	t.Helper()
	c := &confirm{}
	pl, r, err := op.Run(context.Background(), New(p), c)
	return c, pl, r, err
}

func TestHostedUpToDateWritesNothing(t *testing.T) {
	w := &fakeWorker{url: "https://w", id: 42, login: "Octo", build: latestCommit, access: ownerAccess()}
	h := &fakeNibfinHost{worker: "https://w", image: newRef, present: true}
	s := &fakeSide{setUp: true, host: h, records: []workerRef{w}}
	useSide(t, s)
	c, p, r, err := runHosted(t, Params{})
	if err != nil || c.asked || !p.ReadOnly || len(p.Changes()) != 0 || len(h.applied) != 0 || s.rd.signIns != 0 {
		t.Fatalf("up to date: %v asked %v plan %+v", err, c.asked, p)
	}
	ws := r["workers"].([]map[string]any)
	if len(ws) != 1 || ws[0]["current"] != true || ws[0]["owner"] != true {
		t.Errorf("workers %v", ws)
	}
	if w.reads != 1 {
		t.Errorf("current Worker read %d times", w.reads)
	}
}

func TestHostedNewImageAndWorkerBehind(t *testing.T) {
	w := &fakeWorker{url: "https://w", id: 42, login: "Octo", build: behindCommit, access: ownerAccess()}
	org := &fakeWorker{url: "https://o", id: 77, login: "acme", build: "", access: setup.Access{}}
	h := &fakeNibfinHost{worker: "https://o", image: "old"}
	s := &fakeSide{setUp: true, host: h, records: []workerRef{w}, at: map[string]*fakeWorker{"https://o": org}}
	useSide(t, s)
	c, p, r, err := runHosted(t, Params{Repo: "o/r"})
	if err != nil {
		t.Fatalf("upgrade: %v %v", err, r)
	}
	var ids []string
	for _, st := range p.Steps {
		ids = append(ids, st.ID)
	}
	if strings.Join(ids, " ") != "image service login:cloudflare worker:42" || !c.asked {
		t.Errorf("plan %v", ids)
	}
	notes := strings.Join(p.Notes, "\n")
	for _, want := range []string{"-R o/r is not used", "https://o is behind (build not reported", "ask its owner acme"} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes lack %q: %s", want, notes)
		}
	}
	if strings.Contains(notes, "Actions runners") {
		t.Errorf("Actions runner note: %s", notes)
	}
	if h.pulls != 1 || len(h.applied) != 1 || s.rd.signIns != 1 || s.rd.closed != 1 || strings.Join(s.rd.deploys, ",") != "https://w" || org.build != "" {
		t.Errorf("host %+v rd %+v", h, s.rd)
	}
	for _, it := range r[op.ResultItems].([]op.Check) {
		if !it.Confirmed {
			t.Errorf("item %+v", it)
		}
	}
	if s.rdNames[0] != "nibfin-upgrade-42" {
		t.Errorf("box %v", s.rdNames)
	}
	// With nibfin-host the redeploy still uses the latest image, not the one
	// the host runs.
	if !slices.Equal(s.rdRefs, []string{newRef}) {
		t.Errorf("redeployed from %v", s.rdRefs)
	}
}

func TestHostedOrgAdminWithoutHost(t *testing.T) {
	org := &fakeWorker{url: "https://o", id: 77, login: "acme", build: behindCommit, access: ownerAccess()}
	s := &fakeSide{records: []workerRef{org}, invalid: []string{"the record nibfin-worker-5.json is not usable"}, rd: &fakeRedeployer{}}
	useSide(t, s)
	_, p, r, err := runHosted(t, Params{Repo: "o/r"})
	if err != nil {
		t.Fatalf("upgrade: %v %v", err, r)
	}
	if s.recReads != 1 {
		t.Errorf("records read %d times", s.recReads)
	}
	if st, _ := findStep(p.Steps, idImage); st.NoChange || s.rd.pulls != 1 || len(s.rd.deploys) != 1 {
		t.Errorf("plan %+v rd %+v", p.Steps, s.rd)
	}
	// Without nibfin-host the redeployer that pulls the image is the one
	// that deploys, from the latest image.
	if !slices.Equal(s.rdRefs, []string{newRef}) {
		t.Errorf("redeployed from %v", s.rdRefs)
	}
	notes := strings.Join(p.Notes, "\n")
	if !strings.Contains(notes, "no nibfin-host for Octo") || !strings.Contains(notes, "nibfin-worker-5.json is not usable; that Worker is skipped") {
		t.Errorf("notes %s", notes)
	}
	// Current: no host items and no image pull.
	org.access = ownerAccess()
	s.rd = &fakeRedeployer{}
	_, p, _, err = runHosted(t, Params{})
	if _, ok := findStep(p.Steps, idImage); err != nil || ok || s.rd.pulls != 0 || !p.ReadOnly {
		t.Errorf("current org: %v %+v", err, p)
	}
}

func TestHostedPermissions(t *testing.T) {
	w := &fakeWorker{url: "https://w", id: 42, login: "Octo", build: latestCommit, access: ownerAccess()}
	s := &fakeSide{setUp: true, records: []workerRef{w}, gaps: map[string]setup.Gaps{
		"https://w": {App: []string{"workflows: write"}, Install: []string{"issues: write"}, Settings: "https://github.com/settings/apps/nibfin-octo/permissions", Approve: "https://github.com/settings/installations"},
	}}
	useSide(t, s)
	c, p, r, err := runHosted(t, Params{})
	if op.Code(err) != op.CodeNotApplied || c.asked || !p.ReadOnly || len(p.Changes()) != 2 {
		t.Fatalf("permissions: %v %+v", err, p)
	}
	if p.Confirm {
		t.Errorf("blocked-only plan asks to confirm")
	}
	codes := map[string]string{}
	for _, st := range p.Changes() {
		if st.Blocked == nil || st.Blocked.Next == "" {
			t.Fatalf("change without a code and next step: %+v", st)
		}
		codes[st.ID] = st.Blocked.Code + " " + st.Blocked.Next
	}
	if c := codes["app-permissions:42"]; !strings.HasPrefix(c, op.CodeAppPermissionsMissing+" open https://github.com/settings/apps/nibfin-octo/permissions") {
		t.Errorf("app item %q", c)
	}
	if c := codes["approve:42"]; !strings.HasPrefix(c, op.CodeInstallationNotApproved+" open https://github.com/settings/installations") {
		t.Errorf("approve item %q", c)
	}
	links := r["links"].([]string)
	if len(links) != 2 || links[0] != "https://github.com/settings/apps/nibfin-octo/permissions" {
		t.Errorf("links %v", links)
	}
	for _, it := range r[op.ResultItems].([]op.Check) {
		if it.Confirmed {
			t.Errorf("manual item confirmed: %+v", it)
		}
	}
	// Done by the owner: confirmed.
	s.gaps = map[string]setup.Gaps{"https://w": {Unknown: "the App is not installed"}}
	_, p, r, err = runHosted(t, Params{})
	if err != nil || len(p.Changes()) != 0 || !strings.Contains(strings.Join(p.Notes, " "), "unknown: the App is not installed") {
		t.Errorf("no gaps: %v %+v", err, p)
	}
}

func TestHostedPermissionsWithImageChange(t *testing.T) {
	w := &fakeWorker{url: "https://w", id: 42, login: "Octo", build: latestCommit, access: ownerAccess()}
	h := &fakeNibfinHost{worker: "https://w", image: "old"}
	s := &fakeSide{setUp: true, host: h, records: []workerRef{w}, gaps: map[string]setup.Gaps{
		"https://w": {App: []string{"workflows: write"}, Install: []string{"issues: write"}, Settings: "https://github.com/settings/apps/nibfin-octo/permissions", Approve: "https://github.com/settings/installations"},
	}}
	useSide(t, s)
	c, p, _, _ := runHosted(t, Params{})
	if p.ReadOnly || !p.Confirm || !c.asked {
		t.Fatalf("mixed plan must confirm: readOnly=%v confirm=%v asked=%v", p.ReadOnly, p.Confirm, c.asked)
	}
	blocked := 0
	for _, st := range p.Changes() {
		if st.Blocked != nil {
			blocked++
		}
	}
	if blocked != 2 {
		t.Errorf("blocked changes = %d, want 2: %+v", blocked, p.Steps)
	}
	if h.pulls != 1 || len(h.applied) == 0 {
		t.Errorf("the appliable change was not applied: %+v", h)
	}
	for _, id := range h.applied {
		if strings.HasPrefix(id, "app-permissions:") || strings.HasPrefix(id, "approve:") {
			t.Errorf("blocked item applied: %v", h.applied)
		}
	}
}

func TestHostedStops(t *testing.T) {
	ctx := context.Background()
	s := &fakeSide{}
	useSide(t, s)
	p := Params{Repo: "o/r"}
	// No nibfin-host, setup or record: there is nothing to upgrade.
	_, err := New(p).Plan(ctx)
	if op.Code(err) != op.CodeWorkerMissing {
		t.Fatalf("nothing set up: %v", err)
	}
	for _, want := range []string{"Octo", "gh nibfin setup", "gh nibfin runner add"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q lacks %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "profile") {
		t.Errorf("names a profile: %v", err)
	}
	// A gist listing error keeps its code.
	for _, code := range []string{op.CodeScopeMissing, op.CodeGitHubAPIFailed} {
		s.recErr = op.Errorf(code, "gists; run gh auth refresh -s gist")
		if _, err := New(p).Plan(ctx); op.Code(err) != code || !strings.Contains(err.Error(), "gh auth refresh -s gist") {
			t.Errorf("%s: %v", code, err)
		}
	}
	s.recErr = nil
	s.accErr = op.Errorf(op.CodeAuthUnavailable, "no login")
	if _, err := New(p).Plan(ctx); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("no login: %v", err)
	}
	if s.rd.pulls != 0 || s.rd.signIns != 0 || len(s.rd.deploys) != 0 {
		t.Errorf("redeployer used: %+v", s.rd)
	}
	newSide = func() (side, error) { return nil, op.Errorf(op.CodeAuthUnavailable, "no client") }
	if _, err := New(p).Plan(ctx); op.Code(err) != op.CodeAuthUnavailable {
		t.Errorf("no client: %v", err)
	}
	o := New(p)
	if err := o.Apply(ctx, op.Plan{}); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("apply first: %v", err)
	}
	if _, err := o.ReadBack(ctx, op.Plan{}); op.Code(err) != op.CodeInvalidArgument {
		t.Errorf("read back first: %v", err)
	}
}

// The items upgrade reports while it plans are its plan's items, and every
// item it changes starts and ends once.
func TestHostedItemsAndProgress(t *testing.T) {
	w := &fakeWorker{url: "https://w", id: 42, login: "Octo", build: behindCommit, access: ownerAccess()}
	h := &fakeNibfinHost{worker: "https://w", image: "old"}
	useSide(t, &fakeSide{setUp: true, host: h, records: []workerRef{w}})
	var checks []string
	var checked []op.Step
	var events []string
	ctx := op.WithPlanProgress(context.Background(), func(e op.PlanEvent) {
		if e.Kind == op.PlanChecking {
			checks = append(checks, e.Check)
		} else {
			checked = append(checked, e.Steps...)
		}
	})
	ctx = op.WithProgress(ctx, func(e op.Event) { events = append(events, e.Phase+" "+e.ID) })
	p, _, err := op.Run(ctx, New(Params{}), &confirm{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(checked, p.Steps) {
		t.Errorf("checked items differ from the plan:\nchecked %+v\nplan    %+v", checked, p.Steps)
	}
	if len(checks) == 0 || checks[0] != "gh account" {
		t.Errorf("checks %q", checks)
	}
	for _, id := range []string{idImage, idLogin, "worker:42"} {
		if !slices.Contains(events, "started "+id) || !slices.Contains(events, "done "+id) {
			t.Errorf("item %s has no progress: %q", id, events)
		}
	}
}

func TestHostedFailedItem(t *testing.T) {
	w := &fakeWorker{url: "https://w", id: 42, login: "Octo", build: behindCommit, access: ownerAccess()}
	s := &fakeSide{setUp: true, records: []workerRef{w}}
	useSide(t, s)
	newSide = func() (side, error) {
		return &rdSide{fakeSide: s, rd: refusedDeploy{&fakeRedeployer{present: true}}}, nil
	}
	var failed []string
	ctx := op.WithProgress(context.Background(), func(e op.Event) {
		if e.Phase == op.PhaseFailed {
			failed = append(failed, e.ID+" "+e.Code)
		}
	})
	_, _, err := op.Run(ctx, New(Params{}), &confirm{})
	if op.Code(err) != op.CodeCloudflareAPIFailed || !slices.Equal(failed, []string{"worker:42 " + op.CodeCloudflareAPIFailed}) {
		t.Errorf("err %v, failed %q", err, failed)
	}
}

// refusedDeploy fails every deploy.
type refusedDeploy struct{ *fakeRedeployer }

func (refusedDeploy) Deploy(context.Context, workerRef) error {
	return op.Errorf(op.CodeCloudflareAPIFailed, "refused")
}

func TestHostedGistScopeWithHost(t *testing.T) {
	w := &fakeWorker{url: "https://w", id: 42, login: "Octo", build: latestCommit, access: ownerAccess()}
	h := &fakeNibfinHost{worker: "https://w", image: newRef, present: true}
	s := &fakeSide{host: h, recErr: op.Errorf(op.CodeScopeMissing, "no gist"), at: map[string]*fakeWorker{"https://w": w}}
	useSide(t, s)
	_, p, _, err := runHosted(t, Params{})
	if err != nil || !strings.Contains(strings.Join(p.Notes, " "), "only this host's Worker is checked") {
		t.Errorf("host Worker only: %v %+v", err, p.Notes)
	}
	// Without a host the set would be empty: stop with the code.
	s.host, s.setUp = nil, true
	if _, _, _, err := runHosted(t, Params{}); op.Code(err) != op.CodeScopeMissing {
		t.Errorf("no Workers: %v", err)
	}
	// A Worker that cannot be read stops.
	s.host, s.recErr = h, nil
	w.err = op.Errorf(op.CodeWorkerError, "down")
	if _, _, _, err := runHosted(t, Params{}); op.Code(err) != op.CodeWorkerError {
		t.Errorf("Worker down: %v", err)
	}
	// A host Worker without an owner on GitHub stops.
	w.err = nil
	h.worker = "https://gone"
	if _, _, _, err := runHosted(t, Params{}); op.Code(err) != op.CodeGitHubAPIFailed {
		t.Errorf("unknown Worker: %v", err)
	}
}

func TestHostedReadBackFailures(t *testing.T) {
	w := &fakeWorker{url: "https://w", id: 42, login: "Octo", build: behindCommit, builds: []string{behindCommit, behindCommit}, access: ownerAccess()}
	rd := &failingDeploy{fakeRedeployer: &fakeRedeployer{present: true}}
	s := &fakeSide{setUp: true, records: []workerRef{w}}
	useSide(t, s)
	s.rd = rd.fakeRedeployer
	newSide = func() (side, error) { return &rdSide{fakeSide: s, rd: rd}, nil }
	_, _, r, err := runHosted(t, Params{})
	if op.Code(err) != op.CodeNotApplied || r == nil || !strings.Contains(err.Error(), "Nibfin Worker https://w") {
		t.Errorf("Worker still behind: %v", err)
	}
	h := &fakeNibfinHost{worker: "https://w", image: "old", failRB: op.Errorf(op.CodeNotApplied, "old")}
	w.build, w.builds = latestCommit, nil
	s.host = h
	newSide = func() (side, error) { return s, nil }
	if _, _, _, err := runHosted(t, Params{}); op.Code(err) != op.CodeNotApplied {
		t.Errorf("host read back: %v", err)
	}
}

// failingDeploy deploys nothing.
type failingDeploy struct{ *fakeRedeployer }

func (failingDeploy) Deploy(context.Context, workerRef) error { return nil }

type rdSide struct {
	*fakeSide
	rd redeployer
}

func (s *rdSide) Redeployer(string, string, Params) redeployer { return s.rd }

func TestHostedRemovedHostIsNotInstalledAgain(t *testing.T) {
	w := &fakeWorker{url: "https://w", id: 42, login: "Octo", build: latestCommit, access: ownerAccess()}
	h := &fakeNibfinHost{worker: "https://w", image: "old", removed: true}
	s := &fakeSide{host: h, at: map[string]*fakeWorker{"https://w": w}}
	useSide(t, s)
	c, p, _, err := runHosted(t, Params{})
	if err != nil || c.asked || !p.ReadOnly || len(p.Steps) != 0 || len(h.applied) != 0 || h.pulls != 0 {
		t.Errorf("removed host: %v %+v", err, p)
	}
	if !strings.Contains(strings.Join(p.Notes, " "), "no nibfin-host for Octo") {
		t.Errorf("notes %v", p.Notes)
	}
}

// gapsAfter answers the permission comparison: while the Worker answers with
// its older build it reports nothing, with the new one the installation lacks
// one permission.
type gapsAfter struct{ *fakeSide }

func (s *gapsAfter) Gaps(_ context.Context, w workerRef, _ setup.Access) (setup.Gaps, error) {
	if w.(*fakeWorker).reported != latestCommit {
		return setup.Gaps{Unknown: "the Nibfin Worker does not report the installation's permissions", Approve: "https://github.com/settings/installations"}, nil
	}
	return setup.Gaps{Install: []string{"issues: write"}, Approve: "https://github.com/settings/installations"}, nil
}

func TestHostedApprovalAfterRedeploy(t *testing.T) {
	for name, late := range map[string]int{"new build at once": 0, "late build": 3} {
		t.Run(name, func(t *testing.T) {
			w := &fakeWorker{url: "https://w", id: 42, login: "Octo", build: behindCommit, access: ownerAccess(), late: late}
			s := &fakeSide{setUp: true, records: []workerRef{w}}
			useSide(t, s)
			buildWait = time.Minute
			g := &gapsAfter{s}
			newSide = func() (side, error) { return g, nil }
			_, p, r, err := runHosted(t, Params{})
			if op.Code(err) != op.CodeNotApplied || !strings.Contains(err.Error(), "installation's approval") {
				t.Fatalf("after redeploy: %v", err)
			}
			if _, ok := findStep(p.Steps, "approve:42"); ok {
				t.Error("approval planned before the Worker reported it")
			}
			links, _ := r["links"].([]string)
			if len(links) != 1 || links[0] != "https://github.com/settings/installations" {
				t.Errorf("links %v", r["links"])
			}
			found := false
			for _, c := range r[op.ResultItems].([]op.Check) {
				found = found || c.ID == "approve:42" && !c.Confirmed
			}
			if !found {
				t.Errorf("items %v", r[op.ResultItems])
			}
		})
	}
}

func TestHostedLateBuild(t *testing.T) {
	w := &fakeWorker{url: "https://w", id: 42, login: "Octo", build: behindCommit, access: ownerAccess(), late: 3}
	s := &fakeSide{setUp: true, records: []workerRef{w}}
	useSide(t, s)
	buildWait = time.Minute
	_, _, r, err := runHosted(t, Params{})
	if err != nil || len(s.rd.deploys) != 1 {
		t.Fatalf("late build: %v, deploys %v", err, s.rd.deploys)
	}
	if it := workerItem(t, r, "worker:42"); !it.Confirmed || it.State != latestCommit {
		t.Errorf("item %+v", it)
	}
	// Once in the plan, then until the new build and no further.
	if w.reads != 5 {
		t.Errorf("read %d times", w.reads)
	}
}

// Workers that never report the new build share one limit. The second is
// still read once after the first used it up.
func TestHostedBuildNeverAppears(t *testing.T) {
	never := func(context.Context, int) (string, error) { return behindCommit, nil }
	w := &fakeWorker{url: "https://w", id: 42, login: "Octo", access: ownerAccess(), onRead: never}
	o := &fakeWorker{url: "https://o", id: 77, login: "acme", access: ownerAccess(), onRead: never}
	s := &fakeSide{setUp: true, records: []workerRef{w, o}}
	useSide(t, s)
	_, _, r, err := runHosted(t, Params{})
	if op.Code(err) != op.CodeNotApplied || !strings.Contains(err.Error(), "https://w") || !strings.Contains(err.Error(), "https://o") {
		t.Fatalf("never appears: %v", err)
	}
	for _, id := range []string{"worker:42", "worker:77"} {
		if it := workerItem(t, r, id); it.Confirmed || it.State != behindCommit {
			t.Errorf("item %+v", it)
		}
	}
	// One read of each is the plan's. A pause that ends together with the
	// limit may add one more read of the second.
	if w.reads < 3 || o.reads < 2 || o.reads > 3 {
		t.Errorf("reads %d and %d", w.reads, o.reads)
	}
}

// How a repeated read ends the wait: cut off by the limit it keeps the last
// build, while a failure of the Worker and a cancelled command keep their code.
func TestHostedRepeatedReadEnds(t *testing.T) {
	for name, tc := range map[string]struct {
		wait time.Duration
		read func(ctx context.Context, cancel func()) error
		code string
	}{
		"limit": {100 * time.Millisecond, func(ctx context.Context, _ func()) error {
			<-ctx.Done()
			return op.Errorf(op.CodeCancelled, "cancelled")
		}, op.CodeNotApplied},
		"Worker error": {time.Minute, func(context.Context, func()) error {
			return op.Errorf(op.CodeWorkerError, "down")
		}, op.CodeWorkerError},
		"cancelled": {time.Minute, func(ctx context.Context, cancel func()) error {
			cancel()
			<-ctx.Done()
			return op.Errorf(op.CodeCancelled, "cancelled")
		}, op.CodeCancelled},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			w := &fakeWorker{url: "https://w", id: 42, login: "Octo", access: ownerAccess()}
			w.onRead = func(ctx context.Context, n int) (string, error) {
				if n < 3 { // the plan's read and the first one after the deploy
					return behindCommit, nil
				}
				return "", tc.read(ctx, cancel)
			}
			useSide(t, &fakeSide{setUp: true, records: []workerRef{w}})
			buildWait = tc.wait
			_, _, err := op.Run(ctx, New(Params{}), &confirm{})
			if op.Code(err) != tc.code || w.reads != 3 {
				t.Errorf("got %v after %d reads, want %s", err, w.reads, tc.code)
			}
		})
	}
}

func workerItem(t *testing.T, r op.Result, id string) op.Check {
	t.Helper()
	items, _ := r[op.ResultItems].([]op.Check)
	for _, it := range items {
		if it.ID == id {
			return it
		}
	}
	t.Fatalf("no item %s in %v", id, items)
	return op.Check{}
}
