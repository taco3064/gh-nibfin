package initrepo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/setup"
	"github.com/taco3064/gh-nibfin/internal/templates"
	"github.com/taco3064/gh-nibfin/internal/workflowpr"
)

// This file registers "the current gh user uses Nibfin in this repository" at
// the shared Worker, has the user's station on this machine serve the
// repository's installation, and plans the repository settings and the
// cleanup PR (Proposal R5.35–R5.37, R5.50, R5.87, R5.97).

// CleanupBranch is the branch of the PR that deletes old Nibfin workflow
// files.
const CleanupBranch = "nibfin-maint/remove-workflows"

// Item ids.
const (
	loginItem    = "login:" + appauth.Provider
	registerItem = "register"
	oldItem      = "old-workflows"
)

const (
	cleanupTitle   = "Remove old Nibfin workflows"
	stateNoChange  = "No change needed"
	stateRegister  = "registered"
	noAdminSetting = "init changes no repository setting"
)

// sharedWorker is the shared Worker as init uses it, with the App user token
// of the current gh user. io is how an authorization reaches the person; the
// zero value reaches nobody (appauth.ErrNeeded).
type sharedWorker interface {
	// Covered reports the installation that covers repo, when the App's
	// installation does and the user can access it.
	Covered(ctx context.Context, io appauth.IO, repo string) (installation int64, ok bool, err error)
	// Repos are the user's registrations in the installation.
	Repos(ctx context.Context, io appauth.IO, installation int64) ([]string, error)
	Register(ctx context.Context, io appauth.IO, installation int64, owner, name string) error
}

// stationJoin is the user's station on this machine serving the installation
// (op.StationJoin).
type stationJoin interface {
	Plan(ctx context.Context) ([]op.Step, error)
	Apply(ctx context.Context) error
	ReadBack(ctx context.Context, checks *op.Checks) error
	State() string
	Notes() []string
}

// Tests replace these.
var (
	newWorker = func(gh appauth.GitHub) sharedWorker { return realWorker{gh} }
	newJoin   = func(user, installation int64, terminal *op.Terminal, interact op.Interactor) stationJoin {
		return op.JoinStation(user, installation, terminal, interact)
	}
)

type realWorker struct{ gh appauth.GitHub }

func (w realWorker) with(ctx context.Context, o appauth.IO, use func(token string) error) error {
	_, err := appauth.With(ctx, w.gh, o, use)
	return err
}

func (w realWorker) Covered(ctx context.Context, o appauth.IO, repo string) (id int64, ok bool, err error) {
	err = w.with(ctx, o, func(token string) (err error) {
		id, ok, err = nibfinapp.InstalledRepo(ctx, token, repo)
		return err
	})
	return id, ok, err
}

func (w realWorker) Repos(ctx context.Context, o appauth.IO, installation int64) (repos []string, err error) {
	err = w.with(ctx, o, func(token string) (err error) {
		repos, err = nibfinapp.Repos(ctx, token, installation)
		return err
	})
	return repos, err
}

func (w realWorker) Register(ctx context.Context, o appauth.IO, installation int64, owner, name string) error {
	return w.with(ctx, o, func(token string) error {
		return nibfinapp.RegisterRepo(ctx, token, installation, owner, name)
	})
}

// workerPath is what Plan read about the Worker, the registration, the
// station and the old workflow files, for Apply and ReadBack.
type workerPath struct {
	worker sharedWorker
	admin  bool
	// otherOwner is true when the repository belongs to another account.
	otherOwner bool
	user       int64
	// installation is the one covering the repository, 0 until the
	// authorization.
	installation int64
	items        []op.Step
	login        *op.Step // the authorization, when needed
	register     op.Step
	station      stationJoin
	stationSteps []op.Step
	notes        []string

	// The old workflow files: the item when there are none, else the PR.
	old     op.Step
	cleanup *workflowpr.PR
	steps   []op.Step // the cleanup PR's items

	registered bool // already listed before Apply
}

// route reads the login and id of the gh user init works for. The Nibfin App
// and Worker exist only on github.com, so a repository on another host stops
// here, before anything is written.
func (i *initRepo) route(ctx context.Context) (string, int64, error) {
	if !strings.EqualFold(i.host, setup.GitHubHost) {
		if p := profile.Name(); p != "" {
			return "", 0, op.Errorf(op.CodeInvalidArgument, "the profile %s works only with repositories on %s, not on %s", p, setup.GitHubHost, i.host)
		}
		return "", 0, op.Errorf(op.CodeInvalidArgument, "Nibfin works only with repositories on %s, not on %s: the Nibfin App and Worker exist only there", setup.GitHubHost, i.host)
	}
	op.Checking(ctx, "gh account")
	return setup.ReadUser(ctx, i.client)
}

