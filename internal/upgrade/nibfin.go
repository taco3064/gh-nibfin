package upgrade

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/setup"
)

// This file is upgrade for accounts that have run setup (Proposal R5.38–
// R5.40, R5.92, R5.93). It changes no repository: it moves this host's
// nibfin-host to the latest image, redeploys each Worker the caller owns
// that is behind that image's commit, and prints what the App or its
// installation still has to approve. Accounts without setup keep the
// repository upgrade above.

// Params are the inputs of upgrade. Exactly one of Terminal and Interact is
// set by the caller; neither is serialised.
type Params struct {
	// Repo is -R as given. Only the earlier path uses it, through Resolve.
	Repo string `json:"repo,omitempty"`
	// Resolve resolves Repo, or the current directory's repository when it
	// is empty, for the earlier path.
	Resolve func(repo string) (string, error) `json:"-"`
	// Terminal attaches a Cloudflare device login to this TTY.
	Terminal *op.Terminal `json:"-"`
	// Interact receives the Cloudflare sign-in as structured steps.
	Interact op.Interactor `json:"-"`
}

// New is the entry point of upgrade. Its Plan decides the path.
func New(p Params) op.Operation { return &router{p: p} }

// workerRef is one Worker as upgrade uses it (setup.RecordedWorker).
type workerRef interface {
	URL() string
	OwnerID() int64
	OwnerLogin() string
	Build(ctx context.Context) (string, error)
	Access(ctx context.Context) (setup.Access, error)
}

// nibfinHost is this host's nibfin-host part (op.HostUpgradeNibfin).
type nibfinHost interface {
	Worker() string
	// Installed reports whether it has slots, its unit or a running service.
	Installed() bool
	Describe() string
	ImagePresent(ctx context.Context, ref string) (bool, error)
	Pull(ctx context.Context, ref string) error
	Plan(ctx context.Context, ref string) ([]op.Step, error)
	Apply(ctx context.Context, steps []op.Step) error
	ReadBack(ctx context.Context, checks *op.Checks, r op.Result) error
	ActionsRunners(ctx context.Context) (int, error)
}

// redeployer redeploys Workers (setup.Redeployer).
type redeployer interface {
	Present(ctx context.Context) (bool, error)
	Pull(ctx context.Context) error
	SignIn(ctx context.Context) error
	Deploy(ctx context.Context, w workerRef) error
	Close(ctx context.Context)
}

// side is what upgrade reads from GitHub and this host; tests replace it.
type side interface {
	// Account is the gh user and whether setup has run for them.
	Account(ctx context.Context) (caller, bool, error)
	// Host is the user's nibfin-host on this host, nil when there is none.
	Host(ctx context.Context, user int64) (nibfinHost, error)
	// Records are the Workers in the caller's record gist.
	Records(ctx context.Context) ([]workerRef, []string, error)
	// WorkerAt is the Worker a nibfin-host's settings name.
	WorkerAt(ctx context.Context, url string) (workerRef, error)
	// Gaps compares the App and its installation with this version.
	Gaps(ctx context.Context, w workerRef, a setup.Access) (setup.Gaps, error)
	// Redeployer redeploys from ref in the container name.
	Redeployer(ref, name string, p Params) redeployer
}

// newSide is the real side; tests replace it.
var newSide = func() (side, error) {
	gh, err := setup.GitHub()
	if err != nil {
		return nil, err
	}
	return realSide{gh: gh}, nil
}

type realSide struct{ gh setup.RESTClient }

// caller is the current gh user.
type caller struct {
	ID    int64
	Login string
}

func (s realSide) Account(ctx context.Context) (caller, bool, error) {
	a, setUp, err := setup.SetupAccount(ctx, s.gh)
	return caller{ID: a.ID(), Login: a.Login()}, setUp, err
}

func (realSide) Host(ctx context.Context, user int64) (nibfinHost, error) {
	h, found, err := op.FindNibfinHost(ctx, user)
	if err != nil || !found {
		return nil, err
	}
	return h, nil
}

