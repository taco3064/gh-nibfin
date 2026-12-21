package op

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/runners"
)

func (n *nfFake) relayPaths() (pathUnit, service, bin, runner string) {
	u := filepath.Join(n.conf, "systemd", "user")
	return filepath.Join(u, "nibfin-relay-42.path"), filepath.Join(u, "nibfin-relay-42.service"),
		filepath.Join(n.data, "nibfin", "relay", "gh-nibfin-42"), filepath.Join(n.hostDir(), "commands", "runner.json")
}

func relayStation(t *testing.T) (*nfFake, *fakeSide) {
	t.Helper()
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	n := newNFFake(t, f)
	side := useSide(t)
	side.valid = map[int64]string{}
	return n, side
}

func TestStationAddInstallsTheRelay(t *testing.T) {
	t.Setenv("GH_TOKEN", "ghp_secret")
	t.Setenv("GITHUB_TOKEN", "ghp_secret2")
	t.Setenv("GH_CONFIG_DIR", "/home/u/.config/gh")
	t.Setenv("NIBFIN_PROFILE", "")
	n, _ := relayStation(t)
	RelayVersion = "v1.2.3"
	t.Cleanup(func() { RelayVersion = "" })
	p, r, err := Run(context.Background(), StationAdd(StationAddParams{Provider: "claude", Jobs: "2"}), &yes{})
	if err != nil {
		t.Fatalf("station add: %v\n%v", err, r)
	}
	confirmedAll(t, r)
	pathUnit, service, bin, runner := n.relayPaths()
	if got := n.read(t, pathUnit); !strings.Contains(got, "PathChanged="+n.hostDir()+"/commands\n") {
		t.Errorf("path unit\n%s", got)
	}
	svc := n.read(t, service)
	for _, want := range []string{"ExecStart=" + bin + " relay --user 42\n", "Environment=GH_PATH=" + filepath.Join(n.root, "bin", "gh") + "\n", "Environment=GH_CONFIG_DIR=/home/u/.config/gh\n", "Environment=PATH=" + os.Getenv("PATH") + "\n"} {
		if !strings.Contains(svc, want) {
			t.Errorf("service lacks %q:\n%s", want, svc)
		}
	}
	if strings.Contains(svc, "ghp_") || strings.Contains(svc, "NIBFIN_PROFILE") {
		t.Errorf("service\n%s", svc)
	}
	if st, err := os.Stat(bin); err != nil || st.Mode().Perm() != 0o700 || n.read(t, bin) != "gh-nibfin test binary" {
		t.Errorf("binary %v %v", st, err)
	}
	if n.read(t, runner) != `{"version":"v1.2.3","starts":true}`+"\n" {
		t.Errorf("runner.json %q", n.read(t, runner))
	}
	log := n.log(t, "systemctl.log")
	for _, want := range []string{"--user enable nibfin-relay-42.service nibfin-relay-42.path", "--user restart nibfin-relay-42.path", "--user start --no-block nibfin-relay-42.service"} {
		if !strings.Contains(log, want) {
			t.Errorf("systemctl lacks %q:\n%s", want, log)
		}
	}
	for _, bad := range []string{"stop nibfin-relay", "restart nibfin-relay-42.service"} {
		if strings.Contains(log, bad) {
			t.Errorf("systemctl has %q", bad)
		}
	}
	// The relay is installed before nibfin-host starts, so it declares it.
	ids := []string{}
	for _, s := range p.Steps {
		ids = append(ids, s.ID)
	}
	if got := strings.Join(ids[len(ids)-3:], " "); got != "unit relay service" {
		t.Errorf("plan ends %q", got)
	}

	// Aligned: nothing changes and nibfin-host is not restarted for the relay.
	before := len(n.log(t, "systemctl.log"))
	p, r, err = Run(context.Background(), StationAdd(StationAddParams{Provider: "claude"}), &yes{})
	if err != nil {
		t.Fatalf("again: %v %v", err, r)
	}
	for _, s := range p.Steps {
		if s.ID == idRelay && !s.NoChange {
			t.Errorf("aligned relay changes: %+v", s)
		}
		if s.ID == idService && !s.NoChange {
			t.Errorf("aligned station restarts: %+v", s)
		}
	}
	for _, bad := range []string{"start nibfin", "restart", "--user enable ", "daemon-reload"} {
		if again := n.log(t, "systemctl.log")[before:]; strings.Contains(again, bad) {
			t.Errorf("systemctl ran %q again:\n%s", bad, again)
		}
	}

	// A new gh-nibfin changes the copy and restarts nibfin-host so that it
	// reads runner.json.
	RelayVersion = "v1.3.0"
	p, r, err = Run(context.Background(), StationAdd(StationAddParams{Provider: "claude"}), &yes{})
	if err != nil {
		t.Fatalf("new version: %v %v", err, r)
	}
	relay, _ := findID(p.Steps, idRelay)
	svcStep, _ := findID(p.Steps, idService)
	if relay.NoChange || relay.Current != "outdated" || svcStep.NoChange || n.read(t, runner) != `{"version":"v1.3.0","starts":true}`+"\n" {
		t.Errorf("new version: %+v %+v", relay, svcStep)
	}
	exe := filepath.Join(n.root, "gh-nibfin")
	os.WriteFile(exe, []byte("another build"), 0o755)
	if p, err = StationAdd(StationAddParams{Provider: "claude"}).Plan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if relay, _ = findID(p.Steps, idRelay); relay.NoChange {
		t.Errorf("a changed binary: %+v", relay)
	}
}

