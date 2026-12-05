package op

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/host"
)

func (f *fakeHost) Autostart(context.Context) (host.Autostart, error) { return f.entry, f.entryErr }

func (f *fakeHost) EnsureAutostart(context.Context) (host.Autostart, error) {
	if f.registerErr != nil {
		return f.entry, f.registerErr
	}
	if f.entry.Kind != "" && !f.entry.Current {
		f.events = append(f.events, "register autostart")
		if !f.staleRead {
			f.entry.Present, f.entry.Current, f.entry.Outdated = true, true, ""
		}
	}
	return f.entry, nil
}

func (f *fakeHost) StartViaAutostart(context.Context) error {
	f.autoStarts++
	f.stopped = false
	f.events = append(f.events, "start via autostart")
	return nil
}

func (f *fakeHost) RemoveAutostart(context.Context) error {
	if f.entry.Present {
		f.events = append(f.events, "remove autostart")
	}
	f.entry.Present, f.entry.Current = false, false
	return nil
}

func (f *fakeHost) IdleTimeoutSet() (bool, error) { return f.idleSet, f.idleErr }

func (f *fakeHost) EnsureIdleTimeout() (bool, error) {
	if f.idleErr != nil || f.idleSet {
		return false, f.idleErr
	}
	f.idleSet = true
	f.events = append(f.events, "set wslconfig")
	return true, nil
}

func (f *fakeHost) CheckWSL(context.Context) error { return f.wslErr }

// winEntry is an absent Windows task.
func winEntry() host.Autostart {
	return host.Autostart{Kind: host.KindTask, Name: host.TaskName}
}

func current(a host.Autostart) host.Autostart {
	a.Present, a.Current = true, true
	return a
}

// hostAddFake is a nibfin-host fake whose gh user has run setup and is
// logged in to claude.
func hostAddFake(t *testing.T, f *fakeHost) *nfFake {
	t.Helper()
	f.volumes, f.loggedIn = map[string]bool{"claude": true}, map[string]bool{"claude": true}
	n := newNFFake(t, f)
	useSide(t, true).worker.valid = map[string]bool{}
	return n
}

func claudeAdd() Operation { return RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1}) }

func TestRunnerAddHostSteps(t *testing.T) {
	f := &fakeHost{vm: true, wsl: true, entry: winEntry()}
	hostAddFake(t, f)
	p, r, err := Run(context.Background(), claudeAdd(), &yes{})
	if err != nil {
		t.Fatalf("Run: %v %v", err, r)
	}
	got := steps(p)
	want := []string{`set wslconfig %UserProfile%\.wslconfig`, `register autostart task "Nibfin podman machine"`}
	if !reflect.DeepEqual(got[:2], want) {
		t.Fatalf("plan = %q", got)
	}
	if d := p.Changes()[0].Detail; !strings.Contains(d, "[wsl2] vmIdleTimeout=-1") || !strings.Contains(d, "takes effect after the next wsl --shutdown; runner add does not shut down the VM") {
		t.Errorf("wslconfig detail = %q", d)
	}
	if d := p.Changes()[1].Detail; !strings.Contains(d, "at logon and on resume from sleep") {
		t.Errorf("autostart detail = %q", d)
	}
	if f.events[0] != "set wslconfig" || f.events[1] != "register autostart" || f.autoStarts != 0 {
		t.Errorf("events = %v, autoStarts %d", f.events, f.autoStarts)
	}
	if c := items(t, r)["wslconfig"]; !c.Confirmed || c.State != "set, effective after wsl --shutdown" {
		t.Errorf("wslconfig = %+v", c)
	}
	if c := items(t, r)["autostart"]; !c.Confirmed || c.State != "current" {
		t.Errorf("autostart = %+v", c)
	}

	// A rerun plans no host step.
	p, err = claudeAdd().Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Changes() {
		if s.Action == actSetWSLConfig || s.Action == actRegisterAutostart {
			t.Errorf("rerun plans %v", s)
		}
	}
}