func (i *initRepo) ownerName() (string, string) {
	owner, name, _ := strings.Cut(i.info.FullName, "/")
	return owner, name
}

// covered finds the installation of the repository, and stops with the
// install link when the App does not cover it (R5.36, R5.87, R5.57).
func (i *initRepo) covered(ctx context.Context, w *workerPath, o appauth.IO) error {
	op.Checking(ctx, "installation of the Nibfin App")
	id, ok, err := w.worker.Covered(ctx, o, i.info.FullName)
	if err != nil {
		return err
	}
	if !ok {
		ask := ""
		if !w.admin {
			ask = "; ask an admin of " + i.info.FullName + " to install it"
		}
		return op.Errorf(op.CodeAppNotInstalled, "the Nibfin App is not installed on %s%s: %s", i.info.FullName, ask, nibfinapp.InstallURL())
	}
	w.installation = id
	return nil
}

// listed reports whether the Worker lists the repository, ignoring case.
func (i *initRepo) listed(ctx context.Context, w *workerPath, o appauth.IO) (bool, error) {
	repos, err := w.worker.Repos(ctx, o, w.installation)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(repos, func(r string) bool { return strings.EqualFold(r, i.info.FullName) }), nil
}

func (i *initRepo) registerStep(w *workerPath) op.Step {
	s := op.Step{ID: registerItem, Action: "register", Target: i.info.FullName, Detail: "with the Nibfin Worker " + nibfinapp.Current().WorkerURL, Next: stateRegister}
	if w.installation == 0 {
		s.AfterStart = true
		return s
	}
	s.Current = "not registered"
	if w.registered {
		s.Current, s.NoChange = stateRegister, true
	}
	return s
}

func (i *initRepo) planWorker(ctx context.Context, plan op.Plan, login string, user int64) (op.Plan, error) {
	add := func(steps ...op.Step) {
		plan.Steps = append(plan.Steps, steps...)
		op.Checked(ctx, steps...)
	}
	owner, _ := i.ownerName()
	w := &workerPath{worker: newWorker(i.client), admin: i.info.Permissions.Admin, user: user}
	w.otherOwner = !strings.EqualFold(owner, login)
	// Without a usable token the authorization is an item of its own, done
	// by Apply; whatever depends on the installation is checked then.
	err := i.covered(ctx, w, appauth.IO{})
	switch {
	case errors.Is(err, appauth.ErrNeeded):
		s := op.Step{ID: loginItem, Action: "authorize", Target: "Nibfin App " + nibfinapp.Current().AppSlug, Detail: "with a device code; the token is kept on this machine", Current: "not authorized", Next: "authorized"}
		w.login = &s
		add(s)
	case err != nil:
		return plan, err
	default:
		if w.registered, err = i.listed(ctx, w, appauth.IO{}); err != nil {
			return plan, err
		}
	}
	w.register = i.registerStep(w)
	add(w.register)

	w.station = newJoin(user, w.installation, i.p.Terminal, i.p.Interact)
	if w.stationSteps, err = w.station.Plan(ctx); err != nil {
		return plan, err
	}
	// The join reports its own items.
	plan.Steps = append(plan.Steps, w.stationSteps...)
	w.notes = slices.Clone(w.station.Notes())

	if !w.admin {
		w.notes = append(w.notes, "you are not an admin of "+i.info.FullName+": "+noAdminSetting)
	} else {
		if err := i.planRepoSettings(ctx, add); err != nil {
			return plan, err
		}
		// The old workflow files belong to no profile: with one they are
		// neither read nor deleted, and an earlier init PR is not asked for.
		if profile.Name() == "" {
			if err := i.planCleanup(ctx, w, add); err != nil {
				return plan, err
			}
		}
		w.notes = append(w.notes, i.notes()...)
		if profile.Name() == "" {
			note, err := i.oldInitPR(ctx)
			if err != nil {
				return plan, err
			}
			if note != "" {
				w.notes = append(w.notes, note)
			}
		}
	}
	w.items = slices.Clone(plan.Steps)
	i.wk = w
	plan.Notes = slices.Clone(w.notes)
	i.planned = true
	plan.Confirm = true
	return plan, nil
}

