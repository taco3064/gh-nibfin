package op

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/host"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

const (
	jobA     = "0b8e6c1e-4c1a-4f6e-9a39-2f1b6f0c9d11"
	jobB     = "1c9f7d2f-5d2b-4a7f-8b4a-3a2c7a1dae22"
	twoSlots = `{"worker":"` + nfWorker + `","installation":10,"user":42,"name":"box","image":"` + nfImage + `","providers":{"claude":{"slots":2}}}`
	// busyStatus is status.json with one running job, one held job and one
	// whose id is not a UUID.
	busyStatus = `{"name":"box","user":42,"worker":{"state":"connected","since":"2026-12-01T10:00:00.000Z"},
"slots":{"claude":{"total":2,"busy":1}},
"jobs":[{"id":"` + jobA + `","repo":"o/r","issue":7,"stage":"deliver","provider":"claude","state":"running","startedAt":"2026-12-01T10:05:00.000Z","log":"/x"},
{"id":"` + jobB + `","repo":"o/r","sha":"0123456789abcdef0123456789abcdef01234567","stage":"finish","state":"held","code":"HOST_GIT_FAILED","startedAt":"2026-12-01T10:06:00Z","log":"/y"},
{"id":"../etc","repo":"o/r","issue":8,"stage":"deliver","state":"running","startedAt":"2026-12-01T10:06:00Z"},
{"id":"` + jobA + `","repo":"o/r","issue":"7","stage":"deliver","state":"running","startedAt":"2026-12-01T10:06:00Z"}],
"updatedAt":"2026-12-01T10:06:00.000Z"}
`
)

func TestProbeNibfinHostPresent(t *testing.T) {
	n := newNFFake(t, &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}})
	useSide(t)
	n.installed(t, twoSlots, nfImage)
	n.put(filepath.Join(n.stub, "status"), busyStatus)

	p := ProbeNibfinHost(context.Background(), nfUser)
	if p.State != HostPresent || p.Error != nil {
		t.Fatalf("probe = %+v", p)
	}
	rep := p.Report(context.Background())
	nh := rep.NibfinHost
	if nh == nil || nh.Installed == nil || !*nh.Installed || nh.Service != "active" || nh.Image != nfImage || nh.Worker != nfWorker || nh.Name != "box" {
		t.Fatalf("nibfinHost = %+v", nh)
	}
	if nh.Link == nil || nh.Link.State != "connected" || nh.Link.Since == "" {
		t.Errorf("link = %+v", nh.Link)
	}
	if len(nh.Slots) != 1 || nh.Slots[0] != (HostSlot{Provider: "claude", Total: 2, Busy: 1}) {
		t.Errorf("slots = %+v", nh.Slots)
	}
	if len(nh.Jobs) != 2 || nh.Jobs[0].ID != jobA || nh.Jobs[0].Issue != 7 || nh.Jobs[0].Stage != "deliver" || nh.Jobs[0].StartedAt != "2026-12-01T10:05:00Z" ||
		nh.Jobs[1].State != "held" || nh.Jobs[1].Code != "HOST_GIT_FAILED" || nh.Jobs[1].Issue != 0 {
		t.Errorf("jobs = %+v", nh.Jobs)
	}
	if Code(nh.Error) != CodePodmanFailed || !strings.Contains(nh.Error.Error(), "2 job(s)") {
		t.Errorf("error = %v", nh.Error)
	}
	// The login check runs the settings' image.
	if len(rep.Providers) != 1 || !rep.Providers[0].LoggedIn || rep.Providers[0].Error != nil {
		t.Errorf("providers = %+v", rep.Providers)
	}
	for _, c := range n.calls {
		if c[0] == "run" && !strings.Contains(strings.Join(c, " "), nfImage) {
			t.Errorf("login check = %q", c)
		}
	}

	keys, err := p.Keys(context.Background())
	if err != nil || len(keys) != 1 || keys[0] != (ConnectionKey{Installation: nfInst, Kind: runners.KindOwn, Key: "hk-1"}) {
		t.Errorf("keys = %+v, %v", keys, err)
	}
}

