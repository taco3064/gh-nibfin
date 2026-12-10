// Package setup is gh nibfin setup: it installs the shared Nibfin App, which
// the Owner runs, on the current gh account or on an organization the caller
// administers, and reads the installation back through the shared Worker
// (Proposal R5.25, R5.80). It creates no App and no Worker and never signs in
// to Cloudflare. When the App is already installed it only reports.
//
// The package also holds what the other commands need of the Worker: this
// host's side of it, status's reads and the host commands.
package setup

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// Params are the inputs of setup. Exactly one of Terminal and Interact is
// set by the caller; neither is serialised.
type Params struct {
	// Org installs the App on this organization; the caller must be its
	// active admin.
	Org string `json:"org,omitempty"`
	// Terminal receives the device code, the install page and the notices.
	Terminal *op.Terminal `json:"-"`
	// Interact receives the authorization and the install page as
	// structured steps.
	Interact op.Interactor `json:"-"`
}

// New is the entry point of setup.
func New(p Params) op.Operation { return &setup{p: p} }

// Item ids of the plan and the read-back.
const (
	idOwner   = "owner"
	idLogin   = "login:" + appauth.Provider
	idInstall = "install"
)

// providerGitHub names the structured steps of GitHub's install page.
const providerGitHub = "github"

// What the read-back reports for the install item.
const (
	stateAll           = "installed on all repositories"
	stateSelected      = "installed on selected repositories"
	stateInstallOpened = "install page opened"
)

// repositoryPages bounds the pages of 100 read from the installation's
// repository list.
const repositoryPages = 3

type setup struct {
	p     Params
	gh    RESTClient
	owner owner
	steps map[string]op.Step

	// reauthorized is set once a refused token was discarded, so a run
	// authorizes again at most once.
	reauthorized bool
	// login is the account the App is authorized as.
	login string
	// outcome is what Apply did to the install item.
	outcome string
	notes   []string
}

// io is how this run reaches the person.
func (s *setup) io() appauth.IO {
	if s.p.Terminal != nil {
		return appauth.IO{Terminal: s.p.Terminal}
	}
	return appauth.IO{Interact: s.p.Interact}
}

// withToken calls use with the App user token. When the Worker or GitHub
// refuses the token, it is discarded and the account authorized once more.
func (s *setup) withToken(ctx context.Context, o appauth.IO, use func(token string) error) error {
	session, err := appauth.Token(ctx, s.gh, o)
	if err != nil {
		return err
	}
	s.login = session.Login
	err = use(session.Token)
	if s.reauthorized || !nibfinapp.UserTokenRefused(err) && !appauth.Refused(err) {
		return err
	}
	s.reauthorized = true
	if err := appauth.Invalidate(ctx, s.gh); err != nil {
		return err
	}
	if session, err = appauth.Token(ctx, s.gh, o); err != nil {
		return err
	}
	return use(session.Token)
}

// installation reads the App's installation on the owner through the Worker.
func (s *setup) installation(ctx context.Context, o appauth.IO) (nibfinapp.Installation, error) {
	var in nibfinapp.Installation
	err := s.withToken(ctx, o, func(token string) (err error) {
		in, err = nibfinapp.Installed(ctx, token, s.owner.Login)
		return err
	})
	return in, err
}

func installedState(in nibfinapp.Installation) string {
	if in.Selection == "all" {
		return stateAll
	}
	return stateSelected
}

func (s *setup) Plan(ctx context.Context) (op.Plan, error) {
	plan := op.Plan{Operation: "setup", Steps: []op.Step{}, Confirm: true}
	if s.p.Terminal == nil && s.p.Interact == nil {
		return plan, op.Errorf(op.CodeInvalidArgument, "setup needs a terminal or an interactor")
	}
	op.Checking(ctx, "gh account")
	gh, err := newGitHub()
	if err != nil {
		return plan, err
	}
	s.gh = gh
	o, err := readOwner(ctx, gh, s.p.Org)
	if err != nil {
		return plan, err
	}
	s.owner = o
	ownerStep := op.Step{ID: idOwner, Action: "install for account", Target: o.Login, Detail: "the current gh account", Current: "signed in", Next: "signed in", NoChange: true}
	if o.org() {
		ownerStep.Action, ownerStep.Detail, ownerStep.Current, ownerStep.Next = "install for organization", "you are an active admin", "admin", "admin"
	}
	plan.Steps = append(plan.Steps, ownerStep)
	op.Checked(ctx, ownerStep)

	// Plan reaches nobody: without a usable token the authorization is an
	// item of its own, done by Apply.
	slug := nibfinapp.Current().AppSlug
	login := op.Step{ID: idLogin, Action: "authorize", Target: "Nibfin App " + slug, Detail: "with a device code; the token is kept on this machine", Current: "not authorized", Next: "authorized"}
	install := op.Step{ID: idInstall, Action: "check or open", Target: "installation of " + slug + " on " + o.Login, Detail: "checked after authorization", Next: "installed", AfterStart: true}
	op.Checking(ctx, "installation of the Nibfin App")
	in, err := s.installation(ctx, appauth.IO{})
	switch {
	case errors.Is(err, appauth.ErrNeeded):
	case err != nil:
		return plan, err
	default:
		login.Current, login.Next, login.NoChange = "authorized as "+s.login, "authorized as "+s.login, true
		login.Detail = "the stored token"
		install.AfterStart = false
		if in.Installed {
			install.Current, install.Next, install.NoChange = installedState(in), installedState(in), true
			install.Detail = "read back through the Nibfin Worker"
		} else {
			install.Current, install.Detail = "not installed", "open the install page and wait"
		}
	}
	plan.Steps = append(plan.Steps, login, install)
	op.Checked(ctx, login, install)
	s.steps = map[string]op.Step{}
	for _, st := range plan.Steps {
		s.steps[st.ID] = st
	}
	if !install.NoChange {
		plan.Notes = []string{"When the App is not installed yet, setup opens " + nibfinapp.InstallURL() + ": choose the account " + o.Login + ", choose the repositories, then Install."}
	}
	plan.ReadOnly = len(plan.Changes()) == 0
	plan.Confirm = !plan.ReadOnly
	return plan, nil
}

