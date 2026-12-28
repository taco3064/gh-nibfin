package op

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/host"
	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// StationRemoveParams are the inputs of station remove.
type StationRemoveParams struct {
	Provider    string `json:"provider"`
	DeleteLogin bool   `json:"deleteLogin"`
}

const actDeleteVolume = "delete volume"

// hostRemove is station remove for nibfin-host (Proposal R5.31, R5.32,
// R6.23): it removes the provider and restarts nibfin-host at once, so the
// Worker sends it no new job while running job containers keep running and
// are re-attached; the other providers keep the station's count. With the
// last provider the count is 0: it waits for the running jobs, stops
// nibfin-host, removes its unit, revokes the key of every connection and
// deletes it, and removes the resource budget slice and the autostart entry
// when no other station needs them. settings.json stays without providers,
// with the host user's own connections, which a later station add registers
// again. A hosting connection is removed, since only a new code renews it.
//
// The connection of a station limited to named repositories is removed last:
// until then it marks the station as one that needs no gh sign-in, so a rerun
// can finish a removal that stopped. Such a station is also removed from the
// machine when the Worker cannot be told.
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
	// untold is why the Worker was not told of the limited connection's
	// removal, and untoldStep that connection's key item.
	untold     error
	untoldStep string
	// notes are the plan's notes.
	notes []string
	// wrote is true once Apply wrote anything.
	wrote bool
	// stopped is true once Apply stopped nibfin-host. Its "wait" item ran
	// before the stop, so no job runs any more, and the container is gone:
	// a later wait would only find no status feed to read.
	stopped bool
	// relay is the MCP command relay as Plan read it.
	relay *relayState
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

// dropStepID is the item that removes a limited connection from settings.json.
func (v revocation) dropStepID() string { return idConnection + ":" + v.conn.ID }

func removeSettingsStep(p string) Step {
	return Step{ID: idSettings, Action: "remove provider", Target: p}
}