func TestProbeNibfinHostAbsent(t *testing.T) {
	n := newNFFake(t, &fakeHost{volumes: map[string]bool{"claude": true}})
	// Another user's nibfin-host does not count.
	n.put(filepath.Join(n.data, "nibfin", "host", "7", "settings.json"), `{"user":7}`)
	p := ProbeNibfinHost(context.Background(), nfUser)
	if p.State != HostAbsent || p.Error != nil {
		t.Fatalf("probe = %+v", p)
	}
	rep := p.Report(context.Background())
	if nh := rep.NibfinHost; nh == nil || nh.Installed == nil || *nh.Installed || nh.Error != nil || len(nh.Slots) != 0 {
		t.Errorf("nibfinHost = %+v", rep.NibfinHost)
	}
	if Code(rep.Providers[0].Error) != CodeImageUnresolved || !strings.Contains(rep.Providers[0].Error.Error(), "station add") {
		t.Errorf("providers = %+v", rep.Providers)
	}
	if _, err := p.Keys(context.Background()); Code(err) != CodeWorkerMissing {
		t.Errorf("key err = %v", err)
	}
	if err := FollowNibfinHost(context.Background(), nfUser, func(NibfinHostReport) { t.Error("sent") }); Code(err) != CodeNotFound {
		t.Errorf("follow = %v", err)
	}
}

func TestProbeNibfinHostStoppedService(t *testing.T) {
	n := newNFFake(t, &fakeHost{})
	n.installed(t, twoSlots, nfImage)
	n.put(filepath.Join(n.stub, "status"), busyStatus)
	if err := removeFile(filepath.Join(n.stub, "active", "nibfin-host-42.service")); err != nil {
		t.Fatal(err)
	}
	rep := ProbeNibfinHost(context.Background(), nfUser).Report(context.Background())
	nh := rep.NibfinHost
	if nh.Service != "inactive" || nh.Link != nil || len(nh.Jobs) != 0 || nh.Slots[0].Busy != 0 || nh.Error != nil {
		t.Errorf("nibfinHost = %+v", nh)
	}
	if err := FollowNibfinHost(context.Background(), nfUser, func(NibfinHostReport) {}); Code(err) != CodePodmanFailed {
		t.Errorf("follow = %v", err)
	}
}

func TestProbeNibfinHostBadSettings(t *testing.T) {
	n := newNFFake(t, &fakeHost{})
	n.installed(t, `{"providers":[]}`, nfImage)
	p := ProbeNibfinHost(context.Background(), nfUser)
	rep := p.Report(context.Background())
	if p.State != HostPresent || Code(rep.NibfinHost.Error) != CodeInvalidArgument {
		t.Errorf("probe %+v, nibfinHost = %+v", p, rep.NibfinHost)
	}
}

