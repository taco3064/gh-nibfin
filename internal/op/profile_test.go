package op

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/host"
	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// A test profile has its own nibfin-host beside the one without a profile:
// its commands never touch the other, and never the Actions runners.

const profileWorker = "https://nibfin-42-e2e.octo.workers.dev"

// set is the files of one nibfin-host of nfUser.
type set struct{ dir, unit, active string }

func (n *nfFake) set(key string) set {
	return set{
		dir:    filepath.Join(n.data, "nibfin", "host", key),
		unit:   filepath.Join(n.conf, "containers", "systemd", "nibfin-host-"+key+".container"),
		active: filepath.Join(n.stub, "active", "nibfin-host-"+key+".service"),
	}
}

// content is everything of the set that a command of another set must leave.
func (n *nfFake) content(t *testing.T, s set) string {
	t.Helper()
	_, err := os.Stat(s.active)
	out := n.read(t, filepath.Join(s.dir, "settings.json")) + n.read(t, filepath.Join(s.dir, "host-key")) + n.read(t, s.unit)
	if err == nil {
		out += "active"
	}
	return out
}

func useProfileSide(t *testing.T) *fakeSide {
	t.Helper()
	side := useSide(t, true)
	side.caller.AppName = "Nibfin Octo e2e"
	side.worker = &fakeWorkerHost{url: profileWorker, valid: map[string]bool{}, next: "hk-e2e"}
	return side
}

const baseSettings = `{"worker":"` + nfWorker + `","user":42,"name":"box","image":"` + nfImage + `","providers":{"claude":{"slots":1}}}`