// planRepoSettings plans the labels, the repository settings, the
// up-to-date requirement and the default branch ruleset.
func (i *initRepo) planRepoSettings(ctx context.Context, add func(...op.Step)) error {
	op.Checking(ctx, "labels")
	if err := i.planLabels(ctx); err != nil {
		return err
	}
	add(i.labelSteps()...)
	i.planSettings()
	add(i.settingSteps()...)
	var err error
	op.Checking(ctx, "rulesets and branch protection of "+i.info.DefaultBranch)
	if i.upToDate, err = i.planUpToDate(ctx); err != nil {
		return err
	}
	add(i.upToDate.steps()...)
	op.Checking(ctx, "ruleset of "+i.info.DefaultBranch)
	if i.ruleset, err = i.planRuleset(ctx); err != nil {
		return err
	}
	add(i.ruleset.steps()...)
	return nil
}

// oldFiles are the old Nibfin workflow files present on the default branch,
// in the order of templates.OldWorkflows.
func (i *initRepo) oldFiles(ctx context.Context) ([]string, error) {
	all := templates.OldWorkflows()
	got, err := i.repo.ReadFiles(ctx, all, "", i.info.DefaultBranch)
	if err != nil {
		return nil, err
	}
	var present []string
	for _, p := range all {
		if _, ok := got[p]; ok {
			present = append(present, p)
		}
	}
	return present, nil
}

// planCleanup plans the PR that deletes the old workflow files, or the
// no-change item when there are none.
func (i *initRepo) planCleanup(ctx context.Context, w *workerPath, add func(...op.Step)) error {
	op.Checking(ctx, "old Nibfin workflows on "+i.info.DefaultBranch)
	present, err := i.oldFiles(ctx)
	if err != nil {
		return err
	}
	if len(present) == 0 {
		w.old = op.Step{ID: oldItem, Action: "delete old Nibfin workflows", Target: i.info.DefaultBranch, Detail: "none on " + i.info.DefaultBranch, Current: "none", Next: "none", NoChange: true}
		add(w.old)
		return nil
	}
	// Deleting under .github/workflows needs the workflow scope.
	op.Checking(ctx, "gh login scopes")
	if err := i.checkScope(ctx); err != nil {
		return err
	}
	w.cleanup = &workflowpr.PR{
		Repo:          i.repo,
		DefaultBranch: i.info.DefaultBranch,
		Branch:        CleanupBranch,
		Paths:         present,
		Message:       cleanupTitle,
		Title:         cleanupTitle,
		Body:          cleanupBody(present),
		FileDetail:    "old Nibfin workflow",
	}
	op.Checking(ctx, "pull request from "+CleanupBranch)
	if err := w.cleanup.Read(ctx); err != nil {
		return err
	}
	w.steps = w.cleanup.Steps()
	add(w.steps...)
	return nil
}

func cleanupBody(paths []string) string {
	var b strings.Builder
	b.WriteString("Nibfin now runs through your account's Nibfin App and Worker, so this repository needs no Nibfin workflow files. This PR deletes the old ones:\n\n")
	for _, p := range paths {
		fmt.Fprintf(&b, "- `%s`\n", p)
	}
	b.WriteString("\nGenerated by `gh nibfin init`.\n")
	return b.String()
}

// oldInitPR is a note naming an open PR from the branch older versions of init
// used, which would add the Nibfin workflows again.
func (i *initRepo) oldInitPR(ctx context.Context) (string, error) {
	q := url.Values{"head": {i.repo.Owner + ":" + Branch}, "state": {"open"}}
	var prs []workflowpr.PullRequest
	if err := i.client.DoWithContext(ctx, http.MethodGet, i.repo.Base+"/pulls?"+q.Encode(), nil, &prs); err != nil {
		return "", workflowpr.ReadErr("read the open PRs from "+Branch+" of "+i.p.Repo, err)
	}
	if len(prs) == 0 {
		return "", nil
	}
	return fmt.Sprintf("an earlier init PR #%d (%s) would add Nibfin workflows again; close it", prs[0].Number, prs[0].HTMLURL), nil
}

