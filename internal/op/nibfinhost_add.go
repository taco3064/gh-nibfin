package op

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// hostAdd is runner add for nibfin-host (Proposal R5.26–R5.30, R5.79): it
// installs nibfin-host as a rootless Podman quadlet for the current gh user,
// registers the host with the Worker and raises the provider's slots. It
// reuses runnerAdd's host items, provider login and advice.
type hostAdd struct {
	*runnerAdd
	caller Caller

	// What Plan read and decided, which Apply and ReadBack use.
	stopped bool
	n       *nfHost
	worker  HostWorker
	ref     string
	cur     *runners.HostSettings
	next    *runners.HostSettings
	unit    string
	steps   []Step
	// key is the host key in memory once Apply registered the host or
	// ReadBack read it; it is never logged or returned.
	key string
}

// Item ids of runner add, runner remove and upgrade on nibfin-host.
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

// verifyStep is the item that sets the verification slots.
func verifyStep() Step {
	return Step{ID: idVerify, Action: "set verification slots", Target: "settings.json"}
}

// verificationState is the verification slot count set holds, as a preview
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
	plan := Plan{Operation: "runner add", Steps: []Step{}, Confirm: true}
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
		// The Worker is asked for before the machine is started, so a
		// command that cannot register this host stops before any write.
		if _, err := Nibfin.Worker(ctx, WorkerQuery{Org: a.p.Org, URL: a.p.Worker}); err != nil {
			return plan, err
		}
		// Nothing can be asked of a stopped machine; Apply plans the rest
		// once it has started it.
		start := hostStep(where, true)
		if a.entry.Kind != "" {
			start.Detail = "through " + entryName(a.entry)
		}
		later := Step{ID: idNibfin, Action: actAddRunners, Target: fmt.Sprintf("%s ×%d", a.prov.name, a.p.Count),
			Detail: "nibfin-host, its Worker registration and the login are checked after the start", Next: "running", AfterStart: true}
		if v := a.p.VerificationSlots; v != nil {
			later.Target += fmt.Sprintf(", verification slots %d", *v)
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
		return nil, nil, Errorf(CodeUnsupportedHost, "the Podman on %s has no Quadlet generator, which runs nibfin-host as a systemd user service: install or upgrade Podman there (Quadlet needs a recent Podman and cgroup v2), then run gh nibfin runner add again", where)
	}
	if a.cur, err = n.settings(); err != nil {
		return nil, nil, err
	}
	pr, err := a.probe(ctx)
	if err != nil {
		return nil, nil, err
	}
	saved := ""
	if a.cur != nil {
		saved = a.cur.Worker
	}
	Checking(ctx, "Nibfin Worker")
	w, err := Nibfin.Worker(ctx, WorkerQuery{Org: a.p.Org, URL: a.p.Worker, Saved: saved})
	if err != nil {
		return nil, nil, err
	}
	// A nibfin-host that runner remove took to 0 slots has revoked and
	// deleted its key; only its settings are left, so it may move to
	// another Worker.
	in, _ := n.inst()
	if saved != "" && saved != w.URL() && (a.cur.Total() > 0 || in.Key) {
		return nil, nil, Errorf(CodeInvalidArgument, "this host's nibfin-host for %s is registered with the Nibfin Worker %s, not %s; remove this host's Runners first (gh nibfin runner remove <provider>), then add them again", a.caller.Login, saved, w.URL())
	}
	a.worker = w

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

	// An installed nibfin-host keeps its image; upgrade changes it.
	if a.cur != nil && a.cur.Image != "" {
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
	key := Step{ID: idHostKey, Action: "register host", Target: name, Detail: "with the Nibfin Worker " + w.URL() + "; the key is kept in " + n.dir() + "/host-key (mode 0600) only", Current: "absent", Next: "registered"}
	if in.Key {
		Checking(ctx, "host key")
		k, err := n.readKey(ctx, CodeRunnerInstallFailed)
		if err != nil {
			return nil, nil, err
		}
		ok, err := w.KeyValid(ctx, k)
		if err != nil {
			return nil, nil, err
		}
		key.Current, key.NoChange = "refused by the Worker; registered again", ok
		if ok {
			key.Current = "registered"
		}
	}
	steps = append(steps, key)

	next := &runners.HostSettings{}
	if a.cur != nil {
		next = a.cur.Clone()
	}
	next.Worker, next.User, next.Name, next.Image = w.URL(), a.caller.ID, name, a.ref
	next.SelectInstance()
	cur := next.Slots(a.prov.name)
	if cur+a.p.Count > runners.MaxSlots {
		return nil, nil, Errorf(CodeInvalidArgument, "%s has %d slots on this host; nibfin-host runs at most %d per provider", a.prov.name, cur, runners.MaxSlots)
	}
	next.SetSlots(a.prov.name, cur+a.p.Count)
	if a.cur == nil && a.host.WSL() && !next.Has("limits") {
		// A WSL podman machine cannot apply per-container limits
		// (Proposal R6.3); its .wslconfig memory cap protects the VM.
		next.Set("limits", json.RawMessage(`{"enabled":false}`))
	}
	var verify []Step
	kept := ", verification slots"
	if v := a.p.VerificationSlots; v != nil {
		kept = ""
		item := verifyStep()
		item.Detail = "apart from Runners; written with the slots into " + n.dir() + "/settings.json"
		item.Current, item.Next = verificationState(a.cur), fmt.Sprint(*v)
		item.NoChange = item.Current == item.Next
		verify = []Step{item}
		next.SetVerificationSlots(*v)
	}
	a.next = next
	set := Step{ID: idSettings, Action: "set slots", Target: a.prov.name, Detail: n.dir() + "/settings.json; other providers, models" + kept + " and limits are kept",
		Current: fmt.Sprint(cur), Next: fmt.Sprint(cur + a.p.Count)}
	if a.cur == nil {
		set.Current = "absent"
	}
	if a.unit, err = n.quadlet(a.ref); err != nil {
		return nil, nil, Errorf(CodeRunnerInstallFailed, "%v", err)
	}
	unit := Step{ID: idUnit, Action: "install unit", Target: n.unitPath(), Detail: "rootless Podman quadlet, started at boot (linger, default.target)", Current: presence(in.HasUnit), Next: "current", NoChange: in.HasUnit && in.Unit == a.unit}
	if in.HasUnit && !unit.NoChange {
		unit.Current = "outdated"
	}
	svc := Step{ID: idService, Action: "restart", Target: n.service(), Detail: "applies the slots; running jobs keep running", Current: orUnknown(in.Active), Next: "active"}
	if !in.Running() {
		svc.Action = "start"
	}
	steps = append(append(append(steps, set), verify...), unit, svc)
	Checked(ctx, steps[reported:]...)
	a.steps = steps
	return steps, a.hostAdvice(pr, next.Total()), nil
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
		if msg := cgroupAdvice(pr, "or turn the limits off with \"limits\": {\"enabled\": false} in "+a.n.dir()+"/settings.json and run gh nibfin runner add again"); msg != "" {
			out = append(out, msg)
		}
	}
	if a.host.WSL() {
		out = append(out, wslMemoryAdvice(pr, slots))
	}
	return out
}

