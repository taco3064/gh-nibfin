package op

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// hostAdd is station add for nibfin-host (Proposal R5.26–R5.30, R5.79): it
// installs nibfin-host as a rootless Podman quadlet for the current gh user,
// registers the host in every App installation where the user registered a
// repository, puts the provider on the station and sets the station's count of
// concurrent jobs and the machine's resource budget. It reuses runnerAdd's host
// items, provider login and advice.
type hostAdd struct {
	*runnerAdd
	caller Caller
	// ensure is set for the registration code form: the connection that
	// follows puts the station into the boot targets and restarts it.
	ensure bool
	// code is the parsed --code, the zero value without one.
	code parsedCode
	// loginBlocked is set when a run told never to prompt sets up a station
	// for a code with named repositories and leaves the login to the person.
	loginBlocked *Blocked
	// limitedNotes are the notes of a code with named repositories that the
	// result repeats.
	limitedNotes []string

	// What Plan read and decided, which Apply and ReadBack use.
	stopped bool
	n       *nfHost
	name    string
	ref     string
	cur     *runners.HostSettings
	next    *runners.HostSettings
	unit    string
	steps   []Step
	// migrate is true when settings.json is from before the shared Worker:
	// its connections are replaced.
	migrate bool
	// count is the station's concurrent jobs after the run, auto true when it
	// follows the budget; budget is the machine's resource budget.
	count  int
	auto   bool
	budget budgetPlan
	// others are the other stations of this system user whose automatic
	// count this run rewrites or whose nibfin-host it restarts.
	others []otherStation
	// places are the connections of the installations the station serves as
	// its user's own, the default one first.
	places []placement
	// needAuth is true while the installations are unknown for want of an
	// authorization, which Apply asks for.
	needAuth bool
	// relay is the MCP command relay Plan decided on (Linux hosts only).
	relay relayPlan
}

// Item ids of station add, station remove and upgrade on nibfin-host.
const (
	idSocket   = "podman-socket"
	idImage    = "image"
	idHostKey  = "host-key"
	idSettings = "settings"
	idUnit     = "unit"
	idService  = "service"
	idNibfin   = "nibfin-host"
	idVerify   = "verification"
	idBudget   = "budget"
)

func socketStep(where string) Step {
	return Step{ID: idSocket, Action: "enable", Target: "podman.socket", Detail: "the user's Podman API socket on " + where + "; nibfin-host starts the job containers through it", Next: "active"}
}

func imageStep(ref string) Step {
	return Step{ID: idImage, Action: "pull image", Target: ref, Next: "present"}
}

// verifyStep is the item that sets the verification jobs.
func verifyStep() Step {
	return Step{ID: idVerify, Action: "set verification jobs", Target: "settings.json"}
}

// verificationState is the verification job count set holds, as a preview
// and a read back show it.
func verificationState(set *runners.HostSettings) string {
	n, has, ok := 0, false, true
	if set != nil {
		n, has, ok = set.VerificationSlots()
	}
	switch {
	case !ok:
		return "invalid"
	case !has:
		return fmt.Sprintf("%d (default)", runners.DefaultVerificationSlots)
	}
	return fmt.Sprint(n)
}

// userName adds the system user's uid to the host's name: the customers of one
// machine, each under a system user of its own, may hold codes of one admin,
// whose stations need different names (at most 64 characters).
func userName(name string, pr hostProbe) (string, error) {
	uid, err := strconv.ParseUint(pr.uid, 10, 32)
	if err != nil {
		return "", Errorf(CodeStationInstallFailed, "the station host did not report the system user's uid to name the station by")
	}
	return name + "-u" + strconv.FormatUint(uid, 10), nil
}

// registerName is the name the host registers under: the host name and a hash
// of its machine id, which the Worker's host-name pattern accepts.
func registerName(pr hostProbe) (string, error) {
	id, err := pr.hostID()
	if err != nil {
		return "", err
	}
	if node := pr.nodePart(); node != "" {
		return node + "-" + id, nil
	}
	return id, nil
}

func (a *hostAdd) Plan(ctx context.Context) (Plan, error) {
	plan := Plan{Operation: "station add", Steps: []Step{}, Confirm: true}
	if err := a.validate(); err != nil {
		return plan, err
	}
	Checking(ctx, "host")
	if err := a.detect(ctx); err != nil {
		return plan, err
	}
	where := a.host.Describe()
	hostSteps, err := a.hostSteps(ctx)
	if err != nil {
		return plan, err
	}
	plan.Steps = append(plan.Steps, hostSteps...)
	Checked(ctx, hostSteps...)
	a.stopped = a.host.NeedsStart()
	if a.stopped {
		// Nothing can be asked of a stopped machine; Apply plans the rest
		// once it has started it.
		start := hostStep(where, true)
		if a.entry.Kind != "" {
			start.Detail = "through " + entryName(a.entry)
		}
		jobs := a.p.Jobs
		if jobs == "" {
			jobs = "kept"
		}
		later := Step{ID: idNibfin, Action: actAddJobs, Target: fmt.Sprintf("%s, jobs %s", a.prov.name, jobs),
			Detail: "nibfin-host, its Worker registration, the resource budget and the login are checked after the start; with --no-prompt it stops after the start when a login or the authorization is needed", Next: "running", AfterStart: true}
		if v := a.p.VerificationJobs; v != nil {
			later.Target += fmt.Sprintf(", verification jobs %d", *v)
		}
		plan.Steps = append(plan.Steps, start, later)
		Checked(ctx, start, later)
		return plan, nil
	}
	plan.Steps = append(plan.Steps, hostStep(where, false))
	Checked(ctx, hostStep(where, false))
	steps, notes, err := a.planRunning(ctx)
	plan.Steps = append(plan.Steps, steps...)
	plan.Notes = notes
	if err != nil {
		return plan, err
	}
	return plan, a.promptStop(plan)
}

