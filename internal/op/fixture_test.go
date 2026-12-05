package op

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/runners"
)

// The fake runner host and GitHub: the host scripts of nibfin-host's host
// items, and the Actions runners that status and upgrade still read.

// fakeSlot is one Actions runner slot on the fake runner host.
type fakeSlot struct {
	configured, unit, enabled, active bool
	name, url                         string
	// env is the NIBFIN_PROVIDER value of its .env.
	env string
	// oldUnit marks a unit file that differs from unitText; job a running
	// Runner.Worker (see runner_upgrade_test.go).
	oldUnit, job bool
}

type shellCall struct {
	script string
	args   []string
}

const (
	slotDir = "/home/u/.local/share/nibfin/runners"
	unitDir = "/home/u/.config/systemd/user"
	// defaultProbe is a Linux host with every controller delegated.
	defaultProbe = "node my.host_01\nmachine 0123abcd\nlinger 0\ncgroup cpuset cpu io memory pids\nmemkb 16000000\n"
)

var scriptNames = map[string]string{
	runners.ListScript:     "list",
	runners.HostReadScript: "hosts",
	probeScript:            "probe",
	lingerScript:           "linger",
	unitDirScript:          "unitdir",
	slotSpecScript:         "spec",
	slotUpgradeScript:      "upgrade",
}

// shellHelper is the child of a fake Shell: it saves its stdin to
// HELPER_STDIN_SAVE and checks it against HELPER_STDIN_SHA when set, prints
// HELPER_STDOUT (base64) and HELPER_STDERR and exits with HELPER_EXIT.
func shellHelper() {
	if save := os.Getenv("HELPER_STDIN_SAVE"); save != "" {
		in, _ := io.ReadAll(os.Stdin)
		os.WriteFile(save, in, 0o600)
	}
	if want := os.Getenv("HELPER_STDIN_SHA"); want != "" {
		in, _ := io.ReadAll(os.Stdin)
		sum := sha256.Sum256(in)
		if hex.EncodeToString(sum[:]) != want {
			fmt.Fprint(os.Stderr, "unexpected stdin")
			os.Exit(3)
		}
	}
	out, _ := base64.StdEncoding.DecodeString(os.Getenv("HELPER_STDOUT"))
	os.Stdout.Write(out)
	fmt.Fprint(os.Stderr, os.Getenv("HELPER_STDERR"))
	exit, _ := strconv.Atoi(os.Getenv("HELPER_EXIT"))
	os.Exit(exit)
}

func (f *fakeHost) Local() bool { return !f.vm }
func (f *fakeHost) WSL() bool   { return f.wsl }

func shaHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (f *fakeHost) listing() string {
	b := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	out := "dirs " + b(slotDir) + " " + b(unitDir) + "\n"
	for name, s := range f.slots {
		r := "-"
		if s.configured {
			r = "b64:" + b(fmt.Sprintf(`{"AgentName":%q,"GitHubUrl":%q}`, s.name, s.url))
		}
		u, e, a := "0", "disabled", "inactive"
		if s.unit {
			u = "1"
		}
		if s.enabled {
			e = "enabled"
		}
		if s.active {
			a = "active"
		}
		out += fmt.Sprintf("slot %s %s %s %s %s\n", name, r, u, e, a)
	}
	return out
}

// hostListing is what HostReadScript prints: the layout and the lines of
// hostLines, none by default.
func (f *fakeHost) hostListing() string {
	b := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	return "dirs " + b("/h") + " " + b("/q") + " " + b("/run/user/1000") + " 1 active\n" + strings.Join(f.hostLines, "")
}