func TestRelayPlanVariants(t *testing.T) {
	t.Setenv("NIBFIN_PROFILE", "")
	// A host that is not Linux gets no relay item and no write.
	f := &fakeHost{vm: true, volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	n := newNFFake(t, f)
	side := useSide(t)
	side.valid = map[int64]string{}
	p, err := StationAdd(StationAddParams{Provider: "claude"}).Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := findID(p.Steps, idRelay); ok {
		t.Error("a relay on a machine VM")
	}
	if _, err := os.Stat(filepath.Join(n.conf, "systemd", "user", "nibfin-relay-42.path")); err == nil {
		t.Error("wrote a unit")
	}

	// A path a unit file cannot hold means no relay, with the reason.
	n, _ = relayStation(t)
	t.Setenv("GH_PATH", "/opt/my gh/gh")
	p, err = StationAdd(StationAddParams{Provider: "claude"}).Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := findID(p.Steps, idRelay); ok || !strings.Contains(strings.Join(p.Notes, "\n"), "The MCP command relay is not installed") {
		t.Errorf("unsafe gh path: %v %v", p.Steps, p.Notes)
	}

	// No gh at all.
	t.Setenv("GH_PATH", "")
	oldLook := relayLookPath
	relayLookPath = func(string) (string, error) { return "", os.ErrNotExist }
	defer func() { relayLookPath = oldLook }()
	if p, err = StationAdd(StationAddParams{Provider: "claude"}).Plan(context.Background()); err != nil || !strings.Contains(strings.Join(p.Notes, "\n"), "cannot find gh") {
		t.Errorf("no gh: %v %v", p.Notes, err)
	}
	// The running executable cannot be found.
	t.Setenv("GH_PATH", "/usr/bin/gh")
	relayExecutable = func() (string, error) { return "", os.ErrNotExist }
	if p, err = StationAdd(StationAddParams{Provider: "claude"}).Plan(context.Background()); err != nil || !strings.Contains(strings.Join(p.Notes, "\n"), "cannot find this gh-nibfin") {
		t.Errorf("no executable: %v %v", p.Notes, err)
	}
	relayExecutable = func() (string, error) { return filepath.Join(n.root, "missing"), nil }
	if p, err = StationAdd(StationAddParams{Provider: "claude"}).Plan(context.Background()); err != nil || !strings.Contains(strings.Join(p.Notes, "\n"), "cannot read this gh-nibfin") {
		t.Errorf("unreadable executable: %v %v", p.Notes, err)
	}
}

func TestRelayEnvironment(t *testing.T) {
	for _, k := range []string{"PATH", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "GH_CONFIG_DIR"} {
		t.Setenv(k, "")
	}
	t.Setenv("GH_TOKEN", "x")
	t.Setenv("GH_ENTERPRISE_TOKEN", "x")
	t.Setenv("PATH", "/usr/bin:/opt/my tools/bin")
	t.Setenv("XDG_DATA_HOME", "/data")
	t.Setenv("NIBFIN_PROFILE", "stg")
	got := map[string]string{}
	for _, e := range relayEnv() {
		got[e.Name] = e.Value
	}
	if len(got) != 2 || got["XDG_DATA_HOME"] != "/data" || got["NIBFIN_PROFILE"] != "stg" {
		t.Errorf("env %v (an unsafe PATH is left out, no credential is copied)", got)
	}
	if string(relayRunnerJSON()) != `{"version":"development","starts":true}`+"\n" {
		t.Errorf("runner.json %s", relayRunnerJSON())
	}
	RelayVersion = "bad version"
	defer func() { RelayVersion = "" }()
	if string(relayRunnerJSON()) != `{"version":"development","starts":true}`+"\n" {
		t.Error("a version nibfin-host refuses")
	}
}

func TestRelayWithAProfile(t *testing.T) {
	t.Setenv("NIBFIN_PROFILE", "stg")
	n, _ := relayStation(t)
	p, err := StationAdd(StationAddParams{Provider: "claude"}).Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	s, ok := findID(p.Steps, idRelay)
	if !ok || !strings.Contains(s.Target, "nibfin-relay-42-stg.path") {
		t.Errorf("%+v", s)
	}
	_ = n
}

func TestUpgradeAlignsTheRelay(t *testing.T) {
	t.Setenv("NIBFIN_PROFILE", "")
	f := &fakeHost{volumes: map[string]bool{}, loggedIn: map[string]bool{}}
	n := newNFFake(t, f)
	settings := `{"worker":"` + nfWorker + `","installation":10,"user":42,"name":"box","image":"` + nfImage + `","jobs":2,"providers":{"claude":{"slots":3},"codex":{"slots":1}}}`
	n.installed(t, settings, nfImage)
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`)
	ctx := context.Background()
	u, found, err := FindNibfinHost(ctx, nfUser)
	if err != nil || !found {
		t.Fatalf("find: %v %v", found, err)
	}
	// First settle the settings and the budget, so only the relay is left.
	steps, err := u.Plan(ctx, nfImage)
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Apply(ctx, Changes(steps)); err != nil {
		t.Fatal(err)
	}
	pathUnit, _, _, runner := n.relayPaths()
	for _, p := range []string{pathUnit, runner} {
		os.Remove(p)
	}
	u, _, _ = FindNibfinHost(ctx, nfUser)
	steps, err = u.Plan(ctx, nfImage)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range Changes(steps) {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, " ") != "relay service" {
		t.Fatalf("an up-to-date station without the relay changes %v", ids)
	}
	if err := u.Apply(ctx, Changes(steps)); err != nil {
		t.Fatal(err)
	}
	var checks Checks
	if err := u.ReadBack(ctx, &checks, Result{}); err != nil {
		t.Fatalf("read back: %v %+v", err, checks.List(nil))
	}
	if n.read(t, runner) == "" || n.read(t, pathUnit) == "" || !strings.Contains(n.log(t, "podman.log"), "--follow") {
		t.Error("the relay is not installed, or nibfin-host did not wait until idle")
	}
	// Aligned: nothing changes.
	u, _, _ = FindNibfinHost(ctx, nfUser)
	if steps, err = u.Plan(ctx, nfImage); err != nil || len(Changes(steps)) != 0 {
		t.Errorf("aligned: %+v %v", Changes(steps), err)
	}
	// A relay that is not active is not aligned.
	os.Remove(filepath.Join(n.stub, "active", "nibfin-relay-42.path"))
	u, _, _ = FindNibfinHost(ctx, nfUser)
	if steps, err = u.Plan(ctx, nfImage); err != nil || len(Changes(steps)) == 0 {
		t.Errorf("inactive: %+v %v", steps, err)
	}
	// The read-back sees a relay that did not take.
	os.Remove(pathUnit)
	if err := u.ReadBack(ctx, &Checks{}, Result{}); Code(err) != CodeNotApplied {
		t.Errorf("read back: %v", err)
	}
}

func TestStationRemoveTakesTheRelayAway(t *testing.T) {
	t.Setenv("NIBFIN_PROFILE", "")
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{}}
	n := newNFFake(t, f)
	useSide(t)
	n.installed(t, `{"worker":"`+nfWorker+`","installation":10,"user":42,"name":"box","image":"`+nfImage+`","providers":{"claude":{"slots":3}}}`, nfImage)
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`)
	n.put(filepath.Join(n.stub, "status"), `{"jobs":[]}`)
	ctx := context.Background()
	// Install the relay with the upgrade's own steps.
	u, _, _ := FindNibfinHost(ctx, nfUser)
	steps, err := u.Plan(ctx, nfImage)
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Apply(ctx, Changes(steps)); err != nil {
		t.Fatal(err)
	}
	pathUnit, service, bin, runner := n.relayPaths()
	for _, p := range []string{pathUnit, service, bin, runner} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("not installed: %v", err)
		}
	}

	// Removing the only provider removes it, without stopping its service.
	n.put(filepath.Join(n.stub, "active", "nibfin-relay-42.service"), "")
	p, r, err := Run(ctx, StationRemove(StationRemoveParams{Provider: "claude"}), &yes{})
	if err != nil {
		t.Fatalf("remove last: %v %v", err, r)
	}
	if s, ok := findID(p.Steps, idRelay); !ok || s.NoChange || s.Action != "remove MCP command relay" {
		t.Errorf("plan %+v", p.Steps)
	}
	for _, p := range []string{pathUnit, service, bin, runner} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("left %s", p)
		}
	}
	log := n.log(t, "systemctl.log")
	if !strings.Contains(log, "disable --now nibfin-relay-42.path") || !strings.Contains(log, "disable nibfin-relay-42.service") || strings.Contains(log, "stop nibfin-relay") {
		t.Errorf("systemctl:\n%s", log)
	}
	if _, err := os.Stat(filepath.Join(n.stub, "active", "nibfin-relay-42.service")); err != nil {
		t.Error("the relay's service was stopped")
	}

	// A rerun removes a relay left behind at 0 providers.
	n.put(pathUnit, "[Path]\n")
	p, r, err = Run(ctx, StationRemove(StationRemoveParams{Provider: "claude"}), &yes{})
	if err != nil {
		t.Fatalf("rerun: %v %v", err, r)
	}
	if s, ok := findID(p.Steps, idRelay); !ok || s.NoChange {
		t.Errorf("rerun plan %+v", p.Steps)
	}
	if _, err := os.Stat(pathUnit); err == nil {
		t.Error("the rerun left the unit")
	}
	// A read-back that still finds the relay is not applied.
	h := &hostRemove{host: n, caller: Caller{ID: nfUser}, n: &nfHost{h: n, user: nfUser, inv: &runners.HostInventory{}}, prov: provider{name: "claude"}, next: &runners.HostSettings{}}
	n.put(pathUnit, "[Path]\n")
	if _, err := h.ReadBack(ctx, Plan{Steps: []Step{{ID: idRelay, Action: "remove MCP command relay", Target: "x"}}}); Code(err) != CodeNotApplied {
		t.Errorf("a relay left: %v", err)
	}
}