// planRunning plans the items of a running host; it only reads.
func (a *hostAdd) planRunning(ctx context.Context) ([]Step, []string, error) {
	where := a.host.Describe()
	n, err := loadHost(ctx, a.host, a.caller.ID)
	if err != nil {
		return nil, nil, err
	}
	a.n = n
	if !n.inv.Quadlet {
		return nil, nil, Errorf(CodeUnsupportedHost, "the Podman on %s has no Quadlet generator, which runs nibfin-host as a systemd user service: install or upgrade Podman there (Quadlet needs a recent Podman and cgroup v2), then run gh nibfin station add again", where)
	}
	if a.cur, err = n.settings(); err != nil {
		return nil, nil, err
	}
	if err := n.loginGuard(a.code); err != nil {
		return nil, nil, err
	}
	pr, err := a.probe(ctx)
	if err != nil {
		return nil, nil, err
	}
	a.migrate = false
	if a.cur != nil {
		if a.migrate, err = staleSettings(a.cur); err != nil {
			return nil, nil, Errorf(CodeInvalidArgument, "%s/settings.json: %v; fix or delete it, then run the command again", n.dir(), err)
		}
	}
	in, _ := n.inst()

	steps := []Step{}
	linger := lingerStep(where)
	linger.NoChange, linger.Current = pr.linger, "disabled"
	if pr.linger {
		linger.Current = "enabled"
	}
	socket := socketStep(where)
	socket.Current, socket.NoChange = n.inv.Socket, n.inv.Socket == "active"
	has, err := volumeExists(ctx, a.host, toolsVolume)
	if err != nil {
		return nil, nil, err
	}
	tools := volumeStep(toolsVolume)
	tools.Detail, tools.Current, tools.NoChange = where, presence(has), has
	steps = append(steps, linger, socket, tools)

	// An installed nibfin-host keeps its image; upgrade changes it. An image
	// from before the shared Worker cannot serve its connections.
	if a.cur != nil && a.cur.Image != "" && !a.migrate {
		a.ref = a.cur.Image
	} else {
		Checking(ctx, "Nibfin image")
		if a.ref, err = Nibfin.Image(ctx); err != nil {
			return nil, nil, err
		}
	}
	present, err := imageExists(ctx, a.host.Podman, a.ref)
	if err != nil {
		return nil, nil, err
	}
	img := imageStep(a.ref)
	img.Detail, img.Current, img.NoChange = "nibfin-host and the jobs run it", presence(present), present
	steps = append(steps, img)
	Checked(ctx, steps...)

	a.login().ref = a.ref
	logins, err := a.loginSteps(ctx)
	if err != nil {
		return nil, nil, err
	}
	a.planLimitedLogin(logins)
	steps = append(steps, logins...)
	reported := len(steps)

	name, err := registerName(pr)
	if err != nil {
		return nil, nil, err
	}
	if a.code.limited() {
		if name, err = userName(name, pr); err != nil {
			return nil, nil, err
		}
	}
	if a.cur != nil && a.cur.Name != "" {
		name = a.cur.Name
	}
	a.name = name

	if err := a.planCount(ctx, pr); err != nil {
		return nil, nil, err
	}
	// The login is in the provider's items; the installations are read
	// without asking anyone.
	regs, notes, err := a.planRegistrations(ctx)
	if err != nil {
		return nil, nil, err
	}
	steps = append(steps, regs...)
	next := a.next
	var verify []Step
	kept := ", verification jobs"
	if v := a.p.VerificationJobs; v != nil {
		kept = ""
		item := verifyStep()
		item.Detail = "apart from the providers' jobs; written with them into " + n.dir() + "/settings.json"
		item.Current, item.Next = verificationState(a.cur), fmt.Sprint(*v)
		item.NoChange = item.Current == item.Next
		verify = []Step{item}
	}
	set := Step{ID: idSettings, Action: "set jobs", Target: a.prov.name,
		Detail:  fmt.Sprintf("%s/settings.json; providers %s; containerLimits %t; other providers, models%s and settings are kept", n.dir(), strings.Join(next.ProviderNames(), ", "), a.budget.limits, kept),
		Current: "absent", Next: countState(a.count, a.auto)}
	if a.budget.slice {
		set.Detail += "; cgroupSlice " + sliceName
	}
	if a.cur != nil {
		set.Current = countState(a.cur.Count(), a.cur.JobsAuto)
	}
	same := a.cur != nil && !a.migrate && !a.needAuth && bytes.Equal(a.cur.Encode(), next.Encode())
	set.NoChange = same
	if a.migrate {
		set.Detail += "; replaces the connections of the Worker gh nibfin no longer uses"
	}
	unit := Step{ID: idUnit, Action: "install unit", Target: n.unitPath(), Detail: "rootless Podman quadlet, started at boot (linger, default.target)", Current: presence(in.HasUnit), Next: "current", NoChange: in.HasUnit && in.Unit == a.unit}
	if in.HasUnit && !unit.NoChange {
		unit.Current = "outdated"
	}
	if a.needAuth {
		// Whether the station is started at boot is known only with its
		// installations.
		unit.NoChange = false
	}
	// A station for a code with named repositories takes no commands: a
	// hosting connection carries none.
	var relay relayPlan
	if !a.code.limited() {
		if relay, err = n.planRelay(ctx); err != nil {
			return nil, nil, err
		}
	}
	a.relay = relay
	notes = append(notes, relay.notes...)
	svc := a.serviceStep(in)
	if !a.needAuth && !next.Connected() {
		unit.Detail = "rootless Podman quadlet; not started at boot until the station has a connection"
	}
	// Nothing to apply: an aligned station that already has the provider is
	// not restarted, unless its running nibfin-host does not run what the
	// settings say, as after a run that stopped before its restart.
	if same && in.Running() && unit.NoChange && !relay.runnerChanged && len(Changes(regs)) == 0 && (verify == nil || verify[0].NoChange) {
		st, live := n.status(ctx)
		svc.NoChange = !live || runsSettings(st, next)
	}
	if item, ok := a.budget.step(); ok {
		steps = append(steps, item)
	}
	left, err := codexSteps(ctx, a.host, a.cur, n.dir())
	if err != nil {
		return nil, nil, err
	}
	var leftSettings, leftVolume []Step
	for _, s := range left {
		if s.ID == idCodexSettings {
			leftSettings = append(leftSettings, s)
		} else {
			leftVolume = append(leftVolume, s)
		}
	}
	steps = append(append(append(append(steps, set), leftSettings...), verify...), unit)
	steps = append(steps, relay.steps()...)
	// Without a connection of its own the station is started by the code's
	// connection, which follows.
	if !a.ensure || a.needAuth || next.Connected() {
		steps = append(steps, svc)
	}
	steps = append(steps, leftVolume...)
	others, err := a.planOthers(ctx)
	if err != nil {
		return nil, nil, err
	}
	steps = append(steps, others...)
	Checked(ctx, steps[reported:]...)
	a.steps = steps
	return steps, append(append(notes, a.limitedNotes...), a.budget.notes(a.count)...), nil
}

