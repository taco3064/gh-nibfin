package op

import (
	"context"

	"github.com/taco3064/gh-nibfin/internal/profile"
)

// The routing of runner add, runner remove and login between nibfin-host
// and the earlier Actions runners. Each entry point decides its path in
// Plan and then hands Plan, Apply and ReadBack to the chosen operation.
// Without op.Nibfin (set by internal/cmd) the earlier path is taken.
//
// With a test profile the earlier path is never taken: the Actions runners
// and workflow files belong to no profile, so a command stops instead and
// says what the profile needs first.

// router holds the chosen operation.
type router struct {
	chosen Operation
	choose func(ctx context.Context) (Operation, error)
	name   string
}

func (r *router) pick(ctx context.Context) (Operation, error) {
	if r.chosen == nil {
		o, err := r.choose(ctx)
		if err != nil {
			return nil, err
		}
		r.chosen = o
	}
	return r.chosen, nil
}

func (r *router) Plan(ctx context.Context) (Plan, error) {
	o, err := r.pick(ctx)
	if err != nil {
		return Plan{Operation: r.name, Steps: []Step{}, Confirm: true}, err
	}
	return o.Plan(ctx)
}

func (r *router) Apply(ctx context.Context, p Plan) error {
	o, err := r.pick(ctx)
	if err != nil {
		return err
	}
	return o.Apply(ctx, p)
}

func (r *router) ReadBack(ctx context.Context, p Plan) (Result, error) {
	o, err := r.pick(ctx)
	if err != nil {
		return nil, err
	}
	return o.ReadBack(ctx, p)
}

func (r *router) ReadBackAfterApplyError() bool {
	rb, ok := r.chosen.(ReadsBackAfterApplyError)
	return ok && rb.ReadBackAfterApplyError()
}

// ownHost reports whether settings.json of the user's nibfin-host exists on
// h. A stopped machine cannot be asked, so it reports false.
func ownHost(ctx context.Context, h runnerHost, user int64) (bool, error) {
	if h.NeedsStart() {
		return false, nil
	}
	n, err := loadHost(ctx, h, user)
	if err != nil {
		return false, err
	}
	in, ok := n.inst()
	return ok && (in.Settings != nil || in.SettingsErr != ""), nil
}

// profileStopped is machine_stopped for a routing that depends on a stopped
// machine's nibfin-host while a profile is selected.
func profileStopped(h runnerHost) error {
	return Errorf(CodeMachineStopped, "%s is stopped, so the nibfin-host of the profile %s there cannot be read; start it (podman machine start) and run the command again", h.Describe(), profile.Name())
}

// errNoLookup is a profile without op.Nibfin, which only the Actions route
// would be left for.
func errNoLookup() error {
	return Errorf(CodeInvalidArgument, "the profile %s needs the Nibfin Worker lookup, which is not configured", profile.Name())
}

// RunnerAdd is the entry point of runner add. It manages nibfin-host when
// --org or --worker is given, setup has run for the gh user, or the user's
// nibfin-host is on this host; otherwise it adds Actions runners as before,
// or with a profile stops with worker_missing.
func RunnerAdd(p RunnerAddParams) Operation {
	return &router{name: "runner add", choose: func(ctx context.Context) (Operation, error) {
		old := &runnerAdd{p: p}
		if p.Worker != "" && p.Org == "" {
			return nil, Errorf(CodeInvalidArgument, "--worker needs --org: it is the organization's Nibfin Worker URL")
		}
		if Nibfin == nil {
			if profile.Name() != "" {
				return nil, errNoLookup()
			}
			if p.Org != "" {
				return nil, Errorf(CodeInvalidArgument, "--org needs the Nibfin Worker lookup, which is not configured")
			}
			return old, nil
		}
		Checking(ctx, "gh account")
		c, err := Nibfin.Caller(ctx)
		if err != nil {
			return nil, err
		}
		add := &hostAdd{runnerAdd: old, caller: c}
		if p.Org != "" || c.SetupAccount {
			return add, nil
		}
		if err := old.detect(ctx); err != nil {
			return nil, err
		}
		if profile.Name() != "" && old.host.NeedsStart() {
			return nil, profileStopped(old.host)
		}
		own, err := ownHost(ctx, old.host, c.ID)
		if err != nil {
			return nil, err
		}
		if own {
			return add, nil
		}
		if profile.Name() != "" {
			return nil, Errorf(CodeWorkerMissing, "the profile %s has no Nibfin App %q of %s and no nibfin-host on %s; run gh nibfin setup first", profile.Name(), c.AppName, c.Login, old.host.Describe())
		}
		return old, nil
	}}
}

