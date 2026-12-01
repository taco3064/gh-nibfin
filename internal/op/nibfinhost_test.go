package op

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/host"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

const (
	nfUser   = int64(42)
	nfImage  = "ghcr.io/taco3064/nibfin@sha256:aaaa"
	nfImage2 = "ghcr.io/taco3064/nibfin@sha256:bbbb"
	nfWorker = "https://nibfin-42.octo.workers.dev"
)

// The stand-ins the real nibfin-host scripts run with. systemctl keeps the
// active units as files and, on a start, gives the container the image its
// quadlet names; podman answers inspect, exec status (from status, or the
// feed for --follow; an exec fails as podman's does once the service is
// stopped) and ps from files.
const (
	stubSystemctl = `#!/bin/sh
echo "$*" >> "$STUB/systemctl.log"
[ "$1" = --user ] && shift
case $1 in
is-active) if [ -f "$STUB/active/$2" ]; then echo active; else echo inactive; fi ;;
start|restart)
  [ -n "$STUB_FAIL" ] && { echo "$STUB_FAIL" >&2; exit 1; }
  mkdir -p "$STUB/active"; : > "$STUB/active/$2"
  n=${2%.service}
  sed -n 's/^Image=//p' "$XDG_CONFIG_HOME/containers/systemd/$n.container" > "$STUB/image-${n#nibfin-host-}" ;;
stop) rm -f "$STUB/active/$2" ;;
enable) mkdir -p "$STUB/active"; : > "$STUB/active/$3" ;;
esac
exit 0
`
	stubPodman = `#!/bin/sh
echo "$*" >> "$STUB/podman.log"
case $1 in
container) f="$STUB/image-${5#nibfin-host-}"; [ -f "$f" ] && [ -f "$STUB/active/$5.service" ] && cat "$f" ;;
exec)
  [ -f "$STUB/active/$2.service" ] || { echo "Error: no container with name or ID \"$2\" found" >&2; exit 125; }
  if [ "$5" = log ]; then cat "$STUB/log-$6" 2>/dev/null || { echo "nibfin: HOST_LOG_MISSING: No log for job $6 on this host" >&2; exit 1; }
  elif [ "$6" = --follow ]; then cat "$STUB/feed"; else cat "$STUB/status"; fi ;;
ps) cat "$STUB/leftovers" 2>/dev/null ;;
esac
exit 0
`
)

// nfFake is a host whose nibfin-host scripts run under the local sh against
// a directory tree; every other script and podman command is fakeHost's.
type nfFake struct {
	*fakeHost
	root, stub, data, conf string
	env                    []string
	// args are the arguments every nibfin-host script got.
	args [][]string
}

func newNFFake(t *testing.T, f *fakeHost) *nfFake {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the nibfin-host scripts run on the Linux host")
	}
	root := t.TempDir()
	n := &nfFake{fakeHost: f, root: root, stub: filepath.Join(root, "stub"), data: filepath.Join(root, "data"), conf: filepath.Join(root, "conf")}
	bin := filepath.Join(root, "bin")
	gen := filepath.Join(root, "quadlet")
	for _, d := range []string{bin, n.stub, n.data, n.conf} {
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(filepath.Join(bin, "systemctl"), []byte(stubSystemctl), 0o755)
	os.WriteFile(filepath.Join(bin, "podman"), []byte(stubPodman), 0o755)
	os.WriteFile(gen, []byte("#!/bin/sh\n"), 0o755)
	old := runners.QuadletGenerators
	runners.QuadletGenerators = []string{gen}
	t.Cleanup(func() { runners.QuadletGenerators = old })
	n.env = []string{"PATH=" + bin + ":" + os.Getenv("PATH"), "STUB=" + n.stub, "XDG_DATA_HOME=" + n.data, "XDG_CONFIG_HOME=" + n.conf, "XDG_RUNTIME_DIR=/run/user/1000"}
	if f.slots == nil {
		f.slots = map[string]*fakeSlot{}
	}
	useHost(t, f)
	old2 := detectHost
	detectHost = func(context.Context) (runnerHost, error) { return n, nil }
	t.Cleanup(func() { detectHost = old2 })
	return n
}

var nfScripts = map[string]bool{runners.HostReadScript: true, nfWriteScript: true, nfKeyReadScript: true, nfKeyDeleteScript: true, nfUnitScript: true,
	nfUnitRemoveScript: true, nfSocketScript: true, nfServiceScript: true, nfStatusScript: true, nfLeftoverScript: true, nfLogScript: true}

func (n *nfFake) Shell(ctx context.Context, script string, args ...string) *exec.Cmd {
	if script == probeScript && n.linger {
		n.probe = strings.Replace(defaultProbe, "linger 0", "linger 1", 1)
	}
	if !nfScripts[script] {
		return n.fakeHost.Shell(ctx, script, args...)
	}
	n.args = append(n.args, args)
	c := exec.CommandContext(ctx, "sh", append([]string{"-c", script, "nibfin"}, args...)...)
	c.Env = append(os.Environ(), n.env...)
	return c
}

