package op

import (
	"context"
	"fmt"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// HostUpgradeNibfin is upgrade's nibfin-host part (Proposal R5.38, R5.40,
// R5.55): it moves the gh user's nibfin-host on this host to the latest
// image and the current unit and aligns its settings and resource budget:
// settings of the older form get one count of concurrent jobs, every provider
// but codex, every model and the scripted provider are kept (R5.105, R6.26,
// R8.26); a codex entry and the nibfin-home-codex login volume are removed
// (R5.107). An automatic count follows the budget and the user's choices stay. It restarts
// nibfin-host only once no job is running. Running jobs keep their image.
type HostUpgradeNibfin struct {
	host runnerHost
	n    *nfHost
	cur  *runners.HostSettings

	ref     string
	budget  budgetPlan
	next    *runners.HostSettings
	unit    string
	restart bool
	relay   relayPlan
	steps   []Step
}

// Stale reports whether the station is registered from before the shared
// Worker, so nibfin-host on the latest image would refuse its settings.
func (u *HostUpgradeNibfin) Stale() (bool, error) {
	stale, err := staleSettings(u.cur)
	if err != nil {
		return false, Errorf(CodeInvalidArgument, "%s/settings.json: %v; fix or delete it, then run the command again", u.n.dir(), err)
	}
	return stale, nil
}

// FindNibfinHost reads the gh user's nibfin-host on this host. found is
// false when there is none, or when Podman or a running machine is not
// there to ask.
func FindNibfinHost(ctx context.Context, user int64) (h *HostUpgradeNibfin, found bool, err error) {
	rh, err := detectHost(ctx)
	if err != nil || rh.NeedsStart() {
		return nil, false, nil
	}
	n, err := loadHost(ctx, rh, user)
	if err != nil {
		return nil, false, nil
	}
	set, err := n.settings()
	if err != nil || set == nil {
		return nil, err != nil, err
	}
	return &HostUpgradeNibfin{host: rh, n: n, cur: set}, true, nil
}

// Describe names the host.
func (u *HostUpgradeNibfin) Describe() string { return u.host.Describe() }

// ImagePresent reports whether ref is in local storage.
func (u *HostUpgradeNibfin) ImagePresent(ctx context.Context, ref string) (bool, error) {
	return imageExists(ctx, u.host.Podman, ref)
}

// Pull pulls ref when it is missing.
func (u *HostUpgradeNibfin) Pull(ctx context.Context, ref string) error {
	return PullImage(ctx, u.host.Podman, ref, "for nibfin-host", PullMissing)
}

// Plan plans the move to ref: the resource budget, the settings, the unit and
// the restart. It only reads.
func (u *HostUpgradeNibfin) Plan(ctx context.Context, ref string) ([]Step, error) {
	u.ref = ref
	n := u.n
	in, _ := n.inst()
	u.next = u.cur.Clone()
	u.next.Image = ref
	u.next.SelectInstance()
	dropCodex(u.next)
	u.budget = budgetPlan{}
	// A station that station remove took off the machine has no budget to
	// align.
	if u.cur.Count() > 0 {
		pr, err := probeHost(ctx, u.host, CodeStationInstallFailed)
		if err != nil {
			return nil, err
		}
		if u.budget, err = planBudget(ctx, u.host, pr, n.inv.Slice, nil); err != nil {
			return nil, err
		}
		u.next.Convert()
		if u.next.JobsAuto {
			u.next.Jobs = u.budget.count(verificationCount(u.next, nil))
		}
		u.budget.apply(u.next)
	}
	unit, err := n.unitFor(ref, u.next)
	if err != nil {
		return nil, err
	}
	u.unit = unit
	setOK := u.next.Equal(u.cur)
	unitOK := in.HasUnit && in.Unit == unit
	// The relay is aligned with the station that has providers; a station
	// restarts to declare a changed one. A station limited to named
	// repositories has no relay.
	u.relay = relayPlan{}
	if u.cur.Count() > 0 && len(limitedConnections(runners.HostInstance{Settings: u.cur})) == 0 {
		if u.relay, err = n.planRelay(ctx); err != nil {
			return nil, err
		}
	}
	// A station without any connection is not started.
	u.restart = u.cur.Connected() && (!setOK || !unitOK || !in.Running() || in.Image != ref || u.relay.runnerChanged || u.behind(ctx))
	current := u.cur.Image
	if current == "" {
		current = "unset"
	}
	u.steps = []Step{
		{ID: idSettings, Action: "align settings", Target: n.dir() + "/settings.json", Detail: "providers other than codex, models, verification jobs and your choices are kept", Current: current, Next: ref, NoChange: setOK},
		{ID: idUnit, Action: "update unit", Target: n.unitPath(), Current: map[bool]string{true: "current", false: "outdated"}[unitOK], Next: "current", NoChange: unitOK},
		{ID: idService, Action: "restart", Target: n.service(), Detail: "waits until no job is running; running jobs keep their image", Current: orUnknown(in.Active) + ", image " + orUnknown(in.Image), Next: "active, image " + ref, NoChange: !u.restart},
	}
	if rs := u.relay.steps(); len(rs) > 0 {
		u.steps = append(u.steps[:2], append(rs, u.steps[2:]...)...)
	}
	if u.next.Count() > 0 {
		u.steps[0].Detail += fmt.Sprintf("; %s concurrent jobs", countState(u.next.Count(), u.next.JobsAuto))
	}
	if !u.cur.InstanceSelected() {
		u.steps[0].Detail += "; sets the instance " + profile.Name()
	}
	left, err := codexSteps(ctx, u.host, u.cur, n.dir())
	if err != nil {
		return nil, err
	}
	for _, s := range left {
		if s.ID == idCodexSettings {
			u.steps = append(u.steps[:2:2], append([]Step{s}, u.steps[2:]...)...)
			continue
		}
		u.steps = append(u.steps, s)
	}
	if item, ok := u.budget.step(); ok {
		u.steps = append([]Step{item}, u.steps...)
	}
	Checked(ctx, u.steps...)
	return u.steps, nil
}

// behind reports whether the running nibfin-host does not serve a connection
// the settings name or does not run their count of concurrent jobs, as after
// a run that stopped before its restart.
func (u *HostUpgradeNibfin) behind(ctx context.Context) bool {
	st, ok := u.n.status(ctx)
	if !ok {
		return false
	}
	if u.cur.Jobs > 0 && st.Shared != nil && !st.TotalsMatch(u.cur) {
		return true
	}
	if u.cur.Worker != "" && st.Worker.State == "" {
		return true
	}
	conns, err := u.cur.Connections()
	if err != nil {
		return false
	}
	for _, c := range conns {
		if _, ok := st.Connection(c.ID); !ok {
			return true
		}
	}
	return false
}

// Apply applies the changing steps: the slice, the settings and the unit, then, once
// no job runs, the restart.
func (u *HostUpgradeNibfin) Apply(ctx context.Context, steps []Step) error {
	n := u.n
	for _, s := range steps {
		var fn func() error
		switch s.ID {
		case idBudget:
			fn = func() error { return u.budget.writeSlice(ctx, n) }
		case idSettings:
			fn = func() error {
				write := func() error { return n.write(ctx, CodeStationInstallFailed, "settings.json", u.next.Encode(), "") }
				if cs, ok := findID(steps, idCodexSettings); ok {
					return Track(ctx, cs, write)
				}
				return write()
			}
		case idCodexSettings:
			// Written with the settings item above.
			continue
		case idCodexVolume:
			fn = func() error { return deleteCodexVolume(ctx, n, u.host, s) }
		case idUnit:
			fn = func() error {
				_, err := n.script(ctx, CodeStationInstallFailed, "update "+n.unitPath(), nfUnitScript, strings.NewReader(u.unit), "")
				return err
			}
		case idRelay:
			fn = func() error { return u.relay.apply(ctx, n) }
		case idService:
			fn = func() error {
				if err := n.waitIdle(ctx, s, ""); err != nil {
					return err
				}
				// A job's agent stage removes the repository's other
				// images, so the image may have gone during the wait.
				if err := u.Pull(ctx, u.ref); err != nil {
					return err
				}
				return n.systemctl(ctx, CodeStationInstallFailed, "restart")
			}
		default:
			return Errorf(CodeInvalidArgument, "unknown upgrade step %q %q", s.Action, s.Target)
		}
		if err := Track(ctx, s, fn); err != nil {
			return err
		}
	}
	return nil
}

// ReadBack reads the settings' image, the unit, the service and the image
// of its container.
func (u *HostUpgradeNibfin) ReadBack(ctx context.Context, checks *Checks, r Result) error {
	checks.Expect(u.steps...)
	n, err := loadHost(ctx, u.host, u.n.user)
	if err != nil {
		return err
	}
	u.n = n
	in, _ := n.inst()
	sliceOK, err := u.budget.readBack(ctx, n, checks)
	if err != nil {
		return err
	}
	step := func(id string) Step {
		s, _ := findID(u.steps, id)
		return s
	}
	img := ""
	if in.Settings != nil {
		img = in.Settings.Image
	}
	r["nibfinHost"] = map[string]any{"service": n.service(), "active": in.Active, "image": in.Image}
	instanceOK := in.Settings == nil || in.Settings.InstanceSelected()
	why := "settings.json names the image " + orUnknown(img)
	if !instanceOK {
		why = "settings.json does not name the instance " + profile.Name()
	}
	countOK := true
	if in.Settings != nil && u.next.Count() > 0 && (in.Settings.Count() != u.next.Count() || in.Settings.JobsAuto != u.next.JobsAuto) {
		countOK, why = false, "settings.json does not have "+countState(u.next.Count(), u.next.JobsAuto)+" concurrent jobs"
	}
	checks.Set(step(idSettings), img == u.ref && instanceOK && countOK, orUnknown(img), why)
	codexOK, err := readBackCodex(ctx, u.host, checks, u.steps, in.Settings)
	if err != nil {
		return err
	}
	relayOK := true
	if _, planned := findID(u.steps, idRelay); planned {
		if relayOK, err = u.relay.readBack(ctx, n, checks); err != nil {
			return err
		}
	}
	unitOK := in.HasUnit && in.Unit == u.unit
	checks.Set(step(idUnit), unitOK, map[bool]string{true: "current", false: "absent or different"}[unitOK], "the quadlet unit is absent or different")
	ok := in.Running() && in.Image == u.ref || !u.cur.Connected()
	state := fmt.Sprintf("%s, image %s", orUnknown(in.Active), orUnknown(in.Image))
	if !u.cur.Connected() {
		state = "not started: no connection yet"
	}
	checks.Set(step(idService), ok, state, n.service()+" does not run "+u.ref)
	if !codexOK {
		return Errorf(CodeNotApplied, "the Codex leftovers (the codex entry in settings.json or the nibfin-home-codex volume) are still in place after upgrade")
	}
	if !sliceOK || !countOK {
		return Errorf(CodeNotApplied, "the settings or %s are not in place after upgrade", sliceName)
	}
	if img != u.ref || !instanceOK || !unitOK || !relayOK || !ok {
		return Errorf(CodeNotApplied, "nibfin-host does not run %s after upgrade", u.ref)
	}
	return nil
}

// Installed reports whether nibfin-host is installed here: it has concurrent
// jobs, its unit or a running service. A nibfin-host whose last provider
// station remove removed keeps only its settings, which upgrade does not install again.
func (u *HostUpgradeNibfin) Installed() bool {
	in, _ := u.n.inst()
	return u.cur.Count() > 0 || in.HasUnit || in.Running()
}
