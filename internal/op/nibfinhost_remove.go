package op

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/host"
	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// StationRemoveParams are the inputs of station remove. Jobs 0 removes all of
// the provider's jobs on the station.
type StationRemoveParams struct {
	Provider    string `json:"provider"`
	Jobs        int    `json:"jobs"`
	DeleteLogin bool   `json:"deleteLogin"`
}

const actDeleteVolume = "delete volume"

// hostRemove is station remove for nibfin-host (Proposal R5.31, R5.32,
// R6.23): it lowers the provider's slots and restarts nibfin-host at once,
// so the Worker sends no new job beyond the new count while running job
// containers keep running and are re-attached. At 0 slots in total it waits
// for the running jobs, stops nibfin-host, removes its unit, revokes the
// key of every connection and deletes it; settings.json stays with 0 slots
// and the host user's own connections, which a later station add registers
// again. A hosting connection is removed, since only a new code renews it.
type hostRemove struct {
	p      StationRemoveParams
	prov   provider
	host   runnerHost
	caller Caller

	n     *nfHost
	cur   *runners.HostSettings
	next  *runners.HostSettings
	entry host.Autostart
	steps []Step
	// conns are the connections whose keys the removal to 0 slots revokes,
	// and revoked the keys Apply revoked, kept in memory for ReadBack.
	conns   []revocation
	revoked map[string]string
	// wrote is true once Apply wrote anything.
	wrote bool
	// stopped is true once Apply stopped nibfin-host. Its "wait" item ran
	// before the stop, so no job runs any more, and the container is gone:
	// a later wait would only find no status feed to read.
	stopped bool
}

// revocation is one connection whose key station remove revokes and deletes.
type revocation struct {
	placement
	// stale is a connection of a Worker gh nibfin no longer uses: its key
	// is deleted without a revoke.
	stale bool
}

// stepID is the item of the revocation: host-key for the default one.
func (v revocation) stepID() string {
	if v.def {
		return idHostKey
	}
	return idHostKey + ":" + v.conn.ID
}

// revocations are the connections of set, the default one first.
func revocations(set *runners.HostSettings) ([]revocation, error) {
	conns, err := set.Connections()
	if err != nil {
		return nil, err
	}
	var out []revocation
	if set.Worker != "" {
		out = append(out, revocation{placement: placement{def: true, installation: set.Installation}, stale: preShared(set)})
	}
	for _, c := range conns {
		out = append(out, revocation{placement: placement{conn: c, installation: c.Installation, hosting: !c.Own()}, stale: c.Stale() || !runners.SameWorker(c.Worker, Nibfin.WorkerURL())})
	}
	return out, nil
}

func removeSettingsStep(p string) Step {
	return Step{ID: idSettings, Action: "set jobs", Target: p}
}