func (s realSide) Records(ctx context.Context) ([]workerRef, []string, error) {
	r, err := setup.ListRecords(ctx, s.gh)
	if err != nil {
		return nil, nil, err
	}
	out := make([]workerRef, len(r.Workers))
	for i, w := range r.Workers {
		out[i] = w
	}
	return out, r.Invalid, nil
}

func (s realSide) WorkerAt(ctx context.Context, url string) (workerRef, error) {
	return setup.WorkerAt(ctx, s.gh, url)
}

func (s realSide) Gaps(ctx context.Context, w workerRef, a setup.Access) (setup.Gaps, error) {
	return w.(setup.RecordedWorker).Gaps(ctx, s.gh, a)
}

func (realSide) Redeployer(ref, name string, p Params) redeployer {
	return realRedeployer{&setup.Redeployer{Ref: ref, Name: name, Terminal: p.Terminal, Interact: p.Interact}}
}

type realRedeployer struct{ *setup.Redeployer }

func (r realRedeployer) Deploy(ctx context.Context, w workerRef) error {
	return r.Redeployer.Deploy(ctx, w.(setup.RecordedWorker))
}

// router takes the nibfin-host path when the caller's nibfin-host is on this
// host, setup has run for them, or their gist holds a Worker record (setup
// --org writes the organization's there); otherwise the repository path. With
// a test profile the repository path is never taken, since its workflow files
// belong to no profile: upgrade stops instead.
type router struct {
	p      Params
	chosen op.Operation
}

// gistNote is the plan note of a gh login that cannot read gists.
const gistNote = "The gh login cannot read your gists, where gh nibfin setup records its Workers; if you ran gh nibfin setup or setup --org, stop here, run gh auth refresh -s gist and run gh nibfin upgrade again."

func (r *router) Plan(ctx context.Context) (op.Plan, error) {
	plan := op.Plan{Operation: "upgrade", Steps: []op.Step{}}
	op.Checking(ctx, "gh account")
	s, err := newSide()
	if err != nil {
		return plan, err
	}
	a, setUp, err := s.Account(ctx)
	if err != nil {
		return plan, err
	}
	h, err := s.Host(ctx, a.ID)
	if err != nil {
		return plan, err
	}
	n := &hosted{p: r.p, s: s, account: a, host: h}
	if h == nil && !setUp {
		op.Checking(ctx, "Nibfin Worker records in your gists")
		workers, invalid, err := s.Records(ctx)
		prof := profile.Name()
		switch {
		case op.Code(err) == op.CodeScopeMissing && prof == "":
			return r.old(ctx, gistNote)
		case err != nil:
			return plan, err
		case len(workers)+len(invalid) == 0 && prof == "":
			return r.old(ctx, "")
		case len(workers)+len(invalid) == 0:
			return plan, op.Errorf(op.CodeWorkerMissing, "the profile %s has no nibfin-host of %s on this machine, no Nibfin App and no Worker record; run gh nibfin setup or gh nibfin runner add first", prof, a.Login)
		}
		n.records, n.invalid, n.read = workers, invalid, true
	}
	r.chosen = n
	return n.Plan(ctx)
}

// old plans the repository path, with note first when it is set.
func (r *router) old(ctx context.Context, note string) (op.Plan, error) {
	repo := r.p.Repo
	if r.p.Resolve != nil {
		var err error
		if repo, err = r.p.Resolve(r.p.Repo); err != nil {
			return op.Plan{Operation: "upgrade", Steps: []op.Step{}}, err
		}
	}
	o := newRepo(op.RepoParams{Repo: repo})
	r.chosen = o
	plan, err := o.Plan(ctx)
	if note != "" {
		plan.Notes = append([]string{note}, plan.Notes...)
		plan.Confirm = true
		plan.ReadOnly = false
	}
	return plan, err
}

func (r *router) Apply(ctx context.Context, p op.Plan) error {
	if r.chosen == nil {
		return op.Errorf(op.CodeInvalidArgument, "upgrade: Apply needs a Plan on the same operation")
	}
	return r.chosen.Apply(ctx, p)
}

