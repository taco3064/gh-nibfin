package initrepo

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/setup"
	"github.com/taco3064/gh-nibfin/internal/templates"
	"github.com/taco3064/gh-nibfin/internal/workflowpr"
)

// This file registers the repository with the account's own Nibfin Worker,
// found through the record in its secret gist, and plans the repository
// settings and the cleanup PR (Proposal R5.35–R5.37, R5.87, R5.89).

// CleanupBranch is the branch of the PR that deletes old Nibfin workflow
// files.
const CleanupBranch = "nibfin-maint/remove-workflows"

// Item ids; the Worker item comes from setup's lookup.
const (
	registerItem = "register"
	oldItem      = "old-workflows"
)

const (
	cleanupTitle   = "Remove old Nibfin workflows"
	stateNoChange  = "No change needed"
	stateRegister  = "registered"
	noAdminSetting = "init changes no repository setting"
)

// finder and worker are setup's Worker lookup as init uses it: the
// Worker comes from the record in the caller's secret gist, read with the
// gh login, without any Cloudflare sign-in (R5.36, R5.89).
type finder interface {
	Step() op.Step
	Find(ctx context.Context) (worker, error)
}

type worker interface {
	URL() string
	AppSlug(ctx context.Context) (slug, why string, err error)
	Repos(ctx context.Context) ([]string, error)
	Register(ctx context.Context, owner, name string) error
}

// newFinder builds the lookup for the account on the gh client; tests
// replace it.
var newFinder = func(a setup.Account, gh setup.RESTClient) finder {
	return setupFinder{&setup.Finder{Account: a}, gh}
}

type setupFinder struct {
	*setup.Finder
	gh setup.RESTClient
}

func (f setupFinder) Find(ctx context.Context) (worker, error) {
	w, err := f.Finder.Find(ctx, f.gh)
	if err != nil {
		return nil, err
	}
	return w, nil
}

// workerPath is what Plan read about the Worker, the registration and the old
// workflow files, for Apply and ReadBack.
type workerPath struct {
	account setup.Account
	finder  finder
	admin   bool
	// otherOwner is true when the repository belongs to another account,
	// where the App reaches it only once installed there.
	otherOwner bool
	items      []op.Step
	lookup     op.Step // the Worker item
	register   op.Step
	notes      []string

	// The old workflow files: the item when there are none, else the PR.
	old     op.Step
	cleanup *workflowpr.PR
	steps   []op.Step // the cleanup PR's items

	// worker is the Worker Plan found; slug, noSlug and registered are
	// Apply's state. Nothing of it is persisted.
	worker     worker
	slug       string
	noSlug     string
	registered bool // already listed before Apply
}

// route reads the account init works for: the current gh user, who must have
// run setup. The Nibfin App and Worker exist only through setup on github.com,
// so a repository on another host and an account without setup stop here,
// before anything is written.
func (i *initRepo) route(ctx context.Context) (setup.Account, error) {
	p := profile.Name()
	if !strings.EqualFold(i.host, setup.GitHubHost) {
		if p != "" {
			return setup.Account{}, op.Errorf(op.CodeInvalidArgument, "the profile %s works only with repositories on %s, not on %s", p, setup.GitHubHost, i.host)
		}
		return setup.Account{}, op.Errorf(op.CodeInvalidArgument, "Nibfin works only with repositories on %s, not on %s: the Nibfin App and Worker exist only there", setup.GitHubHost, i.host)
	}
	op.Checking(ctx, "Nibfin App of the gh account")
	a, setUp, err := setup.SetupAccount(ctx, i.client)
	if err != nil || setUp {
		return a, err
	}
	if p != "" {
		return a, op.Errorf(op.CodeWorkerMissing, "the profile %s has no Nibfin App %q of %s; run gh nibfin setup first", p, a.AppName(), a.Login())
	}
	return a, op.Errorf(op.CodeWorkerMissing, "the gh account %s has no Nibfin App %q; run gh nibfin setup first", a.Login(), a.AppName())
}

func (i *initRepo) ownerName() (string, string) {
	owner, name, _ := strings.Cut(i.info.FullName, "/")
	return owner, name
}

