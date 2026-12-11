// Package initrepo is the init operation of the shared operation layer.
//
// The GitHub and Worker parts of init run in the shared Nibfin Worker, so
// that gh nibfin, the Dashboard and Nibfin MCP share one implementation
// (Proposal R5.20): it checks that the Nibfin App covers the repository,
// registers the user and, for an admin, applies the labels, the repository
// settings and ruleset and opens the PR that deletes old Nibfin workflow files
// (R5.35–R5.37, R5.87). This package calls it with the App user token
// (R5.104), previews and reads back what it answers, and then has the user's
// station on this machine serve the repository's installation (R5.97).
//
// It lives outside internal/op, whose station join it uses.
package initrepo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/ghretry"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/setup"
)

// Params are the inputs of init. The CLI and the Dashboard set one of
// Terminal and Interact, through which init authorizes the Nibfin App when it
// has no usable token. Neither is serialised.
type Params struct {
	Repo     string        `json:"repo"`
	Terminal *op.Terminal  `json:"-"`
	Interact op.Interactor `json:"-"`
}

// New is the entry point of init.
func New(p Params) op.Operation { return &initRepo{p: p} }

// Item ids gh nibfin adds to the Worker's.
const (
	loginItem = "login:" + appauth.Provider
	// planItem stands for the Worker's items, which cannot be read before
	// the authorization.
	planItem     = "init"
	registerItem = "register"
)

const (
	stateNoChange = "No change needed"
	stateRegister = "registered"
)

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
	// newClient carries the current gh login, which never reaches the
	// Worker.
	newClient = func(host string) (setup.RESTClient, error) {
		return api.NewRESTClient(api.ClientOptions{Host: host, Transport: ghretry.Transport(nil)})
	}
	// useToken calls use with the App user token of the current gh user.
	useToken = func(ctx context.Context, gh appauth.GitHub, o appauth.IO, use func(token string) error) error {
		_, err := appauth.With(ctx, gh, o, use)
		return err
	}
	newJoin = func(user, installation int64, terminal *op.Terminal, interact op.Interactor) stationJoin {
		return op.JoinStation(user, installation, terminal, interact)
	}
)

// initRepo keeps what Plan read for Apply and ReadBack on the same value.
type initRepo struct {
	p Params

	planned bool
	gh      setup.RESTClient
	// owner and name are the repository's as GitHub spells them.
	owner, name string
	admin       bool
	login       string
	user        int64
	// authorize is the authorization item, nil with a usable token.
	authorize *op.Step
	// installation is the one covering the repository, 0 until the
	// authorization.
	installation int64
	// hash and discovery are the Worker's, of the plan being applied.
	hash, discovery string
	// steps are the Worker's items.
	steps []op.Step
	notes []string

	station      stationJoin
	stationSteps []op.Step
}

func (i *initRepo) fullName() string { return i.owner + "/" + i.name }

// printable drops control characters from a text of the Worker, which can
// carry repository content, before it reaches a terminal.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// clean is printable for every text in a decoded JSON value.
func clean(v any) any {
	switch x := v.(type) {
	case string:
		return printable(x)
	case []any:
		for k := range x {
			x[k] = clean(x[k])
		}
	case map[string]any:
		for k := range x {
			x[k] = clean(x[k])
		}
	}
	return v
}

func cleanNotes(notes []string) []string {
	out := make([]string, len(notes))
	for k, n := range notes {
		out[k] = printable(n)
	}
	return out
}

// readRepo parses HOST/OWNER/REPO and reads, with the gh login, the gh user
// and the repository's name and admin permission. The Nibfin App and Worker
// exist only on github.com, so another host stops before anything is read.
func (i *initRepo) readRepo(ctx context.Context) error {
	parts := strings.Split(i.p.Repo, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return op.Errorf(op.CodeInvalidRepo, "repository %q is not HOST/OWNER/REPO", i.p.Repo)
	}
	if host := parts[0]; !strings.EqualFold(host, setup.GitHubHost) {
		if p := profile.Name(); p != "" {
			return op.Errorf(op.CodeInvalidArgument, "the profile %s works only with repositories on %s, not on %s", p, setup.GitHubHost, host)
		}
		return op.Errorf(op.CodeInvalidArgument, "Nibfin works only with repositories on %s, not on %s: the Nibfin App and Worker exist only there", setup.GitHubHost, host)
	}
	gh, err := newClient(parts[0])
	if err != nil {
		return op.Wrap(op.CodeRepoUnreadable, fmt.Errorf("connect to %s: %w", parts[0], err))
	}
	i.gh = gh
	op.Checking(ctx, "gh account")
	if i.login, i.user, err = setup.ReadUser(ctx, gh); err != nil {
		return err
	}
	op.Checking(ctx, "repository "+i.p.Repo)
	var info struct {
		FullName    string `json:"full_name"`
		Permissions struct {
			Admin bool `json:"admin"`
		} `json:"permissions"`
	}
	if err := gh.DoWithContext(ctx, http.MethodGet, "repos/"+url.PathEscape(parts[1])+"/"+url.PathEscape(parts[2]), nil, &info); err != nil {
		return op.Wrap(op.CodeRepoUnreadable, fmt.Errorf("read the repository %s: %w", i.p.Repo, err))
	}
	owner, name, ok := strings.Cut(info.FullName, "/")
	if !ok || owner == "" || name == "" {
		return op.Errorf(op.CodeRepoUnreadable, "read the repository %s: no name", i.p.Repo)
	}
	i.owner, i.name, i.admin = owner, name, info.Permissions.Admin
	return nil
}

