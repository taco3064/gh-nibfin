package op

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/host"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

func TestDefaultBudgetAndCount(t *testing.T) {
	for _, c := range []struct {
		total  int64
		choice budgetChoice
		want   int
	}{
		{8, budgetChoice{}, 1},
		{16, budgetChoice{}, 5},
		{32, budgetChoice{}, 11},
		{256, budgetChoice{}, 64},
		{256, budgetChoice{dedicated: true}, 64},
		{16, budgetChoice{dedicated: true}, 7},
		{4, budgetChoice{}, 1},
	} {
		if got := defaultCount(c.choice.budgetBytes(c.total*gib), 1); got != c.want {
			t.Errorf("%d GiB %s: %d jobs, want %d", c.total, c.choice, got, c.want)
		}
	}
	if b := (budgetChoice{}).budgetBytes(4 * gib); b != jobMemory {
		t.Errorf("a small host's budget = %d", b)
	}
}

func TestParseMemory(t *testing.T) {
	for in, want := range map[string]int64{"auto": 0, "12G": 12 * gib, "12g": 12 * gib, "4096M": 4 * gib, "1T": 1024 * gib, strconv.FormatInt(2*gib, 10): 2 * gib} {
		if c, err := parseMemory(in); err != nil || c.bytes != want || c.dedicated {
			t.Errorf("%s: %+v %v", in, c, err)
		}
	}
	for _, in := range []string{"", "1G", "12GB", "-4G", "4.5G", "99999999999T", "x"} {
		if _, err := parseMemory(in); Code(err) != CodeInvalidArgument {
			t.Errorf("%q: %v", in, err)
		}
	}
	if err := CheckStationAdd(StationAddParams{Memory: "8G", Dedicated: true}); Code(err) != CodeInvalidArgument {
		t.Errorf("--memory with --dedicated: %v", err)
	}
}

func TestSliceText(t *testing.T) {
	want := "# gh-nibfin: memory=auto\n[Unit]\nDescription=Nibfin stations' resource budget\n[Slice]\nMemoryMax=" +
		strconv.FormatInt(12*gib, 10) + "\nMemorySwapMax=0\nCPUWeight=20\n"
	if got := sliceText(budgetChoice{}, 16*gib); got != want || strings.Contains(got, "MemoryHigh") {
		t.Errorf("slice:\n%s", got)
	}
	got := sliceText(budgetChoice{dedicated: true}, 16*gib)
	if strings.Contains(got, "MemoryMax") || !strings.Contains(got, "MemorySwapMax=0\nCPUWeight=20\n") || !storedChoice(got).dedicated {
		t.Errorf("dedicated:\n%s", got)
	}
	if c := storedChoice(sliceText(budgetChoice{bytes: 8 * gib}, 16*gib)); c.bytes != 8*gib {
		t.Errorf("stored size %+v", c)
	}
	if c := storedChoice("[Slice]\n"); c != (budgetChoice{}) {
		t.Errorf("no comment: %+v", c)
	}
}

// bigProbe is a Linux host with 32 GiB and every controller delegated.
var bigProbe = strings.Replace(defaultProbe, "memkb 16000000", "memkb "+strconv.Itoa(32<<20), 1)

func budgetFixture(t *testing.T, probe string) (*nfFake, *fakeHost, *fakeSide) {
	t.Helper()
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}, probe: probe,
		entry: host.Autostart{Kind: host.KindTask, Name: "Nibfin", Present: true, Current: true}}
	n := newNFFake(t, f)
	return n, f, useSide(t)
}

func add(t *testing.T, p StationAddParams) (Plan, Result) {
	t.Helper()
	if p.Provider == "" {
		p.Provider = "claude"
	}
	plan, r, err := Run(context.Background(), StationAdd(p), &yes{})
	if err != nil {
		t.Fatalf("station add %+v: %v\n%+v", p, err, r)
	}
	confirmedAll(t, r)
	return plan, r
}

func (n *nfFake) sliceFile() string { return filepath.Join(n.conf, "systemd", "user", sliceName) }