func TestParseRelay(t *testing.T) {
	s := parseRelay("path -\nservice !!\nversion e30=\nenabled enabled\nactive active\nsha abc\n")
	if s.hasPath || s.hasService || !s.hasRunner || s.runner != "{}" || s.enabled != "enabled" || s.active != "active" || s.sha != "abc" || !s.left() {
		t.Errorf("%+v", s)
	}
	if parseRelay("").left() || parseRelay("sha -\nenabled disabled\n").left() {
		t.Error("nothing is left")
	}
}

func TestPlanServes(t *testing.T) {
	old := Nibfin
	Nibfin = &fakeSide{url: nfWorker}
	t.Cleanup(func() { Nibfin = old })
	key := func(id string, inst int64, name string) Step {
		return Step{ID: id, Action: "register host", Target: name, Detail: keyDetail(inst, "/h/42", "host-key")}
	}
	p := Plan{Steps: []Step{key(idHostKey, 10, "box"), key("host-key:11", 11, "box"), {ID: "host-key:12", Action: "register host", Detail: "in installation 12 with the Nibfin Worker " + nfWorker + " by the registration code; the key is kept only"},
		{ID: idAuth, Action: "authorize"}, {ID: "settings", Action: "set jobs", Detail: keyDetail(13, "/h", "k")}}}
	for inst, want := range map[int64]bool{10: true, 11: true, 12: false, 13: false, 1: false, 110: false} {
		if got := PlanServes(p, inst); got != want {
			t.Errorf("installation %d: %v", inst, got)
		}
	}
	// A key that is already in place is served too.
	s := key(idHostKey, 10, "box")
	s.NoChange = true
	if !PlanServes(Plan{Steps: []Step{s}}, 10) {
		t.Error("a registered key")
	}
}