func (i *initRepo) notInstalled() error {
	ask := ""
	if !i.admin {
		ask = "; ask an admin of " + i.fullName() + " to install it"
	}
	return op.Errorf(op.CodeAppNotInstalled, "the Nibfin App is not installed on %s%s: %s", i.fullName(), ask, nibfinapp.InstallURL())
}

// workerCodes are the Worker's codes that name an op cause; any other keeps
// the code the Worker client gave.
var workerCodes = map[string]string{
	"APP_NOT_INSTALLED":    op.CodeAppNotInstalled,
	"SCOPE_MISSING":        op.CodeScopeMissing,
	"REPO_UNREADABLE":      op.CodeRepoUnreadable,
	"REPO_WRITE_FAILED":    op.CodeRepoWriteFailed,
	"GITHUB_API_FAILED":    op.CodeGitHubAPIFailed,
	"WORKFLOWS_UNREADABLE": op.CodeWorkflowsUnreadable,
	"NOT_APPLIED":          op.CodeNotApplied,
}

// mapWorker gives a Worker refusal its op cause.
func mapWorker(err error) error {
	f := nibfinapp.FailureOf(err)
	if f == nil {
		return err
	}
	if f.Code == "PLAN_CHANGED" {
		return op.Errorf(op.CodeNotApplied, "the repository or your rights changed since the plan; run gh nibfin init again")
	}
	code, ok := workerCodes[f.Code]
	if !ok {
		return err
	}
	msg := printable(err.Error())
	var link string
	if json.Unmarshal(f.Details["install_url"], &link) == nil && link != "" && !strings.Contains(msg, link) {
		msg += ": " + printable(link)
	}
	return op.Errorf(code, "%s", msg)
}

// stalled is the failure of a partial answer that did not get further, so
// calling again would not either.
func stalled(what string) error {
	return op.Errorf(op.CodeWorkerError, "the Nibfin Worker could not finish init's %s; run init again", what)
}

// call runs use with the App user token and maps the Worker's refusal.
func (i *initRepo) call(ctx context.Context, o appauth.IO, use func(token string) error) error {
	err := useToken(ctx, i.gh, o, use)
	if errors.Is(err, appauth.ErrNeeded) {
		return err
	}
	return mapWorker(err)
}

// workerPlan finds the repository's installation and reads the Worker's plan,
// continuing while it answers partial. It stops with the install link where
// the App does not cover the repository, before any write (R5.36, R5.87).
func (i *initRepo) workerPlan(ctx context.Context, o appauth.IO) (plan nibfinapp.InitPlanAnswer, err error) {
	err = i.call(ctx, o, func(token string) error {
		op.Checking(ctx, "installation of the Nibfin App")
		id, covered, err := nibfinapp.InstalledRepo(ctx, token, i.fullName())
		if err != nil {
			return err
		}
		if !covered {
			return i.notInstalled()
		}
		i.installation = id
		op.Checking(ctx, "init plan of the Nibfin Worker")
		discovery := ""
		for {
			if plan, err = nibfinapp.InitPlan(ctx, token, id, i.owner, i.name, discovery); err != nil {
				return err
			}
			if plan.State != nibfinapp.InitPartial {
				return nil
			}
			if plan.Discovery == discovery {
				return stalled("plan")
			}
			discovery = plan.Discovery
		}
	})
	return plan, err
}

// keep records the Worker's plan for Apply and ReadBack.
func (i *initRepo) keep(plan nibfinapp.InitPlanAnswer) {
	i.hash, i.discovery = plan.Hash, plan.Discovery
	i.steps = make([]op.Step, len(plan.Steps))
	for k, s := range plan.Steps {
		i.steps[k] = op.Step{ID: printable(s.ID), Action: printable(s.Action), Target: printable(s.Target), Detail: printable(s.Detail),
			Current: printable(s.Current), Next: printable(s.Next), NoChange: s.NoChange}
	}
	i.notes = cleanNotes(plan.Notes)
}