func TestProfileHostBesideTheOther(t *testing.T) {
	ctx := context.Background()
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true},
		entry: host.Autostart{Kind: host.KindTask, Name: "Nibfin", Present: true, Current: true}}
	n := newNFFake(t, f)
	n.installed(t, baseSettings, nfImage)
	base, mine := n.set("42"), n.set("42-e2e")
	before := n.content(t, base)

	t.Setenv(profile.Env, "e2e")
	side := useProfileSide(t)
	_, r, err := Run(ctx, RunnerAdd(RunnerAddParams{Provider: "claude", Count: 2}), &yes{})
	if err != nil {
		t.Fatalf("add: %v %v", err, r)
	}
	confirmedAll(t, r)
	settings := func() *runners.HostSettings {
		s, err := runners.ParseSettings([]byte(n.read(t, filepath.Join(mine.dir, "settings.json"))))
		if err != nil {
			t.Fatalf("settings: %v", err)
		}
		return s
	}
	if s := settings(); s.Worker != profileWorker || s.Slots("claude") != 2 || !s.InstanceSelected() || !strings.Contains(string(s.Encode()), `"instance": "e2e"`) {
		t.Errorf("settings %s", s.Encode())
	}
	if u := n.read(t, mine.unit); !strings.Contains(u, "ContainerName=nibfin-host-42-e2e\n") || !strings.Contains(u, "Volume="+mine.dir+":"+mine.dir) {
		t.Errorf("unit\n%s", u)
	}
	if q := side.queries[0]; q.Saved != "" {
		t.Errorf("the other set's Worker was offered: %+v", q)
	}
	if n.content(t, base) != before || n.read(t, filepath.Join(mine.dir, "host-key")) != "hk-e2e\n" {
		t.Error("add touched the other set")
	}

	// upgrade writes a missing or wrong instance.
	broken := strings.Replace(string(settings().Encode()), `"instance": "e2e"`, `"instance": "qa"`, 1)
	n.put(filepath.Join(mine.dir, "settings.json"), broken)
	u, found, err := FindNibfinHost(ctx, nfUser)
	if err != nil || !found || u.Worker() != profileWorker {
		t.Fatalf("find: %v %v", found, err)
	}
	steps, err := u.Plan(ctx, nfImage2)
	if err != nil || len(Changes(steps)) == 0 {
		t.Fatalf("plan: %v %+v", err, steps)
	}
	if st, ok := findID(steps, idSettings); !ok || !strings.Contains(st.Detail, "sets the instance e2e") {
		t.Errorf("settings step %+v", st)
	}
	if err := u.ReadBack(ctx, &Checks{}, Result{}); Code(err) != CodeNotApplied {
		t.Errorf("read back before apply: %v", err)
	}
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`)
	if err := u.Apply(ctx, Changes(steps)); err != nil {
		t.Fatal(err)
	}
	if err := u.ReadBack(ctx, &Checks{}, Result{}); err != nil || !settings().InstanceSelected() || settings().Image != nfImage2 {
		t.Errorf("upgrade: %v %s", err, settings().Encode())
	}
	if n.content(t, base) != before {
		t.Error("upgrade touched the other set")
	}

	// The log of a job is asked of the selected set's container.
	const job = "11111111-2222-3333-4444-555555555555"
	n.put(filepath.Join(n.stub, "log-"+job), "line\n")
	if text, _, err := JobLog(ctx, nfUser, job); err != nil || text != "line\n" || !strings.Contains(n.log(t, "podman.log"), "exec nibfin-host-42-e2e nibfin host log "+job) {
		t.Errorf("log: %q %v\n%s", text, err, n.log(t, "podman.log"))
	}

	// Removing everything of the profile waits for and removes only its
	// own job containers, and keeps the entry the other set needs.
	n.put(filepath.Join(n.stub, "leftovers"), "c1\n")
	os.Remove(filepath.Join(n.stub, "podman.log"))
	os.Remove(filepath.Join(n.stub, "systemctl.log"))
	p, r, err := Run(ctx, RunnerRemove(RunnerRemoveParams{Provider: "claude"}), &yes{})
	if err != nil {
		t.Fatalf("remove: %v %v", err, r)
	}
	confirmedAll(t, r)
	if _, ok := findID(p.Steps, "autostart"); ok || hasEvent(f.events, "remove autostart") {
		t.Errorf("entry taken from the other set: %+v", p.Steps)
	}
	if pl := n.log(t, "podman.log"); !strings.Contains(pl, "--filter label=io.github.taco3064.nibfin.instance=42.e2e") || strings.Contains(pl, "nibfin.user=") {
		t.Errorf("podman\n%s", pl)
	}
	for _, l := range strings.Split(n.log(t, "systemctl.log"), "\n") {
		// Listing the host asks every instance whether it is active;
		// nothing else names the other.
		if strings.Contains(l, "nibfin-host-42.") && !strings.Contains(l, "is-active") {
			t.Errorf("systemctl %s", l)
		}
	}
	if n.content(t, base) != before || len(side.worker.revoked) != 1 || side.worker.revoked[0] != "hk-e2e" {
		t.Errorf("remove touched the other set; revoked %v", side.worker.revoked)
	}
	if _, err := os.Stat(mine.unit); err == nil || settings().Total() != 0 {
		t.Error("the profile's unit or slots left")
	}
}

// The autostart entry stays while the other set has its unit or slots, and
// goes with the last Runner of any set.
func TestProfileKeepsAutostartForTheOtherSet(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, profile, other, otherKey string
		removes                        bool
	}{
		{"base removes, profile has slots", "", `{"providers":{"claude":{"slots":1}}}`, "42-e2e", false},
		{"base removes, profile at 0", "", `{"providers":{"claude":{"slots":0}}}`, "42-e2e", true},
		{"profile removes, base has slots", "e2e", baseSettings, "42", false},
		{"profile removes, base at 0", "e2e", `{"providers":{"claude":{"slots":0}}}`, "42", true},
		{"profile removes, another profile has slots", "e2e", `{"providers":{"claude":{"slots":1}}}`, "42-qa", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeHost{volumes: map[string]bool{}, loggedIn: map[string]bool{},
				entry: host.Autostart{Kind: host.KindTask, Name: "Nibfin", Present: true, Current: true}}
			n := newNFFake(t, f)
			t.Setenv(profile.Env, tc.profile)
			useSide(t, false)
			mine := n.set(runners.HostKey(nfUser))
			n.put(filepath.Join(mine.dir, "settings.json"), baseSettings)
			n.put(filepath.Join(mine.dir, "host-key"), "hk-1\n")
			n.put(mine.unit, "[Container]\n")
			n.put(filepath.Join(n.set(tc.otherKey).dir, "settings.json"), tc.other)
			n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`)
			p, r, err := Run(ctx, RunnerRemove(RunnerRemoveParams{Provider: "claude"}), &yes{})
			if err != nil {
				t.Fatalf("remove: %v %v", err, r)
			}
			confirmedAll(t, r)
			if _, ok := findID(p.Steps, "autostart"); ok != tc.removes || hasEvent(f.events, "remove autostart") != tc.removes {
				t.Errorf("plan %+v, events %v", p.Steps, f.events)
			}
		})
	}
}

// profileLine is one instance as HostReadScript lists it, for fakeHost.
func profileLine(name, settings string) string {
	return "host " + name + " b64:" + b64(settings) + " 1 - active \n"
}

const (
	busyProfile = `{"providers":{"claude":{"slots":1}}}`
	idleProfile = `{"providers":{"claude":{"slots":0}}}`
)