func (r *router) ReadBack(ctx context.Context, p op.Plan) (op.Result, error) {
	if r.chosen == nil {
		return nil, op.Errorf(op.CodeInvalidArgument, "upgrade: ReadBack needs a Plan on the same operation")
	}
	return r.chosen.ReadBack(ctx, p)
}

// workerPlan is one Worker as Plan found it.
type workerPlan struct {
	w        workerRef
	build    string
	owner    bool
	access   setup.Access
	redeploy bool
}

// hosted is the nibfin-host path.
type hosted struct {
	p       Params
	s       side
	account caller
	host    nibfinHost
	// run is host when it is installed: it has slots, its unit or a
	// running service. A nibfin-host that runner remove took to 0 slots is
	// not installed again; its Worker is still checked.
	run nibfinHost

	// The records, once read; read is true then.
	records []workerRef
	invalid []string
	read    bool

	ref, commit string
	hostSteps   []op.Step
	workers     []*workerPlan
	rd          redeployer
	signedIn    bool
	steps       []op.Step
	manual      map[string]bool
	notes       []string
	links       []string
}

const (
	idImage = "image"
	idLogin = "login:cloudflare"
)

// container is the temporary container upgrade redeploys Workers in, one per
// account and profile.
func (u *hosted) container() string {
	return "nibfin-upgrade-" + strconv.FormatInt(u.account.ID, 10) + profile.Suffix()
}

func workerStepID(w workerRef) string { return "worker:" + strconv.FormatInt(w.OwnerID(), 10) }

func (u *hosted) Plan(ctx context.Context) (op.Plan, error) {
	plan := op.Plan{Operation: "upgrade", Steps: []op.Step{}}
	op.Checking(ctx, "latest image")
	ref, commit, err := latestImage(ctx)
	if err != nil {
		return plan, err
	}
	u.ref, u.commit = ref, commit
	if u.host != nil && u.host.Installed() {
		u.run = u.host
	}
	u.manual = map[string]bool{}
	if u.p.Repo != "" {
		u.notes = append(u.notes, "upgrade no longer changes repositories for accounts set up with gh nibfin setup; -R "+u.p.Repo+" is not used.")
	}
	if u.run != nil {
		if u.hostSteps, err = u.run.Plan(ctx, ref); err != nil {
			return plan, err
		}
		// With a profile the Actions runners, which belong to none, are not
		// even read.
		if profile.Name() == "" {
			if n, err := u.run.ActionsRunners(ctx); err != nil {
				return plan, err
			} else if n > 0 {
				u.notes = append(u.notes, "The "+strconv.Itoa(n)+" GitHub Actions runners on "+u.run.Describe()+" are left as they are.")
			}
		}
	} else {
		u.notes = append(u.notes, "This machine has no nibfin-host for "+u.account.Login+"; gh nibfin runner add installs one.")
	}
	if err := u.planWorkers(ctx); err != nil {
		return plan, err
	}
	var redeploys []op.Step
	for _, wp := range u.workers {
		if wp.redeploy {
			redeploys = append(redeploys, op.Step{ID: workerStepID(wp.w), Action: "redeploy", Target: "Nibfin Worker " + wp.w.URL(), Detail: "from the image, keeping its settings and secrets", Current: buildName(wp.build), Next: u.commit, AfterStart: true})
		}
	}
	if u.run != nil || len(redeploys) > 0 {
		img := op.Step{ID: idImage, Action: "pull image", Target: ref, Next: "present"}
		present := false
		if u.run != nil {
			present, err = u.run.ImagePresent(ctx, ref)
		} else {
			u.rd = u.s.Redeployer(ref, u.container(), u.p)
			present, err = u.rd.Present(ctx)
		}
		if err != nil {
			return plan, err
		}
		img.Current, img.NoChange = presenceOf(present), present
		u.steps = append(u.steps, img)
	}
	u.steps = append(u.steps, u.hostSteps...)
	if len(redeploys) > 0 {
		if u.rd == nil {
			u.rd = u.s.Redeployer(ref, u.container(), u.p)
		}
		u.steps = append(u.steps, setup.LoginStep())
		u.steps = append(u.steps, redeploys...)
	}
	for _, wp := range u.workers {
		if wp.owner {
			steps, err := u.permissionSteps(ctx, wp)
			if err != nil {
				return plan, err
			}
			u.steps = append(u.steps, steps...)
		}
	}
	op.Checked(ctx, u.steps...)
	plan.Steps = append(plan.Steps, u.steps...)
	plan.Notes = u.notes
	plan.ReadOnly = true
	for _, s := range op.Changes(u.steps) {
		if !u.manual[s.ID] {
			plan.ReadOnly = false
		}
	}
	plan.Confirm = !plan.ReadOnly
	return plan, nil
}

