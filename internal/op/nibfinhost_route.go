package op

import (
	"context"

	"github.com/taco3064/gh-nibfin/internal/profile"
)

// The checks that decide whether station add, station remove and login can act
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

// StationAdd is the entry point of station add. It manages the gh user's
// nibfin-host (the station) on this host. With a registration code it makes
// sure the provider is on the station and then connects the station to the
// code's installation.
func StationAdd(p StationAddParams) Operation {
	return &router{name: "station add", choose: func(ctx context.Context) (Operation, error) {
		base := &runnerAdd{p: p}
		if err := base.validate(); err != nil {
			return nil, err
		}

		if Nibfin == nil {
			return nil, errNoLookup()
		}
		var code parsedCode
		if p.Code != "" {
			var err error
			if code, err = parseCode(p.Code); err != nil {
				return nil, err
			}
		}
		// A code with named repositories is for a machine whose operator has
		// no gh sign-in: it says which GitHub user id the station belongs to.
		c := Caller{ID: code.user}
		if !code.limited() {
			Checking(ctx, "gh account")
			var err error
			if c, err = Nibfin.Caller(ctx); err != nil {
				return nil, err
			}
		}
		add := &hostAdd{runnerAdd: base, caller: c, ensure: p.Code != "", code: code}
		if p.Code == "" {
			return add, nil
		}
		return &codeAdd{add: add, conn: &hostConnect{p: p}}, nil
	}}
}

// StationRemove is the entry point of station remove. It manages the gh user's
// nibfin-host on this host, or the station limited to named repositories
// without reading a gh user, and stops with no_stations when there is none.
func StationRemove(p StationRemoveParams) Operation {
	return &router{name: "station remove", choose: func(ctx context.Context) (Operation, error) {
		if _, ok := lookupProvider(p.Provider); !ok {
			return nil, Errorf(CodeInvalidArgument, "unknown provider %q; use claude", p.Provider)
		}
		if Nibfin == nil {
			return nil, errNoLookup()
		}
		lim := FindLimitedStation(ctx)
		c := Caller{ID: lim.User}
		if !lim.Found {
			Checking(ctx, "gh account")
			var err error
			if c, err = Nibfin.Caller(ctx); err != nil {
				return nil, lim.Explain(err)
			}
		}
		h, err := detectHost(ctx)
		if err != nil {
			return nil, err
		}
		if h.NeedsStart() {
			return nil, errStopped(h, ", then run gh nibfin station remove again")
		}
		own, err := ownHost(ctx, h, c.ID)
		if err != nil {
			return nil, err
		}
		if !own {
			return nil, Errorf(CodeNoStations, "no nibfin-host%s for %s on %s; add a station first: gh nibfin station add %s", ofProfile(), c.name(), h.Describe(), p.Provider)
		}
		return &hostRemove{p: p, host: h, caller: c}, nil
	}}
}

// hostLogin is login's rule: the providers on the gh user's
// nibfin-host on this host are the ones login acts on (Proposal R5.34), and
// the login runs that nibfin-host's image. A station for a registration code
// with named repositories is used without reading a gh user (Proposal R5.102).
// Without a nibfin-host, or without the named provider on it (or any, without
// one), it is no_stations.
func (l *login) hostLogin(ctx context.Context) (map[string]bool, error) {
	if Nibfin == nil {
		return nil, errNoLookup()
	}
	if l.nf != nil {
		return l.nf, nil
	}
	inv, err := readHosts(ctx, l.host)
	if err != nil {
		return nil, err
	}
	var c Caller
	if h, ok := limitedStation(inv); ok {
		c.ID = h.User
	} else if c, err = Nibfin.Caller(ctx); err != nil {
		return nil, err
	}
	n := &nfHost{h: l.host, user: c.ID, inv: inv}
	set, err := n.settings()
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	if set != nil {
		for _, p := range providerTable {
			if set.HasProvider(p.name) {
				have[p.name] = true
			}
		}
	}
	if len(have) == 0 || l.p.Provider != "" && !have[l.p.Provider] {
		what, add := "jobs", "claude"
		if l.p.Provider != "" {
			what, add = l.p.Provider+" jobs", l.p.Provider
		}
		return nil, Errorf(CodeNoStations, "no %s%s for %s on %s; add a station first: gh nibfin station add %s", what, ofProfile(), c.name(), l.host.Describe(), add)
	}
	if l.ref == "" {
		l.ref = set.Image
	}
	l.nf = have
	return have, nil
}
