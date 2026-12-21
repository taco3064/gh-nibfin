package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/taco3064/gh-nibfin/internal/op"
)

const (
	gh   = "/usr/bin/gh"
	id1  = "11111111-1111-4111-8111-111111111111"
	id2  = "22222222-2222-4222-8222-222222222222"
	user = int64(42)
)

// fixture is a relay over a temporary host directory with a fake gh.
type fixture struct {
	t     *testing.T
	r     *Relay
	dir   string
	owner func(context.Context) (string, int64, error)
	// answers maps the space-joined argv (without gh's path) to its output;
	// a prefix match is used when there is no exact one.
	answers map[string]Run
	calls   []string
	now     time.Time
	log     bytes.Buffer
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "commands"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"user":42,"providers":{"scripted":{"slots":1},"claude":{"slots":2}}}`), 0o600)
	f := &fixture{t: t, dir: dir, answers: map[string]Run{}, now: time.Now()}
	f.owner = func(context.Context) (string, int64, error) { return "octo", user, nil }
	f.r = &Relay{User: user, Dir: dir, GH: gh,
		Owner: func(ctx context.Context) (string, int64, error) { return f.owner(ctx) },
		Now:   func() time.Time { return f.now },
		Log:   &f.log,
		Exec: func(_ context.Context, argv []string) (Run, error) {
			if argv[0] != gh {
				t.Errorf("runs %q, not gh", argv[0])
			}
			line := strings.Join(argv[1:], " ")
			f.calls = append(f.calls, line)
			if a, ok := f.answers[line]; ok {
				return a, nil
			}
			t.Errorf("unexpected command line %q", line)
			return Run{Exit: 1}, nil
		}}
	return f
}

func (f *fixture) request(id, body string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, "commands", id+".json"), []byte(body), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) ask(id, command, value, mode string) {
	f.t.Helper()
	f.request(id, `{"id":"`+id+`","command":"`+command+`","value":`+value+`,"mode":"`+mode+`","connection":"x"}`)
}

func (f *fixture) serve() {
	f.t.Helper()
	if err := f.r.Serve(context.Background()); err != nil {
		f.t.Fatalf("Serve: %v", err)
	}
}

func (f *fixture) result(id string) Result {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, "commands", id+".result.json"))
	if err != nil {
		f.t.Fatalf("no result for %s: %v", id, err)
	}
	var r Result
	if err := json.Unmarshal(b, &r); err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *fixture) noResult(id string) {
	f.t.Helper()
	if _, err := os.Stat(filepath.Join(f.dir, "commands", id+".result.json")); err == nil {
		f.t.Errorf("%s has a result", id)
	}
}

func out(s string) Run { return Run{Stdout: []byte(s)} }

const planDone = `{"plan":{"operation":"station add","steps":[]},"result":{"jobs":3,"installations":[10]}}`

func TestCommandLines(t *testing.T) {
	for _, tc := range []struct {
		command, value, mode string
		want                 []string
	}{
		{"jobs", `3`, "plan", []string{"nibfin station add claude --jobs 3 --no-prompt --json"}},
		{"jobs", `"auto"`, "apply", []string{"nibfin station add claude --jobs auto --no-prompt --json --yes"}},
		{"remove_provider", `"claude"`, "plan", []string{"nibfin station remove claude --json"}},
		{"remove_provider", `"claude"`, "apply", []string{"nibfin station remove claude --json --yes"}},
	} {
		f := newFixture(t)
		for _, w := range tc.want {
			f.answers[w] = out(planDone)
		}
		f.ask(id1, tc.command, tc.value, tc.mode)
		f.serve()
		if r := f.result(id1); r.State != StateDone || string(r.Output) != planDone {
			t.Errorf("%s %s %s: %+v", tc.command, tc.value, tc.mode, r)
		}
		if strings.Join(f.calls, "|") != strings.Join(tc.want, "|") {
			t.Errorf("%s %s %s ran %v, want %v", tc.command, tc.value, tc.mode, f.calls, tc.want)
		}
	}
}

func TestUpgrade(t *testing.T) {
	f := newFixture(t)
	f.answers["extension upgrade nibfin --dry-run"] = Run{Tail: "\n[nibfin]: would have upgraded from v1 to v2\n"}
	f.answers["nibfin upgrade --json"] = out(planDone)
	f.ask(id1, "upgrade", `null`, "plan")
	f.serve()
	r := f.result(id1)
	if r.State != StateDone || !strings.Contains(r.Message, "current version") || !strings.Contains(string(r.Output), `"extension":"[nibfin]: would have upgraded from v1 to v2"`) || !strings.Contains(string(r.Output), `"upgrade":{"plan"`) {
		t.Errorf("plan: %+v", r)
	}
	if strings.Join(f.calls, "|") != "extension upgrade nibfin --dry-run|nibfin upgrade --json" {
		t.Errorf("plan ran %v", f.calls)
	}

	f = newFixture(t)
	f.answers["extension upgrade nibfin"] = Run{Tail: "✓ Successfully checked extension upgrades"}
	f.answers["nibfin upgrade --json --yes"] = out(planDone)
	f.ask(id1, "upgrade", `null`, "apply")
	f.serve()
	if r := f.result(id1); r.State != StateDone || r.Message != "" {
		t.Errorf("apply: %+v", r)
	}
	if strings.Join(f.calls, "|") != "extension upgrade nibfin|nibfin upgrade --json --yes" {
		t.Errorf("apply ran %v", f.calls)
	}

	// An extension upgrade that fails stops before gh nibfin upgrade.
	f = newFixture(t)
	f.answers["extension upgrade nibfin"] = Run{Exit: 1, Tail: "HTTP 500"}
	f.ask(id1, "upgrade", `null`, "apply")
	f.serve()
	if r := f.result(id1); r.State != StateFailed || r.Code != CodeExtensionUpgrade || r.Message != "HTTP 500" || len(f.calls) != 1 {
		t.Errorf("extension failure: %+v %v", r, f.calls)
	}
}

func TestMapping(t *testing.T) {
	jobs := "nibfin station add claude --jobs 2 --no-prompt --json"
	for _, tc := range []struct {
		name, command, value, mode, line, printed string
		exit                                      int
		state, code, cmd                          string
	}{
		{"preview", "jobs", `2`, "plan", jobs, `{"code":"confirmation_required","message":"m","plan":{"steps":[]}}`, 1, StateDone, "", ""},
		{"confirmation on apply", "jobs", `2`, "apply", jobs + " --yes", `{"code":"confirmation_required","message":"m"}`, 1, StateFailed, "confirmation_required", ""},
		{"authorization", "jobs", `2`, "plan", jobs, `{"code":"auth_unavailable","message":"authorize","command":"gh nibfin station add claude"}`, 1, StateAuthNeeded, "auth_unavailable", "gh nibfin station add claude"},
		{"authorization without a command", "jobs", `2`, "plan", jobs, `{"code":"auth_unavailable","message":"authorize"}`, 1, StateAuthNeeded, "auth_unavailable", "gh nibfin setup"},
		{"login", "jobs", `2`, "plan", jobs, `{"code":"login_needed","message":"log in","command":"gh nibfin station add claude"}`, 1, StateLoginNeeded, "login_needed", "gh nibfin station add claude"},
		{"another code", "jobs", `2`, "apply", jobs + " --yes", `{"code":"station_install_failed","message":"linger","command":"sudo loginctl enable-linger $USER"}`, 1, StateFailed, "station_install_failed", "sudo loginctl enable-linger $USER"},
		{"no object", "jobs", `2`, "apply", jobs + " --yes", `not json`, 2, StateFailed, CodeRelayFailed, ""},
		{"nothing printed", "jobs", `2`, "apply", jobs + " --yes", ``, 0, StateFailed, CodeRelayFailed, ""},
		{"provider already gone", "remove_provider", `"claude"`, "apply", "nibfin station remove claude --json --yes", `{"code":"no_stations","message":"no claude on the station on fake"}`, 1, StateDone, "no_stations", ""},
		{"no stations elsewhere", "jobs", `2`, "apply", jobs + " --yes", `{"code":"no_stations","message":"no nibfin-host"}`, 1, StateFailed, "no_stations", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.answers[tc.line] = Run{Stdout: []byte(tc.printed), Exit: tc.exit}
			f.ask(id1, tc.command, tc.value, tc.mode)
			f.serve()
			r := f.result(id1)
			if r.State != tc.state || r.Code != tc.code || r.Command != tc.cmd {
				t.Errorf("result %+v", r)
			}
			if tc.state != StateFailed || tc.code != CodeRelayFailed {
				if strings.Contains(tc.printed, "{") && string(r.Output) != tc.printed {
					t.Errorf("output %s", r.Output)
				}
			}
			if tc.code == CodeRelayFailed && strings.Contains(r.Message, tc.printed) && tc.printed != "" {
				t.Errorf("message copies the child's output: %s", r.Message)
			}
		})
	}
}

func TestValidation(t *testing.T) {
	long := `{"id":"` + id1 + `","command":"upgrade","value":null,"mode":"plan","pad":"` + strings.Repeat("x", 70<<10) + `"}`
	for name, body := range map[string]string{
		"unknown command":      `{"id":"` + id1 + `","command":"shell","value":null,"mode":"plan"}`,
		"upgrade with a value": `{"id":"` + id1 + `","command":"upgrade","value":1,"mode":"plan"}`,
		"jobs 0":               `{"id":"` + id1 + `","command":"jobs","value":0,"mode":"plan"}`,
		"jobs 65":              `{"id":"` + id1 + `","command":"jobs","value":65,"mode":"plan"}`,
		"jobs text":            `{"id":"` + id1 + `","command":"jobs","value":"5","mode":"plan"}`,
		"jobs float":           `{"id":"` + id1 + `","command":"jobs","value":1.5,"mode":"plan"}`,
		"jobs injection":       `{"id":"` + id1 + `","command":"jobs","value":"auto --yes","mode":"plan"}`,
		"provider other":       `{"id":"` + id1 + `","command":"remove_provider","value":"scripted","mode":"plan"}`,
		"provider flag":        `{"id":"` + id1 + `","command":"remove_provider","value":"--yes","mode":"plan"}`,
		"installation 0":       `{"id":"` + id1 + `","command":"serve_installation","value":0,"mode":"plan"}`,
		"installation text":    `{"id":"` + id1 + `","command":"serve_installation","value":"7","mode":"plan"}`,
		"other mode":           `{"id":"` + id1 + `","command":"upgrade","value":null,"mode":"force"}`,
		"other id":             `{"id":"` + id2 + `","command":"upgrade","value":null,"mode":"plan"}`,
		"unknown field":        `{"id":"` + id1 + `","command":"upgrade","value":null,"mode":"plan","argv":["x"]}`,
		"trailing data":        `{"id":"` + id1 + `","command":"upgrade","value":null,"mode":"plan"} {}`,
		"not an object":        `[1]`,
		"over 64 KiB":          long,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.request(id1, body)
			f.serve()
			if r := f.result(id1); r.State != StateRefused || r.Code != CodeInvalidArgument {
				t.Errorf("result %+v", r)
			}
			if len(f.calls) != 0 {
				t.Errorf("ran %v", f.calls)
			}
		})
	}
}

func TestExpired(t *testing.T) {
	f := newFixture(t)
	f.ask(id1, "upgrade", `null`, "apply")
	f.now = f.now.Add(25 * time.Hour)
	f.serve()
	if r := f.result(id1); r.State != StateRefused || r.Code != CodeExpired || len(f.calls) != 0 {
		t.Errorf("result %+v %v", r, f.calls)
	}
}

func TestOwnerCheck(t *testing.T) {
	for _, tc := range []struct {
		name  string
		owner func(context.Context) (string, int64, error)
		state string
		code  string
		cmd   string
	}{
		{"another account", func(context.Context) (string, int64, error) { return "mallory", 7, nil }, StateRefused, CodeNotStationOwner, ""},
		{"no login", func(context.Context) (string, int64, error) {
			return "", 0, op.Errorf(op.CodeAuthUnavailable, "no token")
		}, StateAuthNeeded, CodeAuthUnavailable, "gh auth login"},
		{"GitHub failing", func(context.Context) (string, int64, error) {
			return "", 0, op.Errorf(op.CodeGitHubAPIFailed, "read the gh account: HTTP 502")
		}, StateFailed, op.CodeGitHubAPIFailed, ""},
		{"cancelled", func(context.Context) (string, int64, error) { return "", 0, op.Errorf(op.CodeCancelled, "cancelled") }, StateFailed, op.CodeCancelled, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.owner = tc.owner
			f.ask(id1, "upgrade", `null`, "apply")
			f.request(id2, `garbage`)
			f.serve()
			for _, id := range []string{id1, id2} {
				if r := f.result(id); r.State != tc.state || r.Code != tc.code || r.Command != tc.cmd {
					t.Errorf("%s: %+v", id, r)
				}
			}
			if len(f.calls) != 0 {
				t.Errorf("ran %v", f.calls)
			}
		})
	}
	f := newFixture(t)
	f.owner = func(context.Context) (string, int64, error) { return "mallory", 7, nil }
	f.ask(id1, "upgrade", `null`, "apply")
	f.serve()
	if m := f.result(id1).Message; !strings.Contains(m, "mallory") || !strings.Contains(m, "42") {
		t.Errorf("message %q names neither account", m)
	}
}

func TestSkipsAndOrder(t *testing.T) {
	f := newFixture(t)
	// A request with a result is not run again; other names are not requests.
	f.ask(id1, "jobs", `2`, "apply")
	os.WriteFile(filepath.Join(f.dir, "commands", id1+".result.json"), []byte(`{"state":"done"}`), 0o600)
	os.WriteFile(filepath.Join(f.dir, "commands", id2+".json.tmp"), []byte(`{}`), 0o600)
	os.WriteFile(filepath.Join(f.dir, "commands", "runner.json"), []byte(`{"version":"x"}`), 0o600)
	os.WriteFile(filepath.Join(f.dir, "commands", ".hidden.json"), []byte(`{}`), 0o600)
	asked := 0
	f.owner = func(context.Context) (string, int64, error) { asked++; return "octo", user, nil }
	f.serve()
	if len(f.calls) != 0 || asked != 0 {
		t.Errorf("ran %v, asked %d", f.calls, asked)
	}
	if r := f.result(id1); r.State != StateDone || r.Output != nil {
		t.Errorf("result was rewritten: %+v", r)
	}

	// Oldest first; nothing is read from GitHub when nothing is left.
	g := newFixture(t)
	g.answers["nibfin station remove claude --json"] = out(planDone)
	g.answers["nibfin station remove claude --json --yes"] = out(planDone)
	g.ask(id2, "remove_provider", `"claude"`, "plan")
	g.ask(id1, "remove_provider", `"claude"`, "apply")
	old := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(g.dir, "commands", id2+".json"), old, old)
	g.serve()
	if strings.Join(g.calls, "|") != "nibfin station remove claude --json|nibfin station remove claude --json --yes" {
		t.Errorf("order %v", g.calls)
	}
	g.calls = nil
	g.serve()
	if len(g.calls) != 0 {
		t.Errorf("second run ran %v", g.calls)
	}
	// The request is never touched, and no temporary file is left.
	entries, _ := os.ReadDir(filepath.Join(g.dir, "commands"))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("left %s", e.Name())
		}
	}
	if _, err := os.Stat(filepath.Join(g.dir, "commands", id1+".json")); err != nil {
		t.Error("the request was deleted")
	}
	info, _ := os.Stat(filepath.Join(g.dir, "commands", id1+".result.json"))
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
}

// A request that arrives while the relay runs is handled by the same run.
func TestRescan(t *testing.T) {
	f := newFixture(t)
	f.answers["nibfin station remove claude --json"] = out(planDone)
	f.answers["nibfin station remove claude --json --yes"] = out(planDone)
	f.ask(id1, "remove_provider", `"claude"`, "plan")
	inner := f.r.Exec
	f.r.Exec = func(ctx context.Context, argv []string) (Run, error) {
		if len(f.calls) == 0 {
			f.ask(id2, "remove_provider", `"claude"`, "apply")
		}
		return inner(ctx, argv)
	}
	f.serve()
	f.result(id1)
	f.result(id2)
}

func TestTrimsOverlongResults(t *testing.T) {
	f := newFixture(t)
	big := `{"plan":{"steps":[]},"result":{"pad":"` + strings.Repeat("x", 70<<10) + `"}}`
	f.answers["nibfin station remove claude --json"] = out(big)
	f.ask(id1, "remove_provider", `"claude"`, "plan")
	f.serve()
	b, _ := os.ReadFile(filepath.Join(f.dir, "commands", id1+".result.json"))
	r := f.result(id1)
	if len(b) > 64<<10 || r.State != StateDone || r.Output != nil || !strings.Contains(r.Message, "left out") {
		t.Errorf("%d bytes: %+v", len(b), r)
	}
}

func TestServeInstallation(t *testing.T) {
	step := func(id, detail string) string {
		return `{"id":"` + id + `","action":"register host","target":"box","detail":"` + detail + `","noChange":false,"afterStart":false}`
	}
	worker := "https://w.example"
	old := op.Nibfin
	op.Nibfin = workerOnly{worker}
	t.Cleanup(func() { op.Nibfin = old })
	d10 := "in installation 10 with the Nibfin Worker " + worker + "; the key is kept in /h/42/host-key (mode 0600) only"
	d11 := "in installation 11 with the Nibfin Worker " + worker + "; the key is kept in /h/42/host-keys/x (mode 0600) only"
	plan := func(steps ...string) string {
		return `{"operation":"station add","steps":[` + strings.Join(steps, ",") + `]}`
	}
	served := func(ids string) string { return `{"installations":[` + ids + `]}` }
	add := "nibfin station add claude --no-prompt --json"
	for _, tc := range []struct {
		name, mode string
		answers    map[string]string
		state      string
		code       string
		calls      int
	}{
		{"planned", "plan", map[string]string{add: `{"code":"confirmation_required","message":"m","plan":` + plan(step("host-key", d10), step("host-key:11", d11)) + `}`}, StateDone, "", 1},
		{"absent", "plan", map[string]string{add: `{"plan":` + plan(step("host-key", d10)) + `,"result":` + served("10") + `}`}, StateRefused, CodeNotServed, 1},
		{"hosting only", "plan", map[string]string{add: `{"plan":` + plan(step("host-key", d10)) + `,"result":` + served("10,11") + `}`}, StateRefused, CodeNotServed, 1},
		{"needs authorization", "plan", map[string]string{add: `{"code":"auth_unavailable","message":"m","command":"gh nibfin station add claude"}`}, StateAuthNeeded, "auth_unavailable", 1},
		{"applied", "apply", map[string]string{
			add:            `{"code":"confirmation_required","message":"m","plan":` + plan(step("host-key:11", d11)) + `}`,
			add + " --yes": `{"plan":` + plan(step("host-key:11", d11)) + `,"result":` + served("10,11") + `}`}, StateDone, "", 2},
		{"absent in apply", "apply", map[string]string{add: `{"plan":` + plan() + `,"result":` + served("10") + `}`}, StateRefused, CodeNotServed, 1},
		{"not served after apply", "apply", map[string]string{
			add:            `{"code":"confirmation_required","message":"m","plan":` + plan(step("host-key:11", d11)) + `}`,
			add + " --yes": `{"plan":` + plan(step("host-key:11", d11)) + `,"result":` + served("10") + `}`}, StateFailed, CodeNotServed, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.answers = map[string]Run{}
			for line, printed := range tc.answers {
				f.answers[line] = out(printed)
			}
			f.ask(id1, "serve_installation", `11`, tc.mode)
			f.serve()
			if r := f.result(id1); r.State != tc.state || r.Code != tc.code || len(f.calls) != tc.calls {
				t.Errorf("result %+v, calls %v", r, f.calls)
			}
		})
	}
}

type workerOnly struct{ url string }

func (workerOnly) Caller(context.Context) (op.Caller, error) {
	return op.Caller{}, errors.New("unused")
}
func (workerOnly) Image(context.Context) (string, error) { return "", errors.New("unused") }
func (w workerOnly) WorkerURL() string                   { return w.url }
func (workerOnly) Installations(context.Context, op.AuthIO) ([]op.Installation, error) {
	return nil, nil
}
func (workerOnly) ReadExclusion(context.Context, op.AuthIO, string, int) (op.Exclusion, error) {
	return op.Exclusion{}, nil
}
func (workerOnly) AnswerExclusion(context.Context, op.AuthIO, op.ExclusionReply) (op.ExclusionAnswered, error) {
	return op.ExclusionAnswered{}, nil
}
func (workerOnly) RegisterHost(context.Context, op.AuthIO, int64, string) (string, error) {
	return "", nil
}
func (workerOnly) RegisterHostWithCode(context.Context, int64, string, string) (string, error) {
	return "", nil
}
func (workerOnly) KeyValid(context.Context, int64, string) (bool, error) { return false, nil }
func (workerOnly) RevokeSelf(context.Context, int64, string) error       { return nil }

func TestStationWithoutAProvider(t *testing.T) {
	f := newFixture(t)
	os.WriteFile(filepath.Join(f.dir, "settings.json"), []byte(`{"user":42,"providers":{"scripted":{"slots":1}}}`), 0o600)
	f.ask(id1, "jobs", `2`, "plan")
	f.ask(id2, "serve_installation", `5`, "plan")
	f.serve()
	for _, id := range []string{id1, id2} {
		if r := f.result(id); r.State != StateRefused || r.Code != CodeNoStations {
			t.Errorf("%s: %+v", id, r)
		}
	}
	os.Remove(filepath.Join(f.dir, "settings.json"))
	f.ask("33333333-3333-4333-8333-333333333333", "jobs", `2`, "plan")
	f.serve()
	if r := f.result("33333333-3333-4333-8333-333333333333"); r.Code != CodeNoStations {
		t.Errorf("no settings: %+v", r)
	}
}

func TestExecFailureAndMissingDirectory(t *testing.T) {
	f := newFixture(t)
	f.r.Exec = func(context.Context, []string) (Run, error) { return Run{}, errors.New("no such file") }
	f.ask(id1, "jobs", `2`, "plan")
	f.ask(id2, "upgrade", `null`, "plan")
	f.serve()
	if r := f.result(id1); r.Code != CodeRelayFailed {
		t.Errorf("%+v", r)
	}
	if r := f.result(id2); r.Code != CodeExtensionUpgrade {
		t.Errorf("%+v", r)
	}
	// A host directory without commands/ has nothing to do.
	g := &Relay{Dir: filepath.Join(t.TempDir(), "none")}
	if err := g.Serve(context.Background()); err != nil {
		t.Error(err)
	}
}

func TestExecChildAndHostDir(t *testing.T) {
	run, err := execChild(context.Background(), []string{"sh", "-c", `echo '{"a":1}'; echo err >&2; exit 3`})
	if err != nil || run.Exit != 3 || strings.TrimSpace(string(run.Stdout)) != `{"a":1}` || !strings.Contains(run.Tail, "err") {
		t.Errorf("%+v %v", run, err)
	}
	if _, err := execChild(context.Background(), []string{"/nonexistent/gh"}); err == nil {
		t.Error("a missing program is an error")
	}
	t.Setenv("XDG_DATA_HOME", "/data")
	t.Setenv("NIBFIN_PROFILE", "")
	if d, _ := HostDir(42); d != "/data/nibfin/host/42" {
		t.Error(d)
	}
	t.Setenv("NIBFIN_PROFILE", "stg")
	if d, _ := HostDir(42); d != "/data/nibfin/host/42-stg" {
		t.Error(d)
	}
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("HOME", "/home/u")
	if d, _ := HostDir(42); d != "/home/u/.local/share/nibfin/host/42-stg" {
		t.Error(d)
	}
	if got := trim("héllo wörld", 5); strings.ToValidUTF8(got, "") != got {
		t.Errorf("trim cut a rune: %q", got)
	}
	if trimEnd("héllo", 2) != "h" {
		t.Error("trimEnd")
	}
}

// Codex is no longer a provider: its removal is refused before any command
// runs, and a station that has only a codex provider has no station add to run.
func TestCodexIsRefused(t *testing.T) {
	f := newFixture(t)
	f.ask(id1, "remove_provider", `"codex"`, "apply")
	f.serve()
	if r := f.result(id1); r.State != StateRefused || r.Code != "invalid_argument" || len(f.calls) != 0 {
		t.Errorf("result %+v, calls %v", r, f.calls)
	}
	os.WriteFile(filepath.Join(f.dir, "settings.json"), []byte(`{"user":42,"providers":{"codex":{"slots":2}}}`), 0o600)
	f.ask(id2, "jobs", `3`, "plan")
	f.serve()
	if r := f.result(id2); r.State != StateRefused || r.Code != "no_stations" || len(f.calls) != 0 {
		t.Errorf("result %+v, calls %v", r, f.calls)
	}
}