func presenceOf(has bool) string {
	if has {
		return "present"
	}
	return "absent"
}

func buildName(b string) string {
	if b == "" {
		return "build not reported"
	}
	return b
}

// planWorkers reads the Workers upgrade looks at: the one this host's
// nibfin-host names and every one in the caller's record gist, once each.
func (u *hosted) planWorkers(ctx context.Context) error {
	if !u.read {
		op.Checking(ctx, "Nibfin Worker records in your gists")
		var err error
		u.records, u.invalid, err = u.s.Records(ctx)
		if op.Code(err) == op.CodeScopeMissing && u.host != nil {
			u.notes = append(u.notes, "The gh login cannot read your gists, where gh nibfin setup records its Workers, so only this host's Worker is checked; run gh auth refresh -s gist and run gh nibfin upgrade again to check the others.")
		} else if err != nil {
			return err
		}
	}
	for _, bad := range u.invalid {
		u.notes = append(u.notes, bad+"; that Worker is skipped: run gh nibfin setup (or setup --org) again to rewrite it.")
	}
	seen := map[string]bool{}
	var list []workerRef
	if u.host != nil && u.host.Worker() != "" {
		found := false
		for _, w := range u.records {
			found = found || w.URL() == u.host.Worker()
		}
		if !found {
			w, err := u.s.WorkerAt(ctx, u.host.Worker())
			if err != nil {
				return err
			}
			list = append(list, w)
		}
	}
	list = append(list, u.records...)
	for _, w := range list {
		if seen[w.URL()] {
			continue
		}
		seen[w.URL()] = true
		op.Checking(ctx, "Nibfin Worker "+w.URL())
		build, err := w.Build(ctx)
		if err != nil {
			return err
		}
		a, err := w.Access(ctx)
		if err != nil {
			return err
		}
		wp := &workerPlan{w: w, build: build, owner: a.Owner, access: a, redeploy: a.Owner && build != u.commit}
		if !a.Owner && build != u.commit {
			who := "its owner"
			if w.OwnerLogin() != "" {
				who = "its owner " + w.OwnerLogin() + " (an admin, for an organization)"
			}
			u.notes = append(u.notes, "The Nibfin Worker "+w.URL()+" is behind ("+buildName(build)+", latest "+u.commit+"); ask "+who+" to run gh nibfin upgrade.")
		}
		u.workers = append(u.workers, wp)
	}
	return nil
}

// permissionSteps are the manual items of the permissions and events this
// version needs that the App, or its installation, lacks (Proposal R5.40).
// GitHub has no API to change them, so only the owner can, in the browser.
func (u *hosted) permissionSteps(ctx context.Context, wp *workerPlan) ([]op.Step, error) {
	g, err := u.s.Gaps(ctx, wp.w, wp.access)
	if err != nil {
		return nil, err
	}
	id := strconv.FormatInt(wp.w.OwnerID(), 10)
	var out []op.Step
	if g.Unknown != "" && !wp.redeploy {
		u.notes = append(u.notes, "Nibfin App permissions of "+wp.w.URL()+" unknown: "+g.Unknown+".")
	}
	app, approve := gapSteps(id, g)
	if len(g.App) > 0 {
		u.manual[app.ID] = true
		u.links = append(u.links, g.Settings)
		out = append(out, app)
	}
	if len(g.Install) > 0 {
		u.manual[approve.ID] = true
		u.links = append(u.links, g.Approve)
		out = append(out, approve)
	}
	return out, nil
}

