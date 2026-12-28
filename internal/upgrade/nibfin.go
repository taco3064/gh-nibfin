// Package upgrade is the upgrade operation of the shared operation layer
// (Proposal R5.38, R5.40, R5.93). It changes no repository, deploys no Worker
// and syncs no App: it moves this host's nibfin-host to the latest attested
// image and says which installations have yet to accept the App's new
// permissions. It lives outside internal/op because image and setup import op
// for their error codes.
package upgrade

import (
	"context"
	"errors"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/appauth"
	"github.com/taco3064/gh-nibfin/internal/image"
	"github.com/taco3064/gh-nibfin/internal/nibfinapp"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/setup"
)

// latestImage finds the latest attested image and the nibfin-core commit it
// was built from; tests replace it.
var latestImage = image.LatestRelease

// Params are the inputs of upgrade. Exactly one of Terminal and Interact is
// set by the caller; neither is serialised.
type Params struct {
	// Repo is -R as given. upgrade changes no repository: it only notes that
	// the value is not used.
	Repo string `json:"repo,omitempty"`
	// Terminal and Interact reach the person; upgrade asks them nothing.
	Terminal *op.Terminal  `json:"-"`
	Interact op.Interactor `json:"-"`
}

// New is the entry point of upgrade.
func New(p Params) op.Operation { return &hosted{p: p} }

// nibfinHost is this host's nibfin-host part (op.HostUpgradeNibfin).
type nibfinHost interface {
	// Installed reports whether it has slots, its unit or a running service.
	Installed() bool
	Describe() string
	// Stale reports a station registered from before the shared Worker.
	Stale() (bool, error)
	ImagePresent(ctx context.Context, ref string) (bool, error)
	Pull(ctx context.Context, ref string) error
	Plan(ctx context.Context, ref string) ([]op.Step, error)
	Apply(ctx context.Context, steps []op.Step) error
	ReadBack(ctx context.Context, checks *op.Checks, r op.Result) error
}