func (i *initRepo) planWorker(ctx context.Context, plan op.Plan, a setup.Account) (op.Plan, error) {
	add := func(steps ...op.Step) {
		plan.Steps = append(plan.Steps, steps...)
		op.Checked(ctx, steps...)
	}
	owner, _ := i.ownerName()
	w := &workerPath{account: a, finder: newFinder(a, i.client), admin: i.info.Permissions.Admin}
	w.otherOwner = !strings.EqualFold(owner, a.Login())
	// The Worker is found first and read-only, so without a usable record
	// init stops before confirmation and nothing is written (R5.36).
	op.Checking(ctx, "Nibfin Worker record in your gists")
	found, err := w.finder.Find(ctx)
	if err != nil {
		return plan, err
	}
	w.worker = found
	w.lookup = w.finder.Step()
	w.lookup.Current, w.lookup.NoChange = "found: "+found.URL(), true
	add(w.lookup)
	w.register = op.Step{ID: registerItem, Action: "register", Target: i.info.FullName, Detail: "with the Nibfin Worker " + a.WorkerName() + "; checked when applied", Next: stateRegister, AfterStart: true}
	add(w.register)

	if !w.admin {
		w.notes = []string{"you are not an admin of " + i.info.FullName + ": " + noAdminSetting + "; ask an admin to install your Nibfin App from the link shown once init is applied"}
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
		w.notes = i.notes()
		if w.otherOwner {
			w.notes = append(w.notes, "your Nibfin App reaches only repositories where it is installed; the install link for "+i.info.FullName+" follows once init is applied")
		}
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

// applyWorker asks the Worker Plan found for its App first, so a Worker
// that does not answer leaves the repository unwritten, then registers the
// repository and, for an admin, applies the settings and the cleanup PR.
func (i *initRepo) applyWorker(ctx context.Context) error {
	w := i.wk
	found := w.worker
	var err error
	if w.slug, w.noSlug, err = found.AppSlug(ctx); err != nil {
		return err
	}
	listed, err := w.listed(ctx, i.info.FullName)
	if err != nil {
		return err
	}
	w.registered = listed
	if !listed {
		owner, name := i.ownerName()
		if err := op.Track(ctx, w.register, func() error { return found.Register(ctx, owner, name) }); err != nil {
			return err
		}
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

// listed reports whether the Worker lists the repository, ignoring case.
func (w *workerPath) listed(ctx context.Context, repo string) (bool, error) {
	repos, err := w.worker.Repos(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(repos, func(r string) bool { return strings.EqualFold(r, repo) }), nil
}

// readBackWorker reads every item of the plan again. The items read
// so far are returned also with an error.
func (i *initRepo) readBackWorker(ctx context.Context) (op.Result, error) {
	w := i.wk
	var checks op.Checks
	checks.Expect(w.items...)
	r := op.Result{"repo": i.p.Repo, "admin": w.admin}
	notes := slices.Clone(w.notes)
	fail := func(err error) (op.Result, error) { return checks.Fill(r, notes, err), err }

	if w.worker == nil {
		return fail(op.Errorf(op.CodeNotApplied, "init did not find the Nibfin Worker"))
	}
	checks.Set(w.lookup, true, "found: "+w.worker.URL(), "")
	r["workerUrl"] = w.worker.URL()
	listed, err := w.listed(ctx, i.info.FullName)
	if err != nil {
		return fail(err)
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

// installNote sets the install link when the admin must install the App:
// for a collaborator without admin rights (R5.87, R5.57) and for an admin
// of another account's repository. Without a slug it says why instead of
// guessing a link.
func (i *initRepo) installNote(r op.Result) string {
	w := i.wk
	if w.admin && !w.otherOwner {
		return ""
	}
	if w.slug == "" {
		return "no install link for your Nibfin App: " + w.noSlug
	}
	link := setup.InstallURL(w.slug)
	r["install"] = map[string]string{"url": link}
	if !w.admin {
		return "ask an admin of " + i.info.FullName + " to install your Nibfin App on it: " + link
	}
	return "install your Nibfin App on " + i.info.FullName + " so Nibfin reaches it: " + link
}