func (n *nfFake) hostDir() string { return filepath.Join(n.data, "nibfin", "host", "42") }
func (n *nfFake) unitFile() string {
	return filepath.Join(n.conf, "containers", "systemd", "nibfin-host-42.container")
}

func (n *nfFake) read(t *testing.T, path string) string {
	t.Helper()
	b, _ := os.ReadFile(path)
	return string(b)
}

func (n *nfFake) put(path, content string) {
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(content), 0o600)
}

func (n *nfFake) settings(t *testing.T) *runners.HostSettings {
	t.Helper()
	s, err := runners.ParseSettings([]byte(n.read(t, filepath.Join(n.hostDir(), "settings.json"))))
	if err != nil {
		t.Fatalf("settings.json: %v", err)
	}
	return s
}

// installed is an earlier install: settings, key, unit and a running
// service with img.
func (n *nfFake) installed(t *testing.T, settings, img string) {
	t.Helper()
	n.put(filepath.Join(n.hostDir(), "settings.json"), settings)
	n.put(filepath.Join(n.hostDir(), "host-key"), "hk-1\n")
	inv := &runners.HostInventory{Dir: filepath.Join(n.data, "nibfin", "host"), RuntimeDir: "/run/user/1000"}
	u, err := runners.Quadlet(runners.QuadletSpec{User: nfUser, Image: img, Dir: inv.HostDir(nfUser), Socket: inv.SocketPath()})
	if err != nil {
		t.Fatal(err)
	}
	n.put(n.unitFile(), u)
	n.put(filepath.Join(n.stub, "active", "nibfin-host-42.service"), "")
	n.put(filepath.Join(n.stub, "active", "podman.socket"), "")
	n.put(filepath.Join(n.stub, "image-42"), img+"\n")
}

func (n *nfFake) log(t *testing.T, name string) string { return n.read(t, filepath.Join(n.stub, name)) }

// fakeWorkerHost is the Worker's host endpoints.
type fakeWorkerHost struct {
	url      string
	valid    map[string]bool
	next     string
	names    []string
	revoked  []string
	checkErr error
	validErr error
}

func (w *fakeWorkerHost) URL() string { return w.url }
func (w *fakeWorkerHost) CheckIn(_ context.Context, name string) (string, error) {
	if w.checkErr != nil {
		return "", w.checkErr
	}
	w.names = append(w.names, name)
	w.valid = map[string]bool{w.next: true}
	return w.next, nil
}
func (w *fakeWorkerHost) KeyValid(_ context.Context, key string) (bool, error) {
	return w.valid[key], w.validErr
}
func (w *fakeWorkerHost) Revoke(_ context.Context, key string) error {
	w.revoked = append(w.revoked, key)
	delete(w.valid, key)
	return nil
}

// fakeSide is op.Nibfin.
type fakeSide struct {
	caller    Caller
	callerErr error
	worker    *fakeWorkerHost
	workerErr error
	image     string
	queries   []WorkerQuery
}

func (s *fakeSide) Caller(context.Context) (Caller, error) { return s.caller, s.callerErr }
func (s *fakeSide) Worker(_ context.Context, q WorkerQuery) (HostWorker, error) {
	s.queries = append(s.queries, q)
	if s.workerErr != nil {
		return nil, s.workerErr
	}
	return s.worker, nil
}
func (s *fakeSide) Image(context.Context) (string, error) { return s.image, nil }

func useSide(t *testing.T, setUp bool) *fakeSide {
	t.Helper()
	s := &fakeSide{caller: Caller{Login: "Octo", ID: nfUser, SetupAccount: setUp}, image: nfImage,
		worker: &fakeWorkerHost{url: nfWorker, valid: map[string]bool{"hk-1": true}, next: "hk-new"}}
	old := Nibfin
	Nibfin = s
	t.Cleanup(func() { Nibfin = old })
	return s
}

func confirmedAll(t *testing.T, r Result) {
	t.Helper()
	for _, c := range r[ResultItems].([]Check) {
		if !c.Confirmed {
			t.Errorf("item %s not confirmed: %s", c.ID, c.Reason)
		}
	}
}