// gapSteps are the manual items of the owner id's App (app-permissions:<id>)
// and its installation (approve:<id>) for the gaps g.
func gapSteps(id string, g setup.Gaps) (app, approve op.Step) {
	app = op.Step{ID: "app-permissions:" + id, Action: "add in the App settings", Target: g.Settings, Detail: "the App lacks " + strings.Join(g.App, ", ") + "; open the page, tick them under Permissions & events and save (GitHub has no API for this)", Current: "missing", Next: "present"}
	approve = op.Step{ID: "approve:" + id, Action: "approve the new permissions", Target: g.Approve, Detail: "the installation has not approved " + strings.Join(g.Install, ", ") + "; open the page, choose the Nibfin App and accept the new permissions", Current: "not approved", Next: "approved"}
	return app, approve
}

func (u *hosted) Apply(ctx context.Context, plan op.Plan) error {
	if u.manual == nil {
		return op.Errorf(op.CodeInvalidArgument, "upgrade: Apply needs a Plan on the same operation")
	}
	changes := map[string]op.Step{}
	for _, s := range plan.Changes() {
		changes[s.ID] = s
	}
	if s, ok := changes[idImage]; ok {
		err := op.Track(ctx, s, func() error {
			if u.run != nil {
				return u.run.Pull(ctx, u.ref)
			}
			return u.rd.Pull(ctx)
		})
		if err != nil {
			return err
		}
	}
	if u.run != nil {
		if err := u.run.Apply(ctx, op.Changes(u.hostSteps)); err != nil {
			return err
		}
	}
	login, ok := changes[idLogin]
	if !ok {
		return nil
	}
	defer u.rd.Close(ctx)
	if err := op.Track(ctx, login, func() error { return u.rd.SignIn(ctx) }); err != nil {
		return err
	}
	u.signedIn = true
	for _, wp := range u.workers {
		s, ok := changes[workerStepID(wp.w)]
		if !ok {
			continue
		}
		if err := op.Track(ctx, s, func() error { return u.rd.Deploy(ctx, wp.w) }); err != nil {
			return err
		}
	}
	return nil
}

// How often and how long the read-back reads redeployed Workers again until
// they report the new build. Tests shorten them.
var (
	buildPoll = 5 * time.Second
	buildWait = 3 * time.Minute
)

// waitBuild reads the build of the redeployed Worker w until it is the image's
// commit, because Cloudflare can answer with the old build for a while after a
// deploy: the redeploy limits how long the Worker's Durable Object may stay on
// the old code, so the new build appears within the wait. When limited ends
// first, it returns the last build read. limited is a child of ctx that all
// redeployed Workers of one read-back share; the first read uses ctx, so each
// Worker is read at least once. A failed read ends the wait with its error.
func (u *hosted) waitBuild(ctx, limited context.Context, w workerRef) (string, error) {
	build, err := w.Build(ctx)
	for err == nil && build != u.commit {
		select {
		case <-limited.Done():
		case <-time.After(buildPoll):
			var b string
			if b, err = w.Build(limited); err == nil {
				build = b
			}
		}
		if ctx.Err() != nil {
			return "", op.Errorf(op.CodeCancelled, "upgrade cancelled while waiting for the new build of the Nibfin Worker %s", w.URL())
		}
		if limited.Err() != nil {
			// The limit cut off the pause or the read; that is no error.
			return build, nil
		}
	}
	return build, err
}

