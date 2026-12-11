package op

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/host"
)

func TestHostBase(t *testing.T) {
	f := &fakeHost{vm: true, wsl: true, probe: defaultProbe + "memavailkb 9000000\n"}
	useHost(t, f)
	rep, running := hostBase(context.Background(), f, nil)
	if !running || rep.Host.Describe != "fake" || !rep.Host.Running || rep.Host.Error != nil {
		t.Errorf("host = %+v, %v", rep.Host, running)
	}
	if rep.Memory != (MemoryReport{TotalKB: 16000000, AvailableKB: 9000000}) {
		t.Errorf("memory = %+v", rep.Memory)
	}
	if len(f.events) != 0 {
		t.Errorf("the read changed the host: %v", f.events)
	}

	// A failed probe is the memory's error only.
	f.shellExit = map[string]int{"probe": 1}
	if rep, running = hostBase(context.Background(), f, nil); !running || rep.Memory.Error == nil || rep.Host.Error != nil {
		t.Errorf("probe failure: %+v", rep)
	}
}

func TestHostBaseStoppedMachine(t *testing.T) {
	f := &fakeHost{stopped: true, vm: true}
	useHost(t, f)
	rep, running := hostBase(context.Background(), f, nil)
	if running || rep.Host.Running || rep.Host.Error != nil || f.starts != 0 {
		t.Errorf("host = %+v, starts %d", rep.Host, f.starts)
	}
	if len(f.calls) != 0 || len(f.shells) != 0 {
		t.Errorf("the read touched a stopped machine: %v %v", f.calls, f.shells)
	}
	errs := []*Error{rep.Memory.Error}
	for _, p := range rep.Providers {
		errs = append(errs, p.Error)
	}
	if len(errs) != 3 {
		t.Fatalf("providers = %+v", rep.Providers)
	}
	for _, e := range errs {
		if Code(e) != CodeMachineStopped {
			t.Errorf("err = %v", e)
		}
	}
}

func TestHostBaseDetectErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code string
	}{
		{host.ErrPodmanMissing, CodePodmanMissing},
		{host.ErrMachineMissing, CodeMachineMissing},
		{host.ErrUnsupported, CodeUnsupportedHost},
		{host.ErrPodman, CodePodmanFailed},
	} {
		rep, running := hostBase(context.Background(), nil, hostError(tc.err))
		if running || Code(rep.Host.Error) != tc.code || Code(rep.Memory.Error) != tc.code || Code(rep.Autostart.Error) != tc.code || len(rep.Providers) != 2 || Code(rep.Providers[1].Error) != tc.code {
			t.Errorf("%v: report = %+v", tc.err, rep)
		}
	}
}

// The login check runs the image it is given without a pull, and only for a
// provider with a login volume.
func TestReadProvider(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	useHost(t, f)
	image := func() (string, error) { return testImage, nil }
	var got []ProviderReport
	for _, p := range providerTable {
		got = append(got, readProvider(context.Background(), f, p, image))
	}
	if want := []ProviderReport{{Provider: "claude", LoggedIn: true}, {Provider: "codex"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("providers = %+v", got)
	}
	var runs [][]string
	for _, c := range f.calls {
		switch {
		case c[0] == "run":
			runs = append(runs, c)
		case c[0] == "volume" && c[1] == "exists":
		default:
			t.Errorf("unexpected podman call %q", c)
		}
	}
	claude, _ := lookupProvider("claude")
	if len(runs) != 1 || !reflect.DeepEqual(runs[0], statusCheckArgs(claude, testImage)) {
		t.Fatalf("runs = %q", runs)
	}
	if !hasArg(runs[0], "--pull=never") || flag(runs[0], "--name") != "nibfin-status-claude" || hasArg(runs[0], "--pull=newer") {
		t.Errorf("status check argv = %q", runs[0])
	}

	// Without the image the check does not run.
	f.calls = nil
	rep := readProvider(context.Background(), f, claude, func() (string, error) {
		return "", Errorf(CodeImageUnresolved, "no image")
	})
	if Code(rep.Error) != CodeImageUnresolved || rep.LoggedIn || imageArgs(t, f.calls, "") != 0 {
		t.Errorf("no image: %+v, %q", rep, f.calls)
	}

	// An absent image makes podman exit 125.
	f.checkExit = 125
	if rep = readProvider(context.Background(), f, claude, image); Code(rep.Error) != CodePodmanFailed || rep.LoggedIn {
		t.Errorf("absent image: %+v", rep)
	}
}

func TestProbeMemAvailable(t *testing.T) {
	f := &fakeHost{probe: defaultProbe + "memavailkb 1234\n"}
	useHost(t, f)
	pr, err := probeHost(context.Background(), f, CodeStationInstallFailed)
	if err != nil || pr.memKB != 16000000 || pr.memAvailKB != 1234 {
		t.Errorf("probe = %+v, %v", pr, err)
	}
	if !strings.Contains(probeScript, "/^MemAvailable:/") {
		t.Error("probeScript does not read MemAvailable")
	}
}