func TestHostAddFirstInstall(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	n := newNFFake(t, f)
	side := useSide(t, true)
	side.worker.valid = map[string]bool{}
	p, r, err := Run(context.Background(), RunnerAdd(RunnerAddParams{Provider: "claude", Count: 2}), &yes{})
	if err != nil {
		t.Fatalf("runner add: %v\n%+v", err, r)
	}
	confirmedAll(t, r)
	s := n.settings(t)
	name := side.worker.names[0]
	if s.Worker != nfWorker || s.User != nfUser || s.Image != nfImage || s.Slots("claude") != 2 || s.Name != name || !strings.HasPrefix(name, "my-host-01-") || s.Has("limits") {
		t.Errorf("settings %s", n.read(t, filepath.Join(n.hostDir(), "settings.json")))
	}
	if r["slots"] != 2 || r["worker"] != nfWorker || r["name"] != name {
		t.Errorf("result %v", r)
	}
	key := filepath.Join(n.hostDir(), "host-key")
	if st, err := os.Stat(key); err != nil || st.Mode().Perm() != 0o600 || n.read(t, key) != "hk-new\n" {
		t.Errorf("host-key %v %v", st, err)
	}
	for _, a := range n.args {
		for _, x := range a {
			if strings.Contains(x, "hk-new") {
				t.Errorf("key in argv %v", a)
			}
		}
	}
	unit := n.read(t, n.unitFile())
	if !strings.Contains(unit, "Image="+nfImage) || !strings.Contains(unit, "Volume="+n.hostDir()+":"+n.hostDir()) || !strings.Contains(unit, "Volume=/run/user/1000/podman/podman.sock:") {
		t.Errorf("unit\n%s", unit)
	}
	log := n.log(t, "systemctl.log")
	for _, want := range []string{"--user enable --now podman.socket", "--user daemon-reload", "--user start nibfin-host-42.service"} {
		if !strings.Contains(log, want) {
			t.Errorf("systemctl lacks %q:\n%s", want, log)
		}
	}
	if !f.linger || !f.volumes["tools"] && !hasEvent(f.events, "create volume nibfin-tools") {
		t.Errorf("linger %v events %v", f.linger, f.events)
	}
	ids := map[string]bool{}
	for _, s := range p.Steps {
		ids[s.ID] = true
	}
	for _, id := range []string{"host", "linger", idSocket, "volume:nibfin-tools", idImage, "login:claude", idHostKey, idSettings, idUnit, idService} {
		if !ids[id] {
			t.Errorf("plan lacks %s: %+v", id, p.Steps)
		}
	}

	// Adding again keeps everything else and restarts.
	n.put(filepath.Join(n.hostDir(), "settings.json"), `{"worker":"`+nfWorker+`","user":42,"name":"`+name+`","image":"`+nfImage+`","providers":{"scripted":{"slots":1},"claude":{"slots":2,"model":"opus"},"codex":{"slots":1}},"limits":{"cpus":2}}`)
	side.worker.names = nil
	_, r, err = Run(context.Background(), RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1}), &yes{})
	if err != nil {
		t.Fatalf("again: %v", err)
	}
	s = n.settings(t)
	if s.Slots("claude") != 3 || s.Slots("scripted") != 1 || s.Slots("codex") != 1 || s.Providers[1].Model() != "opus" || !s.Has("limits") || len(side.worker.names) != 0 {
		t.Errorf("again: %s, check-ins %v", n.read(t, filepath.Join(n.hostDir(), "settings.json")), side.worker.names)
	}
	if !strings.Contains(n.log(t, "systemctl.log"), "--user restart nibfin-host-42.service") {
		t.Error("no restart")
	}
	if q := side.queries[len(side.queries)-1]; q.Saved != nfWorker {
		t.Errorf("query %+v", q)
	}

	// A key the Worker refuses registers again.
	side.worker.valid, side.worker.next = map[string]bool{}, "hk-3"
	p, err = RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1}).Plan(context.Background())
	if k, _ := findID(p.Steps, idHostKey); err != nil || k.NoChange || !strings.Contains(k.Current, "refused") {
		t.Errorf("refused key: %+v %v", k, err)
	}

	// Another Worker is refused; so are too many slots.
	side.worker.url = "https://nibfin-77.acme.workers.dev"
	if _, err := RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1, Org: "acme"}).Plan(context.Background()); Code(err) != CodeInvalidArgument || !strings.Contains(err.Error(), "remove this host's Runners first") {
		t.Errorf("other Worker: %v", err)
	}
	side.worker.url = nfWorker
	if _, err := RunnerAdd(RunnerAddParams{Provider: "claude", Count: 62}).Plan(context.Background()); Code(err) != CodeInvalidArgument {
		t.Errorf("too many: %v", err)
	}
	side.workerErr = Errorf(CodeWorkerMissing, "no record")
	if _, err := RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1}).Plan(context.Background()); Code(err) != CodeWorkerMissing {
		t.Errorf("no Worker: %v", err)
	}
	side.workerErr = nil
	side.worker.validErr = Errorf(CodeWorkerError, "down")
	if _, err := RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1}).Plan(context.Background()); Code(err) != CodeWorkerError {
		t.Errorf("Worker down: %v", err)
	}
	side.worker.validErr = nil
	n.put(filepath.Join(n.hostDir(), "settings.json"), "{bad")
	if _, err := RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1}).Plan(context.Background()); Code(err) != CodeInvalidArgument || !strings.Contains(err.Error(), "settings.json") {
		t.Errorf("bad settings: %v", err)
	}
	runners.QuadletGenerators = []string{"/nonexistent"}
	if _, err := RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1}).Plan(context.Background()); Code(err) != CodeUnsupportedHost {
		t.Errorf("no quadlet: %v", err)
	}
}

