package op

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// secondInstallation adds an installation of an organization where the user
// registered a repository.
func secondInstallation(side *fakeSide) {
	side.installations = append(side.installations, Installation{ID: 20, Login: "acme", Type: "Organization", Repos: []string{"acme/app"}},
		// One without a registered repository is not served.
		Installation{ID: 30, Login: "idle", Type: "Organization"})
}

func TestHostAddServesEveryInstallation(t *testing.T) {
	ctx := context.Background()
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	n := newNFFake(t, f)
	side := useSide(t)
	side.valid = map[int64]string{}
	secondInstallation(side)
	p, r, err := Run(ctx, StationAdd(StationAddParams{Provider: "claude", Jobs: "1"}), &yes{})
	if err != nil {
		t.Fatalf("station add: %v\n%+v", err, r)
	}
	confirmedAll(t, r)
	if got := r["installations"].([]int64); len(got) != 2 || got[0] != nfInst || got[1] != 20 {
		t.Errorf("installations %v", got)
	}
	s := n.settings(t)
	if s.Installation != nfInst || !strings.Contains(string(s.Encode()), `{"id":"own-20","kind":"own","worker":"`+nfWorker+`","installation":20,"user":42}`) {
		t.Errorf("settings %s", s.Encode())
	}
	for _, key := range []string{"host-key", "host-keys/own-20"} {
		if st, err := os.Stat(filepath.Join(n.hostDir(), key)); err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", key, st, err)
		}
	}
	noSecret(t, "plan", p)

	// Removing every Runner revokes the key of every installation.
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`)
	_, r, err = Run(ctx, StationRemove(StationRemoveParams{Provider: "claude"}), &yes{})
	if err != nil {
		t.Fatalf("remove: %v\n%+v", err, r)
	}
	confirmedAll(t, r)
	if len(side.revoked) != 2 || len(side.valid) != 0 {
		t.Errorf("revoked %v, still valid %v", side.revoked, side.valid)
	}
	for _, key := range []string{"host-key", "host-keys/own-20"} {
		if _, err := os.Stat(filepath.Join(n.hostDir(), key)); err == nil {
			t.Errorf("%s left", key)
		}
	}
	if !strings.Contains(string(n.settings(t).Encode()), `"id":"own-20"`) {
		t.Errorf("own connection dropped: %s", n.settings(t).Encode())
	}
}

func TestHostAddWithoutInstallations(t *testing.T) {
	ctx := context.Background()
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	n := newNFFake(t, f)
	side := useSide(t)
	side.installations = nil
	_, r, err := Run(ctx, StationAdd(StationAddParams{Provider: "claude", Jobs: "1"}), &yes{})
	if err != nil {
		t.Fatalf("station add: %v\n%+v", err, r)
	}
	confirmedAll(t, r)
	s := n.settings(t)
	if s.Worker != "" || s.Installation != 0 || s.Slots("claude") != 1 || len(side.names) != 0 {
		t.Errorf("settings %s", s.Encode())
	}
	if unit := n.read(t, n.unitFile()); unit == "" || strings.Contains(unit, "[Install]") {
		t.Errorf("unit\n%s", unit)
	}
	if strings.Contains(n.log(t, "systemctl.log"), "start nibfin-host") {
		t.Error("started without a connection")
	}
	if notes := strings.Join(r[ResultNotes].([]string), " "); !strings.Contains(notes, connectsOnInit) {
		t.Errorf("notes %v", notes)
	}

	// init in a repository connects it, and starts it at boot from then on.
	j := JoinStation(nfUser, nfInst, nil, &recInteract{})
	steps, err := j.Plan(ctx)
	if err != nil || j.State() != StationJoined {
		t.Fatalf("plan: %v %s %v", err, j.State(), j.Notes())
	}
	if _, ok := findID(steps, idUnit); !ok {
		t.Errorf("unit not updated: %+v", steps)
	}
	if err := j.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	var checks Checks
	if err := j.ReadBack(ctx, &checks); err != nil {
		t.Fatalf("read back: %v %+v", err, checks.List(nil))
	}
	if s := n.settings(t); s.Worker != nfWorker || s.Installation != nfInst {
		t.Errorf("settings %s", s.Encode())
	}
	if !strings.Contains(n.read(t, n.unitFile()), "[Install]") || !strings.Contains(n.log(t, "systemctl.log"), "--user start nibfin-host-42.service") {
		t.Errorf("not started: %s", n.log(t, "systemctl.log"))
	}
}

func TestJoinStation(t *testing.T) {
	ctx := context.Background()
	f := &fakeHost{volumes: map[string]bool{}, loggedIn: map[string]bool{}}
	n := newNFFake(t, f)
	side := useSide(t)
	join := func(inst int64) (*StationJoin, []Step) {
		t.Helper()
		j := JoinStation(nfUser, inst, nil, nil)
		steps, err := j.Plan(ctx)
		if err != nil {
			t.Fatalf("plan: %v", err)
		}
		return j, steps
	}
	if j, steps := join(20); j.State() != StationNone || len(steps) != 0 || len(j.Notes()) != 1 {
		t.Errorf("no station: %s %+v", j.State(), steps)
	}
	n.installed(t, `{"worker":"`+nfWorker+`","installation":10,"user":42,"name":"box","image":"`+nfImage+`","providers":{"claude":{"slots":1}}}`, nfImage)
	if j, steps := join(0); j.State() != StationJoined || len(steps) != 1 || steps[0].ID != StationItem {
		t.Errorf("unknown installation: %s %+v", j.State(), steps)
	}
	n.put(filepath.Join(n.stub, "status"), `{"jobs":[{"state":"running"}]}`)
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[{"state":"running"}]}`+`{"jobs":[]}`)
	j, _ := join(20)
	if j.State() != StationJoined {
		t.Fatalf("join: %s %v", j.State(), j.Notes())
	}
	if err := j.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if pl := n.log(t, "podman.log"); !strings.Contains(pl, "--follow") {
		t.Errorf("restarted without waiting for the running job: %s", pl)
	}
	if !strings.Contains(n.log(t, "systemctl.log"), "--user restart nibfin-host-42.service") {
		t.Error("no restart")
	}
	if n.read(t, filepath.Join(n.hostDir(), "host-keys", "own-20")) != "hk-new\n" {
		t.Error("no key")
	}

	// With the connection listed, a rerun changes nothing.
	n.put(filepath.Join(n.stub, "status"), `{"worker":{"state":"connected"},"connections":[{"id":"own-20","worker":{"state":"connected"}}]}`)
	if j, steps := join(20); j.State() != StationServed || len(Changes(steps)) != 0 {
		t.Errorf("rerun: %s %+v", j.State(), steps)
	}
	// A run that stopped before its restart is finished by the next one.
	n.put(filepath.Join(n.stub, "status"), `{"worker":{"state":"connected"}}`)
	if _, steps := join(20); len(Changes(steps)) != 1 || Changes(steps)[0].ID != idService {
		t.Errorf("interrupted: %+v", steps)
	}

	// An installation served for its admin is left alone.
	n.put(filepath.Join(n.hostDir(), "settings.json"), `{"worker":"`+nfWorker+`","installation":10,"user":42,"name":"box","image":"`+nfImage+`","providers":{},"connections":[{"id":"hosting-20","kind":"hosting","worker":"`+nfWorker+`","installation":20,"user":42}]}`)
	if j, steps := join(20); j.State() != StationServed || len(steps) != 0 {
		t.Errorf("hosting: %s %+v", j.State(), steps)
	}
	// So is a station from before the shared Worker.
	n.put(filepath.Join(n.hostDir(), "settings.json"), `{"worker":"https://nibfin-42.octo.workers.dev.example","user":42,"name":"box","providers":{}}`)
	if j, steps := join(20); j.State() != StationNone || len(steps) != 0 || !strings.Contains(strings.Join(j.Notes(), " "), "station add") {
		t.Errorf("stale: %s %+v", j.State(), steps)
	}
	f.vm, f.stopped = true, true
	if j, _ := join(20); j.State() != StationStopped {
		t.Errorf("stopped: %s", j.State())
	}
	_ = side
}