func (n *nfFake) wantStation(t *testing.T, count int, auto bool, limit int64) {
	t.Helper()
	s := n.settings(t)
	if s.Count() != count || s.JobsAuto != auto {
		t.Errorf("station %s, want %s", countState(s.Count(), s.JobsAuto), countState(count, auto))
	}
	text := n.read(t, n.sliceFile())
	max := "MemoryMax=" + strconv.FormatInt(limit, 10) + "\n"
	if limit == 0 && strings.Contains(text, "MemoryMax") || limit != 0 && !strings.Contains(text, max) {
		t.Errorf("slice, want limit %d:\n%s", limit, text)
	}
}

// The options are kept across runs and an automatic count follows the budget.
func TestHostAddBudgetOptions(t *testing.T) {
	n, _, _ := budgetFixture(t, bigProbe)
	add(t, StationAddParams{})
	n.wantStation(t, 11, true, 24*gib)
	s := n.settings(t)
	if s.Text(fieldCgroupSlice) != sliceName || s.Text(fieldCgroupPath) != "/user.slice/user-1000.slice/user@1000.service/nibfin.slice" {
		t.Errorf("settings %s", s.Encode())
	}
	if limits, set := s.Flag(fieldContainerLimits); !limits || !set {
		t.Errorf("containerLimits %s", s.Encode())
	}

	add(t, StationAddParams{Memory: "8G"})
	n.wantStation(t, 3, true, 8*gib)
	if log := n.log(t, "systemctl.log"); !strings.Contains(log, "set-property --runtime nibfin.slice MemoryMax="+strconv.FormatInt(8*gib, 10)) {
		t.Errorf("not applied at once:\n%s", log)
	}
	p, _ := add(t, StationAddParams{})
	n.wantStation(t, 3, true, 8*gib)
	if len(Changes(p.Steps)) != 0 {
		t.Errorf("a run without options changes %+v", Changes(p.Steps))
	}

	add(t, StationAddParams{Jobs: "2"})
	add(t, StationAddParams{Dedicated: true})
	n.wantStation(t, 2, false, 0)
	add(t, StationAddParams{Jobs: "auto"})
	n.wantStation(t, 15, true, 0)
	add(t, StationAddParams{Memory: "auto"})
	n.wantStation(t, 11, true, 24*gib)

	// Adding the provider again keeps the count.
	add(t, StationAddParams{Provider: "claude"})
	s = n.settings(t)
	if got := strings.Join(s.ProviderNames(), ","); got != "claude" || s.Count() != 11 || strings.Contains(string(s.Encode()), `"slots": 0`) || strings.Count(string(s.Encode()), `"slots"`) != 1 {
		t.Errorf("providers %s", s.Encode())
	}
	if _, err := StationAdd(StationAddParams{Provider: "claude", Memory: "64G"}).Plan(context.Background()); Code(err) != CodeInvalidArgument {
		t.Errorf("above the memory: %v", err)
	}
}

func TestHostAddWithoutDelegation(t *testing.T) {
	for controllers, limits := range map[string]bool{"cpu pids": true, "pids": false} {
		n, _, _ := budgetFixture(t, strings.Replace(bigProbe, "cgroup cpuset cpu io memory pids", "cgroup "+controllers, 1))
		p, _ := add(t, StationAddParams{Memory: "8G"})
		note := strings.Join(p.Notes, "\n")
		if !strings.Contains(note, "only protection") || !strings.Contains(note, "are not kept") || !strings.Contains(note, "Delegate=") {
			t.Errorf("%s: notes %q", controllers, p.Notes)
		}
		s := n.settings(t)
		if got, _ := s.Flag(fieldContainerLimits); got != limits || s.Has(fieldCgroupSlice) || s.Has(fieldCgroupPath) || s.Count() != 11 || !s.JobsAuto {
			t.Errorf("%s: settings %s", controllers, s.Encode())
		}
		if _, err := os.Stat(n.sliceFile()); err == nil {
			t.Errorf("%s: a slice was written", controllers)
		}
		add(t, StationAddParams{})
		u, _, err := FindNibfinHost(context.Background(), nfUser)
		if err != nil {
			t.Fatal(err)
		}
		steps, err := u.Plan(context.Background(), nfImage)
		if _, ok := findID(steps, idBudget); err != nil || ok || u.next.Count() != 11 {
			t.Errorf("%s: upgrade %d %+v %v", controllers, u.next.Count(), steps, err)
		}
	}
}