func (i *initRepo) Plan(ctx context.Context) (op.Plan, error) {
	plan := op.Plan{Operation: "init", Repo: i.p.Repo, Steps: []op.Step{}}
	*i = initRepo{p: i.p}
	if err := i.readRepo(ctx); err != nil {
		return plan, err
	}
	add := func(steps ...op.Step) {
		plan.Steps = append(plan.Steps, steps...)
		op.Checked(ctx, steps...)
	}
	// The plan reaches nobody: without a usable token the authorization is
	// an item of its own, and the Worker's items are read by Apply.
	answer, err := i.workerPlan(ctx, appauth.IO{})
	switch {
	case errors.Is(err, appauth.ErrNeeded):
		s := op.Step{ID: loginItem, Action: "authorize", Target: "Nibfin App " + nibfinapp.Current().AppSlug, Detail: "with a device code; the token is kept on this machine", Current: "not authorized", Next: "authorized"}
		i.authorize = &s
		add(s)
		add(op.Step{ID: planItem, Action: "plan", Target: i.fullName(), Detail: "read from the Nibfin Worker after the authorization", Next: "planned", AfterStart: true})
	case err != nil:
		return plan, err
	default:
		i.keep(answer)
		add(i.steps...)
	}

	i.station = newJoin(i.user, i.installation, i.p.Terminal, i.p.Interact)
	if i.stationSteps, err = i.station.Plan(ctx); err != nil {
		return plan, err
	}
	// The join reports its own items.
	plan.Steps = append(plan.Steps, i.stationSteps...)
	plan.Notes = append(slices.Clone(i.notes), i.station.Notes()...)
	i.planned = true
	plan.Confirm = true
	return plan, nil
}

// planAfterAuthorization authorizes, then reads the plan the preview could
// not show. Only the registration was previewed, so any other change stops
// here for the user to review it (R5.21).
func (i *initRepo) planAfterAuthorization(ctx context.Context, o appauth.IO) error {
	if err := op.Track(ctx, *i.authorize, func() error {
		return i.call(ctx, o, func(string) error { return nil })
	}); err != nil {
		return err
	}
	item := op.Step{ID: planItem, Action: "plan", Target: i.fullName()}
	if err := op.Track(ctx, item, func() error {
		answer, err := i.workerPlan(ctx, o)
		if err != nil {
			return err
		}
		i.keep(answer)
		for _, s := range op.Changes(i.steps) {
			if s.ID != registerItem {
				return op.Errorf(op.CodeNotApplied, "authorized as %s; run gh nibfin init again to review init's plan", i.login)
			}
		}
		return nil
	}); err != nil {
		return err
	}
	// The station's items depend on the installation.
	i.station = newJoin(i.user, i.installation, i.p.Terminal, i.p.Interact)
	var err error
	i.stationSteps, err = i.station.Plan(ctx)
	return err
}

// Apply runs the Worker's steps of the confirmed plan, then the station join.
func (i *initRepo) Apply(ctx context.Context, _ op.Plan) error {
	if !i.planned {
		return op.Errorf(op.CodeInvalidArgument, "init: Apply needs a Plan on the same operation")
	}
	o := appauth.IO{Terminal: i.p.Terminal, Interact: i.p.Interact}
	if i.authorize != nil {
		if err := i.planAfterAuthorization(ctx, o); err != nil {
			return err
		}
	}
	if err := i.applyWorker(ctx, o); err != nil {
		return err
	}
	return i.station.Apply(ctx)
}

// applyWorker applies the confirmed plan, calling again with the same hash
// while the Worker answers partial and gets further. An item is done only
// when the Worker says so.
func (i *initRepo) applyWorker(ctx context.Context, o appauth.IO) error {
	changes := op.Changes(i.steps)
	batch := op.StartAll(ctx, changes)
	done := map[string]bool{}
	discovery := i.discovery
	err := i.call(ctx, o, func(token string) error {
		for {
			answer, err := nibfinapp.InitApply(ctx, token, i.installation, i.owner, i.name, i.hash, discovery)
			if err != nil {
				return err
			}
			progressed := answer.Discovery != "" && answer.Discovery != discovery
			undone := []string{}
			for _, s := range answer.Steps {
				id := printable(s.ID)
				switch {
				case !s.Done:
					undone = append(undone, id)
				case !done[id]:
					done[id], progressed = true, true
					batch.Done(id)
				}
			}
			if answer.State == nibfinapp.InitApplied {
				// A step no longer listed has nothing left to change.
				for _, id := range undone {
					if !done[id] {
						batch.Fail(id, op.Errorf(op.CodeNotApplied, "the Nibfin Worker did not report it done"))
					}
				}
				return nil
			}
			if !progressed {
				return stalled("apply")
			}
			if answer.Discovery != "" {
				discovery = answer.Discovery
			}
		}
	})
	batch.Close(err)
	return err
}