// A station whose relay was installed by a version that declared no start
// files gets the declaration from upgrade and from station add, and
// nibfin-host starts again so that it reads it.
func TestRelayDeclaresStartFilesOnAnEarlierStation(t *testing.T) {
	t.Setenv("NIBFIN_PROFILE", "")
	earlier := `{"version":"development"}` + "\n"
	declared := `{"version":"development","starts":true}` + "\n"
	ctx := context.Background()

	t.Run("station add", func(t *testing.T) {
		n, _ := relayStation(t)
		if _, r, err := Run(ctx, StationAdd(StationAddParams{Provider: "claude", Jobs: "2"}), &yes{}); err != nil {
			t.Fatalf("station add: %v %v", err, r)
		}
		_, _, _, runner := n.relayPaths()
		n.put(runner, earlier)
		p, r, err := Run(ctx, StationAdd(StationAddParams{Provider: "claude"}), &yes{})
		if err != nil {
			t.Fatalf("align: %v %v", err, r)
		}
		relay, _ := findID(p.Steps, idRelay)
		service, _ := findID(p.Steps, idService)
		if relay.NoChange || relay.Current != "outdated" || service.NoChange || n.read(t, runner) != declared {
			t.Errorf("align: %+v %+v %q", relay, service, n.read(t, runner))
		}
		p, r, err = Run(ctx, StationAdd(StationAddParams{Provider: "claude"}), &yes{})
		if err != nil {
			t.Fatalf("again: %v %v", err, r)
		}
		relay, _ = findID(p.Steps, idRelay)
		service, _ = findID(p.Steps, idService)
		if !relay.NoChange || !service.NoChange {
			t.Errorf("again: %+v %+v", relay, service)
		}
	})

	t.Run("upgrade", func(t *testing.T) {
		n := newNFFake(t, &fakeHost{volumes: map[string]bool{}, loggedIn: map[string]bool{}})
		n.installed(t, `{"worker":"`+nfWorker+`","installation":10,"user":42,"name":"box","image":"`+nfImage+`","jobs":2,"providers":{"claude":{"slots":3}}}`, nfImage)
		n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`)
		apply := func() []string {
			u, found, err := FindNibfinHost(ctx, nfUser)
			if err != nil || !found {
				t.Fatalf("find: %v %v", found, err)
			}
			steps, err := u.Plan(ctx, nfImage)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, s := range Changes(steps) {
				ids = append(ids, s.ID)
			}
			if len(ids) > 0 {
				if err := u.Apply(ctx, Changes(steps)); err != nil {
					t.Fatal(err)
				}
			}
			return ids
		}
		apply()
		_, _, _, runner := n.relayPaths()
		n.put(runner, earlier)
		if got := strings.Join(apply(), " "); got != "relay service" || n.read(t, runner) != declared {
			t.Errorf("upgrade changes %q, runner.json %q", got, n.read(t, runner))
		}
		if got := apply(); len(got) != 0 {
			t.Errorf("again: %v", got)
		}
	})
}