func (s *setup) Apply(ctx context.Context, _ op.Plan) error {
	if s.steps == nil {
		return op.Errorf(op.CodeInvalidArgument, "setup applies only a plan it made")
	}
	if st := s.steps[idLogin]; !st.NoChange {
		err := op.Track(ctx, st, func() error {
			_, err := appauth.Token(ctx, s.gh, s.io())
			return err
		})
		if err != nil {
			return err
		}
	}
	in, err := s.installation(ctx, s.io())
	if err != nil {
		op.Failed(ctx, s.steps[idInstall], err)
		return err
	}
	if in.Installed {
		return nil
	}
	err = op.Track(ctx, s.steps[idInstall], func() error {
		s.io().Show(providerGitHub, nibfinapp.InstallURL(), "Install the Nibfin App: choose "+s.owner.Login+", choose the repositories, then Install")
		s.outcome = stateInstallOpened
		return nil
	})
	if err != nil {
		return err
	}
	return s.waitInstalled(ctx)
}

// account is the result's account.
type account struct {
	Login string `json:"login"`
	Type  string `json:"type"`
}

func (a account) String() string { return a.Login + " (" + a.Type + ")" }

// installationID is the result's installation.
type installationID struct {
	ID        int64  `json:"id"`
	Selection string `json:"repository_selection"`
}

func (i installationID) String() string {
	return fmt.Sprintf("%d, %s repositories", i.ID, i.Selection)
}

// repositories are the selected repositories an installation covers.
type repositories struct {
	Names []string `json:"names"`
	// Complete is false when there are more than were read.
	Complete bool `json:"complete"`
}

func (r repositories) String() string {
	s := strings.Join(r.Names, ", ")
	if !r.Complete {
		s += " (and more)"
	}
	return s
}

// pending is what the installation has not accepted yet.
type pending struct {
	Permissions map[string]string `json:"permissions"`
	Events      []string          `json:"events"`
	AcceptURL   string            `json:"accept_url"`
	list        []string
}

func (p pending) String() string { return strings.Join(p.list, ", ") + "; accept at " + p.AcceptURL }

// selected lists the repositories of the installation id. The Worker names
// only repositories it is asked about, so GitHub's own list is read with the
// same App user token.
func (s *setup) selected(ctx context.Context, o appauth.IO, id int64) (repositories, error) {
	out := repositories{Names: []string{}}
	err := s.withToken(ctx, o, func(token string) error {
		out.Names = []string{}
		for page := 1; page <= repositoryPages; page++ {
			var r struct {
				Total        int `json:"total_count"`
				Repositories []struct {
					FullName string `json:"full_name"`
				} `json:"repositories"`
			}
			path := fmt.Sprintf("user/installations/%d/repositories?per_page=100&page=%d", id, page)
			if err := appauth.Get(ctx, token, path, &r); err != nil {
				return err
			}
			for _, x := range r.Repositories {
				if op.ValidRepo(x.FullName) {
					out.Names = append(out.Names, x.FullName)
				}
			}
			out.Complete = len(out.Names) >= r.Total
			if out.Complete || len(r.Repositories) == 0 {
				break
			}
		}
		return nil
	})
	return out, err
}

// ReadBack reads the installation again through the Worker. The items read so
// far are returned also with an error.
func (s *setup) ReadBack(ctx context.Context, plan op.Plan) (op.Result, error) {
	var checks op.Checks
	checks.Expect(plan.Steps...)
	r := op.Result{"account": account{Login: s.owner.Login, Type: s.owner.Type}}
	fail := func(err error) (op.Result, error) { return checks.Fill(r, s.notes, err), err }
	step := func(id string) op.Step { return s.steps[id] }

	checks.Set(step(idOwner), true, step(idOwner).Current, "")
	// A device flow in the read-back would not reach the Dashboard, which
	// streams interactive steps only while it applies.
	o := appauth.IO{Terminal: s.p.Terminal}
	in, err := s.installation(ctx, o)
	if err != nil {
		return fail(err)
	}
	checks.Set(step(idLogin), true, "authorized as "+s.login, "")
	if !in.Installed {
		state := "not installed"
		if s.outcome != "" {
			state = s.outcome
		}
		checks.Set(step(idInstall), false, state, "not installed: finish at "+nibfinapp.InstallURL()+", then run gh nibfin setup again")
		return checks.Fill(r, s.notes, nil), nil
	}
	r["installation"] = installationID{ID: in.ID, Selection: in.Selection}
	if in.Selection == "all" {
		r["repositories"] = "all"
	} else {
		repos, err := s.selected(ctx, o, in.ID)
		if err != nil {
			return fail(err)
		}
		r["repositories"] = repos
	}
	checks.Set(step(idInstall), true, installedState(in), "")
	notes := s.notes
	if list := in.Pending(); len(list) > 0 {
		r["pending"] = pending{Permissions: in.Permissions, Events: in.Events, AcceptURL: in.AcceptURL, list: list}
		notes = append(notes, "The installation has not accepted "+strings.Join(list, ", ")+"; its admin accepts them at "+in.AcceptURL)
	}
	return checks.Fill(r, notes, nil), nil
}