func TestProbeNibfinHostUnreadable(t *testing.T) {
	t.Run("stopped machine", func(t *testing.T) {
		f := &fakeHost{stopped: true, vm: true}
		useHost(t, f)
		p := ProbeNibfinHost(context.Background(), nfUser)
		if p.State != HostUnknown || Code(p.Error) != CodeMachineStopped || !strings.Contains(p.Error.Error(), "podman machine start") {
			t.Fatalf("probe = %+v", p)
		}
		rep := p.Report(context.Background())
		if rep.Host.Running || rep.Host.Error != nil || Code(rep.Memory.Error) != CodeMachineStopped ||
			rep.NibfinHost.Installed != nil || Code(rep.NibfinHost.Error) != CodeMachineStopped || f.starts != 0 || len(f.shells) != 0 {
			t.Errorf("report = %+v", rep)
		}
		if _, _, err := JobLog(context.Background(), nfUser, jobA); Code(err) != CodeMachineStopped {
			t.Errorf("log = %v", err)
		}
		if err := FollowNibfinHost(context.Background(), nfUser, nil); Code(err) != CodeMachineStopped {
			t.Errorf("follow = %v", err)
		}
	})
	t.Run("podman missing", func(t *testing.T) {
		old := detectHost
		t.Cleanup(func() { detectHost = old })
		detectHost = func(context.Context) (runnerHost, error) { return nil, hostError(host.ErrPodmanMissing) }
		p := ProbeNibfinHost(context.Background(), nfUser)
		rep := p.Report(context.Background())
		if p.State != HostUnknown || Code(p.Error) != CodePodmanMissing || Code(rep.Host.Error) != CodePodmanMissing ||
			Code(rep.NibfinHost.Error) != CodePodmanMissing || rep.NibfinHost.Installed != nil || Code(rep.Providers[0].Error) != CodePodmanMissing {
			t.Errorf("probe = %+v, report = %+v", p, rep)
		}
		if _, _, err := JobLog(context.Background(), nfUser, jobA); Code(err) != CodePodmanMissing {
			t.Errorf("log = %v", err)
		}
	})
	t.Run("read fails", func(t *testing.T) {
		f := &fakeHost{volumes: map[string]bool{"claude": true}}
		f.shellErr = map[string]string{"hosts": "permission denied"}
		f.shellExit = map[string]int{"hosts": 2}
		useHost(t, f)
		p := ProbeNibfinHost(context.Background(), nfUser)
		if p.State != HostUnknown || Code(p.Error) != CodePodmanFailed {
			t.Fatalf("probe = %+v", p)
		}
		rep := p.Report(context.Background())
		if rep.NibfinHost.Installed != nil || Code(rep.NibfinHost.Error) != CodePodmanFailed || Code(rep.Providers[0].Error) != CodeImageUnresolved {
			t.Errorf("report = %+v %+v", rep.NibfinHost, rep.Providers)
		}
	})
}

func TestNibfinHostStatusFailure(t *testing.T) {
	n := newNFFake(t, &fakeHost{})
	n.installed(t, twoSlots, nfImage)
	n.put(filepath.Join(n.stub, "status"), "not json")
	rep := ProbeNibfinHost(context.Background(), nfUser).Report(context.Background())
	if Code(rep.NibfinHost.Error) != CodePodmanFailed || rep.NibfinHost.Slots[0].Total != 2 {
		t.Errorf("nibfinHost = %+v", rep.NibfinHost)
	}
}