func (r *hostRemove) Plan(ctx context.Context) (Plan, error) {
	plan := Plan{Operation: "station remove", Steps: []Step{}, Confirm: true}
	p, ok := lookupProvider(r.p.Provider)
	if !ok {
		return plan, Errorf(CodeInvalidArgument, "unknown provider %q; use claude", r.p.Provider)
	}
	r.prov = p
	where := r.host.Describe()
	n, err := loadHost(ctx, r.host, r.caller.ID)
	if err != nil {
		return plan, err
	}
	r.n, r.relay = n, nil
	if r.cur, err = n.settings(); err != nil {
		return plan, err
	}
	if r.cur == nil {
		return plan, Errorf(CodeNoStations, "no nibfin-host for %s on %s; add a station first: gh nibfin station add %s", r.caller.name(), where, p.name)
	}
	conv := r.cur.Clone()
	conv.Convert()
	have := conv.HasProvider(p.name)
	in, _ := n.inst()
	// A removal of the last provider that was cancelled, or whose wait
	// failed, left the settings without one with nibfin-host still
	// installed: a rerun finishes it.
	count := conv.Count()
	unfinished := count == 0 && (in.HasUnit || in.Running() || in.Key)
	// So did one that still lists a limited connection, with or without its
	// key.
	if count == 0 && len(limitedConnections(in)) > 0 {
		unfinished = true
	}
	// So did one that stopped before it removed the slice.
	if count == 0 && r.lastStation() && r.sliceLeft() {
		unfinished = true
	}
	// So did one that stopped before it removed the MCP command relay.
	if count == 0 && !unfinished {
		left, err := r.relayLeft(ctx)
		if err != nil {
			return plan, err
		}
		unfinished = left
	}
	if count == 0 && !unfinished {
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
	st, live := n.status(ctx)
	// One that stopped before its restart left a nibfin-host that still
	// serves the provider.
	_, served := st.Providers[p.name]
	served = live && !have && count > 0 && (served || st.Slots[p.name].Total > 0)
	if !have && !r.p.DeleteLogin && !unfinished && !served {
		return plan, Errorf(CodeNoStations, "no %s on the station on %s; add it first: gh nibfin station add %s", p.name, where, p.name)
	}
	r.revoked = map[string]string{}
	r.conns, r.notes, r.untold, r.untoldStep = nil, nil, nil, ""
	r.next = conv.Clone()
	r.next.RemoveProvider(p.name)
	total := r.next.Count()
	busy := "no job running"
	if live {
		busy = fmt.Sprintf("%d of its jobs running; running jobs finish first", st.BusyOf(p.name))
	}
	set := removeSettingsStep(p.name)
	set.Detail, set.Current, set.Next, set.NoChange = n.dir()+"/settings.json; "+busy+"; verification jobs are kept", presence(have), "absent", !have
	plan.Steps = append(plan.Steps, set)
	if in.Running() && (have || served || live && !st.TotalsMatch(conv)) {
		detail := "applies the removal at once; running jobs keep running and finish"
		if total > 0 {
			detail += fmt.Sprintf("; the station keeps %d concurrent jobs", total)
		}
		plan.Steps = append(plan.Steps, Step{ID: idService, Action: "restart", Target: n.service(), Detail: detail, Current: "active", Next: "active"})
	}
	if total == 0 {
		steps, err := r.zeroSteps(ctx, in)
		if err != nil {
			return plan, err
		}
		plan.Steps = append(plan.Steps, steps...)
	}
	if r.p.DeleteLogin {
		has, err := volumeExists(ctx, r.host, p.volume())
		if err != nil {
			return plan, err
		}
		vs := Step{ID: "volume:" + p.volume(), Action: actDeleteVolume, Target: p.volume(), Detail: "once no " + p.name + " job runs", Current: presence(has), Next: "absent", NoChange: !has}
		plan.Steps = append(plan.Steps, vs)
	}
	if total == 0 && r.lastStation() {
		slice := Step{ID: idBudget, Action: "remove", Target: sliceName, Detail: "the resource budget; no other station of this user remains", Current: presence(r.sliceLeft()), Next: "absent", NoChange: !r.sliceLeft()}
		if n.inv.Slice.Present || r.sliceLeft() {
			plan.Steps = append(plan.Steps, slice)
		}
		steps, err := r.autostartSteps(ctx)
		if err != nil {
			return plan, err
		}
		plan.Steps = append(plan.Steps, steps...)
	}
	for _, v := range r.conns {
		if v.conn.Limited {
			plan.Steps = append(plan.Steps, Step{ID: v.dropStepID(), Action: "remove connection", Target: "settings.json connections",
				Detail: "the hosting connection " + v.conn.ID + " leaves settings.json", Current: "present", Next: "absent"})
		}
	}
	plan.Notes = r.notes
	Checked(ctx, plan.Steps...)
	r.steps = plan.Steps
	plan.ReadOnly = len(plan.Changes()) == 0
	return plan, nil
}

// zeroSteps are the items of the last provider: wait, stop, unit, and one revoke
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
		if v.conn.Limited && !has && !v.stale {
			r.notes = append(r.notes, fmt.Sprintf("the host key of this station is already deleted, so it is unknown whether the Nibfin Worker was told; the installation's admin checks gh nibfin station list and revokes %d:%s if it is still listed", r.caller.ID, r.cur.Name))
		}
		if v.hosting && !v.conn.Limited {
			s.Detail += "; the hosting connection " + v.conn.ID + " leaves settings.json"
		}
		steps = append(steps, s)
	}
	left, err := r.relayLeft(ctx)
	if err != nil {
		return nil, err
	}
	if left {
		steps = append(steps, n.relayRemoveStep(*r.relay))
	}
	return steps, nil
}

