package op

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/host"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

func slots(n int) *int { return &n }

// stored is the verification count of the fake host's settings.json.
func (n *nfFake) stored(t *testing.T) (int, bool) {
	t.Helper()
	v, set, ok := n.settings(t).VerificationSlots()
	if !ok {
		t.Fatalf("invalid verification jobs: %s", n.settings(t).Encode())
	}
	return v, set
}

func TestVerificationSlotsRange(t *testing.T) {
	for v, ok := range map[int]bool{-1: false, 0: true, runners.MaxSlots: true, runners.MaxSlots + 1: false} {
		a := &runnerAdd{p: StationAddParams{Provider: "claude", Jobs: 1, VerificationJobs: slots(v)}}
		if err := a.validate(); (err == nil) != ok || err != nil && Code(err) != CodeInvalidArgument {
			t.Errorf("%d: %v", v, err)
		}
	}
}

func TestHostAddVerificationSlots(t *testing.T) {
	ctx := context.Background()
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	n := newNFFake(t, f)
	side := useSide(t)
	side.valid = map[int64]string{}
	add := func(v *int) (Step, bool, Step, Result) {
		t.Helper()
		var events []string
		ectx := WithProgress(ctx, func(e Event) { events = append(events, e.ID+" "+e.Phase) })
		p, r, err := Run(ectx, StationAdd(StationAddParams{Provider: "claude", Jobs: 1, VerificationJobs: v}), &yes{})
		if err != nil {
			t.Fatalf("station add: %v\n%+v", err, r)
		}
		confirmedAll(t, r)
		item, has := findID(p.Steps, idVerify)
		set, _ := findID(p.Steps, idSettings)
		if done := hasEvent(events, idVerify+" "+PhaseDone); done != (has && !item.NoChange) {
			t.Errorf("progress of the verification item %v: %v", done, events)
		}
		return item, has, set, r
	}

	// A new host without the option gets no field; nibfin-host then runs 1.
	_, has, set, r := add(nil)
	if _, stored := n.stored(t); has || stored || r["verificationSlots"] != 1 || !strings.Contains(set.Detail, "verification jobs") {
		t.Errorf("new host: item %v, stored %v, result %v, detail %q", has, stored, r["verificationSlots"], set.Detail)
	}
	item, _, set, r := add(slots(2))
	if v, _ := n.stored(t); v != 2 || r["verificationSlots"] != 2 || item.Action != "set verification jobs" || item.Target != "settings.json" ||
		item.Current != "1 (default)" || item.Next != "2" || item.NoChange || strings.Contains(set.Detail, "verification") {
		t.Errorf("set: stored %d, result %v, item %+v, detail %q", v, r["verificationSlots"], item, set.Detail)
	}
	// Without the option the count is kept.
	_, has, _, r = add(nil)
	if v, _ := n.stored(t); has || v != 2 || r["verificationSlots"] != 2 {
		t.Errorf("kept: item %v, stored %d, result %v", has, v, r["verificationSlots"])
	}
	if item, _, _, _ = add(slots(2)); !item.NoChange || item.Current != "2" {
		t.Errorf("equal: %+v", item)
	}
	item, _, _, r = add(slots(0))
	if v, stored := n.stored(t); !stored || v != 0 || r["verificationSlots"] != 0 || item.Current != "2" {
		t.Errorf("zero: stored %v %d, result %v, item %+v", stored, v, r["verificationSlots"], item)
	}

	// A stored value nibfin-host refuses is shown as invalid and replaced.
	file := filepath.Join(n.hostDir(), "settings.json")
	n.put(file, strings.Replace(n.read(t, file), `"verificationSlots": 0`, `"verificationSlots": "many"`, 1))
	p, err := StationAdd(StationAddParams{Provider: "claude", Jobs: 1, VerificationJobs: slots(3)}).Plan(ctx)
	if item, _ := findID(p.Steps, idVerify); err != nil || item.Current != "invalid" || item.NoChange {
		t.Errorf("invalid: %+v %v", item, err)
	}
	// Kept as it is without the option, and then not reported.
	_, r, err = Run(ctx, StationAdd(StationAddParams{Provider: "claude", Jobs: 1}), &yes{})
	if _, reported := r["verificationSlots"]; err != nil || reported || !strings.Contains(n.read(t, file), `"many"`) {
		t.Errorf("invalid kept: %v %v", r["verificationSlots"], err)
	}
}