// Without a profile, removing the Actions runners keeps the autostart entry a
// profile's nibfin-host needs.
func TestRunnerRemoveKeepsAutostartForAProfileHost(t *testing.T) {
	ctx := context.Background()
	hostsRead := func(f *fakeHost) int {
		n := 0
		for _, s := range f.shells {
			if s.script == "hosts" {
				n++
			}
		}
		return n
	}
	last := func(t *testing.T, lines ...string) *fakeHost {
		t.Helper()
		f := &fakeHost{vm: true, wsl: true, entry: current(winEntry()), volumes: map[string]bool{"codex": true},
			slots: map[string]*fakeSlot{"codex-1": done(hostName("codex-1"), "https://github.com/o/r")}, hostLines: lines}
		useRunnerHost(t, f).gh.regs = []*fakeReg{reg(1, hostName("codex-1"), "github.com/o/r", false)}
		return f
	}
	remove := func() Operation { return RunnerRemove(RunnerRemoveParams{Provider: "codex"}) }

	t.Run("last Actions runner", func(t *testing.T) {
		for _, line := range []string{profileLine("42-e2e", busyProfile), profileLine("7-qa", busyProfile)} {
			f := last(t, line)
			p, r, err := Run(ctx, remove(), &yes{})
			if err != nil {
				t.Fatalf("remove: %v %v", err, r)
			}
			confirmedAll(t, r)
			if _, ok := findStep(p.Steps, actRemoveAutostart); ok || !f.entry.Present || len(f.slots) != 0 {
				t.Errorf("plan %v events %v", steps(p), f.events)
			}
		}
	})
	t.Run("an instance that needs nothing", func(t *testing.T) {
		// Without a profile, another user's instance does not count here.
		f := last(t, profileLine("42-e2e", idleProfile), profileLine("7", busyProfile))
		p, r, err := Run(ctx, remove(), &yes{})
		if _, ok := findStep(p.Steps, actRemoveAutostart); err != nil || !ok || f.entry.Present {
			t.Errorf("remove: %v %v %v", err, steps(p), r)
		}
	})
	t.Run("no runner of the provider", func(t *testing.T) {
		f := &fakeHost{vm: true, wsl: true, entry: current(winEntry()), volumes: map[string]bool{}, slots: map[string]*fakeSlot{}, hostLines: []string{profileLine("42-e2e", busyProfile)}}
		useRunnerHost(t, f)
		if _, err := remove().Plan(ctx); Code(err) != CodeNoRunners || !f.entry.Present {
			t.Errorf("k = 0: %v", err)
		}
		f.hostLines = nil
		if p, err := remove().Plan(ctx); err != nil || !hasStep(p.Steps, actRemoveAutostart) {
			t.Errorf("k = 0 without a profile's host: %v %v", err, steps(p))
		}
	})
	t.Run("stopped machine", func(t *testing.T) {
		f := last(t, profileLine("42-e2e", busyProfile))
		f.stopped = true
		p, r, err := Run(ctx, remove(), &yes{})
		if err != nil || !hasStep(p.Steps, actRemoveAutostart) {
			t.Fatalf("remove: %v %v %v", err, steps(p), r)
		}
		if f.starts != 1 || !f.entry.Present || hasEvent(f.events, "remove autostart") {
			t.Errorf("events %v", f.events)
		}
	})
	t.Run("the host appears after the plan", func(t *testing.T) {
		f := last(t)
		o := remove()
		p, err := o.Plan(ctx)
		if err != nil || !hasStep(p.Steps, actRemoveAutostart) {
			t.Fatalf("plan: %v %v", err, steps(p))
		}
		f.hostLines = []string{profileLine("42-e2e", busyProfile)}
		if err := o.Apply(ctx, p); err != nil {
			t.Fatal(err)
		}
		r, err := o.ReadBack(ctx, p)
		if err != nil || !f.entry.Present {
			t.Fatalf("read back: %v %v", err, f.events)
		}
		confirmedAll(t, r)
		if c := items(t, r)["autostart"]; c.State != "present: a nibfin-host remains on the host" {
			t.Errorf("autostart item %+v", c)
		}
	})
	t.Run("unreadable instances", func(t *testing.T) {
		f := last(t)
		f.shellExit = map[string]int{"hosts": 1}
		if _, err := remove().Plan(ctx); Code(err) == "" || !f.entry.Present {
			t.Errorf("plan: %v", err)
		}
		f.shellExit = nil
		o := remove()
		p, err := o.Plan(ctx)
		if err != nil {
			t.Fatal(err)
		}
		f.shellExit = map[string]int{"hosts": 1}
		if err := o.Apply(ctx, p); err == nil || !f.entry.Present {
			t.Errorf("apply: %v, events %v", err, f.events)
		}
		r, err := o.ReadBack(ctx, p)
		if err == nil {
			t.Error("read back confirmed")
		}
		for id, c := range items(t, r) {
			if c.Confirmed == (id == "autostart") {
				t.Errorf("item %s: %+v", id, c)
			}
		}
	})
	t.Run("not read when nothing depends on it", func(t *testing.T) {
		f := last(t)
		f.entry.Present = false
		if _, _, err := Run(ctx, remove(), &yes{}); err != nil || hostsRead(f) != 0 {
			t.Errorf("without the entry: %v, %d reads", err, hostsRead(f))
		}
		f = last(t)
		f.slots["codex-2"] = done(hostName("codex-2"), "https://github.com/o/r")
		if _, err := RunnerRemove(RunnerRemoveParams{Provider: "codex", Count: 1}).Plan(ctx); err != nil || hostsRead(f) != 0 {
			t.Errorf("runners remain: %v, %d reads", err, hostsRead(f))
		}
	})
}

