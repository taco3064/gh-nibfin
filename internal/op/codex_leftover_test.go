package op

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/runners"
)

// Codex is not a provider any more (Proposal R6.25); these tests cover the
// cleanup station add and upgrade make of what an older station left (R5.107).

func codexSettings(providers string) string {
	return `{"worker":"` + nfWorker + `","installation":10,"user":42,"name":"box","image":"` + nfImage + `","slots":2,"providers":` + providers + `}`
}

const (
	newFormCodex = `{"scripted":{},"claude":{"model":"opus"},"codex":{}}`
	oldFormCodex = `{"scripted":{"slots":1},"claude":{"slots":2,"model":"opus"},"codex":{"slots":5}}`
	oldFormClean = `{"scripted":{"slots":1},"claude":{"slots":2,"model":"opus"}}`
)

func codexFixtureHost(t *testing.T, providers string, volume bool) (*nfFake, *fakeHost) {
	t.Helper()
	f := &fakeHost{volumes: map[string]bool{"claude": true, "codex": volume}, loggedIn: map[string]bool{"claude": true}}
	n := newNFFake(t, f)
	useSide(t)
	n.installed(t, codexSettings(providers), nfImage)
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`)
	return n, f
}

func hasNamed(s *runners.HostSettings, name string) bool {
	for _, p := range s.Providers {
		if p.Name == name {
			return true
		}
	}
	return false
}

func hasCodex(s *runners.HostSettings) bool { return hasNamed(s, "codex") }

func TestDropCodex(t *testing.T) {
	for _, in := range []string{newFormCodex, oldFormCodex, `{"codex":{"slots":0},"claude":{}}`} {
		s, err := runners.ParseSettings([]byte(codexSettings(in)))
		if err != nil {
			t.Fatalf("%s: reading settings that name codex failed: %v", in, err)
		}
		if !dropCodex(s) || hasCodex(s) || !hasNamed(s, "claude") {
			t.Errorf("%s: %s", in, s.Encode())
		}
		if dropCodex(s) {
			t.Errorf("%s: codex dropped twice", in)
		}
	}
	if dropCodex(nil) {
		t.Error("nil settings")
	}
}

func TestStationAddRemovesTheCodexLeftovers(t *testing.T) {
	ctx := context.Background()
	for name, providers := range map[string]string{"new form": newFormCodex, "old form": oldFormCodex} {
		n, f := codexFixtureHost(t, providers, true)
		p, r, err := Run(ctx, StationAdd(StationAddParams{Provider: "claude"}), &yes{})
		if err != nil {
			t.Fatalf("%s: %v %v", name, err, r)
		}
		sets, ok := findID(p.Steps, idCodexSettings)
		vol, ok2 := findID(p.Steps, idCodexVolume)
		if !ok || !ok2 || sets.NoChange || vol.NoChange || vol.Action != actDeleteVolume || vol.Target != "nibfin-home-codex" || sets.Action != "remove provider" {
			t.Errorf("%s: plan %+v", name, p.Steps)
		}
		confirmedAll(t, r)
		s := n.settings(t)
		if hasCodex(s) || strings.Contains(string(s.Encode()), "codex") || !hasNamed(s, "claude") || !hasNamed(s, "scripted") || s.Providers[1].Model() != "opus" {
			t.Errorf("%s: settings %s", name, s.Encode())
		}
		if f.volumes["codex"] || !hasEvent(f.events, "rm volume nibfin-home-codex") {
			t.Errorf("%s: the volume stayed: %v", name, f.events)
		}
		for _, c := range f.calls {
			if hasArg(c, "--force") {
				t.Errorf("%s: forced removal: %q", name, c)
			}
		}
	}
}

// The old form's codex slots are not summed into the station's count.
func TestStationAddCountLeavesOutCodexSlots(t *testing.T) {
	count := func(providers string) int {
		n, _ := codexFixtureHost(t, providers, false)
		n.installed(t, strings.Replace(codexSettings(providers), `"slots":2,`, "", 1), nfImage)
		if _, r, err := Run(context.Background(), StationAdd(StationAddParams{Provider: "claude"}), &yes{}); err != nil {
			t.Fatalf("%v %v", err, r)
		}
		return n.settings(t).Count()
	}
	if with, without := count(oldFormCodex), count(oldFormClean); with != without || with == 0 {
		t.Errorf("count with codex slots %d, without %d", with, without)
	}
}

func TestUpgradeRemovesTheCodexLeftovers(t *testing.T) {
	ctx := context.Background()
	for name, providers := range map[string]string{"new form": newFormCodex, "old form": oldFormCodex} {
		n, f := codexFixtureHost(t, providers, true)
		u, found, err := FindNibfinHost(ctx, nfUser)
		if err != nil || !found {
			t.Fatalf("%s: find %v %v", name, found, err)
		}
		steps, err := u.Plan(ctx, nfImage)
		if err != nil {
			t.Fatal(err)
		}
		sets, ok := findID(steps, idCodexSettings)
		vol, ok2 := findID(steps, idCodexVolume)
		if !ok || !ok2 || sets.NoChange || vol.NoChange {
			t.Fatalf("%s: plan %+v", name, steps)
		}
		if steps[len(steps)-1].ID != idCodexVolume {
			t.Errorf("%s: the volume is not last: %+v", name, steps)
		}
		if err := u.Apply(ctx, Changes(steps)); err != nil {
			t.Fatalf("%s: apply: %v", name, err)
		}
		checks := &Checks{}
		if err := u.ReadBack(ctx, checks, Result{}); err != nil {
			t.Fatalf("%s: read back: %v", name, err)
		}
		s := n.settings(t)
		if hasCodex(s) || !hasNamed(s, "claude") || !hasNamed(s, "scripted") {
			t.Errorf("%s: settings %s", name, s.Encode())
		}
		if f.volumes["codex"] {
			t.Errorf("%s: the volume stayed", name)
		}
	}
}

// A station that only had codex ends with no providers and no jobs.
func TestUpgradeOfACodexOnlyStation(t *testing.T) {
	ctx := context.Background()
	n, _ := codexFixtureHost(t, `{"codex":{"slots":3}}`, false)
	u, found, err := FindNibfinHost(ctx, nfUser)
	if err != nil || !found {
		t.Fatalf("find %v %v", found, err)
	}
	steps, err := u.Plan(ctx, nfImage)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := findID(steps, idCodexSettings); !ok {
		t.Fatalf("plan %+v", steps)
	}
	if _, ok := findID(steps, idCodexVolume); ok {
		t.Errorf("a volume that is absent is planned: %+v", steps)
	}
	if err := u.Apply(ctx, Changes(steps)); err != nil {
		t.Fatal(err)
	}
	if s := n.settings(t); hasCodex(s) || s.Count() != 0 {
		t.Errorf("settings %s", s.Encode())
	}
}

func TestNoCodexLeftoversNoExtraSteps(t *testing.T) {
	ctx := context.Background()
	_, _ = codexFixtureHost(t, oldFormClean, false)
	u, _, err := FindNibfinHost(ctx, nfUser)
	if err != nil {
		t.Fatal(err)
	}
	steps, err := u.Plan(ctx, nfImage)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range steps {
		if strings.Contains(s.ID, "codex") {
			t.Errorf("extra step %+v", s)
		}
	}
	p, err := StationAdd(StationAddParams{Provider: "claude"}).Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range p.Steps {
		if strings.Contains(s.ID, "codex") {
			t.Errorf("extra add step %+v", s)
		}
	}
}

func TestDeleteCodexVolumeExitStatus(t *testing.T) {
	ctx := context.Background()
	for exit, want := range map[int]string{0: "", 1: "", 2: CodePodmanFailed, 125: CodePodmanFailed} {
		n, f := codexFixtureHost(t, newFormCodex, true)
		f.rmExit = exit
		h, err := loadHost(ctx, f, nfUser)
		if err != nil {
			t.Fatal(err)
		}
		_ = n
		err = deleteCodexVolume(ctx, h, f, codexVolumeStep())
		if Code(err) != want {
			t.Errorf("exit %d: %v", exit, err)
		}
		if want != "" && !strings.Contains(err.Error(), "run the command again") {
			t.Errorf("exit %d: %v", exit, err)
		}
	}
}

// A volume that is back after the upgrade fails the read-back.
func TestUpgradeReadBackFailsWhileTheCodexVolumeStays(t *testing.T) {
	ctx := context.Background()
	_, f := codexFixtureHost(t, newFormCodex, true)
	u, found, err := FindNibfinHost(ctx, nfUser)
	if err != nil || !found {
		t.Fatalf("find %v %v", found, err)
	}
	steps, err := u.Plan(ctx, nfImage)
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Apply(ctx, Changes(steps)); err != nil {
		t.Fatal(err)
	}
	f.volumes["codex"] = true
	if err := u.ReadBack(ctx, &Checks{}, Result{}); err == nil {
		t.Fatal("read-back passed with the volume present")
	}
}