// The read back fails when settings.json does not hold the count asked for.
func TestHostAddVerificationReadBack(t *testing.T) {
	ctx := context.Background()
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	n := newNFFake(t, f)
	side := useSide(t)
	side.valid = map[int64]string{}
	o := StationAdd(StationAddParams{Provider: "claude", Jobs: 1, VerificationJobs: slots(2)})
	p, err := o.Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Apply(ctx, p); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(n.hostDir(), "settings.json")
	n.put(file, strings.Replace(n.read(t, file), `"verificationSlots": 2`, `"verificationSlots": 1`, 1))
	r, err := o.ReadBack(ctx, p)
	if Code(err) != CodeStationMissing || !strings.Contains(err.Error(), "verification jobs") {
		t.Fatalf("read back: %v", err)
	}
	for _, c := range r[ResultItems].([]Check) {
		if c.ID == idVerify && (c.Confirmed || c.State != "1") {
			t.Errorf("item %+v", c)
		}
	}
}

// upgrade and a station remove that leaves slots keep the stored count.
func TestVerificationSlotsKept(t *testing.T) {
	ctx := context.Background()
	f := &fakeHost{volumes: map[string]bool{}, loggedIn: map[string]bool{}}
	n := newNFFake(t, f)
	useSide(t)
	n.installed(t, `{"worker":"`+nfWorker+`","installation":10,"user":42,"name":"box","image":"`+nfImage+`","providers":{"claude":{"slots":2}},"verificationSlots":3}`, nfImage)
	n.put(filepath.Join(n.stub, "status"), `{"worker":{"state":"connected"},"slots":{"claude":{"total":2,"busy":0}},"jobs":[]}`)
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`)
	u, found, err := FindNibfinHost(ctx, nfUser)
	if err != nil || !found {
		t.Fatalf("found %v %v", found, err)
	}
	steps, err := u.Plan(ctx, nfImage)
	if err != nil || len(Changes(steps)) != 0 || !strings.Contains(steps[0].Detail, "verification jobs") {
		t.Errorf("current: %+v %v", steps, err)
	}
	if steps, err = u.Plan(ctx, nfImage2); err != nil {
		t.Fatal(err)
	}
	if err := u.Apply(ctx, Changes(steps)); err != nil {
		t.Fatal(err)
	}
	if v, _ := n.stored(t); v != 3 || n.settings(t).Image != nfImage2 {
		t.Errorf("after upgrade %s", n.settings(t).Encode())
	}
	p, r, err := Run(ctx, StationRemove(StationRemoveParams{Provider: "claude", Jobs: 1}), &yes{})
	if err != nil {
		t.Fatalf("remove: %v\n%v", err, r)
	}
	if set, _ := findID(p.Steps, idSettings); !strings.Contains(set.Detail, "verification jobs are kept") {
		t.Errorf("detail %q", set.Detail)
	}
	if v, _ := n.stored(t); v != 3 || n.settings(t).Slots("claude") != 1 {
		t.Errorf("after remove %s", n.settings(t).Encode())
	}
}

func TestVerificationInStatus(t *testing.T) {
	base := NibfinHostReport{}
	for raw, want := range map[string]*HostSlotCount{
		`{}`:                                    nil,
		`{"verification":{"total":2,"busy":1}}`: {Total: 2, Busy: 1},
		`{"verification":{"total":-2,"busy":-1}}`: {},
	} {
		st, err := runners.DecodeStatus([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		got := base.withStatus(st)
		if (got.Verification == nil) != (want == nil) || want != nil && *got.Verification != *want {
			t.Errorf("%s: %+v", raw, got.Verification)
		}
		if len(got.Slots) != 0 {
			t.Errorf("%s: concurrent jobs %+v", raw, got.Slots)
		}
	}
}

// On a stopped machine the later item names the count, which is written once
// the machine has started.
func TestHostAddVerificationOnAStoppedMachine(t *testing.T) {
	f := &fakeHost{vm: true, wsl: true, idleSet: true, stopped: true, volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true},
		entry: host.Autostart{Kind: host.KindTask, Name: "Nibfin", Present: true, Current: true}}
	n := newNFFake(t, f)
	useSide(t)
	p, r, err := Run(context.Background(), StationAdd(StationAddParams{Provider: "claude", Jobs: 1, VerificationJobs: slots(2)}), &yes{})
	if err != nil {
		t.Fatalf("station add: %v\n%v", err, r)
	}
	if s, _ := findID(p.Steps, idNibfin); !strings.Contains(s.Target, "verification jobs 2") {
		t.Errorf("plan %+v", p.Steps)
	}
	if v, _ := n.stored(t); v != 2 {
		t.Errorf("stored %d", v)
	}
	confirmedAll(t, r)
}