// applyWorker authorizes when needed, checks the installation again, then
// registers the repository, has the station serve the installation and, for
// an admin, applies the settings and the cleanup PR.
func (i *initRepo) applyWorker(ctx context.Context) error {
	w := i.wk
	io := appauth.IO{Terminal: i.p.Terminal, Interact: i.p.Interact}
	if w.login != nil {
		if err := op.Track(ctx, *w.login, func() error {
			_, _, err := w.worker.Covered(ctx, io, i.info.FullName)
			return err
		}); err != nil {
			return err
		}
	}
	if err := i.covered(ctx, w, io); err != nil {
		return err
	}
	listed, err := i.listed(ctx, w, io)
	if err != nil {
		return err
	}
	w.registered = listed
	if !listed {
		owner, name := i.ownerName()
		if err := op.Track(ctx, w.register, func() error { return w.worker.Register(ctx, io, w.installation, owner, name) }); err != nil {
			return err
		}
	}
	if w.login != nil {
		// The station's items depend on the installation.
		w.station = newJoin(w.user, w.installation, i.p.Terminal, i.p.Interact)
		if w.stationSteps, err = w.station.Plan(ctx); err != nil {
			return err
		}
		w.notes = append(w.notes, w.station.Notes()...)
	}
	if err := w.station.Apply(ctx); err != nil {
		return err
	}
	if !w.admin {
		return nil
	}
	if err := i.applyRepoSettings(ctx); err != nil {
		return err
	}
	if w.cleanup == nil || w.cleanup.Done() {
		return nil
	}
	return w.cleanup.Apply(ctx)
}

// readBackWorker reads every item of the plan again. The items read
// so far are returned also with an error.
func (i *initRepo) readBackWorker(ctx context.Context) (op.Result, error) {
	w := i.wk
	var checks op.Checks
	checks.Expect(w.items...)
	// The station placeholder stands for the items planned once the
	// installation was known.
	checks.Drop(op.StationItem)
	r := op.Result{"repo": i.p.Repo, "admin": w.admin, "workerUrl": nibfinapp.Current().WorkerURL}
	notes := slices.Clone(w.notes)
	fail := func(err error) (op.Result, error) { return checks.Fill(r, notes, err), err }

	if w.installation == 0 {
		return fail(op.Errorf(op.CodeNotApplied, "init did not find the installation of the Nibfin App"))
	}
	r["installation"] = w.installation
	listed, err := i.listed(ctx, w, appauth.IO{})
	if err != nil {
		return fail(err)
	}
	if w.login != nil {
		checks.Set(*w.login, true, "authorized", "")
	}
	r["registered"] = listed
	state := stateRegister
	if w.registered {
		state = stateNoChange
	}
	if !listed {
		state = "not registered"
	}
	checks.Set(w.register, listed, state, i.info.FullName+" is not registered with the Nibfin Worker")
	if note := i.installNote(r); note != "" {
		notes = append(notes, note)
	}
	var notApplied []string
	if !listed {
		notApplied = append(notApplied, "not registered with the Nibfin Worker")
	}
	r["station"] = w.station.State()
	if err := w.station.ReadBack(ctx, &checks); err != nil {
		if op.Code(err) != op.CodeStationMissing {
			return fail(err)
		}
		notApplied = append(notApplied, err.Error())
	}

	var prErr error
	if w.admin {
		if err := i.readBackRepo(ctx, r); err != nil {
			return fail(err)
		}
		if err := i.readBackRepoSettings(ctx, &checks, r, &notApplied); err != nil {
			return fail(err)
		}
		if w.cleanup != nil {
			pr, err := w.cleanup.ReadBackItems(ctx, &checks, w.steps)
			if err == nil {
				r["cleanupPr"] = pr.HTMLURL
			}
			prErr = err
		} else if profile.Name() == "" {
			present, err := i.oldFiles(ctx)
			if err != nil {
				return fail(err)
			}
			checks.Set(w.old, len(present) == 0, "none on "+i.info.DefaultBranch, "old Nibfin workflow files appeared on "+i.info.DefaultBranch+": "+strings.Join(present, ", ")+"; run gh nibfin init again")
			if len(present) > 0 {
				notApplied = append(notApplied, "old Nibfin workflow files on "+i.info.DefaultBranch)
			}
		}
	}
	if len(notApplied) > 0 {
		err := op.Errorf(op.CodeNotApplied, "init of %s reads back different: %s", i.p.Repo, strings.Join(notApplied, "; "))
		return checks.Fill(r, notes, prErr), err
	}
	if prErr != nil {
		return fail(prErr)
	}
	return checks.Fill(r, notes, nil), nil
}

// installNote gives an admin of another account's repository the link where
// the App's installation chooses its repositories.
func (i *initRepo) installNote(r op.Result) string {
	w := i.wk
	if !w.admin || !w.otherOwner {
		return ""
	}
	link := nibfinapp.InstallURL()
	r["install"] = map[string]string{"url": link}
	return "the Nibfin App reaches only the repositories its installation covers; choose them for " + i.info.FullName + " at " + link
}