func TestJobLog(t *testing.T) {
	n := newNFFake(t, &fakeHost{})
	n.installed(t, twoSlots, nfImage)
	n.put(filepath.Join(n.stub, "log-"+jobA), "step 1\nstep 2\n")

	text, cut, err := JobLog(context.Background(), nfUser, strings.ToUpper(jobA))
	if text != "step 1\nstep 2\n" || cut || err != nil {
		t.Errorf("log = %q %v %v", text, cut, err)
	}
	if _, _, err := JobLog(context.Background(), nfUser, jobB); Code(err) != CodeHostLogMissing {
		t.Errorf("missing = %v", err)
	}
	for _, bad := range []string{"", "../x", jobA + ";rm", "0b8e6c1e4c1a4f6e9a392f1b6f0c9d11"} {
		if _, _, err := JobLog(context.Background(), nfUser, bad); Code(err) != CodeInvalidArgument {
			t.Errorf("%q: %v", bad, err)
		}
	}
	last := n.args[len(n.args)-1]
	if len(last) != 2 || last[0] != "42" || last[1] != strings.ToLower(jobB) {
		t.Errorf("args = %q", last)
	}
	// The container is gone: podman's own error.
	if err := removeFile(filepath.Join(n.stub, "active", "nibfin-host-42.service")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := JobLog(context.Background(), nfUser, jobA); Code(err) != CodePodmanFailed || !strings.Contains(err.Error(), "no container") {
		t.Errorf("gone = %v", err)
	}
}

func TestJobLogCancelled(t *testing.T) {
	n := newNFFake(t, &fakeHost{})
	n.installed(t, twoSlots, nfImage)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := JobLog(ctx, nfUser, jobA); Code(err) != CodeCancelled {
		t.Errorf("err = %v", err)
	}
}

func TestTailWriter(t *testing.T) {
	w := &tailWriter{max: 5}
	w.Write([]byte("abc"))
	if string(w.b) != "abc" || w.cut {
		t.Fatalf("w = %q %v", w.b, w.cut)
	}
	w.Write([]byte("defg"))
	if string(w.b) != "cdefg" || !w.cut {
		t.Errorf("w = %q %v", w.b, w.cut)
	}
}

func TestFollowNibfinHost(t *testing.T) {
	n := newNFFake(t, &fakeHost{})
	n.installed(t, twoSlots, nfImage)
	idle := `{"name":"box","user":42,"worker":{"state":"connecting","since":"x"},"slots":{"claude":{"total":2,"busy":0}},"jobs":[],"updatedAt":"x"}`
	n.put(filepath.Join(n.stub, "feed"), idle+"\n"+busyStatus)
	var got []NibfinHostReport
	err := FollowNibfinHost(context.Background(), nfUser, func(r NibfinHostReport) { got = append(got, r) })
	if Code(err) != CodePodmanFailed || !strings.Contains(err.Error(), "ended") {
		t.Errorf("err = %v", err)
	}
	if len(got) != 2 || got[0].Link.State != "connecting" || len(got[0].Jobs) != 0 || got[1].Slots[0].Busy != 1 || len(got[1].Jobs) != 2 || got[1].Image != nfImage {
		t.Errorf("sent = %+v", got)
	}

	n.put(filepath.Join(n.stub, "feed"), idle+"\n{bad")
	if err := FollowNibfinHost(context.Background(), nfUser, func(NibfinHostReport) {}); Code(err) != CodePodmanFailed || !strings.Contains(err.Error(), "unreadable") {
		t.Errorf("bad feed = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := FollowNibfinHost(ctx, nfUser, func(NibfinHostReport) {}); err != nil && !errors.Is(err, context.Canceled) && Code(err) != CodeCancelled && Code(err) != CodePodmanFailed {
		t.Errorf("cancelled = %v", err)
	}
}

func TestJobReportValidation(t *testing.T) {
	ok := map[string]string{"id": jobA, "repo": "o/r", "stage": "deliver", "state": "running", "startedAt": "2026-12-01T10:00:00Z"}
	if _, valid := jobReport(hostJob(ok)); !valid {
		t.Fatal("valid job refused")
	}
	for k, v := range map[string]string{"repo": "o/r/x", "stage": "na p", "state": "done", "startedAt": "yesterday", "sha": "abc", "code": "a b", "provider": "Claude!"} {
		j := map[string]string{}
		for a, b := range ok {
			j[a] = b
		}
		j[k] = v
		if _, valid := jobReport(hostJob(j)); valid {
			t.Errorf("%s=%q accepted", k, v)
		}
	}
}

// A stage gh does not know is kept by its name; a malformed one is refused.
func TestJobReportStage(t *testing.T) {
	job := func(stage string) (HostJobReport, bool) {
		return jobReport(hostJob(map[string]string{"id": jobA, "repo": "o/r", "stage": stage, "state": "running", "startedAt": "2026-12-01T10:00:00Z"}))
	}
	for _, stage := range []string{"later-stage", "Later_2.0", strings.Repeat("a", 64)} {
		if r, valid := job(stage); !valid || r.Stage != stage {
			t.Errorf("stage %q: %+v %v", stage, r, valid)
		}
	}
	for _, stage := range []string{"", "-x", "na p", "a\nb", "a\x1b[0m", "../x", "a/b", `a"b`, "a'b", strings.Repeat("a", 65)} {
		if _, valid := job(stage); valid {
			t.Errorf("stage %q accepted", stage)
		}
	}
}

// A verify job is about its repository only, so it has no Issue or commit.
func TestVerifyJobReport(t *testing.T) {
	st, err := runners.DecodeStatus([]byte(`{"jobs":[
{"id":"` + jobA + `","repo":"o/r","stage":"verify","state":"running","startedAt":"2026-12-01T10:00:00Z"},
{"id":"` + jobB + `","repo":"o/r","stage":"verify","state":"held","code":"HOST_GIT_FAILED","startedAt":"2026-12-01T10:01:00Z"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	r := NibfinHostReport{}.withStatus(st)
	want := []HostJobReport{
		{ID: jobA, Repo: "o/r", Stage: "verify", State: "running", StartedAt: "2026-12-01T10:00:00Z"},
		{ID: jobB, Repo: "o/r", Stage: "verify", State: "held", Code: "HOST_GIT_FAILED", StartedAt: "2026-12-01T10:01:00Z"},
	}
	if r.Error != nil || !slices.Equal(r.Jobs, want) {
		t.Errorf("jobs %+v, error %v", r.Jobs, r.Error)
	}
}

// A held job's reason is outside text: it is reported on one line without
// control or bidirectional characters, only for a held job, and never costs
// the job its place in the report.
func TestHeldJobReason(t *testing.T) {
	long := strings.Repeat("x", 5000) + "; run it again"
	for _, tc := range []struct {
		state, reason, want string
	}{
		{"held", `"GITHUB_READ_FAILED: 502; retry"`, "GITHUB_READ_FAILED: 502; retry"},
		{"held", `" a\r\nb\tc\u001b[31md\u0007e\u009bf\u2028g\u2029h\u0085i <b>j</b> "`, "a b c [31md e f g h i <b>j</b>"},
		{"held", `"a \u202e \u2066b\u200f\u061c"`, "a b"},
		{"held", `"` + long + `"`, long},
		{"held", `" \n\u202e "`, ""},
		{"held", `null`, ""},
		{"held", `false`, ""},
		{"running", `"left over"`, ""},
	} {
		st, err := runners.DecodeStatus([]byte(`{"jobs":[{"id":"` + jobA + `","repo":"o/r","issue":7,"stage":"route","state":"` + tc.state +
			`","code":"GITHUB_READ_FAILED","startedAt":"2026-12-01T10:00:00Z","reason":` + tc.reason + `}]}`))
		if err != nil {
			t.Fatal(err)
		}
		r := NibfinHostReport{}.withStatus(st)
		if r.Error != nil || len(r.Jobs) != 1 || r.Jobs[0].Reason != tc.want || r.Jobs[0].Code != "GITHUB_READ_FAILED" {
			t.Errorf("%s %s: jobs %+v, error %v", tc.state, tc.reason, r.Jobs, r.Error)
			continue
		}
		b, err := json.Marshal(r.Jobs[0])
		if err != nil || strings.Contains(string(b), `"reason"`) != (tc.want != "") {
			t.Errorf("%s %s: json %s %v", tc.state, tc.reason, b, err)
		}
	}
}

func removeFile(path string) error { return os.Remove(path) }

// hostJob decodes fields as status.json would list them.
func hostJob(fields map[string]string) runners.HostJob {
	b, _ := json.Marshal(fields)
	var j runners.HostJob
	_ = json.Unmarshal(b, &j)
	return j
}

func TestValidRepo(t *testing.T) {
	for s, want := range map[string]bool{"o/r": true, "my-org/re.po_1": true, "o/..": false, "../x": false, "o/r/x": false, "-o/r": false, "o/": false} {
		if ValidRepo(s) != want {
			t.Errorf("%q = %v", s, !want)
		}
	}
}