func TestHostAddMachineHint(t *testing.T) {
	for wsl, how := range map[bool]string{true: `[wsl2] memory=24GB in %UserProfile%\.wslconfig`, false: "podman machine set --memory 24576"} {
		n, f, _ := budgetFixture(t, bigProbe)
		f.vm, f.wsl, f.idleSet, f.computer = true, wsl, true, 32*gib
		p, _ := add(t, StationAddParams{})
		if note := strings.Join(p.Notes, "\n"); !strings.Contains(note, how) || !strings.Contains(note, "every station on this machine shares it") {
			t.Errorf("above the reserve: %q", p.Notes)
		}
		s := n.settings(t)
		if got, _ := s.Flag(fieldContainerLimits); got == wsl || s.Has(fieldCgroupSlice) || s.Count() != 15 {
			t.Errorf("wsl %v: %s", wsl, s.Encode())
		}
		if _, err := os.Stat(n.sliceFile()); err == nil {
			t.Error("a slice was written")
		}
		// Below 2 GiB per job; --memory changes only the recommendation.
		f.computer = 128 * gib
		p, _ = add(t, StationAddParams{Jobs: "20", Memory: "48G"})
		if note := strings.Join(p.Notes, "\n"); !strings.Contains(note, "recommended size is 48.0 GiB for 20 concurrent jobs") {
			t.Errorf("below the jobs: %q", p.Notes)
		}
		// The computer's memory cannot be read: only the jobs' need is named.
		f.computer = 0
		p, _ = add(t, StationAddParams{})
		if note := strings.Join(p.Notes, "\n"); !strings.Contains(note, "recommended size is 40.0 GiB") {
			t.Errorf("unread: %q", p.Notes)
		}
	}
}

// Another station of the same system user: its automatic count follows the
// budget, and a run after an interrupted one finishes the rewrite and the
// restart.
func TestHostAddOtherStations(t *testing.T) {
	ctx := context.Background()
	n, _, _ := budgetFixture(t, bigProbe)
	add(t, StationAddParams{})
	other := func(key, settings string, running bool) string {
		path := filepath.Join(n.data, "nibfin", "host", key, "settings.json")
		n.put(path, settings)
		if running {
			n.put(filepath.Join(n.stub, "active", "nibfin-host-"+key+".service"), "")
		}
		return path
	}
	auto := `{"user":7,"slots":11,"jobsAuto":true,"providers":{"claude":{"slots":11}}}`
	count := func(path string) int {
		s, err := runners.ParseSettings([]byte(n.read(t, path)))
		if err != nil {
			t.Fatal(err)
		}
		return s.Count()
	}
	running := other("7", auto, true)
	stopped := other("8", auto, false)
	fixed := other("9", `{"user":9,"slots":2,"providers":{"claude":{"slots":2}}}`, true)
	old := other("10", `{"user":10,"providers":{"claude":{"slots":2}}}`, true)
	n.put(filepath.Join(n.stub, "status"), `{"shared":{"total":11,"busy":0},"providers":{"claude":{"busy":0}}}`)

	p, err := StationAdd(StationAddParams{Provider: "claude", Memory: "8G"}).Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"jobs:7": true, "restart:7": true, "jobs:8": true, "restart:8": false, "jobs:9": false, "restart:9": false, "jobs:10": false, "restart:10": false} {
		if _, ok := findID(p.Steps, id); ok != want {
			t.Errorf("%s planned %v, want %v", id, ok, want)
		}
	}
	add(t, StationAddParams{Memory: "8G"})
	if count(running) != 3 || count(stopped) != 3 || count(fixed) != 2 || count(old) != 2 {
		t.Errorf("counts %d %d %d %d", count(running), count(stopped), count(fixed), count(old))
	}
	if log := n.log(t, "systemctl.log"); !strings.Contains(log, "restart nibfin-host-7.service") || strings.Contains(log, "restart nibfin-host-8.service") {
		t.Errorf("restarts:\n%s", log)
	}

	// Station 7 has its new count but still runs the old one.
	p, err = StationAdd(StationAddParams{Provider: "claude"}).Plan(ctx)
	if _, jobs := findID(p.Steps, "jobs:7"); err != nil || jobs {
		t.Errorf("rewrite again: %v %+v", err, p.Steps)
	}
	if _, ok := findID(p.Steps, "restart:7"); !ok {
		t.Errorf("missed restart: %+v", p.Steps)
	}
	// With a matching feed nothing is left. (The one feed stands for every
	// station, so the own one is 3 too.)
	n.put(filepath.Join(n.stub, "status"), `{"shared":{"total":3,"busy":0},"providers":{"claude":{"busy":0}}}`)
	p, err = StationAdd(StationAddParams{Provider: "claude"}).Plan(ctx)
	if err != nil || len(Changes(p.Steps)) != 0 {
		t.Errorf("aligned: %v %+v", err, Changes(p.Steps))
	}
}

