package op

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// hostAdd is station add for nibfin-host (Proposal R5.26–R5.30, R5.79): it
// installs nibfin-host as a rootless Podman quadlet for the current gh user,
// registers the host in every App installation where the user registered a
// repository and raises the provider's jobs. It reuses runnerAdd's host
// items, provider login and advice.
type hostAdd struct {
	*runnerAdd
	caller Caller
	// ensure is set for the registration code form: the add only makes sure
	// the provider is on the station, so a provider with jobs keeps its count.
	ensure bool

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
	// count is the provider's job count after the run.
	count int
	// places are the connections of the installations the station serves as
	// its user's own, the default one first.
	places []placement
	// needAuth is true while the installations are unknown for want of an
	// authorization, which Apply asks for.
	needAuth bool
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
		later := Step{ID: idNibfin, Action: actAddJobs, Target: fmt.Sprintf("%s ×%d", a.prov.name, a.p.Jobs),
			Detail: "nibfin-host, its Worker registration and the login are checked after the start", Next: "running", AfterStart: true}
		if a.ensure {
			later.Detail += "; a provider that already has jobs keeps its count"
		}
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
	return plan, err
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
	steps = append(steps, logins...)
	reported := len(steps)

	name, err := registerName(pr)
	if err != nil {
		return nil, nil, err
	}
	if a.cur != nil && a.cur.Name != "" {
		name = a.cur.Name
	}
	a.name = name

	cur := 0
	if a.cur != nil {
		cur = a.cur.Slots(a.prov.name)
	}
	// The registration code form only makes sure the provider is on the
	// station; the default job count cannot be told from a chosen one. A
	// provider that keeps its count adds nothing, so the limit does not apply.
	keep := a.ensure && cur > 0
	if !keep && cur+a.p.Jobs > runners.MaxSlots {
		return nil, nil, Errorf(CodeInvalidArgument, "%s has %d jobs on this host; nibfin-host runs at most %d per provider", a.prov.name, cur, runners.MaxSlots)
	}
	a.count = cur + a.p.Jobs
	if keep {
		a.count = cur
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
	set := Step{ID: idSettings, Action: "set jobs", Target: a.prov.name, Detail: n.dir() + "/settings.json; other providers, models" + kept + " and limits are kept",
		Current: fmt.Sprint(cur), Next: fmt.Sprint(a.count)}
	if a.cur == nil {
		set.Current = "absent"
	}
	set.NoChange = keep && !a.migrate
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
	svc := a.serviceStep(in)
	if !a.needAuth && !next.Connected() {
		unit.Detail = "rootless Podman quadlet; not started at boot until the station has a connection"
	}
	// Nothing to apply: an aligned station that already has the provider is
	// not restarted.
	if a.ensure && !a.needAuth && in.Running() && a.cur != nil && unit.NoChange && len(Changes(regs)) == 0 && bytes.Equal(a.cur.Encode(), next.Encode()) {
		svc.NoChange = true
	}
	steps = append(append(append(steps, set), verify...), unit)
	// Without a connection of its own the station is started by the code's
	// connection, which follows.
	if !a.ensure || a.needAuth || next.Connected() {
		steps = append(steps, svc)
	}
	Checked(ctx, steps[reported:]...)
	a.steps = steps
	if keep {
		notes = append(notes, fmt.Sprintf("%s keeps its %d jobs; to add more, run gh nibfin station add %s --jobs N without --code", a.prov.name, cur, a.prov.name))
	}
	return steps, append(notes, a.hostAdvice(pr, next.Total())...), nil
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
// identity and image and the provider's jobs.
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
	set.SetSlots(a.prov.name, a.count)
	if a.cur == nil && a.host.WSL() && !set.Has("limits") {
		// A WSL podman machine cannot apply per-container limits
		// (Proposal R6.3); its .wslconfig memory cap protects the VM.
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
			key = Step{ID: stepID, Action: "register host", Target: a.name, Detail: fmt.Sprintf("in installation %d with the Nibfin Worker %s; the key is kept in %s/%s (mode 0600) only", id, Nibfin.WorkerURL(), n.dir(), p.keyFile()), Current: "absent", Next: "registered"}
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

// hostAdvice is the non-blocking host advice for nibfin-host: cgroup
// delegation on a Linux host, the VM memory cap on a WSL machine.
func (a *hostAdd) hostAdvice(pr hostProbe, slots int) []string {
	out := []string{}
	if a.host.Local() {
		if msg := cgroupAdvice(pr, "or turn the limits off with \"limits\": {\"enabled\": false} in "+a.n.dir()+"/settings.json and run gh nibfin station add again"); msg != "" {
			out = append(out, msg)
		}
	}
	if a.host.WSL() {
		out = append(out, wslMemoryAdvice(pr, slots))
	}
	return out
}

// idAuth is the authorization of the Nibfin App, which a plan without a usable
// token asks for.
const idAuth = "login:nibfin"

func (a *hostAdd) Apply(ctx context.Context, plan Plan) error {
	if a.host == nil || (a.n == nil && !a.stopped) {
		return Errorf(CodeInvalidArgument, "station add applies only a plan it made")
	}
	steps := plan.Changes()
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
		steps = Changes(running)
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
				return Errorf(CodeStationInstallFailed, "%v; enable it with: sudo loginctl enable-linger $USER", err)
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
		{idService, func() error { return n.systemctl(ctx, CodeStationInstallFailed, byID[idService].Action) }},
	} {
		// The settings also hold the connections, which change without the
		// jobs item when the code form keeps the provider's count.
		if _, ok := byID[idSettings]; !ok && x.id == idSettings && a.ensure {
			if err := x.fn(); err != nil {
				return err
			}
			continue
		}
		if err := do(x.id, x.fn); err != nil {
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

	slots := 0
	if in.Settings != nil {
		slots = in.Settings.Slots(a.prov.name)
	}
	want := a.next.Slots(a.prov.name)
	setStep := Step{ID: idSettings, Action: "set jobs", Target: a.prov.name}
	why := fmt.Sprintf("%s has %d jobs in settings.json, not %d", a.prov.name, slots, want)
	instanceOK := in.Settings == nil || in.Settings.InstanceSelected()
	if !instanceOK {
		why = "settings.json does not name the instance " + profile.Name()
	}
	checks.Set(setStep, in.Settings != nil && slots >= want && in.Settings.Worker == a.next.Worker && in.Settings.Installation == a.next.Installation && instanceOK, fmt.Sprint(slots), why)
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
	r["slots"], r["worker"], r["name"], r["installations"] = slots, Nibfin.WorkerURL(), a.name, served
	if valid {
		r["verificationSlots"] = stored
	}
	if st, ok := n.status(ctx); ok {
		r["link"] = st.Worker.State
	}
	notes := a.hostAdvice(pr, a.next.Total())
	if !connected && !a.ensure {
		notes = append([]string{connectsOnInit}, notes...)
	}
	checks.Fill(r, notes, nil)
	switch {
	case !in2:
		return r, Errorf(CodeNotLoggedIn, "%s is not logged in after station add", a.prov.name)
	case !svcOK || !unitOK || !keyOK || slots < want || !instanceOK:
		return r, Errorf(CodeStationMissing, "nibfin-host is not running with %d %s jobs registered with %s after station add", want, a.prov.name, Nibfin.WorkerURL())
	case !verifyOK:
		return r, Errorf(CodeStationMissing, "settings.json does not have %d verification jobs after station add", *a.p.VerificationJobs)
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