// planLimitedLogin handles the login of a station for a code with named
// repositories: it notes a login that is there before the customer's
// connection, and in a run told never to prompt it leaves a missing login to
// the person, so the rest is applied.
func (a *hostAdd) planLimitedLogin(logins []Step) {
	a.loginBlocked, a.limitedNotes = nil, nil
	if !a.code.limited() {
		return
	}
	connected := false
	if a.cur != nil {
		conns, err := a.cur.Connections()
		connected = err == nil && slices.ContainsFunc(conns, func(c runners.Connection) bool { return c.Limited })
	}
	for i, s := range logins {
		if s.ID != loginStep(a.prov).ID {
			continue
		}
		switch {
		case s.NoChange && !connected:
			a.limitedNotes = append(a.limitedNotes, a.prov.name+" is already logged in on this system user, and the customer's jobs will use that login; if it is not the customer's, the customer runs gh nibfin login "+a.prov.name)
		case !s.NoChange && a.p.NoPrompt:
			a.loginBlocked = &Blocked{Code: CodeLoginNeeded, Next: "gh nibfin login " + a.prov.name}
			logins[i].Blocked = a.loginBlocked
		}
	}
}

// runsSettings reports whether the status is of a nibfin-host that runs set's
// count and providers.
func runsSettings(st runners.HostStatus, set *runners.HostSettings) bool {
	for _, p := range set.ProviderNames() {
		_, shared := st.Providers[p]
		if _, listed := st.Slots[p]; !shared && !listed {
			return false
		}
	}
	return st.TotalsMatch(set)
}

// countState names a station's count of concurrent jobs.
func countState(n int, auto bool) string {
	how := "fixed"
	if auto {
		how = "automatic"
	}
	return fmt.Sprintf("%d (%s)", n, how)
}

// planCount decides the resource budget and the station's count: --jobs N
// fixes it, --jobs auto and a count that is already automatic follow the
// budget, and without --jobs a station keeps its count. A station without one
// starts automatic.
func (a *hostAdd) planCount(ctx context.Context, pr hostProbe) error {
	var given *budgetChoice
	switch {
	case a.p.Dedicated:
		given = &budgetChoice{dedicated: true}
	case a.p.Memory != "":
		c, err := parseMemory(a.p.Memory)
		if err != nil {
			return err
		}
		given = &c
	}
	var err error
	if a.budget, err = planBudget(ctx, a.host, pr, a.n.inv.Slice, given); err != nil {
		return err
	}
	cur := &runners.HostSettings{}
	if a.cur != nil {
		cur = a.cur.Clone()
		dropCodex(cur)
		cur.Convert()
	}
	switch {
	case a.p.Jobs == "auto":
		a.auto = true
	case a.p.Jobs != "":
		a.count, err = strconv.Atoi(a.p.Jobs)
		a.auto = false
		return err
	default:
		a.count, a.auto = cur.Count(), cur.JobsAuto || cur.Count() == 0
	}
	if a.auto {
		a.count = a.budget.count(verificationCount(a.cur, a.p.VerificationJobs))
	}
	return nil
}