// The slice and the autostart entry go with the last station of the user.
func TestHostRemoveSlice(t *testing.T) {
	ctx := context.Background()
	n, f, _ := budgetFixture(t, bigProbe)
	add(t, StationAddParams{})
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`)
	other := filepath.Join(n.data, "nibfin", "host", "7", "settings.json")
	n.put(other, `{"slots":1,"providers":{"claude":{"slots":1}}}`)
	remove := func() Plan {
		t.Helper()
		p, r, err := Run(ctx, StationRemove(StationRemoveParams{Provider: "claude"}), &yes{})
		if err != nil {
			t.Fatalf("remove: %v\n%v", err, r)
		}
		confirmedAll(t, r)
		return p
	}
	p := remove()
	if _, ok := findID(p.Steps, idBudget); ok {
		t.Errorf("the slice another station uses: %+v", p.Steps)
	}
	if _, err := os.Stat(n.sliceFile()); err != nil || hasEvent(f.events, "remove autostart") {
		t.Errorf("removed: %v %v", err, f.events)
	}

	os.RemoveAll(filepath.Dir(other))
	add(t, StationAddParams{})
	p = remove()
	if s, ok := findID(p.Steps, idBudget); !ok || s.NoChange {
		t.Errorf("slice item %+v", p.Steps)
	}
	if _, err := os.Stat(n.sliceFile()); err == nil || !hasEvent(f.events, "remove autostart") {
		t.Errorf("left: %v", f.events)
	}

	// An interrupted removal left the slice: the next run finishes it.
	f.entry.Present = false
	n.put(n.sliceFile(), "[Slice]\n")
	p = remove()
	if _, err := os.Stat(n.sliceFile()); err == nil {
		t.Errorf("rerun left the slice: %+v", p.Steps)
	}

	// A slice that is on disk but not active, as after a reboot with nothing
	// running in it, goes too, and the autostart entry after it.
	add(t, StationAddParams{})
	if err := os.Remove(filepath.Join(n.stub, "active", sliceName)); err != nil {
		t.Fatal(err)
	}
	f.events, f.entry.Present = nil, true
	remove()
	if _, err := os.Stat(n.sliceFile()); err == nil || !hasEvent(f.events, "remove autostart") {
		t.Errorf("inactive slice left: %v", f.events)
	}
}

func TestHostUpgradeConvertsTheOldForm(t *testing.T) {
	ctx := context.Background()
	n, _, _ := budgetFixture(t, bigProbe)
	n.installed(t, `{"worker":"`+nfWorker+`","installation":10,"user":42,"name":"box","image":"`+nfImage+`","providers":{"scripted":{"slots":40},"codex":{"slots":0},"claude":{"slots":40}}}`, nfImage)
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`)
	upgrade := func() *HostUpgradeNibfin {
		t.Helper()
		u, found, err := FindNibfinHost(ctx, nfUser)
		if err != nil || !found {
			t.Fatalf("found %v %v", found, err)
		}
		steps, err := u.Plan(ctx, nfImage)
		if err != nil {
			t.Fatal(err)
		}
		if err := u.Apply(ctx, Changes(steps)); err != nil {
			t.Fatal(err)
		}
		if err := u.ReadBack(ctx, &Checks{}, Result{}); err != nil {
			t.Fatal(err)
		}
		return u
	}
	upgrade()
	n.wantStation(t, 64, false, 24*gib)
	if got := strings.Join(n.settings(t).ProviderNames(), ","); got != "scripted,claude" {
		t.Errorf("providers %s", got)
	}
	if out := n.read(t, filepath.Join(n.hostDir(), "settings.json")); strings.Count(out, `"slots"`) != 1 || !strings.Contains(out, `"scripted": {}`) || strings.Contains(out, "codex") {
		t.Errorf("old form written back with provider counts:\n%s", out)
	}
	// The user's own values stay.
	add(t, StationAddParams{Jobs: "5", Memory: "10G"})
	before := n.read(t, filepath.Join(n.hostDir(), "settings.json"))
	u := upgrade()
	n.wantStation(t, 5, false, 10*gib)
	if len(Changes(u.steps)) != 0 || n.read(t, filepath.Join(n.hostDir(), "settings.json")) != before {
		t.Errorf("second upgrade changed %+v", Changes(u.steps))
	}
}

