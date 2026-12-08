package op

import (
	"context"

	"github.com/taco3064/gh-nibfin/internal/profile"
)

// The checks that decide whether runner add, runner remove and login can act
// on nibfin-host. Each entry point makes them in Plan and then hands Plan,
// Apply and ReadBack to the nibfin-host operation. When the Nibfin Worker
// lookup, setup or the user's nibfin-host that a command needs is missing,
// the command stops and says what to run first.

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
// h. A stopped machine cannot be asked, so callers check that first.
func ownHost(ctx context.Context, h runnerHost, user int64) (bool, error) {
	n, err := loadHost(ctx, h, user)
	if err != nil {
		return false, err
	}
	in, ok := n.inst()
	return ok && (in.Settings != nil || in.SettingsErr != ""), nil
}

// ofProfile names the test profile in a message; "" without one.
func ofProfile() string {
	if profile.Name() == "" {
		return ""
	}
	return " of the profile " + profile.Name()
}

// errNoLookup is a command without the Worker lookup.
func errNoLookup() error {
	what := "this command"
	if profile.Name() != "" {
		what = "the profile " + profile.Name()
	}
	return Errorf(CodeInvalidArgument, "%s needs the Nibfin Worker lookup, which is not configured", what)
}

// errStopped is a command that cannot read which nibfin-host is on a stopped
// machine.
func errStopped(h runnerHost, then string) error {
	return Errorf(CodeMachineStopped, "%s is stopped, so nibfin-host%s on it cannot be read; start it (podman machine start)%s", h.Describe(), ofProfile(), then)
}

// RunnerAdd is the entry point of runner add. It manages nibfin-host once
// the gh user has run setup, with --org, or when their nibfin-host is
// already on this host; otherwise it stops and says to run setup first.
// With a registration code it connects the user's nibfin-host to the code's
// Worker instead.
func RunnerAdd(p RunnerAddParams) Operation {
	return &router{name: "runner add", choose: func(ctx context.Context) (Operation, error) {
		if p.Code != "" {
			if err := validateConnect(p); err != nil {
				return nil, err
			}
			if Nibfin == nil {
				return nil, errNoLookup()
			}
			return &hostConnect{p: p}, nil
		}
		base := &runnerAdd{p: p}
		if err := base.validate(); err != nil {
			return nil, err
		}
		if p.Worker != "" && p.Org == "" {
			return nil, Errorf(CodeInvalidArgument, "--worker needs --org (the organization's Nibfin Worker URL) or --code (the Worker URL the registration code is for)")
		}
		if Nibfin == nil {
			return nil, errNoLookup()
		}
		Checking(ctx, "gh account")
		c, err := Nibfin.Caller(ctx)
		if err != nil {
			return nil, err
		}
		add := &hostAdd{runnerAdd: base, caller: c}
		if p.Org != "" || c.SetupAccount {
			return add, nil
		}
		if err := base.detect(ctx); err != nil {
			return nil, err
		}
		if base.host.NeedsStart() {
			return nil, errStopped(base.host, " or give --org, then run gh nibfin runner add again")
		}
		own, err := ownHost(ctx, base.host, c.ID)
		if err != nil {
			return nil, err
		}
		if !own {
			what := ""
			if profile.Name() != "" {
				what = "the profile " + profile.Name() + " has "
			}
			return nil, Errorf(CodeWorkerMissing, "%sno Nibfin App %q of %s and no nibfin-host on %s; run gh nibfin setup first, or add the host to an organization's Worker with gh nibfin runner add %s --org <org>", what, c.AppName, c.Login, base.host.Describe(), p.Provider)
		}
		return add, nil
	}}
}

// RunnerRemove is the entry point of runner remove. It manages the gh user's
// nibfin-host on this host and stops with no_runners when there is none.
func RunnerRemove(p RunnerRemoveParams) Operation {
	return &router{name: "runner remove", choose: func(ctx context.Context) (Operation, error) {
		if _, ok := lookupProvider(p.Provider); !ok {
			return nil, Errorf(CodeInvalidArgument, "unknown provider %q; use claude or codex", p.Provider)
		}
		if Nibfin == nil {
			return nil, errNoLookup()
		}
		Checking(ctx, "gh account")
		c, err := Nibfin.Caller(ctx)
		if err != nil {
			return nil, err
		}
		h, err := detectHost(ctx)
		if err != nil {
			return nil, err
		}
		if h.NeedsStart() {
			return nil, errStopped(h, ", then run gh nibfin runner remove again")
		}
		own, err := ownHost(ctx, h, c.ID)
		if err != nil {
			return nil, err
		}
		if !own {
			return nil, Errorf(CodeNoRunners, "no nibfin-host%s for %s on %s; add Runners first: gh nibfin runner add %s", ofProfile(), c.Login, h.Describe(), p.Provider)
		}
		return &hostRemove{p: p, host: h, caller: c}, nil
	}}
}

// hostLogin is login's rule: the providers with slots in the gh user's
// nibfin-host on this host are the ones login acts on (Proposal R5.34), and
// the login runs that nibfin-host's image. Without a nibfin-host, or without
// a slot of the named provider (or of any, without one), it is no_runners.
func (l *login) hostLogin(ctx context.Context) (map[string]bool, error) {
	if Nibfin == nil {
		return nil, errNoLookup()
	}
	if l.nf != nil {
		return l.nf, nil
	}
	c, err := Nibfin.Caller(ctx)
	if err != nil {
		return nil, err
	}
	n, err := loadHost(ctx, l.host, c.ID)
	if err != nil {
		return nil, err
	}
	set, err := n.settings()
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	if set != nil {
		for _, p := range providerTable {
			if set.Slots(p.name) > 0 {
				have[p.name] = true
			}
		}
	}
	if len(have) == 0 || l.p.Provider != "" && !have[l.p.Provider] {
		what, add := "Runners", "<claude|codex>"
		if l.p.Provider != "" {
			what, add = l.p.Provider+" Runners", l.p.Provider
		}
		return nil, Errorf(CodeNoRunners, "no %s%s for %s on %s; add Runners first: gh nibfin runner add %s", what, ofProfile(), c.Login, l.host.Describe(), add)
	}
	if l.ref == "" {
		l.ref = set.Image
	}
	l.nf = have
	return have, nil
}