// otherStation is another station of this system user, of any GitHub user or
// test profile, whose automatic count this run touches.
type otherStation struct {
	key string
	// from and to are its count before and after; they are equal when only
	// its nibfin-host must restart.
	from, to int
	restart  bool
}

func (o otherStation) jobsStep() Step {
	return Step{ID: "jobs:" + o.key, Action: "set jobs", Target: "station " + o.key,
		Detail: "automatic; the shared resource budget changed", Current: fmt.Sprint(o.from), Next: fmt.Sprint(o.to)}
}

func (o otherStation) restartStep() Step {
	return Step{ID: "restart:" + o.key, Action: "restart", Target: "nibfin-host-" + o.key + ".service",
		Detail: "applies the job count; running jobs keep running", Next: "active"}
}

// planOthers plans the rewrite and restart of every other station whose count
// is automatic. It compares state, so a run after an interrupted one plans
// what is left: a stale count, or a running nibfin-host that still has the
// old one.
func (a *hostAdd) planOthers(ctx context.Context) ([]Step, error) {
	a.others = nil
	var steps []Step
	for _, h := range a.n.inv.Hosts {
		own := h.User == a.caller.ID && h.Profile == profile.Name()
		if own || h.Settings == nil || !h.Settings.JobsAuto || h.Settings.Count() == 0 {
			continue
		}
		o := otherStation{key: h.InstanceKey(), from: h.Settings.Count(), to: a.budget.count(verificationCount(h.Settings, nil))}
		if h.Running() {
			o.restart = o.from != o.to
			if !o.restart {
				Checking(ctx, "nibfin-host status of station "+o.key)
				out, _, err := hostScript(ctx, a.host, CodePodmanFailed, "read nibfin-host status", nfStatusScript, nil, "", o.key)
				if err == nil {
					st, err := runners.DecodeStatus([]byte(out))
					o.restart = err == nil && !st.TotalsMatch(h.Settings)
				} else if ctx.Err() != nil {
					return nil, err
				}
			}
		}
		if o.from == o.to && !o.restart {
			continue
		}
		if o.from != o.to {
			steps = append(steps, o.jobsStep())
		}
		if o.restart {
			steps = append(steps, o.restartStep())
		}
		a.others = append(a.others, o)
	}
	return steps, nil
}

// applyOther rewrites another station's count and restarts its nibfin-host.
func (a *hostAdd) applyOther(ctx context.Context, o otherStation, byID map[string]Step) error {
	run := func(what, script string, stdin io.Reader, args ...string) error {
		_, _, err := hostScriptOutput(ctx, a.host, CodeStationInstallFailed, what, script, stdin, "", append([]string{o.key}, args...)...)
		return err
	}
	if s, ok := byID[o.jobsStep().ID]; ok {
		if err := Track(ctx, s, func() error {
			// The settings as they are now, with only the count changed.
			h, ok, err := a.otherHost(ctx, o.key)
			if err != nil || !ok || h.Settings == nil || !h.Settings.JobsAuto || h.Settings.Count() == 0 {
				return err
			}
			next := h.Settings.Clone()
			next.Jobs = o.to
			return run("write settings.json of nibfin-host-"+o.key, nfWriteScript, bytes.NewReader(next.Encode()), "settings.json")
		}); err != nil {
			return err
		}
	}
	if s, ok := byID[o.restartStep().ID]; ok {
		return Track(ctx, s, func() error {
			return run("restart nibfin-host-"+o.key+".service", nfServiceScript, nil, "restart")
		})
	}
	return nil
}

// otherHost reads the station with the key.
func (a *hostAdd) otherHost(ctx context.Context, key string) (runners.HostInstance, bool, error) {
	inv, err := readHosts(ctx, a.host)
	if err != nil {
		return runners.HostInstance{}, false, err
	}
	for _, h := range inv.Hosts {
		if h.InstanceKey() == key {
			return h, true, nil
		}
	}
	return runners.HostInstance{}, false, nil
}

// serviceStep is the item that starts or restarts nibfin-host; a station
// without any connection is not started.
func (a *hostAdd) serviceStep(in runners.HostInstance) Step {
	svc := Step{ID: idService, Action: "restart", Target: a.n.service(), Detail: "applies the job count; running jobs keep running", Current: orUnknown(in.Active), Next: "active"}
	if !in.Running() {
		svc.Action = "start"
	}
	if !a.needAuth && !a.next.Connected() {
		svc.Detail, svc.Next, svc.NoChange = "not started: "+connectsOnInit, "not started", true
	}
	return svc
}

// change applies what station add changes to set: the connections, the host's
// identity and image, the provider, the station's count and the resource
// budget's settings.
func (a *hostAdd) change(set *runners.HostSettings) error {
	if a.migrate {
		conns, err := set.Connections()
		if err != nil {
			return err
		}
		set.Worker, set.Installation = "", 0
		for _, c := range conns {
			if c.Stale() {
				if err := set.RemoveConnection(c.ID); err != nil {
					return err
				}
			}
		}
	}
	set.User, set.Name, set.Image = a.caller.ID, a.name, a.ref
	set.SelectInstance()
	dropCodex(set)
	set.Convert()
	set.AddProvider(a.prov.name)
	set.Jobs, set.JobsAuto = a.count, a.auto
	a.budget.apply(set)
	if a.cur == nil && a.host.WSL() && !set.Has("limits") {
		// A WSL podman machine cannot apply per-container limits
		// (Proposal R6.3). An earlier nibfin-host reads this field; the
		// current one reads containerLimits.
		set.Set("limits", json.RawMessage(`{"enabled":false}`))
	}
	if v := a.p.VerificationJobs; v != nil {
		set.SetVerificationSlots(*v)
	}
	for _, p := range a.places {
		if err := p.put(set); err != nil {
			return err
		}
	}
	return nil
}