func flag(args []string, name string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// Shell simulates the runner-host scripts. Their effect on the fake host
// happens when the command is built.
func (f *fakeHost) Shell(ctx context.Context, script string, args ...string) *exec.Cmd {
	name, ok := scriptNames[script]
	if !ok {
		name = "unknown"
	}
	f.shells = append(f.shells, shellCall{name, args})
	stdout, stdinSHA := "", ""
	exit := f.shellExit[name]
	slot := ""
	if len(args) > 0 {
		slot = strings.TrimPrefix(args[0], slotDir+"/")
	}
	switch name {
	case "list":
		stdout = f.listing()
	case "hosts":
		stdout = f.hostListing()
	case "probe":
		stdout = f.probe
		if stdout == "" {
			stdout = defaultProbe
		}
	case "linger":
		f.events = append(f.events, "linger")
		f.linger = true
	case "unitdir":
		f.events = append(f.events, "unitdir "+args[0])
	case "spec", "upgrade":
		stdout, stdinSHA = f.upgradeShell(name, slot, args, exit)
	}
	if out, ok := f.shellOut[name]; ok {
		stdout = out
	}
	c := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLoginHelper$")
	c.Env = append(os.Environ(), "GO_WANT_LOGIN_HELPER=1", "HELPER_MODE=shell",
		"HELPER_STDOUT="+base64.StdEncoding.EncodeToString([]byte(stdout)),
		"HELPER_STDERR="+f.shellErr[name], "HELPER_EXIT="+strconv.Itoa(exit), "HELPER_STDIN_SHA="+stdinSHA)
	return c
}

// fakeReg is a runner registration on the fake GitHub.
type fakeReg struct {
	ghRunner
	repo string
}

type fakeRunnerAPI struct {
	host *fakeHost
	user int64
	// listErr fails ListRunners; busy marks runners busy by name.
	listErr error
	busy    map[string]bool
	err     error
	// regs, when set, are the registrations instead of one per configured
	// slot.
	regs []*fakeReg
	// lists counts ListRunners per repository.
	lists map[string]int
	// setErr fails SetCustomLabels (see runner_upgrade_test.go).
	setErr error

	perms    *repoPerms
	permsErr error
}

func (g *fakeRunnerAPI) User(context.Context) (ghUser, error) {
	return ghUser{ID: g.user, Login: "alice"}, g.err
}

func (g *fakeRunnerAPI) RepoPermissions(context.Context, string) (repoPerms, error) {
	if g.perms == nil {
		return repoPerms{Admin: true, Push: true}, g.permsErr
	}
	return *g.perms, g.permsErr
}

func (g *fakeRunnerAPI) ListRunners(_ context.Context, repo string) ([]ghRunner, error) {
	if g.listErr != nil {
		return nil, g.listErr
	}
	if g.lists == nil {
		g.lists = map[string]int{}
	}
	g.lists[repo]++
	var out []ghRunner
	if g.regs != nil {
		for _, r := range g.regs {
			if r.repo == repo {
				out = append(out, r.ghRunner)
			}
		}
		return out, nil
	}
	for _, s := range g.host.slots {
		if s.configured {
			out = append(out, ghRunner{Name: strings.ToUpper(s.name), Status: "online", Busy: g.busy[s.name]})
		}
	}
	return out, nil
}

type runnerFixture struct {
	host *fakeHost
	gh   *fakeRunnerAPI
	// hosts records the hosts newGitHub was asked for.
	hosts *[]string
}

// useRunnerHost installs the fake host and the fake GitHub.
func useRunnerHost(t *testing.T, f *fakeHost) runnerFixture {
	t.Helper()
	useHost(t, f)
	gh := &fakeRunnerAPI{host: f, user: 42}
	hosts := &[]string{}
	old := newGitHub
	t.Cleanup(func() { newGitHub = old })
	newGitHub = func(host string) (github, error) { *hosts = append(*hosts, host); return gh, nil }
	return runnerFixture{f, gh, hosts}
}

type yes struct{ plans []Plan }

func (y *yes) Confirm(p Plan) (bool, error) { y.plans = append(y.plans, p); return true, nil }

// items maps the read-back items of r by id.
func items(t *testing.T, r Result) map[string]Check {
	t.Helper()
	m := map[string]Check{}
	for _, c := range r[ResultItems].([]Check) {
		m[c.ID] = c
	}
	return m
}

// hostErr is a host error of the given kind.
type hostErr struct{ kind error }

func (e *hostErr) Error() string { return e.kind.Error() + ": details" }
func (e *hostErr) Unwrap() error { return e.kind }

func (g *fakeRunnerAPI) reg(repo string, id int64) *fakeReg {
	for _, r := range g.regs {
		if r.repo == repo && r.ID == id {
			return r
		}
	}
	return nil
}

// hostName is the name of a slot's Actions runner on the default probe's
// host, in the form without the GitHub User ID.
func hostName(slot string) string {
	return "my-host-01-" + shaHex("gh-nibfin runner\n0123abcd")[:8] + "-" + slot
}

// newName is the same with the User ID 42 in the name.
func newName(slot string) string {
	return "my-host-01-" + shaHex("gh-nibfin runner\n0123abcd")[:8] + "-u42-" + slot
}

func labelled(custom ...string) []ghLabel {
	ls := []ghLabel{{"self-hosted", "read-only"}, {"Linux", "read-only"}, {"X64", "read-only"}}
	for _, c := range custom {
		ls = append(ls, ghLabel{c, "custom"})
	}
	return ls
}

func reg(id int64, name, repo string, busy bool) *fakeReg {
	return &fakeReg{ghRunner{ID: id, Name: name, Status: "online", Busy: busy, Labels: labelled("nibfin", "nibfin-42-claude")}, repo}
}

func done(name, url string) *fakeSlot {
	return &fakeSlot{configured: true, unit: true, enabled: true, active: true, name: name, url: url}
}

func resultJSON(t *testing.T, r Result) map[string]any {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// rewrite sends every request to the test server.
type rewrite struct{ u *url.URL }

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = r.u.Scheme, r.u.Host
	return http.DefaultTransport.RoundTrip(req)
}

// TestFakeWorker is the body of the fake Runner.Worker processes of
// TestUpgradeScriptsUnderSh: a copy of the test binary that sleeps.
func TestFakeWorker(t *testing.T) {
	d, err := time.ParseDuration(os.Getenv("GO_WANT_FAKE_WORKER"))
	if err != nil {
		t.Skip("not a fake worker")
	}
	time.Sleep(d)
}