// ReadBack reads the image, nibfin-host, each Worker's build and the
// permission items again. The items read so far are returned also with an
// error.
func (u *hosted) ReadBack(ctx context.Context, plan op.Plan) (op.Result, error) {
	var checks op.Checks
	checks.Expect(plan.Steps...)
	r := op.Result{"image": u.ref, "commit": u.commit}
	notes, links := slices.Clone(plan.Notes), slices.Clone(u.links)
	fail := func(err error) (op.Result, error) { return checks.Fill(r, plan.Notes, err), err }
	var failed []string
	for _, s := range plan.Steps {
		if s.ID != idImage {
			continue
		}
		var has bool
		var err error
		if u.run != nil {
			has, err = u.run.ImagePresent(ctx, u.ref)
		} else {
			has, err = u.rd.Present(ctx)
		}
		if err != nil {
			return fail(err)
		}
		checks.Set(s, has, presenceOf(has), "the image is not in local storage")
		if !has {
			failed = append(failed, "the image")
		}
	}
	if u.run != nil {
		if err := u.run.ReadBack(ctx, &checks, r); err != nil {
			return fail(err)
		}
	}
	if s, ok := findStep(plan.Steps, idLogin); ok {
		checks.Set(s, u.signedIn, map[bool]string{true: "signed in for this run; nothing stored", false: "not signed in"}[u.signedIn], "upgrade did not sign in to Cloudflare")
	}
	var workers []map[string]any
	var limited context.Context // set at the first redeployed Worker
	for _, wp := range u.workers {
		build := wp.build
		if s, ok := findStep(plan.Steps, workerStepID(wp.w)); ok {
			if limited == nil {
				var stop context.CancelFunc
				limited, stop = context.WithTimeout(ctx, buildWait)
				defer stop()
			}
			b, err := u.waitBuild(ctx, limited, wp.w)
			if err != nil {
				return fail(err)
			}
			build = b
			checks.Set(s, b == u.commit, buildName(b), "the Worker reports "+buildName(b)+", not "+u.commit)
			if b != u.commit {
				failed = append(failed, "Nibfin Worker "+wp.w.URL())
			}
			if wp.owner {
				// A Worker that was behind may report the installation's
				// permissions only now.
				a, err := wp.w.Access(ctx)
				if err != nil {
					return fail(err)
				}
				wp.access = a
			}
		}
		workers = append(workers, map[string]any{"url": wp.w.URL(), "build": build, "owner": wp.owner, "current": build == u.commit})
		if !wp.owner {
			continue
		}
		g, err := u.s.Gaps(ctx, wp.w, wp.access)
		if err != nil {
			return fail(err)
		}
		// A redeployed Worker is compared again: what it reports only now
		// gets its item and link here.
		id := strconv.FormatInt(wp.w.OwnerID(), 10)
		app, approve := gapSteps(id, g)
		if s, ok := findStep(plan.Steps, app.ID); ok || len(g.App) > 0 {
			if !ok {
				s, links = app, append(links, g.Settings)
			}
			checks.Set(s, len(g.App) == 0, map[bool]string{true: "present", false: "missing: " + strings.Join(g.App, ", ")}[len(g.App) == 0], "add them at "+g.Settings+" under Permissions & events, then run gh nibfin upgrade again")
			if len(g.App) > 0 {
				failed = append(failed, "the App's permissions")
			}
		}
		if s, ok := findStep(plan.Steps, approve.ID); ok || len(g.Install) > 0 {
			if !ok {
				s, links = approve, append(links, g.Approve)
			}
			checks.Set(s, len(g.Install) == 0, map[bool]string{true: "approved", false: "not approved: " + strings.Join(g.Install, ", ")}[len(g.Install) == 0], "approve them at "+g.Approve+", then run gh nibfin upgrade again")
			if len(g.Install) > 0 {
				failed = append(failed, "the installation's approval")
			}
		}
		if wp.redeploy && g.Unknown != "" {
			notes = append(notes, "Nibfin App permissions of "+wp.w.URL()+" unknown: "+g.Unknown+".")
		}
	}
	r["workers"] = workers
	if len(links) > 0 {
		r["links"] = links
	}
	checks.Fill(r, notes, nil)
	if len(failed) > 0 {
		return r, op.Errorf(op.CodeNotApplied, "not current after upgrade: %s", strings.Join(failed, ", "))
	}
	return r, nil
}

func findStep(steps []op.Step, id string) (op.Step, bool) {
	for _, s := range steps {
		if s.ID == id {
			return s, true
		}
	}
	return op.Step{}, false
}