// status shows the one count its providers share, with the busy numbers from
// either form of the feed.
func TestStationReportShared(t *testing.T) {
	n, _, _ := budgetFixture(t, bigProbe)
	add(t, StationAddParams{})
	h, err := loadHost(context.Background(), n, nfUser)
	if err != nil {
		t.Fatal(err)
	}
	base := h.baseReport()
	if base.Shared == nil || *base.Shared != (HostSlotCount{Total: 11}) || !base.JobsAuto {
		t.Fatalf("base %+v", base)
	}
	for feed, busy := range map[string]int{
		`{"shared":{"total":11,"busy":3},"providers":{"claude":{"busy":2},"codex":{"busy":1}},"slots":{"claude":{"total":11,"busy":2},"codex":{"total":11,"busy":1}}}`: 3,
		`{"slots":{"claude":{"total":11,"busy":2},"codex":{"total":0,"busy":1}}}`:                                                                                      3,
	} {
		st, err := runners.DecodeStatus([]byte(feed))
		if err != nil {
			t.Fatal(err)
		}
		r := base.withStatus(st)
		// A status that still names codex, as an older station reports, is read.
		want := []HostSlot{{Provider: "claude", Total: 11, Busy: 2}, {Provider: "codex", Total: 11, Busy: 1}}
		if strings.Contains(feed, `"total":0`) {
			want[1].Total = 0
		}
		if r.Shared.Busy != busy || !slices.Equal(r.Slots, want) || base.Shared.Busy != 0 {
			t.Errorf("%s: %+v %+v", feed, r.Shared, r.Slots)
		}
	}
}

// A station already in the current form (one top-level count, provider
// entries without counts, scripted included) keeps its count and providers
// byte for byte; the limit fields upgrade adds around them are not the subject.
func TestHostUpgradeKeepsTheCurrentForm(t *testing.T) {
	ctx := context.Background()
	n, _, _ := budgetFixture(t, bigProbe)
	n.installed(t, `{"worker":"`+nfWorker+`","installation":10,"user":42,"name":"box","image":"`+nfImage+`","slots":4,"providers":{"scripted":{},"claude":{"model":"opus"}}}`, nfImage)
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`)
	path := filepath.Join(n.hostDir(), "settings.json")
	n.put(path, string(n.settings(t).Encode()))
	before := n.read(t, path)
	u, found, err := FindNibfinHost(ctx, nfUser)
	if err != nil || !found {
		t.Fatalf("found %v %v", found, err)
	}
	steps, err := u.Plan(ctx, nfImage)
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Apply(ctx, Changes(steps)); err != nil {
		t.Fatal(err)
	}
	if after := n.read(t, path); !strings.Contains(after, before[strings.Index(before, `"slots"`):strings.LastIndex(before, "}\n}")+1]) || strings.Count(after, `"slots"`) != 1 || !strings.Contains(after, `"scripted": {}`) {
		t.Errorf("settings changed:\n%s\nto\n%s", before, after)
	}
}