// lastStation reports whether no other nibfin-host, of another user or
// another profile, remains on the host, so what the stations share goes too
// (Proposal R5.16).
func (r *hostRemove) lastStation() bool {
	for _, h := range r.n.inv.Hosts {
		own := h.User == r.caller.ID && h.Profile == profile.Name()
		if !own && h.NeedsAutostart() {
			return false
		}
	}
	return true
}

// sliceLeft reports whether the slice's file or the slice itself is there.
func (r *hostRemove) sliceLeft() bool {
	return r.n.inv.Slice.Present || r.n.inv.Slice.Active == "active"
}

// autostartSteps remove the autostart entry.
func (r *hostRemove) autostartSteps(ctx context.Context) ([]Step, error) {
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
		case idBudget:
			fn = func() error {
				_, err := n.script(ctx, CodeStationRemoveFailed, "remove "+sliceName, nfSliceRemoveScript, nil, "")
				return err
			}
		case idRelay:
			fn = func() error { return n.removeRelay(ctx) }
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
			if v, ok := r.dropped(s.ID); ok {
				fn = func() error { return r.dropConnection(ctx, v.conn.ID) }
				break
			}
			v, ok := r.revocation(s.ID)
			if !ok {
				return Errorf(CodeInvalidArgument, "unknown station remove step %q %q", s.Action, s.Target)
			}
			fn = func() error { return r.revoke(ctx, v) }
		}
		r.wrote = true
		// A Worker that could not be told fails its item, and the rest of
		// the removal goes on.
		if err := Track(ctx, s, fn); err != nil && (r.untold == nil || !errors.Is(err, r.untold)) {
			return err
		}
	}
	return r.untold
}

// dropped is the limited connection the item id removes from settings.json.
func (r *hostRemove) dropped(id string) (revocation, bool) {
	for _, v := range r.conns {
		if v.conn.Limited && v.dropStepID() == id {
			return v, true
		}
	}
	return revocation{}, false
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
// settings.json; a limited one leaves it with its own, later item, and its
// key is deleted even when the Worker could not be told.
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
		switch err := Nibfin.RevokeSelf(ctx, v.installation, key); {
		case err == nil:
			r.revoked[v.stepID()] = key
		case !v.conn.Limited || ctx.Err() != nil || Code(err) == CodeCancelled:
			return err
		default:
			r.untold, r.untoldStep = r.notTold(err, key), v.stepID()
		}
	}
	if _, err := n.script(ctx, CodeStationRemoveFailed, "remove the jobs left by "+runners.HostName(r.caller.ID), nfLeftoverScript, nil, "", runners.JobLabel(r.caller.ID)); err != nil {
		return err
	}
	if v.def {
		_, err = n.script(ctx, CodeStationRemoveFailed, "delete the host key", nfKeyDeleteScript, nil, "")
		return err
	}
	if _, err = n.script(ctx, CodeStationRemoveFailed, "delete the key of the connection "+v.conn.ID, nfConnectionKeyDeleteScript, nil, "", v.conn.ID); err != nil {
		return err
	}
	if v.conn.Limited {
		if r.untoldStep == v.stepID() {
			return r.untold
		}
		return nil
	}
	if !v.hosting {
		return nil
	}
	return r.dropConnection(ctx, v.conn.ID)
}

// notTold is the error of a removal the Worker does not know of. The key never
// appears in it.
func (r *hostRemove) notTold(cause error, key string) error {
	code := Code(cause)
	if code == "" {
		code = CodeWorkerError
	}
	return Errorf(code, "the station is removed from this machine, but the Nibfin Worker could not be told: %s. The installation's admin still has to revoke it: gh nibfin station revoke %d:%s (with --org for an organization)",
		strings.ReplaceAll(cause.Error(), key, "***"), r.caller.ID, r.cur.Name)
}