func hasEvent(events []string, e string) bool {
	for _, x := range events {
		if x == e {
			return true
		}
	}
	return false
}

func TestHostAddFailures(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	n := newNFFake(t, f)
	side := useSide(t, true)
	side.worker.checkErr = Errorf(CodeWorkerError, "NOT_MEMBER")
	if _, _, err := Run(context.Background(), RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1}), &yes{}); Code(err) != CodeWorkerError {
		t.Errorf("check-in refused: %v", err)
	}
	if _, err := os.Stat(filepath.Join(n.hostDir(), "settings.json")); err == nil {
		t.Error("settings written after a refused check-in")
	}
	side.worker.checkErr = nil
	n.env = append(n.env, "STUB_FAIL=unit failed to start")
	_, r, err := Run(context.Background(), RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1}), &yes{})
	if Code(err) != CodeRunnerInstallFailed || !strings.Contains(err.Error(), "unit failed to start") || r != nil {
		t.Errorf("start failed: %v", err)
	}
	// The rerun sees the written key and settings, and starts the service.
	n.env = n.env[:len(n.env)-1]
	p, r, err := Run(context.Background(), RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1}), &yes{})
	if err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if k, _ := findID(p.Steps, idHostKey); !k.NoChange || n.settings(t).Slots("claude") != 2 || r["slots"] != 2 {
		t.Errorf("rerun plan %+v", p.Steps)
	}
	// A login that is not there fails the read-back.
	f.loggedIn["claude"] = false
	o := RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1})
	p, _ = o.Plan(context.Background())
	if _, err := o.ReadBack(context.Background(), p); Code(err) != CodeNotLoggedIn {
		t.Errorf("not logged in: %v", err)
	}
	f.loggedIn["claude"] = true
	os.Remove(filepath.Join(n.stub, "active", "nibfin-host-42.service"))
	if _, err := o.ReadBack(context.Background(), p); Code(err) != CodeRunnerMissing {
		t.Errorf("stopped service: %v", err)
	}
	if err := (&hostAdd{runnerAdd: &runnerAdd{}}).Apply(context.Background(), p); Code(err) != CodeInvalidArgument {
		t.Errorf("apply without plan: %v", err)
	}
	if _, err := (&hostAdd{runnerAdd: &runnerAdd{}}).ReadBack(context.Background(), p); Code(err) != CodeInvalidArgument {
		t.Errorf("read back without plan: %v", err)
	}
}

func TestHostAddMachine(t *testing.T) {
	f := &fakeHost{vm: true, wsl: true, idleSet: true, stopped: true, volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true},
		entry: host.Autostart{Kind: host.KindTask, Name: "Nibfin", Present: true, Current: true}}
	n := newNFFake(t, f)
	useSide(t, true)
	p, r, err := Run(context.Background(), RunnerAdd(RunnerAddParams{Provider: "claude", Count: 2}), &yes{})
	if err != nil {
		t.Fatalf("runner add: %v\n%v", err, r)
	}
	if f.autoStarts != 1 {
		t.Error("the machine was not started through the autostart entry")
	}
	if s, _ := findID(p.Steps, idNibfin); !s.AfterStart {
		t.Errorf("plan %+v", p.Steps)
	}
	s := n.settings(t)
	if !s.Has("limits") || !strings.Contains(string(s.Encode()), `"limits": {"enabled":false}`) {
		t.Errorf("WSL limits: %s", s.Encode())
	}
	notes := r[ResultNotes].([]string)
	if len(notes) != 1 || !strings.Contains(notes[0], "6 GB for 2 runners") {
		t.Errorf("notes %v", notes)
	}
	confirmedAll(t, r)
}