func (r *hostRemove) Plan(ctx context.Context) (Plan, error) {
	plan := Plan{Operation: "station remove", Steps: []Step{}, Confirm: true}
	p, ok := lookupProvider(r.p.Provider)
	if !ok {
		return plan, Errorf(CodeInvalidArgument, "unknown provider %q; use claude or codex", r.p.Provider)
	}
	if r.p.Jobs < 0 {
		return plan, Errorf(CodeInvalidArgument, "jobs must not be negative, got %d", r.p.Jobs)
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
		return plan, Errorf(CodeNoStations, "no nibfin-host for %s on %s; add a station first: gh nibfin station add %s", r.caller.Login, where, p.name)
	}
	have := r.cur.Slots(p.name)
	in, _ := n.inst()
	// A removal to 0 slots that was cancelled, or whose wait failed, left
	// the settings at 0 with nibfin-host still installed: a rerun finishes
	// it.
	unfinished := r.cur.Total() == 0 && (in.HasUnit || in.Running() || in.Key)
	if r.cur.Total() == 0 && !unfinished {
		// A named connection's key left by a cancelled removal.
		all, err := revocations(r.cur)
		if err != nil {
			return plan, Errorf(CodeInvalidArgument, "%s/settings.json: %v; fix or delete it, then run the command again", n.dir(), err)
		}
		for _, v := range all {
			if v.def {
				continue
			}
			key, err := n.connectionKey(ctx, v.conn.ID)
			if err != nil {
				return plan, err
			}
			unfinished = unfinished || key != ""
		}
	}
	if have == 0 && !r.p.DeleteLogin && !unfinished {
		return plan, Errorf(CodeNoStations, "no %s jobs on %s; add jobs first: gh nibfin station add %s", p.name, where, p.name)
	}
	left := 0
	if r.p.Jobs > 0 {
		left = max(0, have-r.p.Jobs)
	}
	r.revoked = map[string]string{}
	r.next = r.cur.Clone()
	r.next.SetSlots(p.name, left)
	total := r.next.Total()
	st, live := n.status(ctx)
	busy := "no job running"
	if live {
		busy = fmt.Sprintf("%d of them busy; running jobs finish first", st.Busy(p.name))
	}
	set := removeSettingsStep(p.name)
	set.Detail, set.Current, set.Next, set.NoChange = n.dir()+"/settings.json; "+busy+"; verification jobs are kept", fmt.Sprint(have), fmt.Sprint(left), have == left
	plan.Steps = append(plan.Steps, set)
	if in.Running() && (!set.NoChange || live && !st.TotalsMatch(r.cur)) {
		plan.Steps = append(plan.Steps, Step{ID: idService, Action: "restart", Target: n.service(), Detail: "applies the job count at once; running jobs keep running and finish", Current: "active", Next: "active"})
	}
	if total == 0 {
		steps, err := r.zeroSteps(ctx, in)
		if err != nil {
			return plan, err
		}
		plan.Steps = append(plan.Steps, steps...)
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

// zeroSteps are the items of the last slot: wait, stop, unit, and one revoke
// per connection.
func (r *hostRemove) zeroSteps(ctx context.Context, in runners.HostInstance) ([]Step, error) {
	n := r.n
	running := in.Running()
	steps := []Step{
		{ID: "wait", Action: "wait for running jobs", Target: runners.HostName(r.caller.ID), Detail: "reads nibfin-host's status feed; no timer", Next: "no job running", NoChange: !running},
		{ID: "stop", Action: "stop", Target: n.service(), Current: orUnknown(in.Active), Next: "inactive", NoChange: !running},
		{ID: idUnit, Action: "remove unit", Target: n.unitPath(), Current: presence(in.HasUnit), Next: "absent", NoChange: !in.HasUnit},
	}
	var err error
	if r.conns, err = revocations(r.cur); err != nil {
		return nil, Errorf(CodeInvalidArgument, "%s/settings.json: %v; fix or delete it, then run the command again", n.dir(), err)
	}
	for _, v := range r.conns {
		has := v.def && in.Key
		if !v.def {
			key, err := n.connectionKey(ctx, v.conn.ID)
			if err != nil {
				return nil, err
			}
			has = key != ""
		}
		s := Step{ID: v.stepID(), Action: "revoke host key", Target: r.cur.Name, Current: presence(has), Next: "revoked", NoChange: !has && !v.hosting,
			Detail: fmt.Sprintf("of installation %d with the Nibfin Worker %s; then %s/%s is deleted", v.installation, Nibfin.WorkerURL(), n.dir(), v.keyFile())}
		if v.stale {
			s.Action, s.Next = "delete host key", "deleted"
			s.Detail = n.dir() + "/" + v.keyFile() + " is for a Worker gh nibfin no longer uses; it is not revoked there"
		}
		if v.hosting {
			s.Detail += "; the hosting connection " + v.conn.ID + " leaves settings.json"
		}
		steps = append(steps, s)
	}
	return steps, nil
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
		return Errorf(CodeInvalidArgument, "station remove applies only a plan it made")
	}
	n := r.n
	for _, s := range plan.Changes() {
		var fn func() error
		switch s.ID {
		case idSettings:
			fn = func() error { return n.write(ctx, CodeStationRemoveFailed, "settings.json", r.next.Encode(), "") }
		case idService:
			fn = func() error { return n.systemctl(ctx, CodeStationRemoveFailed, "restart") }
		case "wait":
			fn = func() error { return n.waitIdle(ctx, s, "") }
		case "stop":
			fn = func() error {
				if err := n.systemctl(ctx, CodeStationRemoveFailed, "stop"); err != nil {
					return err
				}
				r.stopped = true
				return nil
			}
		case idUnit:
			fn = func() error {
				_, err := n.script(ctx, CodeStationRemoveFailed, "remove "+n.unitPath(), nfUnitRemoveScript, nil, "")
				return err
			}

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
			v, ok := r.revocation(s.ID)
			if !ok {
				return Errorf(CodeInvalidArgument, "unknown station remove step %q %q", s.Action, s.Target)
			}
			fn = func() error { return r.revoke(ctx, v) }
		}
		r.wrote = true
		if err := Track(ctx, s, fn); err != nil {
			return err
		}
	}
	return nil
}

func (r *hostRemove) revocation(id string) (revocation, bool) {
	for _, v := range r.conns {
		if v.stepID() == id {
			return v, true
		}
	}
	return revocation{}, false
}

// revoke revokes one connection's key under its installation (the Worker
// requeues the host's unfinished jobs), removes the job containers left after
// the wait, and deletes the key file. A hosting connection then leaves
// settings.json.
func (r *hostRemove) revoke(ctx context.Context, v revocation) error {
	n := r.n
	var key string
	var err error
	if v.def {
		key, err = n.readKey(ctx, CodeStationRemoveFailed)
	} else {
		key, err = n.connectionKey(ctx, v.conn.ID)
	}
	if err != nil {
		return err
	}
	if key != "" && !v.stale {
		if err := Nibfin.RevokeSelf(ctx, v.installation, key); err != nil {
			return err
		}
		r.revoked[v.stepID()] = key
	}
	if _, err := n.script(ctx, CodeStationRemoveFailed, "remove the jobs left by "+runners.HostName(r.caller.ID), nfLeftoverScript, nil, "", runners.JobLabel(r.caller.ID)); err != nil {
		return err
	}
	if v.def {
		_, err = n.script(ctx, CodeStationRemoveFailed, "delete the host key", nfKeyDeleteScript, nil, "")
		return err
	}
	if _, err = n.script(ctx, CodeStationRemoveFailed, "delete the key of the connection "+v.conn.ID, nfConnectionKeyDeleteScript, nil, "", v.conn.ID); err != nil || !v.hosting {
		return err
	}
	fresh, err := loadHost(ctx, r.host, r.caller.ID)
	if err != nil {
		return err
	}
	set, err := fresh.settings()
	if err != nil || set == nil {
		return err
	}
	next := set.Clone()
	if err := next.RemoveConnection(v.conn.ID); err != nil {
		return err
	}
	return n.write(ctx, CodeStationRemoveFailed, "settings.json", next.Encode(), "")
}

// ReadBack reads the remaining slots per provider (Proposal R5.32) and, at
// 0, that the service is stopped, the unit gone and the key refused. The
// items read so far are returned also with an error.
func (r *hostRemove) ReadBack(ctx context.Context, plan Plan) (Result, error) {
	var checks Checks
	checks.Expect(plan.Steps...)
	if r.n == nil {
		return nil, Errorf(CodeInvalidArgument, "station remove reads back only a plan it made")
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
			set(s, in.Settings != nil && got == want, fmt.Sprint(got), fmt.Sprintf("%d jobs in settings.json, not %d", got, want))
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
		default:
			v, ok := r.revocation(s.ID)
			if !ok {
				continue
			}
			gone := !in.Key
			if !v.def {
				key, err := n.connectionKey(ctx, v.conn.ID)
				if err != nil {
					return fail(err)
				}
				gone = key == ""
				if v.hosting && gone && in.Settings != nil {
					conns, err := in.Settings.Connections()
					if err != nil {
						return fail(err)
					}
					gone = !slices.ContainsFunc(conns, func(c runners.Connection) bool { return c.ID == v.conn.ID })
				}
			}
			if key := r.revoked[s.ID]; gone && key != "" {
				valid, err := Nibfin.KeyValid(ctx, v.installation, key)
				if err != nil {
					return fail(err)
				}
				gone = !valid
			}
			set(s, gone, map[bool]string{true: s.Next, false: "still accepted or present"}[gone], "the host key is still present or accepted by the Worker")
		}
	}
	checks.Fill(res, nil, nil)
	if len(missing) > 0 {
		return res, Errorf(CodeNotApplied, "not in place after station remove: %s", strings.Join(missing, ", "))
	}
	return res, nil
}