// side is what upgrade reads from GitHub and this host; tests replace it.
type side interface {
	// Account is the gh user.
	Account(ctx context.Context) (caller, error)
	// Host is the user's nibfin-host on this host, nil when there is none.
	Host(ctx context.Context, user int64) (nibfinHost, error)
	// Pending are the notes on the permissions the user's installations have
	// yet to accept.
	Pending(ctx context.Context) ([]string, error)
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

func (s realSide) Account(ctx context.Context) (caller, error) {
	login, id, err := setup.ReadUser(ctx, s.gh)
	return caller{ID: id, Login: login}, err
}

func (realSide) Host(ctx context.Context, user int64) (nibfinHost, error) {
	h, found, err := op.FindNibfinHost(ctx, user)
	if err != nil || !found {
		return nil, err
	}
	return h, nil
}

// Pending reads each of the user's installations with the stored App user
// token; upgrade asks nobody to authorize.
func (s realSide) Pending(ctx context.Context) ([]string, error) {
	var notes []string
	_, err := appauth.With(ctx, s.gh, appauth.IO{}, func(token string) error {
		notes = nil
		list, _, err := nibfinapp.Installations(ctx, token)
		if err != nil {
			return err
		}
		for _, x := range list {
			in, err := nibfinapp.Installed(ctx, token, x.Login)
			if err != nil {
				return err
			}
			if p := in.Pending(); len(p) > 0 {
				notes = append(notes, "the installation on "+x.Login+" has not accepted "+strings.Join(p, ", ")+"; its admin accepts them at "+in.AcceptURL)
			}
		}
		return nil
	})
	if errors.Is(err, appauth.ErrNeeded) {
		return []string{"run gh nibfin setup to authorize the Nibfin App, so that the permissions your installations have yet to accept can be checked"}, nil
	}
	return notes, err
}

// findLimited looks for a station limited to named repositories, and findHost
// reads a user's nibfin-host, neither with a gh sign-in; tests replace them.
var (
	findLimited = op.FindLimitedStation
	findHost    = realSide{}.Host
)

const limitedNote = "This station serves named repositories, so permissions an installation has yet to accept are not checked here. The installation's admin sees them with gh nibfin upgrade under a system user without such a station."

// hosted is upgrade; it keeps what Plan read for Apply and ReadBack.
type hosted struct {
	p Params
	// run is this host's nibfin-host, nil when this machine has no station.
	run     nibfinHost
	planned bool

	ref, commit string
	hostSteps   []op.Step
}

const idImage = "image"

const noStation = "this machine has no station, so there is nothing to update here; add one with gh nibfin station add claude"

// find reads this host's nibfin-host and returns the notes on pending
// permissions. A station limited to named repositories is read by its own user
// id, any other by the gh user's. A station that cannot be run on the latest
// image stops upgrade before any write.
func (u *hosted) find(ctx context.Context) ([]string, error) {
	lim := findLimited(ctx)
	if lim.Found {
		h, err := findHost(ctx, lim.User)
		if err != nil {
			return nil, err
		}
		return []string{limitedNote}, u.use(h)
	}
	op.Checking(ctx, "gh account")
	s, err := newSide()
	if err != nil {
		return nil, lim.Explain(err)
	}
	a, err := s.Account(ctx)
	if err != nil {
		return nil, lim.Explain(err)
	}
	h, err := s.Host(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	if err := u.use(h); err != nil {
		return nil, err
	}
	op.Checking(ctx, "permissions of the Nibfin App")
	return s.Pending(ctx)
}

// use takes h, which may be nil, as the nibfin-host to upgrade.
func (u *hosted) use(h nibfinHost) error {
	// A nibfin-host that station remove took to 0 slots is not installed
	// again.
	if h == nil || !h.Installed() {
		return nil
	}
	stale, err := h.Stale()
	if err != nil {
		return err
	}
	if stale {
		return op.Errorf(op.CodeInvalidArgument, "this station is registered with a Worker gh nibfin no longer uses; run gh nibfin station add claude")
	}
	u.run = h
	return nil
}

func (u *hosted) Plan(ctx context.Context) (op.Plan, error) {
	plan := op.Plan{Operation: "upgrade", Steps: []op.Step{}}
	*u = hosted{p: u.p}
	pending, err := u.find(ctx)
	if err != nil {
		return plan, err
	}
	if u.p.Repo != "" {
		plan.Notes = append(plan.Notes, "upgrade changes no repository; -R "+u.p.Repo+" is not used.")
	}
	if u.run == nil {
		plan.Notes = append(plan.Notes, noStation)
		plan.Notes = append(plan.Notes, pending...)
		plan.ReadOnly, u.planned = true, true
		return plan, nil
	}
	plan.Notes = append(plan.Notes, pending...)
	op.Checking(ctx, "latest image")
	ref, commit, err := latestImage(ctx)
	if err != nil {
		return plan, err
	}
	u.ref, u.commit, u.planned = ref, commit, true
	if u.hostSteps, err = u.run.Plan(ctx, ref); err != nil {
		return plan, err
	}
	present, err := u.run.ImagePresent(ctx, ref)
	if err != nil {
		return plan, err
	}
	img := op.Step{ID: idImage, Action: "pull image", Target: ref, Current: presenceOf(present), Next: "present", NoChange: present}
	steps := append([]op.Step{img}, u.hostSteps...)
	op.Checked(ctx, steps...)
	plan.Steps = append(plan.Steps, steps...)
	plan.ReadOnly = len(op.Appliable(steps)) == 0
	plan.Confirm = !plan.ReadOnly
	return plan, nil
}

func presenceOf(has bool) string {
	if has {
		return "present"
	}
	return "absent"
}

func (u *hosted) Apply(ctx context.Context, plan op.Plan) error {
	if u.planned && u.run == nil {
		return nil
	}
	if u.run == nil {
		return op.Errorf(op.CodeInvalidArgument, "upgrade: Apply needs a Plan on the same operation")
	}
	for _, s := range plan.Changes() {
		if s.ID != idImage {
			continue
		}
		if err := op.Track(ctx, s, func() error { return u.run.Pull(ctx, u.ref) }); err != nil {
			return err
		}
	}
	return u.run.Apply(ctx, op.Changes(u.hostSteps))
}

// ReadBack reads the image and nibfin-host again. The items read so far are
// returned also with an error.
func (u *hosted) ReadBack(ctx context.Context, plan op.Plan) (op.Result, error) {
	if u.planned && u.run == nil {
		var checks op.Checks
		return checks.Fill(op.Result{}, plan.Notes, nil), nil
	}
	if u.run == nil {
		return nil, op.Errorf(op.CodeInvalidArgument, "upgrade: ReadBack needs a Plan on the same operation")
	}
	var checks op.Checks
	checks.Expect(plan.Steps...)
	r := op.Result{"image": u.ref, "commit": u.commit}
	fail := func(err error) (op.Result, error) { return checks.Fill(r, plan.Notes, err), err }
	missing := false
	for _, s := range plan.Steps {
		if s.ID != idImage {
			continue
		}
		has, err := u.run.ImagePresent(ctx, u.ref)
		if err != nil {
			return fail(err)
		}
		checks.Set(s, has, presenceOf(has), "the image is not in local storage")
		missing = !has
	}
	if err := u.run.ReadBack(ctx, &checks, r); err != nil {
		return fail(err)
	}
	checks.Fill(r, plan.Notes, nil)
	if missing {
		return r, op.Errorf(op.CodeNotApplied, "not current after upgrade: the image")
	}
	return r, nil
}