func (a *hostAdd) Apply(ctx context.Context, plan Plan) error {
	if a.host == nil || (a.n == nil && !a.stopped) {
		return Errorf(CodeInvalidArgument, "runner add applies only a plan it made")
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
		if strings.HasPrefix(s.ID, "login:") || s.ID == volumeStep(a.prov.volume()).ID {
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
				return Errorf(CodeRunnerInstallFailed, "%v; enable it with: sudo loginctl enable-linger $USER", err)
			}
			return nil
		}},
		{idSocket, func() error {
			_, err := n.script(ctx, CodeRunnerInstallFailed, "enable podman.socket", nfSocketScript, nil, "")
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
	for _, x := range []struct {
		id string
		fn func() error
	}{
		{idHostKey, func() error {
			key, err := a.worker.CheckIn(ctx, a.next.Name)
			if err != nil {
				return err
			}
			a.key = key
			return n.write(ctx, CodeRunnerInstallFailed, "host-key", []byte(key+"\n"), key)
		}},
		{idSettings, func() error {
			write := func() error { return n.write(ctx, CodeRunnerInstallFailed, "settings.json", a.next.Encode(), "") }
			// The one write also sets the verification slots, so its item
			// progresses with it.
			if s, ok := byID[idVerify]; ok {
				return Track(ctx, s, write)
			}
			return write()
		}},
		{idUnit, func() error {
			_, err := n.script(ctx, CodeRunnerInstallFailed, "install "+n.unitPath(), nfUnitScript, strings.NewReader(a.unit), "")
			return err
		}},
		{idService, func() error { return n.systemctl(ctx, CodeRunnerInstallFailed, byID[idService].Action) }},
	} {
		if err := do(x.id, x.fn); err != nil {
			return err
		}
	}
	return nil
}

// ReadBack reads every item back: the host items, linger, the socket, the
// tools volume, the image, the login, then the slots, the unit, the service
// and the Worker's answer to the host key. The items read so far are
// returned also with an error.
func (a *hostAdd) ReadBack(ctx context.Context, plan Plan) (Result, error) {
	if a.host == nil {
		return nil, Errorf(CodeInvalidArgument, "runner add reads back only a plan it made")
	}
	where := a.host.Describe()
	var checks Checks
	checks.Expect(plan.Steps...)
	checks.Drop(idNibfin)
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
		return fail(Errorf(CodeNotApplied, "runner add did not reach nibfin-host"))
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
	setStep := Step{ID: idSettings, Action: "set slots", Target: a.prov.name}
	why := fmt.Sprintf("%s has %d slots in settings.json, not %d", a.prov.name, slots, want)
	instanceOK := in.Settings == nil || in.Settings.InstanceSelected()
	if !instanceOK {
		why = "settings.json does not name the instance " + profile.Name()
	}
	checks.Set(setStep, in.Settings != nil && slots >= want && in.Settings.Worker == a.next.Worker && instanceOK, fmt.Sprint(slots), why)
	stored, has, valid := 0, false, false
	if in.Settings != nil {
		stored, has, valid = in.Settings.VerificationSlots()
	}
	if valid && !has {
		stored = runners.DefaultVerificationSlots
	}
	verifyOK := true
	if want := a.p.VerificationSlots; want != nil {
		verifyOK = has && valid && stored == *want
		state := "absent"
		if has {
			state = verificationState(in.Settings)
		}
		checks.Set(verifyStep(), verifyOK, state, fmt.Sprintf("settings.json does not have %d verification slots", *want))
	}
	unitOK := in.HasUnit && in.Unit == a.unit
	checks.Set(Step{ID: idUnit, Action: "install unit", Target: n.unitPath()}, unitOK, map[bool]string{true: "current", false: "absent or different"}[unitOK], "the quadlet unit is absent or different")
	svcStep := Step{ID: idService, Action: "restart", Target: n.service()}
	if s, ok := findID(plan.Steps, idService); ok {
		svcStep = s
	}
	checks.Set(svcStep, in.Running(), orUnknown(in.Active), n.service()+" is "+orUnknown(in.Active))
	keyOK := false
	if a.key == "" && in.Key {
		if a.key, err = n.readKey(ctx, CodeRunnerInstallFailed); err != nil {
			return fail(err)
		}
	}
	if a.key != "" {
		if keyOK, err = a.worker.KeyValid(ctx, a.key); err != nil {
			return fail(err)
		}
	}
	keyStep := Step{ID: idHostKey, Action: "register host", Target: a.next.Name}
	checks.Set(keyStep, keyOK, map[bool]string{true: "registered", false: "not accepted by the Worker"}[keyOK], "the Nibfin Worker does not accept this host's key")
	r["slots"], r["worker"], r["name"] = slots, a.next.Worker, a.next.Name
	if valid {
		r["verificationSlots"] = stored
	}
	if st, ok := n.status(ctx); ok {
		r["link"] = st.Worker.State
	}
	notes := a.hostAdvice(pr, a.next.Total())
	checks.Fill(r, notes, nil)
	switch {
	case !in2:
		return r, Errorf(CodeNotLoggedIn, "%s is not logged in after runner add", a.prov.name)
	case !in.Running() || !unitOK || !keyOK || slots < want || !instanceOK:
		return r, Errorf(CodeRunnerMissing, "nibfin-host is not running with %d %s slots registered with %s after runner add", want, a.prov.name, a.next.Worker)
	case !verifyOK:
		return r, Errorf(CodeRunnerMissing, "settings.json does not have %d verification slots after runner add", *a.p.VerificationSlots)
	}
	return r, nil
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