func TestRunnerAddStoppedMachineStartsThroughEntry(t *testing.T) {
	f := &fakeHost{stopped: true, vm: true, wsl: true, entry: winEntry()}
	hostAddFake(t, f)
	o := claudeAdd()
	p, err := o.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := steps(p)
	want := []string{`set wslconfig %UserProfile%\.wslconfig`, `register autostart task "Nibfin podman machine"`, "start fake"}
	if !reflect.DeepEqual(got[:3], want) || p.Changes()[2].Detail != `through task "Nibfin podman machine"` {
		t.Fatalf("plan = %q, %+v", got, p.Changes()[2])
	}
	if strings.Contains(p.Changes()[0].Detail, "wsl --shutdown") {
		t.Errorf("a stopped VM picks the key up at its start: %q", p.Changes()[0].Detail)
	}
	if err := o.Apply(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if want := []string{"set wslconfig", "register autostart", "start via autostart", "linger"}; !reflect.DeepEqual(f.events[:4], want) || f.starts != 0 {
		t.Errorf("events = %v, starts %d", f.events, f.starts)
	}
	r, _ := o.ReadBack(context.Background(), p)
	if c := items(t, r)["wslconfig"]; !c.Confirmed || c.State != "set" {
		t.Errorf("wslconfig = %+v", c)
	}

	// A plan made while the entry is current still starts through it.
	f.stopped, f.events = true, nil
	o = claudeAdd()
	if p, err = o.Plan(context.Background()); err != nil || steps(p)[0] != "start fake" {
		t.Fatalf("plan = %q, %v", steps(p), err)
	}
	if err := o.Apply(context.Background(), p); err != nil || f.autoStarts != 2 {
		t.Errorf("Apply: %v, autoStarts %d", err, f.autoStarts)
	}
}

func TestRunnerAddHostRefusals(t *testing.T) {
	f := &fakeHost{vm: true, wsl: true, entry: winEntry()}
	hostAddFake(t, f)
	f.wslErr = &hostErr{host.ErrUnsupported}
	if _, err := claudeAdd().Plan(context.Background()); Code(err) != CodeUnsupportedHost {
		t.Errorf("old WSL: %v", err)
	}

	for name, f := range map[string]*fakeHost{
		"refused registration":            {vm: true, entry: winEntry(), registerErr: &hostErr{host.ErrAutostart}},
		"registered but reads back stale": {vm: true, entry: winEntry(), staleRead: true},
	} {
		t.Run(name, func(t *testing.T) {
			hostAddFake(t, f)
			if _, _, err := Run(context.Background(), claudeAdd(), &yes{}); Code(err) != CodeAutostartFailed {
				t.Errorf("err = %v", err)
			}
			if hasEvent(f.events, "linger") {
				t.Errorf("a later step ran after the refusal: %v", f.events)
			}
		})
	}
}

// The autostart entry goes with the last nibfin-host slot even when an
// Actions runner slot directory is still on the host.
func TestRunnerRemoveTakesTheEntryDespiteAnActionsRunner(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{}, entry: current(winEntry()),
		slots: map[string]*fakeSlot{"claude-1": done(hostName("claude-1"), "https://github.com/o/r")}}
	n := newNFFake(t, f)
	useSide(t, false)
	n.installed(t, `{"worker":"`+nfWorker+`","user":42,"name":"box","image":"`+nfImage+`","providers":{"claude":{"slots":1}}}`, nfImage)
	p, err := RunnerRemove(RunnerRemoveParams{Provider: "claude"}).Plan(context.Background())
	if err != nil || !hasStep(p.Steps, actRemoveAutostart) {
		t.Errorf("plan = %q, %v", steps(p), err)
	}
}

func TestReadHostAutostart(t *testing.T) {
	f := &fakeHost{stopped: true, vm: true, entry: current(winEntry())}
	useRunnerHost(t, f)
	rep := ReadHost(context.Background())
	if rep.Autostart != (AutostartReport{Kind: "task", Name: host.TaskName, Present: true, Current: true}) || f.starts != 0 || f.autoStarts != 0 {
		t.Errorf("autostart = %+v", rep.Autostart)
	}
	f.entryErr = &hostErr{host.ErrAutostart}
	if rep = ReadHost(context.Background()); Code(rep.Autostart.Error) != CodeAutostartFailed {
		t.Errorf("error = %+v", rep.Autostart)
	}
	f2 := &fakeHost{}
	useRunnerHost(t, f2)
	if rep = ReadHost(context.Background()); rep.Autostart != (AutostartReport{}) {
		t.Errorf("linux = %+v", rep.Autostart)
	}
}

// hasStep reports whether any step of the plan has the given action.
func hasStep(steps []Step, action string) bool {
	for _, s := range steps {
		if s.Action == action {
			return true
		}
	}
	return false
}