func TestRunnerRouting(t *testing.T) {
	ctx := context.Background()
	f := &fakeHost{volumes: map[string]bool{}, loggedIn: map[string]bool{}}
	n := newNFFake(t, f)
	route := func(o Operation) Operation {
		t.Helper()
		rt := o.(*router)
		got, err := rt.pick(ctx)
		if err != nil {
			t.Fatalf("pick: %v", err)
		}
		return got
	}
	// Without the lookup: the earlier operations.
	if _, ok := route(RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1})).(*runnerAdd); !ok {
		t.Error("add without Nibfin")
	}
	if _, ok := route(RunnerRemove(RunnerRemoveParams{Provider: "claude"})).(*runnerRemove); !ok {
		t.Error("remove without Nibfin")
	}
	if _, err := RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1, Org: "acme"}).Plan(ctx); Code(err) != CodeInvalidArgument {
		t.Errorf("--org without Nibfin: %v", err)
	}
	side := useSide(t, false)
	if _, ok := route(RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1})).(*runnerAdd); !ok {
		t.Error("add without setup")
	}
	if _, ok := route(RunnerRemove(RunnerRemoveParams{Provider: "claude"})).(*runnerRemove); !ok {
		t.Error("remove without nibfin-host")
	}
	if _, ok := route(RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1, Org: "acme"})).(*hostAdd); !ok {
		t.Error("add --org")
	}
	if _, err := RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1, Worker: nfWorker}).Plan(ctx); Code(err) != CodeInvalidArgument {
		t.Errorf("--worker alone: %v", err)
	}
	n.put(filepath.Join(n.hostDir(), "settings.json"), `{"worker":"`+nfWorker+`","user":42,"providers":{"claude":{"slots":1}}}`)
	if _, ok := route(RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1})).(*hostAdd); !ok {
		t.Error("add with nibfin-host")
	}
	if _, ok := route(RunnerRemove(RunnerRemoveParams{Provider: "claude"})).(*hostRemove); !ok {
		t.Error("remove with nibfin-host")
	}
	f.stopped = true
	if _, ok := route(RunnerRemove(RunnerRemoveParams{Provider: "claude"})).(*runnerRemove); !ok {
		t.Error("remove on a stopped machine")
	}
	f.stopped = false
	side.callerErr = Errorf(CodeAuthUnavailable, "no login")
	for _, o := range []Operation{RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1}), RunnerRemove(RunnerRemoveParams{Provider: "claude"})} {
		if _, err := o.Plan(ctx); Code(err) != CodeAuthUnavailable {
			t.Errorf("no login: %v", err)
		}
		if err := o.Apply(ctx, Plan{}); Code(err) != CodeAuthUnavailable {
			t.Errorf("no login apply: %v", err)
		}
		if _, err := o.ReadBack(ctx, Plan{}); Code(err) != CodeAuthUnavailable {
			t.Errorf("no login read back: %v", err)
		}
		if o.(*router).ReadBackAfterApplyError() {
			t.Error("reads back with nothing chosen")
		}
	}
	side.callerErr = nil
	n.env = append(n.env, "PATH=/nonexistent")
	if _, err := RunnerRemove(RunnerRemoveParams{Provider: "claude"}).Plan(ctx); Code(err) != CodePodmanFailed {
		t.Errorf("unreadable host: %v", err)
	}
}

const twoProviders = `{"worker":"` + nfWorker + `","user":42,"name":"box","image":"` + nfImage + `","providers":{"claude":{"slots":3},"codex":{"slots":1}}}`

func TestHostRemoveSome(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{}}
	n := newNFFake(t, f)
	useSide(t, false)
	n.installed(t, twoProviders, nfImage)
	n.put(filepath.Join(n.stub, "status"), `{"slots":{"claude":{"total":3,"busy":1},"codex":{"total":1,"busy":0}},"jobs":[{"provider":"claude","state":"running"}]}`)
	p, r, err := Run(context.Background(), RunnerRemove(RunnerRemoveParams{Provider: "claude", Count: 1}), &yes{})
	if err != nil {
		t.Fatalf("remove: %v\n%v", err, r)
	}
	confirmedAll(t, r)
	if s := n.settings(t); s.Slots("claude") != 2 || s.Slots("codex") != 1 {
		t.Errorf("settings %s", s.Encode())
	}
	if set, _ := findID(p.Steps, idSettings); !strings.Contains(set.Detail, "1 of them busy") {
		t.Errorf("plan %+v", p.Steps)
	}
	log := n.log(t, "systemctl.log")
	if !strings.Contains(log, "restart nibfin-host-42.service") || strings.Contains(log, "stop") || strings.Contains(n.log(t, "podman.log"), "--follow") {
		t.Errorf("systemctl %s", log)
	}
	if rem := r["remaining"].(map[string]int); rem["claude"] != 2 || rem["codex"] != 1 {
		t.Errorf("remaining %v", rem)
	}
	// Removing more than there are leaves 0 of the provider; a provider
	// without slots is no_runners.
	if _, _, err := Run(context.Background(), RunnerRemove(RunnerRemoveParams{Provider: "codex", Count: 5}), &yes{}); err != nil {
		t.Fatal(err)
	}
	if _, err := RunnerRemove(RunnerRemoveParams{Provider: "codex"}).Plan(context.Background()); Code(err) != CodeNoRunners {
		t.Errorf("no codex: %v", err)
	}
	for _, p := range []RunnerRemoveParams{{Provider: "x"}, {Provider: "claude", Count: -1}} {
		if _, err := RunnerRemove(p).Plan(context.Background()); Code(err) != CodeInvalidArgument {
			t.Errorf("%+v: %v", p, err)
		}
	}
	h := &hostRemove{}
	if err := h.Apply(context.Background(), Plan{}); Code(err) != CodeInvalidArgument {
		t.Errorf("apply without plan: %v", err)
	}
	if _, err := h.ReadBack(context.Background(), Plan{}); Code(err) != CodeInvalidArgument {
		t.Errorf("read back without plan: %v", err)
	}
}