// RunnerRemove is the entry point of runner remove. It manages nibfin-host
// when the gh user's nibfin-host is on this host; otherwise it removes
// Actions runners as before, or with a profile stops with no_runners.
func RunnerRemove(p RunnerRemoveParams) Operation {
	return &router{name: "runner remove", choose: func(ctx context.Context) (Operation, error) {
		old := &runnerRemove{p: p}
		if Nibfin == nil {
			if profile.Name() != "" {
				return nil, errNoLookup()
			}
			return old, nil
		}
		Checking(ctx, "gh account")
		c, err := Nibfin.Caller(ctx)
		if err != nil {
			return nil, err
		}
		if err := old.detect(ctx); err != nil {
			return nil, err
		}
		if profile.Name() != "" && old.host.NeedsStart() {
			return nil, profileStopped(old.host)
		}
		own, err := ownHost(ctx, old.host, c.ID)
		if err != nil {
			return nil, err
		}
		if own {
			return &hostRemove{p: p, host: old.host, caller: c}, nil
		}
		if profile.Name() != "" {
			return nil, Errorf(CodeNoRunners, "no nibfin-host of the profile %s for %s on %s; add Runners first: gh nibfin runner add %s", profile.Name(), c.Login, old.host.Describe(), p.Provider)
		}
		return old, nil
	}}
}

// hostLogin is login's rule on a host with the gh user's nibfin-host: the
// providers with slots there are the ones login acts on (Proposal R5.34),
// and the login runs that nibfin-host's image. ok is false when the user
// has no nibfin-host here, or it has no slot of the named provider (or of
// any, without one): then the earlier rule of the Actions runners applies.
// With a profile that case is no_runners instead.
func (l *login) hostLogin(ctx context.Context) (have map[string]bool, ok bool, err error) {
	if Nibfin == nil {
		if profile.Name() != "" {
			return nil, false, errNoLookup()
		}
		return nil, false, nil
	}
	if l.nf != nil {
		return l.nf, true, nil
	}
	c, err := Nibfin.Caller(ctx)
	if err != nil {
		return nil, false, err
	}
	n, err := loadHost(ctx, l.host, c.ID)
	if err != nil {
		return nil, false, err
	}
	set, err := n.settings()
	if err != nil {
		return nil, false, err
	}
	// none is the outcome without the slots login needs.
	none := func() (map[string]bool, bool, error) {
		if profile.Name() == "" {
			return nil, false, nil
		}
		what, add := "Runners", "<claude|codex>"
		if l.p.Provider != "" {
			what, add = l.p.Provider+" Runners", l.p.Provider
		}
		return nil, false, Errorf(CodeNoRunners, "no %s of the profile %s for %s on %s; add Runners first: gh nibfin runner add %s", what, profile.Name(), c.Login, l.host.Describe(), add)
	}
	if set == nil {
		return none()
	}
	have = map[string]bool{}
	for _, p := range providerTable {
		if set.Slots(p.name) > 0 {
			have[p.name] = true
		}
	}
	if len(have) == 0 || l.p.Provider != "" && !have[l.p.Provider] {
		return none()
	}
	if l.ref == "" {
		l.ref = set.Image
	}
	l.nf = have
	return have, true, nil
}