// readBack asks the Worker what holds, continuing while it answers partial.
func (i *initRepo) readBack(ctx context.Context) (answer nibfinapp.InitReadBackAnswer, err error) {
	err = i.call(ctx, appauth.IO{}, func(token string) error {
		discovery := i.discovery
		for {
			if answer, err = nibfinapp.InitReadBack(ctx, token, i.installation, i.owner, i.name, discovery); err != nil {
				return err
			}
			if answer.State != nibfinapp.InitPartial {
				return nil
			}
			if answer.Discovery == discovery {
				return stalled("read-back")
			}
			discovery = answer.Discovery
		}
	})
	return answer, err
}

// resultKeys are the facts of the Worker's read-back the result passes on.
var resultKeys = []string{"visibility", "labels", "pullRequestCreation", "deleteBranchOnMerge", "mergeMethods", "ruleset", "upToDate", "manual", "cleanupPr", "install", "registered"}

// ReadBack reads the Worker's steps, then the station's, back. The items read
// so far are returned also with an error.
func (i *initRepo) ReadBack(ctx context.Context, _ op.Plan) (op.Result, error) {
	if !i.planned {
		return nil, op.Errorf(op.CodeInvalidArgument, "init: ReadBack needs a Plan and an Apply on the same operation")
	}
	var checks op.Checks
	if i.authorize != nil {
		checks.Expect(*i.authorize)
	}
	checks.Expect(i.steps...)
	checks.Expect(i.stationSteps...)
	// The station placeholder stands for the items planned once the
	// installation was known.
	checks.Drop(op.StationItem)
	r := op.Result{"repo": i.p.Repo, "admin": i.admin, "workerUrl": nibfinapp.Current().WorkerURL}
	notes := append(slices.Clone(i.notes), i.station.Notes()...)
	fail := func(err error) (op.Result, error) { return checks.Fill(r, notes, err), err }

	if i.installation == 0 {
		return fail(op.Errorf(op.CodeNotApplied, "init did not find the installation of the Nibfin App"))
	}
	r["installation"] = i.installation
	answer, err := i.readBack(ctx)
	if err != nil {
		return fail(err)
	}
	if i.authorize != nil {
		checks.Set(*i.authorize, true, "authorized", "")
	}
	notes = append(cleanNotes(answer.Notes), i.station.Notes()...)
	for _, key := range resultKeys {
		var v any
		if raw, ok := answer.Fields[key]; !ok || json.Unmarshal(raw, &v) != nil || v == nil {
			continue
		}
		r[key] = clean(v)
	}
	// The text output prints the step the user takes in the web UI apart.
	if m, ok := r["manual"].(map[string]any); ok {
		url, _ := m["url"].(string)
		instruction, _ := m["instruction"].(string)
		r["manual"] = map[string]string{"url": url, "instruction": instruction}
	}
	notApplied := i.setChecks(&checks, answer)

	r["station"] = i.station.State()
	if err := i.station.ReadBack(ctx, &checks); err != nil {
		if op.Code(err) != op.CodeStationMissing {
			return fail(err)
		}
		notApplied = append(notApplied, err.Error())
	}
	if len(notApplied) > 0 {
		err := op.Errorf(op.CodeNotApplied, "init of %s reads back different: %s", i.p.Repo, strings.Join(notApplied, "; "))
		return checks.Fill(r, notes, nil), err
	}
	return checks.Fill(r, notes, nil), nil
}

// setChecks records the Worker's checks and returns what they find different.
func (i *initRepo) setChecks(checks *op.Checks, answer nibfinapp.InitReadBackAnswer) []string {
	planned := map[string]op.Step{}
	for _, s := range i.steps {
		planned[s.ID] = s
	}
	var notApplied []string
	for _, c := range answer.Steps {
		id := printable(c.ID)
		s, ok := planned[id]
		if !ok {
			s = op.Step{ID: id, Action: id}
		}
		state, problem := printable(c.State), printable(c.Problem)
		if id == registerItem && c.Confirmed {
			state = stateRegister
			if s.NoChange {
				state = stateNoChange
			}
		}
		checks.Set(s, c.Confirmed, state, problem)
		if !c.Confirmed {
			notApplied = append(notApplied, problem)
		}
	}
	if answer.State != nibfinapp.InitConfirmed && len(notApplied) == 0 {
		notApplied = append(notApplied, "the Nibfin Worker did not confirm it")
	}
	return notApplied
}