// dropConnection removes the connection id from settings.json.
func (r *hostRemove) dropConnection(ctx context.Context, id string) error {
	fresh, err := loadHost(ctx, r.host, r.caller.ID)
	if err != nil {
		return err
	}
	set, err := fresh.settings()
	if err != nil || set == nil {
		return err
	}
	next := set.Clone()
	if err := next.RemoveConnection(id); err != nil {
		return err
	}
	return r.n.write(ctx, CodeStationRemoveFailed, "settings.json", next.Encode(), "")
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
	fail := func(err error) (Result, error) { return checks.Fill(res, plan.Notes, err), err }
	n, err := loadHost(ctx, r.host, r.caller.ID)
	if err != nil {
		return fail(err)
	}
	r.n = n
	in, _ := n.inst()
	// The providers left, each with the station's count they share.
	remaining := map[string]int{}
	if in.Settings != nil {
		for _, name := range in.Settings.ProviderNames() {
			remaining[name] = in.Settings.Count()
		}
		res["jobs"] = in.Settings.Count()
	}
	res["remaining"] = remaining
	want := r.next.Count()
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
			_, listed := remaining[r.prov.name]
			set(s, in.Settings != nil && !listed && in.Settings.Count() == want, presence(listed), fmt.Sprintf("settings.json does not have the station without %s and with %d jobs", r.prov.name, want))
		case idService:
			if want == 0 {
				// Restarted without providers, then stopped below.
				checks.Set(s, true, "restarted, then stopped", "")
				continue
			}
			set(s, in.Running(), orUnknown(in.Active), n.service()+" is "+orUnknown(in.Active))
		case idRelay:
			st, err := n.readRelay(ctx)
			if err != nil {
				return fail(err)
			}
			set(s, !st.left(), presence(st.left()), "the MCP command relay is still there")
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
		case idBudget:
			left := r.sliceLeft()
			set(s, !left, presence(left), sliceName+" is still there")
		case "autostart":
			as, err := r.host.Autostart(ctx)
			if err != nil {
				return fail(autostartError(ctx, err))
			}
			set(s, !as.Present, entryState(as), "the autostart entry is still registered")
		default:
			if v, ok := r.dropped(s.ID); ok {
				listed, err := hasConnection(in.Settings, v.conn.ID)
				if err != nil {
					return fail(err)
				}
				set(s, !listed, presence(listed), "settings.json still lists the connection")
				continue
			}
			v, ok := r.revocation(s.ID)
			if !ok {
				continue
			}
			if s.ID == r.untoldStep {
				set(s, false, "not revoked at the Worker", "the Nibfin Worker could not be told")
				continue
			}
			gone := !in.Key
			if !v.def {
				key, err := n.connectionKey(ctx, v.conn.ID)
				if err != nil {
					return fail(err)
				}
				gone = key == ""
				// A limited connection leaves with its own item.
				if v.hosting && !v.conn.Limited && gone {
					listed, err := hasConnection(in.Settings, v.conn.ID)
					if err != nil {
						return fail(err)
					}
					gone = !listed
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
	checks.Fill(res, plan.Notes, nil)
	if len(missing) > 0 {
		return res, Errorf(CodeNotApplied, "not in place after station remove: %s", strings.Join(missing, ", "))
	}
	return res, nil
}

// hasConnection reports whether s, which may be nil, lists the connection id.
func hasConnection(s *runners.HostSettings, id string) (bool, error) {
	if s == nil {
		return false, nil
	}
	conns, err := s.Connections()
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(conns, func(c runners.Connection) bool { return c.ID == id }), nil
}

// relayLeft reports whether anything of the MCP command relay is on the host;
// only a Linux host has one.
func (r *hostRemove) relayLeft(ctx context.Context) (bool, error) {
	if !r.host.Local() {
		return false, nil
	}
	if r.relay == nil {
		st, err := r.n.readRelay(ctx)
		if err != nil {
			return false, err
		}
		r.relay = &st
	}
	return r.relay.left(), nil
}