func TestHostRemoveAll(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{}, entry: host.Autostart{Kind: host.KindTask, Name: "Nibfin", Present: true, Current: true}}
	n := newNFFake(t, f)
	side := useSide(t, false)
	n.installed(t, `{"worker":"`+nfWorker+`","user":42,"name":"box","image":"`+nfImage+`","providers":{"claude":{"slots":2}}}`, nfImage)
	running := `{"jobs":[{"provider":"claude","state":"running"}]}`
	n.put(filepath.Join(n.stub, "status"), running)
	n.put(filepath.Join(n.stub, "feed"), running+"\n"+running+`{"jobs":[{"state":"held"}]}`)
	n.put(filepath.Join(n.stub, "leftovers"), "c1\n")
	var events []Event
	ctx := WithProgress(context.Background(), func(e Event) { events = append(events, e) })
	p, r, err := Run(ctx, RunnerRemove(RunnerRemoveParams{Provider: "claude", DeleteLogin: true}), &yes{})
	if err != nil {
		t.Fatalf("remove: %v\n%v", err, r)
	}
	confirmedAll(t, r)
	var ids []string
	for _, s := range p.Steps {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, " ") != "settings service wait stop unit host-key volume:nibfin-home-claude autostart" {
		t.Errorf("plan %v", ids)
	}
	if _, err := os.Stat(n.unitFile()); err == nil {
		t.Error("unit left")
	}
	if _, err := os.Stat(filepath.Join(n.hostDir(), "host-key")); err == nil {
		t.Error("key left")
	}
	if n.settings(t).Total() != 0 || n.settings(t).Worker != nfWorker {
		t.Error("settings not kept with 0 slots")
	}
	if len(side.worker.revoked) != 1 || side.worker.revoked[0] != "hk-1" || f.volumes["claude"] || !hasEvent(f.events, "remove autostart") {
		t.Errorf("revoked %v volumes %v events %v", side.worker.revoked, f.volumes, f.events)
	}
	if pl := n.log(t, "podman.log"); !strings.Contains(pl, "--follow") || !strings.Contains(pl, "rm -f c1") {
		t.Errorf("podman %s", pl)
	}
	waited := false
	for _, e := range events {
		waited = waited || e.ID == "wait" && strings.Contains(e.Message, "waiting for running jobs")
	}
	if !waited {
		t.Errorf("no waiting event: %+v", events)
	}
	if q := side.queries[0]; q.Saved != nfWorker {
		t.Errorf("query %+v", q)
	}

	// Another user's nibfin-host keeps the autostart entry.
	n.installed(t, `{"worker":"`+nfWorker+`","user":42,"name":"box","image":"`+nfImage+`","providers":{"claude":{"slots":1}}}`, nfImage)
	n.put(filepath.Join(n.data, "nibfin", "host", "7", "settings.json"), `{"providers":{"claude":{"slots":1}}}`)
	f.entry.Present = true
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`)
	p, _, err = Run(context.Background(), RunnerRemove(RunnerRemoveParams{Provider: "claude"}), &yes{})
	if _, ok := findID(p.Steps, "autostart"); err != nil || ok {
		t.Errorf("autostart with another user: %v %+v", err, p.Steps)
	}

	// The revoke fails: the rest is read back.
	n.installed(t, `{"worker":"`+nfWorker+`","user":42,"name":"box","image":"`+nfImage+`","providers":{"claude":{"slots":1}}}`, nfImage)
	side.worker.valid["hk-1"] = true
	o := &hostRemove{p: RunnerRemoveParams{Provider: "claude"}, host: n, caller: side.caller, worker: &failingRevoke{side.worker}}
	p, err = o.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	r, err = Finish(context.Background(), o, p, true)
	if Code(err) != CodeWorkerError || r == nil || !o.ReadBackAfterApplyError() {
		t.Errorf("revoke failed: %v %v", err, r)
	}
}

type failingRevoke struct{ *fakeWorkerHost }

func (failingRevoke) Revoke(context.Context, string) error { return Errorf(CodeWorkerError, "down") }

func TestHostLogin(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	n := newNFFake(t, f)
	useSide(t, false)
	n.installed(t, `{"worker":"`+nfWorker+`","user":42,"image":"`+nfImage+`","providers":{"claude":{"slots":1},"scripted":{"slots":1}}}`, nfImage)
	p, r, err := Run(context.Background(), Login(LoginParams{}), &yes{})
	if err != nil {
		t.Fatalf("login: %v %v", err, r)
	}
	for _, s := range p.Steps {
		if strings.Contains(s.ID, "codex") {
			t.Errorf("codex offered: %+v", p.Steps)
		}
	}
	ran := false
	for _, c := range f.calls {
		if c[0] == "run" {
			ran = true
			if !hasArg(c, nfImage) {
				t.Errorf("login check without the nibfin-host image: %v", c)
			}
		}
	}
	if !ran {
		t.Error("no login check")
	}
	if _, err := Login(LoginParams{Provider: "codex"}).Plan(context.Background()); Code(err) != CodeNoRunners {
		t.Errorf("codex: %v", err)
	}
	n.put(filepath.Join(n.hostDir(), "settings.json"), `{"providers":{"scripted":{"slots":1}}}`)
	if _, err := Login(LoginParams{}).Plan(context.Background()); Code(err) != CodeNoRunners {
		t.Errorf("only scripted: %v", err)
	}
	Nibfin.(*fakeSide).callerErr = errors.New("boom")
	if _, err := Login(LoginParams{}).Plan(context.Background()); err == nil {
		t.Error("caller error ignored")
	}
}

func TestHostUpgrade(t *testing.T) {
	ctx := context.Background()
	f := &fakeHost{volumes: map[string]bool{}, loggedIn: map[string]bool{}}
	n := newNFFake(t, f)
	if _, found, err := FindNibfinHost(ctx, nfUser); found || err != nil {
		t.Errorf("no nibfin-host: %v %v", found, err)
	}
	settings := `{"worker":"` + nfWorker + `","user":42,"name":"box","image":"` + nfImage + `","providers":{"scripted":{"slots":1},"claude":{"slots":2,"model":"opus"}},"limits":{"enabled":false}}`
	n.installed(t, settings, nfImage)
	u, found, err := FindNibfinHost(ctx, nfUser)
	if err != nil || !found || u.Worker() != nfWorker || u.Describe() != "fake" {
		t.Fatalf("found %v %v", found, err)
	}
	// Up to date: nothing changes.
	steps, err := u.Plan(ctx, nfImage)
	if err != nil || len(Changes(steps)) != 0 {
		t.Errorf("current: %+v %v", steps, err)
	}
	// A new image: settings, unit and an idle restart.
	running := `{"jobs":[{"provider":"claude","state":"running"}]}`
	n.put(filepath.Join(n.stub, "feed"), running+`{"jobs":[]}`)
	steps, err = u.Plan(ctx, nfImage2)
	if err != nil || len(Changes(steps)) != 3 {
		t.Fatalf("new image: %+v %v", steps, err)
	}
	if ok, err := u.ImagePresent(ctx, nfImage2); !ok || err != nil {
		t.Error("image")
	}
	if err := u.Apply(ctx, Changes(steps)); err != nil {
		t.Fatal(err)
	}
	var checks Checks
	r := Result{}
	if err := u.ReadBack(ctx, &checks, r); err != nil {
		t.Fatalf("read back: %v %+v", err, checks.List(nil))
	}
	s := n.settings(t)
	if s.Image != nfImage2 || s.Slots("scripted") != 1 || s.Providers[1].Model() != "opus" || !s.Has("limits") {
		t.Errorf("settings %s", s.Encode())
	}
	if pl := n.log(t, "podman.log"); !strings.Contains(pl, "--follow") {
		t.Errorf("no idle wait: %s", pl)
	}
	if err := u.Apply(ctx, []Step{{ID: "x"}}); Code(err) != CodeInvalidArgument {
		t.Errorf("unknown step: %v", err)
	}
	if c, err := u.ActionsRunners(ctx); c != 0 || err != nil {
		t.Errorf("runners %d %v", c, err)
	}
	// The read-back sees an image that did not take.
	os.Remove(filepath.Join(n.stub, "active", "nibfin-host-42.service"))
	if err := u.ReadBack(ctx, &Checks{}, Result{}); Code(err) != CodeNotApplied {
		t.Errorf("stopped: %v", err)
	}
	n.put(filepath.Join(n.hostDir(), "settings.json"), "{bad")
	if _, found, err := FindNibfinHost(ctx, nfUser); !found || err == nil {
		t.Errorf("bad settings: %v %v", found, err)
	}
	f.stopped = true
	if _, found, _ := FindNibfinHost(ctx, nfUser); found {
		t.Error("found on a stopped machine")
	}
}

func TestHostLoginFallsBackToActionsRunners(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{},
		slots: map[string]*fakeSlot{"claude-1": {configured: true, unit: true, enabled: true, active: true, name: "h-claude-1", url: "https://github.com/o/r"}}}
	n := newNFFake(t, f)
	useSide(t, false)
	n.installed(t, `{"worker":"`+nfWorker+`","user":42,"image":"`+nfImage+`","providers":{"codex":{"slots":1}}}`, nfImage)
	old := JobImage
	JobImage = func(context.Context, string) (string, error) {
		return "", Errorf(CodeImageUnresolved, "the Jobs' image")
	}
	defer func() { JobImage = old }()
	// claude has Actions runners here but no nibfin-host slot: the
	// earlier rule applies, with the Jobs' image.
	p, _, err := Run(context.Background(), Login(LoginParams{Provider: "claude", Interact: &recInteract{}}), &yes{})
	if _, ok := findID(p.Steps, "login:claude"); !ok || Code(err) != CodeImageUnresolved {
		t.Errorf("claude: %v %+v", err, p.Steps)
	}
	for _, c := range f.calls {
		if hasArg(c, nfImage) {
			t.Errorf("nibfin-host image used: %v", c)
		}
	}
}

func TestHostAddMovesARemovedHost(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true}}
	n := newNFFake(t, f)
	side := useSide(t, false)
	// runner remove took it to 0 slots: settings only, no key, no unit.
	n.put(filepath.Join(n.hostDir(), "settings.json"), `{"worker":"`+nfWorker+`","user":42,"name":"box","image":"`+nfImage+`","providers":{"claude":{"slots":0}}}`)
	side.worker.url = "https://nibfin-77.acme.workers.dev"
	_, r, err := Run(context.Background(), RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1, Org: "acme"}), &yes{})
	if err != nil {
		t.Fatalf("move: %v %v", err, r)
	}
	if s := n.settings(t); s.Worker != side.worker.url || s.Slots("claude") != 1 || len(side.worker.names) != 1 {
		t.Errorf("settings %s check-ins %v", s.Encode(), side.worker.names)
	}
	// With a key left, it is refused.
	n.put(filepath.Join(n.hostDir(), "settings.json"), `{"worker":"`+nfWorker+`","user":42,"name":"box","image":"`+nfImage+`","providers":{"claude":{"slots":0}}}`)
	if _, err := RunnerAdd(RunnerAddParams{Provider: "claude", Count: 1, Org: "acme"}).Plan(context.Background()); Code(err) != CodeInvalidArgument {
		t.Errorf("with a key: %v", err)
	}
}

func TestHostRemoveFeedEndsEarly(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{}, loggedIn: map[string]bool{}}
	n := newNFFake(t, f)
	side := useSide(t, false)
	n.installed(t, `{"worker":"`+nfWorker+`","user":42,"name":"box","image":"`+nfImage+`","providers":{"claude":{"slots":1}}}`, nfImage)
	// The feed ends while a job still runs: nothing is stopped or revoked.
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[{"provider":"claude","state":"running"}]}`)
	n.put(filepath.Join(n.stub, "leftovers"), "c1\n")
	_, r, err := Run(context.Background(), RunnerRemove(RunnerRemoveParams{Provider: "claude"}), &yes{})
	if Code(err) != CodePodmanFailed || !strings.Contains(err.Error(), "ended before running jobs ended") || r == nil {
		t.Fatalf("feed ended: %v", err)
	}
	if len(side.worker.revoked) != 0 || strings.Contains(n.log(t, "systemctl.log"), "stop") || strings.Contains(n.log(t, "podman.log"), "rm -f") {
		t.Errorf("went on after the wait: revoked %v", side.worker.revoked)
	}
	// The rerun, for any provider, finishes the removal.
	n.put(filepath.Join(n.stub, "feed"), `{"jobs":[]}`)
	if _, r, err := Run(context.Background(), RunnerRemove(RunnerRemoveParams{Provider: "codex"}), &yes{}); err != nil {
		t.Fatalf("rerun: %v %v", err, r)
	}
	if _, err := os.Stat(n.unitFile()); err == nil || len(side.worker.revoked) != 1 {
		t.Errorf("rerun left the unit or the key: revoked %v", side.worker.revoked)
	}
	if _, err := RunnerRemove(RunnerRemoveParams{Provider: "claude"}).Plan(context.Background()); Code(err) != CodeNoRunners {
		t.Errorf("finished: %v", err)
	}
	// An empty feed is no answer either.
	n.installed(t, `{"worker":"`+nfWorker+`","user":42,"name":"box","image":"`+nfImage+`","providers":{"claude":{"slots":1}}}`, nfImage)
	n.put(filepath.Join(n.stub, "feed"), "")
	if _, _, err := Run(context.Background(), RunnerRemove(RunnerRemoveParams{Provider: "claude"}), &yes{}); Code(err) != CodePodmanFailed {
		t.Errorf("empty feed: %v", err)
	}
	var lw bytes.Buffer
	l := &limitedWriter{w: &lw, n: 3}
	if k, _ := l.Write([]byte("abcdef")); k != 6 || lw.String() != "abc" {
		t.Errorf("limited %q", lw.String())
	}
}