// planRegistrations finds the installations the station serves as its user's
// own (those with registered repositories and those already in the settings)
// and plans each one's registration: the default connection's item is
// host-key, every further one has its key and connection items. It sets
// a.places, a.next and a.unit.
// A station for a code with named repositories has none of its own: no
// installation is read and no authorization is planned.
func (a *hostAdd) planRegistrations(ctx context.Context) ([]Step, []string, error) {
	n := a.n
	base := &runners.HostSettings{}
	if a.cur != nil {
		base = a.cur.Clone()
	}
	notes := []string{}
	if a.migrate {
		conns, err := base.Connections()
		if err != nil {
			return nil, nil, err
		}
		for _, c := range conns {
			if c.Stale() {
				notes = append(notes, fmt.Sprintf("drops the connection %s to %s, which gh nibfin no longer uses, and deletes its key", c.ID, c.Worker))
			}
		}
		if base.Worker != "" {
			notes = append(notes, "replaces the connection to "+base.Worker+" with the shared Nibfin Worker")
		}
	}
	a.places, a.needAuth = nil, false
	// work is the settings as they will be; places are added one by one.
	work := base.Clone()
	a.next = work
	if err := a.change(work); err != nil {
		return nil, nil, err
	}

	if a.code.limited() {
		unit, err := n.unitFor(a.ref, work)
		a.unit = unit
		return nil, notes, err
	}

	var targets []int64
	add := func(id int64) {
		if id > 0 && !slices.Contains(targets, id) {
			targets = append(targets, id)
		}
	}
	if work.Worker != "" {
		add(work.Installation)
	}
	conns, err := work.Connections()
	if err != nil {
		return nil, nil, err
	}
	for _, c := range conns {
		if c.Own() {
			add(c.Installation)
		}
	}
	Checking(ctx, "your installations of the Nibfin App")
	list, err := Nibfin.Installations(ctx, AuthIO{})
	switch {
	case errors.Is(err, ErrAuthNeeded):
		a.needAuth = true
	case err != nil:
		return nil, nil, err
	}
	for _, x := range list {
		if len(x.Repos) > 0 {
			add(x.ID)
		}
	}

	var steps []Step
	for _, id := range targets {
		if a.needAuth {
			break
		}
		p, err := place(work, a.caller.ID, id)
		if err != nil {
			return nil, nil, err
		}
		if p.hosting {
			notes = append(notes, fmt.Sprintf("installation %d is served for its admin (a hosting connection), not as yours", id))
			continue
		}
		suffix := ":" + strconv.FormatInt(id, 10)
		stepID := idHostKey
		if !p.def {
			stepID += suffix
		}
		// A replaced connection's key was for another Worker.
		var key Step
		if a.migrate {
			key = Step{ID: stepID, Action: "register host", Target: a.name, Detail: keyDetail(id, n.dir(), p.keyFile()), Current: "absent", Next: "registered"}
		} else if key, err = n.keyStep(ctx, stepID, p, a.name); err != nil {
			return nil, nil, err
		}
		steps = append(steps, key)
		if !p.def {
			steps = append(steps, entryStep(p))
		}
		if err := p.put(work); err != nil {
			return nil, nil, err
		}
		a.places = append(a.places, p)
	}
	if a.needAuth {
		auth := Step{ID: idAuth, Action: "authorize", Target: "Nibfin App", Detail: "with a device code; the token is kept on this machine", Current: "not authorized", Next: "authorized"}
		key := Step{ID: idHostKey, Action: "register host", Target: a.name, Detail: "in every installation where you registered a repository, read after the authorization", Next: "registered", AfterStart: true}
		steps = append(steps, auth, key)
	} else if !work.Connected() && !a.ensure {
		notes = append(notes, connectsOnInit)
	}
	if a.unit, err = n.unitFor(a.ref, work); err != nil {
		return nil, nil, err
	}
	return steps, notes, nil
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// idAuth is the authorization of the Nibfin App, which a plan without a usable
// token asks for.
const idAuth = "login:nibfin"

// lingerCommand is the privileged command that enables linger when station
// add cannot.
const lingerCommand = "sudo loginctl enable-linger $USER"

func (a *hostAdd) Apply(ctx context.Context, plan Plan) error {
	if a.host == nil || (a.n == nil && !a.stopped) {
		return Errorf(CodeInvalidArgument, "station add applies only a plan it made")
	}
	steps := Appliable(plan.Steps)
	if err := a.applyHostSteps(ctx, steps); err != nil {
		return err
	}
	if a.stopped {
		start, _ := findStep(steps, actStart)
		if err := Track(ctx, start, func() error {
			if err := a.host.StartViaAutostart(ctx); err != nil {
				return autostartError(ctx, err)
			}
			return nil
		}); err != nil {
			return err
		}
		running, _, err := a.planRunning(ctx)
		if err != nil {
			return err
		}
		full := plan
		full.Steps = append(append([]Step{}, plan.Steps...), running...)
		if err := a.promptStop(full); err != nil {
			return err
		}
		steps = Appliable(running)
	}
	byID := map[string]Step{}
	var logins []Step
	for _, s := range steps {
		byID[s.ID] = s
		if strings.HasPrefix(s.ID, "login:") && s.ID != idAuth || s.ID == volumeStep(a.prov.volume()).ID {
			logins = append(logins, s)
		}
	}
	do := func(id string, fn func() error) error {
		s, ok := byID[id]
		if !ok {
			return nil
		}
		return Track(ctx, s, fn)
	}
	n := a.n
	for _, x := range []struct {
		id string
		fn func() error
	}{
		{lingerStep("").ID, func() error {
			if _, err := a.script(ctx, "enable linger", lingerScript, nil, ""); err != nil {
				return ErrorWithCommand(CodeStationInstallFailed, lingerCommand, "%v; enable it with: %s", err, lingerCommand)
			}
			return nil
		}},
		{idSocket, func() error {
			_, err := n.script(ctx, CodeStationInstallFailed, "enable podman.socket", nfSocketScript, nil, "")
			return err
		}},
		{volumeStep(toolsVolume).ID, func() error { return createVolume(ctx, a.host, toolsVolume) }},
		{idImage, func() error { return PullImage(ctx, a.host.Podman, a.ref, "for nibfin-host", PullMissing) }},
	} {
		if err := do(x.id, x.fn); err != nil {
			return err
		}
	}
	if len(logins) > 0 {
		if err := a.login().Apply(ctx, Plan{Operation: "login", Steps: logins}); err != nil {
			return err
		}
	}
	if err := do(idBudget, func() error { return a.budget.writeSlice(ctx, n) }); err != nil {
		return err
	}
	io := AuthIO{Terminal: a.p.Terminal, Interact: a.p.Interact}
	if auth, ok := byID[idAuth]; ok {
		if err := Track(ctx, auth, func() error {
			_, err := Nibfin.Installations(ctx, io)
			return err
		}); err != nil {
			return err
		}
		regs, _, err := a.planRegistrations(ctx)
		if err != nil {
			return err
		}
		delete(byID, idHostKey)
		for _, s := range Changes(regs) {
			byID[s.ID] = s
		}
		in, _ := n.inst()
		svc := a.serviceStep(in)
		if svc.NoChange {
			delete(byID, idService)
		}
	}
	// Every key is written before settings.json names its connection.
	for _, p := range a.places {
		id := idHostKey
		if !p.def {
			id += ":" + strconv.FormatInt(p.installation, 10)
		}
		if err := do(id, func() error { return n.register(ctx, io, p, a.name) }); err != nil {
			return err
		}
	}
	var entries []Step
	for _, p := range a.places {
		if s, ok := byID[entryStep(p).ID]; ok {
			entries = append(entries, s)
		}
	}
	for _, x := range []struct {
		id string
		fn func() error
	}{
		{idSettings, func() error {
			write := func() error {
				// The settings as they are now, so what another run added
				// meanwhile is kept.
				fresh, err := loadHost(ctx, a.host, a.caller.ID)
				if err != nil {
					return err
				}
				cur, err := fresh.settings()
				if err != nil {
					return err
				}
				next := &runners.HostSettings{}
				if cur != nil {
					next = cur.Clone()
				}
				var dropped []string
				if a.migrate {
					conns, err := next.Connections()
					if err != nil {
						return err
					}
					for _, c := range conns {
						if c.Stale() {
							dropped = append(dropped, c.ID)
						}
					}
				}
				if err := a.change(next); err != nil {
					return err
				}
				if err := TrackAll(ctx, entries, func() error {
					return n.write(ctx, CodeStationInstallFailed, "settings.json", next.Encode(), "")
				}); err != nil {
					return err
				}
				return a.dropKeys(ctx, next, dropped)
			}
			if s, ok := byID[idCodexSettings]; ok {
				drop := write
				write = func() error { return Track(ctx, s, drop) }
			}
			// The one write also sets the verification jobs, so its item
			// progresses with it.
			if s, ok := byID[idVerify]; ok {
				return Track(ctx, s, write)
			}
			return write()
		}},
		{idUnit, func() error {
			_, err := n.script(ctx, CodeStationInstallFailed, "install "+n.unitPath(), nfUnitScript, strings.NewReader(a.unit), "")
			return err
		}},
		{idRelay, func() error { return a.relay.apply(ctx, n) }},
		{idService, func() error { return n.systemctl(ctx, CodeStationInstallFailed, byID[idService].Action) }},
		{idCodexVolume, func() error { return deleteCodexVolume(ctx, n, a.host, byID[idCodexVolume]) }},
	} {
		if err := do(x.id, x.fn); err != nil {
			return err
		}
	}
	for _, o := range a.others {
		if err := a.applyOther(ctx, o, byID); err != nil {
			return err
		}
	}
	return nil
}

// ReadBack reads every item back: the host items, linger, the socket, the
// tools volume, the image, the login, then the jobs, the unit, the service
// and the Worker's answer to the host key. The items read so far are
// returned also with an error.
func (a *hostAdd) ReadBack(ctx context.Context, plan Plan) (Result, error) {
	if a.host == nil {
		return nil, Errorf(CodeInvalidArgument, "station add reads back only a plan it made")
	}
	where := a.host.Describe()
	var checks Checks
	checks.Expect(plan.Steps...)
	checks.Drop(idNibfin)
	if len(a.places) == 0 && !a.needAuth {
		// The placeholder of the registrations found none to make.
		checks.Drop(idHostKey)
	}
	r := Result{"host": where, "provider": a.prov.name}
	fail := func(err error) (Result, error) { return checks.Fill(r, nil, err), err }
	if err := a.readBackHostItems(ctx, &checks, r); err != nil {
		return fail(err)
	}
	if a.host.NeedsStart() {
		checks.Set(hostStep(where, false), false, "stopped", where+" is not running")
		return fail(Errorf(CodePodmanFailed, "%s is not running", where))
	}
	checks.Set(hostStep(where, false), true, "running", "")
	if a.n == nil || a.next == nil {
		return fail(Errorf(CodeNotApplied, "station add did not reach nibfin-host"))
	}
	n, err := loadHost(ctx, a.host, a.caller.ID)
	if err != nil {
		return fail(err)
	}
	a.n = n
	in, _ := n.inst()
	pr, err := a.probe(ctx)
	if err != nil {
		return fail(err)
	}
	checks.Set(lingerStep(where), pr.linger, map[bool]string{true: "enabled", false: "disabled"}[pr.linger], "linger is not enabled")
	checks.Set(socketStep(where), n.inv.Socket == "active", n.inv.Socket, "podman.socket is not active")
	for _, v := range []string{toolsVolume, a.prov.volume()} {
		has, err := volumeExists(ctx, a.host, v)
		if err != nil {
			return fail(err)
		}
		checks.Set(volumeStep(v), has, presence(has), "the volume does not exist")
	}
	present, err := imageExists(ctx, a.host.Podman, a.ref)
	if err != nil {
		return fail(err)
	}
	checks.Set(imageStep(a.ref), present, presence(present), "the image is not in local storage")
	in2, err := a.login().check(ctx, a.prov)
	if err != nil {
		return fail(err)
	}
	checks.Set(loginStep(a.prov), in2, loggedIn(in2), a.prov.name+" is not logged in")
	r["login"] = map[string]any{a.prov.name: map[string]bool{"loggedIn": in2}}

	sliceOK, err := a.budget.readBack(ctx, n, &checks)
	if err != nil {
		return fail(err)
	}
	count, auto, has2, providers := 0, false, false, []string{}
	fields := false
	if set := in.Settings; set != nil {
		count, auto, has2, providers = set.Count(), set.JobsAuto, set.HasProvider(a.prov.name), set.ProviderNames()
		limits, _ := set.Flag(fieldContainerLimits)
		fields = set.Text(fieldCgroupSlice) == a.next.Text(fieldCgroupSlice) && set.Text(fieldCgroupPath) == a.next.Text(fieldCgroupPath) && limits == a.budget.limits
	}
	setStep := Step{ID: idSettings, Action: "set jobs", Target: a.prov.name}
	why := fmt.Sprintf("settings.json has %s concurrent jobs, not %s, or does not have %s and the budget's settings", countState(count, auto), countState(a.count, a.auto), a.prov.name)
	instanceOK := in.Settings == nil || in.Settings.InstanceSelected()
	if !instanceOK {
		why = "settings.json does not name the instance " + profile.Name()
	}
	jobsOK := has2 && count == a.count && auto == a.auto && fields
	checks.Set(setStep, jobsOK && in.Settings.Worker == a.next.Worker && in.Settings.Installation == a.next.Installation && instanceOK, countState(count, auto), why)
	codexOK, err := readBackCodex(ctx, a.host, &checks, plan.Steps, in.Settings)
	if err != nil {
		return fail(err)
	}
	othersOK := true
	for _, o := range a.others {
		h, found := runners.HostInstance{}, false
		for _, x := range n.inv.Hosts {
			if x.InstanceKey() == o.key {
				h, found = x, true
			}
		}
		if s, ok := findID(plan.Steps, o.jobsStep().ID); ok {
			now := 0
			if found && h.Settings != nil {
				now = h.Settings.Count()
			}
			checks.Set(s, now == o.to, fmt.Sprint(now), fmt.Sprintf("station %s has %d jobs, not %d", o.key, now, o.to))
			othersOK = othersOK && now == o.to
		}
		if s, ok := findID(plan.Steps, o.restartStep().ID); ok {
			checks.Set(s, h.Running(), orUnknown(h.Active), "nibfin-host-"+o.key+".service is "+orUnknown(h.Active))
			othersOK = othersOK && h.Running()
		}
	}
	stored, has, valid := 0, false, false
	if in.Settings != nil {
		stored, has, valid = in.Settings.VerificationSlots()
	}
	if valid && !has {
		stored = runners.DefaultVerificationSlots
	}
	verifyOK := true
	if want := a.p.VerificationJobs; want != nil {
		verifyOK = has && valid && stored == *want
		state := "absent"
		if has {
			state = verificationState(in.Settings)
		}
		checks.Set(verifyStep(), verifyOK, state, fmt.Sprintf("settings.json does not have %d verification jobs", *want))
	}
	unitOK := in.HasUnit && in.Unit == a.unit
	checks.Set(Step{ID: idUnit, Action: "install unit", Target: n.unitPath()}, unitOK, map[bool]string{true: "current", false: "absent or different"}[unitOK], "the quadlet unit is absent or different")
	relayOK := true
	if _, planned := findID(plan.Steps, idRelay); planned {
		if relayOK, err = a.relay.readBack(ctx, n, &checks); err != nil {
			return fail(err)
		}
	}
	connected := a.next.Connected()
	svcStep := Step{ID: idService, Action: "restart", Target: n.service()}
	if s, ok := findID(plan.Steps, idService); ok {
		svcStep = s
	}
	svcOK := in.Running() || !connected
	svcState := orUnknown(in.Active)
	if !connected {
		svcState = "not started: no connection yet"
	}
	checks.Set(svcStep, svcOK, svcState, n.service()+" is "+orUnknown(in.Active))
	if _, ok := findID(plan.Steps, idAuth); ok {
		checks.Set(Step{ID: idAuth, Action: "authorize", Target: "Nibfin App"}, !a.needAuth, "authorized", "the Nibfin App is not authorized")
	}
	keyOK := true
	served := []int64{}
	for _, p := range a.places {
		_, accepted, err := n.keyAccepted(ctx, p)
		if err != nil {
			return fail(err)
		}
		id := idHostKey
		if !p.def {
			id += ":" + strconv.FormatInt(p.installation, 10)
		}
		checks.Set(Step{ID: id, Action: "register host", Target: a.name}, accepted, map[bool]string{true: "registered", false: "not accepted by the Worker"}[accepted], "the Nibfin Worker does not accept this host's key")
		keyOK = keyOK && accepted
		if !p.def {
			now := false
			if in.Settings != nil {
				at, err := place(in.Settings, a.caller.ID, p.installation)
				if err != nil {
					return fail(err)
				}
				now = at.present
			}
			checks.Set(entryStep(p), now, presence(now), "settings.json does not have the connection")
			keyOK = keyOK && now
		}
		served = append(served, p.installation)
	}
	r["jobs"], r["jobsAuto"], r["providers"], r["budget"] = count, auto, providers, a.budget.report()
	r["worker"], r["name"], r["installations"] = Nibfin.WorkerURL(), a.name, served
	if valid {
		r["verificationSlots"] = stored
	}
	if st, ok := n.status(ctx); ok {
		r["link"] = st.Worker.State
	}
	notes := append(append([]string{}, a.limitedNotes...), a.budget.notes(a.count)...)
	if !connected && !a.ensure {
		notes = append([]string{connectsOnInit}, notes...)
	}
	checks.Fill(r, notes, nil)
	// A login left to the person is reported after every other failure.
	switch {
	case !in2 && a.loginBlocked == nil:
		return r, Errorf(CodeNotLoggedIn, "%s is not logged in after station add", a.prov.name)
	case !svcOK || !unitOK || !relayOK || !keyOK || !jobsOK || !instanceOK:
		return r, Errorf(CodeStationMissing, "nibfin-host is not running with %s and %d concurrent jobs registered with %s after station add", a.prov.name, a.count, Nibfin.WorkerURL())
	case !sliceOK:
		return r, Errorf(CodeStationMissing, "%s is not in place after station add", sliceName)
	case !othersOK:
		return r, Errorf(CodeStationMissing, "another station of this user does not have its new job count after station add")
	case !verifyOK:
		return r, Errorf(CodeStationMissing, "settings.json does not have %d verification jobs after station add", *a.p.VerificationJobs)
	case !codexOK:
		return r, Errorf(CodeStationMissing, "the Codex leftovers (the codex entry in settings.json or the nibfin-home-codex volume) are still in place after station add")
	case !in2:
		return r, ErrorWithCommand(a.loginBlocked.Code, a.loginBlocked.Next, "%s is not logged in: the station is set up; log in in your own terminal: run %s", a.prov.name, a.loginBlocked.Next)
	}
	return r, nil
}

// dropKeys deletes the keys of connections replaced because their Worker is
// no longer used; none is revoked there. host-key goes too when set has no
// default connection to use it.
func (a *hostAdd) dropKeys(ctx context.Context, set *runners.HostSettings, ids []string) error {
	for _, id := range ids {
		if _, err := a.n.script(ctx, CodeStationInstallFailed, "delete the key of the connection "+id, nfConnectionKeyDeleteScript, nil, "", id); err != nil {
			return err
		}
	}
	if a.migrate && set.Worker == "" {
		_, err := a.n.script(ctx, CodeStationInstallFailed, "delete the host key", nfKeyDeleteScript, nil, "")
		return err
	}
	return nil
}

// findID returns the step with the id.
func findID(steps []Step, id string) (Step, bool) {
	for _, s := range steps {
		if s.ID == id {
			return s, true
		}
	}
	return Step{}, false
}

// readBackHostItems reads back the .wslconfig key and the autostart entry.
func (a *runnerAdd) readBackHostItems(ctx context.Context, checks *Checks, r Result) error {
	as, err := a.host.Autostart(ctx)
	if err != nil {
		return autostartError(ctx, err)
	}
	r["autostart"] = as
	if as.Kind != "" {
		why := "not registered"
		if as.Present {
			why = "differs: " + as.Outdated
		}
		checks.Set(autostartStep(actRegisterAutostart, as), as.Current, entryState(as), why)
	}
	if a.host.WSL() {
		set, err := a.host.IdleTimeoutSet()
		if err != nil {
			return autostartError(ctx, err)
		}
		state := "not set"
		if set {
			state = "set"
			if a.wslPending {
				state = "set, effective after wsl --shutdown"
			}
		}
		checks.Set(wslStep(), set, state, "does not set "+wslConfigValue)
	}
	return nil
}
