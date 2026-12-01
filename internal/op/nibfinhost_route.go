package op

import "context"

// The routing of runner add, runner remove and login between nibfin-host
// and the earlier Actions runners. Each entry point decides its path in
// Plan and then hands Plan, Apply and ReadBack to the chosen operation.
// Without op.Nibfin (set by internal/cmd) the earlier path is taken.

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

// RunnerAdd is the entry point of runner add. It manages nibfin-host when
// --org or --worker is given, setup has run for the gh user, or the user's
// nibfin-host is on this host; otherwise it adds Actions runners as before.
func RunnerAdd(p RunnerAddParams) Operation {
	return &router{name: "runner add", choose: func(ctx context.Context) (Operation, error) {
		old := &runnerAdd{p: p}
		if p.Worker != "" && p.Org == "" {
			return nil, Errorf(CodeInvalidArgument, "--worker needs --org: it is the organization's Nibfin Worker URL")
		}
		if Nibfin == nil {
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
		own, err := ownHost(ctx, old.host, c.ID)
		if err != nil || !own {
			return old, err
		}
		return add, nil
	}}
}

// RunnerRemove is the entry point of runner remove. It manages nibfin-host
// when the gh user's nibfin-host is on this host; otherwise it removes
// Actions runners as before.
func RunnerRemove(p RunnerRemoveParams) Operation {
	return &router{name: "runner remove", choose: func(ctx context.Context) (Operation, error) {
		old := &runnerRemove{p: p}
		if Nibfin == nil {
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
		own, err := ownHost(ctx, old.host, c.ID)
		if err != nil || !own {
			return old, err
		}
		return &hostRemove{p: p, host: old.host, caller: c}, nil
	}}
}

// hostLogin is login's rule on a host with the gh user's nibfin-host: the
// providers with slots there are the ones login acts on (Proposal R5.34),
// and the login runs that nibfin-host's image. ok is false when the user
// has no nibfin-host here, and the earlier rule applies.
func (l *login) hostLogin(ctx context.Context) (have map[string]bool, ok bool, err error) {
	if Nibfin == nil {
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
	if err != nil || set == nil {
		return nil, false, err
	}
	have = map[string]bool{}
	for _, p := range providerTable {
		if set.Slots(p.name) > 0 {
			have[p.name] = true
		}
	}
	where := l.host.Describe()
	if l.p.Provider != "" && !have[l.p.Provider] {
		return nil, true, Errorf(CodeNoRunners, "no %s Runners on %s; add Runners first: gh nibfin runner add %s", l.p.Provider, where, l.p.Provider)
	}
	if len(have) == 0 {
		return nil, true, Errorf(CodeNoRunners, "no Runners on %s; add Runners first: gh nibfin runner add <claude|codex>", where)
	}
	if l.ref == "" {
		l.ref = set.Image
	}
	l.nf = have
	return have, true, nil
}
