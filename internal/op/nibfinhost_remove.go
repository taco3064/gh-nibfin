package op

import (
	"context"
	"fmt"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/host"
	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// RunnerRemoveParams are the inputs of runner remove. Count 0 removes all of
// the provider's Runner slots on the host.
type RunnerRemoveParams struct {
	Provider    string `json:"provider"`
	Count       int    `json:"count"`
	DeleteLogin bool   `json:"deleteLogin"`
}

const actDeleteVolume = "delete volume"

// hostRemove is runner remove for nibfin-host (Proposal R5.31, R5.32,
// R6.23): it lowers the provider's slots and restarts nibfin-host at once,
// so the Worker sends no new job beyond the new count while running job
// containers keep running and are re-attached. At 0 slots in total it waits
// for the running jobs, stops nibfin-host, removes its unit, revokes the
// host key and deletes it; settings.json stays with 0 slots, so a later
// runner add reuses its Worker (R5.91).
type hostRemove struct {
	p      RunnerRemoveParams
	prov   provider
	host   runnerHost
	caller Caller

	n      *nfHost
	cur    *runners.HostSettings
	next   *runners.HostSettings
	worker HostWorker
	entry  host.Autostart
	steps  []Step
	// key is the host key Apply revoked, kept in memory for ReadBack.
	key string
	// wrote is true once Apply wrote anything.
	wrote bool
	// stopped is true once Apply stopped nibfin-host. Its "wait" item ran
	// before the stop, so no job runs any more, and the container is gone:
	// a later wait would only find no status feed to read.
	stopped bool
}

func removeSettingsStep(p string) Step {
	return Step{ID: idSettings, Action: "set slots", Target: p}
}

func (r *hostRemove) Plan(ctx context.Context) (Plan, error) {
	plan := Plan{Operation: "runner remove", Steps: []Step{}, Confirm: true}
	p, ok := lookupProvider(r.p.Provider)
	if !ok {
		return plan, Errorf(CodeInvalidArgument, "unknown provider %q; use claude or codex", r.p.Provider)
	}
	if r.p.Count < 0 {
		return plan, Errorf(CodeInvalidArgument, "count must not be negative, got %d", r.p.Count)
	}
	r.prov = p
	where := r.host.Describe()
	n, err := loadHost(ctx, r.host, r.caller.ID)
	if err != nil {
		return plan, err
	}
	r.n = n
	if r.cur, err = n.settings(); err != nil {
		return plan, err
	}
	if r.cur == nil {
		return plan, Errorf(CodeNoRunners, "no nibfin-host for %s on %s; add Runners first: gh nibfin runner add %s", r.caller.Login, where, p.name)
	}
	have := r.cur.Slots(p.name)
	in, _ := n.inst()
	// A removal to 0 slots that was cancelled, or whose wait failed, left
	// the settings at 0 with nibfin-host still installed: a rerun finishes
	// it.
	unfinished := r.cur.Total() == 0 && (in.HasUnit || in.Running() || in.Key)
	if have == 0 && !r.p.DeleteLogin && !unfinished {
		return plan, Errorf(CodeNoRunners, "no %s Runners on %s; add Runners first: gh nibfin runner add %s", p.name, where, p.name)
	}
	left := 0
	if r.p.Count > 0 {
		left = max(0, have-r.p.Count)
	}
	r.next = r.cur.Clone()
	r.next.SetSlots(p.name, left)
	total := r.next.Total()
	st, live := n.status(ctx)
	busy := "no job running"
	if live {
		busy = fmt.Sprintf("%d of them busy; running jobs finish first", st.Busy(p.name))
	}
	set := removeSettingsStep(p.name)
	set.Detail, set.Current, set.Next, set.NoChange = n.dir()+"/settings.json; "+busy+"; verification slots are kept", fmt.Sprint(have), fmt.Sprint(left), have == left
	plan.Steps = append(plan.Steps, set)
	if in.Running() && (!set.NoChange || live && !st.TotalsMatch(r.cur)) {
		plan.Steps = append(plan.Steps, Step{ID: idService, Action: "restart", Target: n.service(), Detail: "applies the slots at once; running jobs keep running and finish", Current: "active", Next: "active"})
	}
	if total == 0 {
		plan.Steps = append(plan.Steps, r.zeroSteps(ctx, in)...)
		if r.worker == nil {
			Checking(ctx, "Nibfin Worker")
			if r.worker, err = Nibfin.Worker(ctx, WorkerQuery{Saved: r.cur.Worker}); err != nil {
				return plan, err
			}
		}
	}
	if r.p.DeleteLogin && left == 0 {
		has, err := volumeExists(ctx, r.host, p.volume())
		if err != nil {
			return plan, err
		}
		vs := Step{ID: "volume:" + p.volume(), Action: actDeleteVolume, Target: p.volume(), Detail: "once no " + p.name + " job runs", Current: presence(has), Next: "absent", NoChange: !has}
		plan.Steps = append(plan.Steps, vs)
	}
	if total == 0 {
		steps, err := r.autostartSteps(ctx)
		if err != nil {
			return plan, err
		}
		plan.Steps = append(plan.Steps, steps...)
	}
	Checked(ctx, plan.Steps...)
	r.steps = plan.Steps
	plan.ReadOnly = len(plan.Changes()) == 0
	return plan, nil
}

// zeroSteps are the items of the last slot: wait, stop, unit, revoke.
func (r *hostRemove) zeroSteps(ctx context.Context, in runners.HostInstance) []Step {
	n := r.n
	running := in.Running()
	return []Step{
		{ID: "wait", Action: "wait for running jobs", Target: runners.HostName(r.caller.ID), Detail: "reads nibfin-host's status feed; no timer", Next: "no job running", NoChange: !running},
		{ID: "stop", Action: "stop", Target: n.service(), Current: orUnknown(in.Active), Next: "inactive", NoChange: !running},
		{ID: idUnit, Action: "remove unit", Target: n.unitPath(), Current: presence(in.HasUnit), Next: "absent", NoChange: !in.HasUnit},
		{ID: idHostKey, Action: "revoke host key", Target: r.cur.Name, Detail: "with the Nibfin Worker " + r.cur.Worker + "; then " + n.dir() + "/host-key is deleted", Current: presence(in.Key), Next: "revoked", NoChange: !in.Key},
	}
}

// autostartSteps remove the autostart entry when no other nibfin-host, of
// another user or another profile, remains on the host (Proposal R5.16).
func (r *hostRemove) autostartSteps(ctx context.Context) ([]Step, error) {
	for _, h := range r.n.inv.Hosts {
		own := h.User == r.caller.ID && h.Profile == profile.Name()
		if !own && h.NeedsAutostart() {
			return nil, nil
		}
	}
	as, err := r.host.Autostart(ctx)
	if err != nil {
		return nil, autostartError(ctx, err)
	}
	r.entry = as
	if as.Kind == "" || !as.Present {
		return nil, nil
	}
	s := autostartStep(actRemoveAutostart, as)
	s.Current, s.Next = entryState(as), "absent"
	return []Step{s}, nil
}

func (r *hostRemove) ReadBackAfterApplyError() bool { return r.wrote }

func (r *hostRemove) Apply(ctx context.Context, plan Plan) error {
	if r.n == nil {
		return Errorf(CodeInvalidArgument, "runner remove applies only a plan it made")
	}
	n := r.n
	for _, s := range plan.Changes() {
		var fn func() error
		switch s.ID {
		case idSettings:
			fn = func() error { return n.write(ctx, CodeRunnerRemoveFailed, "settings.json", r.next.Encode(), "") }
		case idService:
			fn = func() error { return n.systemctl(ctx, CodeRunnerRemoveFailed, "restart") }
		case "wait":
			fn = func() error { return n.waitIdle(ctx, s, "") }
		case "stop":
			fn = func() error {
				if err := n.systemctl(ctx, CodeRunnerRemoveFailed, "stop"); err != nil {
					return err
				}
				r.stopped = true
				return nil
			}
		case idUnit:
			fn = func() error {
				_, err := n.script(ctx, CodeRunnerRemoveFailed, "remove "+n.unitPath(), nfUnitRemoveScript, nil, "")
				return err
			}
		case idHostKey:
			fn = func() error { return r.revoke(ctx) }
		case "volume:" + r.prov.volume():
			fn = func() error {
				if !r.stopped {
					if err := n.waitIdle(ctx, s, r.prov.name); err != nil {
						return err
					}
				}
				code, stderr, err := quiet(ctx, r.host, "volume", "rm", r.prov.volume())
				if err == nil && code != 0 {
					err = Errorf(CodePodmanFailed, "podman volume rm %s exited with status %d: %s", r.prov.volume(), code, stderr.String())
				}
				return err
			}
		case "autostart":
			fn = func() error {
				if err := r.host.RemoveAutostart(ctx); err != nil {
					return autostartError(ctx, err)
				}
				return nil
			}
		default:
			return Errorf(CodeInvalidArgument, "unknown runner remove step %q %q", s.Action, s.Target)
		}
		r.wrote = true
		if err := Track(ctx, s, fn); err != nil {
			return err
		}
	}
	return nil
}

// revoke revokes the host key with the Worker (the Worker requeues the
// host's unfinished jobs), removes the job containers left after the wait,
// and deletes host-key.
func (r *hostRemove) revoke(ctx context.Context) error {
	n := r.n
	key, err := n.readKey(ctx, CodeRunnerRemoveFailed)
	if err != nil {
		return err
	}
	if key != "" {
		if err := r.worker.Revoke(ctx, key); err != nil {
			return err
		}
		r.key = key
	}
	if _, err := n.script(ctx, CodeRunnerRemoveFailed, "remove the jobs left by "+runners.HostName(r.caller.ID), nfLeftoverScript, nil, "", runners.JobLabel(r.caller.ID)); err != nil {
		return err
	}
	_, err = n.script(ctx, CodeRunnerRemoveFailed, "delete the host key", nfKeyDeleteScript, nil, "")
	return err
}

// ReadBack reads the remaining slots per provider (Proposal R5.32) and, at
// 0, that the service is stopped, the unit gone and the key refused. The
// items read so far are returned also with an error.
func (r *hostRemove) ReadBack(ctx context.Context, plan Plan) (Result, error) {
	var checks Checks
	checks.Expect(plan.Steps...)
	if r.n == nil {
		return nil, Errorf(CodeInvalidArgument, "runner remove reads back only a plan it made")
	}
	res := Result{"host": r.host.Describe(), "provider": r.prov.name}
	fail := func(err error) (Result, error) { return checks.Fill(res, nil, err), err }
	n, err := loadHost(ctx, r.host, r.caller.ID)
	if err != nil {
		return fail(err)
	}
	r.n = n
	in, _ := n.inst()
	remaining := map[string]int{}
	if in.Settings != nil {
		for _, p := range in.Settings.Providers {
			remaining[p.Name] = p.Slots
		}
	}
	res["remaining"] = remaining
	want := r.next.Slots(r.prov.name)
	got := remaining[r.prov.name]
	var missing []string
	set := func(s Step, ok bool, state, why string) {
		checks.Set(s, ok, state, why)
		if !ok && !s.NoChange {
			missing = append(missing, s.Action+" "+s.Target)
		}
	}
	for _, s := range plan.Steps {
		switch s.ID {
		case idSettings:
			set(s, in.Settings != nil && got == want, fmt.Sprint(got), fmt.Sprintf("%d slots in settings.json, not %d", got, want))
		case idService:
			if r.next.Total() == 0 {
				// Restarted with 0 slots, then stopped below.
				checks.Set(s, true, "restarted, then stopped", "")
				continue
			}
			set(s, in.Running(), orUnknown(in.Active), n.service()+" is "+orUnknown(in.Active))
		case "wait":
			checks.Set(s, true, "done", "")
		case "stop":
			set(s, !in.Running(), orUnknown(in.Active), n.service()+" is still "+in.Active)
		case idUnit:
			set(s, !in.HasUnit, presence(in.HasUnit), "the quadlet unit is still there")
		case idHostKey:
			ok := !in.Key
			if ok && r.key != "" {
				valid, err := r.worker.KeyValid(ctx, r.key)
				if err != nil {
					return fail(err)
				}
				ok = !valid
			}
			set(s, ok, map[bool]string{true: "revoked", false: "still accepted or present"}[ok], "the host key is still present or accepted by the Worker")
		case "volume:" + r.prov.volume():
			has, err := volumeExists(ctx, r.host, r.prov.volume())
			if err != nil {
				return fail(err)
			}
			set(s, !has, presence(has), "the volume still exists")
		case "autostart":
			as, err := r.host.Autostart(ctx)
			if err != nil {
				return fail(autostartError(ctx, err))
			}
			set(s, !as.Present, entryState(as), "the autostart entry is still registered")
		}
	}
	checks.Fill(res, nil, nil)
	if len(missing) > 0 {
		return res, Errorf(CodeNotApplied, "not in place after runner remove: %s", strings.Join(missing, ", "))
	}
	return res, nil
}