// With a profile no command reads or changes the Actions runners: it says
// what the profile needs first.
func TestProfileNeverTakesTheActionsRoute(t *testing.T) {
	ctx := context.Background()
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true},
		slots: map[string]*fakeSlot{"claude-1": done(hostName("claude-1"), "https://github.com/o/r")}}
	n := newNFFake(t, f)
	// The other set's nibfin-host is here.
	n.installed(t, baseSettings, nfImage)
	t.Setenv(profile.Env, "e2e")
	old := JobImage
	JobImage = func(context.Context, string) (string, error) { t.Error("workflows read"); return "", nil }
	t.Cleanup(func() { JobImage = old })
	add := func() Operation { return RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1}) }
	remove := func() Operation { return RunnerRemove(RunnerRemoveParams{Provider: "claude"}) }
	login := func() Operation { return Login(LoginParams{Provider: "claude", Interact: &recInteract{}}) }
	check := func(name string, o Operation, code string, says ...string) {
		t.Helper()
		_, err := o.Plan(ctx)
		if Code(err) != code {
			t.Errorf("%s: %v, want %s", name, err, code)
			return
		}
		for _, s := range says {
			if !strings.Contains(err.Error(), s) {
				t.Errorf("%s: %q lacks %q", name, err, s)
			}
		}
	}

	Nibfin = nil
	check("add without lookup", add(), CodeInvalidArgument, "profile e2e")
	check("remove without lookup", remove(), CodeInvalidArgument, "profile e2e")
	check("login without lookup", login(), CodeInvalidArgument, "profile e2e")

	side := useProfileSide(t)
	side.caller.SetupAccount = false
	check("add", add(), CodeWorkerMissing, `"Nibfin Octo e2e"`, "gh nibfin setup")
	check("remove", remove(), CodeNoRunners, "profile e2e", "gh nibfin runner add claude")
	check("login", login(), CodeNoRunners, "profile e2e", "gh nibfin runner add claude")
	check("login of any provider", Login(LoginParams{}), CodeNoRunners, "gh nibfin runner add <claude|codex>")
	rt := RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1, Org: "acme"}).(*router)
	if o, err := rt.pick(ctx); err != nil {
		t.Errorf("--org: %v", err)
	} else if _, ok := o.(*hostAdd); !ok {
		t.Errorf("--org: %T", o)
	}

	f.stopped = true
	check("add on a stopped machine", add(), CodeMachineStopped, "podman machine start")
	check("remove on a stopped machine", remove(), CodeMachineStopped, "podman machine start")
	f.stopped = false

	// A host of the profile with slots of another provider, or no image.
	mine := n.set("42-e2e")
	n.put(filepath.Join(mine.dir, "settings.json"), `{"user":42,"providers":{"codex":{"slots":1}}}`)
	check("login without slots of the provider", login(), CodeNoRunners, "gh nibfin runner add claude")
	n.put(filepath.Join(mine.dir, "settings.json"), `{"user":42,"providers":{"claude":{"slots":1}}}`)
	_, _, err := Run(ctx, login(), &yes{})
	if Code(err) != CodeImageUnresolved || !strings.Contains(err.Error(), "gh nibfin runner add") {
		t.Errorf("settings without image: %v", err)
	}
	if slices.ContainsFunc(f.shells, func(c shellCall) bool { return c.script == "list" }) {
		t.Errorf("Actions runners read: %+v", f.shells)
	}
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