func TestHostAddMigratesAPreSharedStation(t *testing.T) {
	ctx := context.Background()
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	n := newNFFake(t, f)
	side := useSide(t)
	side.image = nfImage2
	old := `{"worker":"https://nibfin-77.acme.workers.dev","user":42,"name":"box","image":"` + nfImage + `","providers":{"claude":{"slots":1}},"connections":[{"id":"beta","worker":"https://nibfin-88.beta.workers.dev","user":88}]}`
	n.installed(t, old, nfImage)
	n.put(filepath.Join(n.hostDir(), "host-keys", "beta"), "old-beta\n")

	u, found, err := FindNibfinHost(ctx, nfUser)
	if err != nil || !found {
		t.Fatalf("found %v %v", found, err)
	}
	if stale, err := u.Stale(); !stale || err != nil {
		t.Errorf("stale %v %v", stale, err)
	}

	_, r, err := Run(ctx, StationAdd(StationAddParams{Provider: "claude", Jobs: "1"}), &yes{})
	if err != nil {
		t.Fatalf("station add: %v\n%+v", err, r)
	}
	confirmedAll(t, r)
	s := n.settings(t)
	raw := string(s.Encode())
	if s.Worker != nfWorker || s.Installation != nfInst || s.Image != nfImage2 || s.Count() != 1 || strings.Contains(raw, "beta") {
		t.Errorf("settings %s", raw)
	}
	if _, err := os.Stat(filepath.Join(n.hostDir(), "host-keys", "beta")); err == nil {
		t.Error("the dropped connection's key is left")
	}
	if n.read(t, filepath.Join(n.hostDir(), "host-key")) != "hk-new\n" || len(side.revoked) != 0 {
		t.Errorf("key not replaced; revoked %v", side.revoked)
	}
}

// A plan reads without asking anyone; Apply authorizes and then registers.
func TestHostAddAuthorizesInApply(t *testing.T) {
	ctx := context.Background()
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	n := newNFFake(t, f)
	side := useSide(t)
	side.valid, side.needAuth = map[int64]string{}, true
	o := StationAdd(StationAddParams{Provider: "claude", Jobs: "1", Interact: &recInteract{}})
	p, err := o.Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := findID(p.Steps, idAuth); !ok || s.NoChange || !side.needAuth || len(side.names) != 0 {
		t.Errorf("plan %+v", p.Steps)
	}
	r, err := Finish(ctx, o, p, true)
	if err != nil {
		t.Fatalf("apply: %v\n%+v", err, r)
	}
	confirmedAll(t, r)
	if s := n.settings(t); s.Installation != nfInst || len(side.registered) != 1 {
		t.Errorf("settings %s registered %v", s.Encode(), side.registered)
	}
}
