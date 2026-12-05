package op

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// The cgroup advice names only nibfin-host's limits setting, and the memory
// advice counts Runner slots.
func TestHostAdvice(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true},
		probe: strings.Replace(defaultProbe, "cgroup cpuset cpu io memory pids", "cgroup memory pids", 1)}
	n := newNFFake(t, f)
	useSide(t, true).worker.valid = map[string]bool{}
	p, err := claudeAdd().Plan(context.Background())
	if err != nil || len(p.Notes) != 1 {
		t.Fatalf("plan: %v %q", err, p.Notes)
	}
	last := p.Notes[0]
	if !strings.Contains(last, "cpu are not delegated") || !strings.Contains(last, "Delegate=cpu cpuset io memory pids") ||
		!strings.Contains(last, `"limits": {"enabled": false} in `) || !strings.Contains(last, "settings.json") || strings.Contains(last, "NIBFIN_CONTAINER_LIMITS") {
		t.Errorf("advice = %q", last)
	}
	f.vm, f.wsl, f.probe = true, true, strings.Replace(defaultProbe, "memkb 16000000", "memkb 8000000", 1)
	n.linger = false
	p, err = RunnerAdd(RunnerAddParams{Provider: "claude", Count: 4}).Plan(context.Background())
	if err != nil || len(p.Notes) != 1 || !strings.Contains(p.Notes[0], `%UserProfile%\.wslconfig, leaving at least 12 GB for 4 Runner slots (3 GB each)`) ||
		!strings.Contains(p.Notes[0], "the VM has 7.6 GB, below that minimum") || !strings.Contains(p.Notes[0], "wsl --shutdown") || strings.Contains(p.Notes[0], "NIBFIN_") {
		t.Errorf("WSL advice: %v %q", err, p.Notes)
	}
	if got := wslMemoryAdvice(hostProbe{memKB: 32 << 20}, 2); !strings.HasSuffix(got, "; the VM has 32.0 GB") {
		t.Errorf("enough memory: %q", got)
	}
	if got := cgroupAdvice(hostProbe{}, "x"); !strings.HasPrefix(got, "the delegated cgroup controllers cannot be read") {
		t.Errorf("unreadable: %q", got)
	}
}

func TestOutputTailBounds(t *testing.T) {
	if got := outputTail(" \n\n"); got != "" {
		t.Errorf("blank = %q", got)
	}
	if got := outputTail("a\r\nb\n"); got != "a | b" {
		t.Errorf("short = %q", got)
	}
	long := strings.Repeat("é", childTailBytes) + "END"
	got := outputTail(long)
	if !strings.HasPrefix(got, childCutMark) || !strings.HasSuffix(got, "END") || !utf8.ValidString(got) ||
		len(got) > childTailBytes+len(childCutMark) {
		t.Errorf("long line kept %d bytes: valid=%v", len(got), utf8.ValidString(got))
	}
	many := strings.Repeat(strings.Repeat("y", 300)+"\n", 10)
	if got := outputTail(many); !strings.HasPrefix(got, childCutMark) || len(got) > childTailBytes+len(childCutMark) {
		t.Errorf("bytes cap: %d", len(got))
	}
}

// A failed host script keeps the child's exit status and output, and a
// failed podman machine ssh is podman_failed.
func TestRunnerAddScriptFailures(t *testing.T) {
	f := &fakeHost{shellExit: map[string]int{"linger": 3}, shellErr: map[string]string{"linger": "no tok-1 here"}, shellOut: map[string]string{"linger": "out"}}
	a := &runnerAdd{host: f}
	_, err := a.script(context.Background(), "enable linger", lingerScript, nil, "tok-1")
	if Code(err) != CodeRunnerInstallFailed || !strings.Contains(err.Error(), "exit status 3; stderr: no [token] here; stdout: out") {
		t.Errorf("script: %v", err)
	}
	f.vm, f.shellExit = true, map[string]int{"linger": 125}
	if _, err := a.script(context.Background(), "enable linger", lingerScript, nil, ""); Code(err) != CodePodmanFailed {
		t.Errorf("ssh: %v", err)
	}
	f.shellOut = map[string]string{"probe": "bogus line\n"}
	if _, err := a.probe(context.Background()); Code(err) != CodeRunnerInstallFailed {
		t.Errorf("unexpected probe line: %v", err)
	}
	f.shellOut = nil
	f.shellExit = map[string]int{"probe": 1}
	if _, err := a.probe(context.Background()); err == nil {
		t.Error("probe failure ignored")
	}
}

func TestRegisterName(t *testing.T) {
	id := shaHex("gh-nibfin runner\nabc")[:8]
	n, err := registerName(hostProbe{node: "..weird.Host_name.." + strings.Repeat("x", 40), machine: "abc"})
	if want := "weird-Host-name-xxxxxxxxxxxxxxxx-" + id; err != nil || n != want {
		t.Errorf("name = %q, want %q (%v)", n, want, err)
	}
	if n, err := registerName(hostProbe{machine: "abc"}); err != nil || n != id {
		t.Errorf("empty node = %q (%v)", n, err)
	}
	if _, err := registerName(hostProbe{node: "x"}); Code(err) != CodeRunnerInstallFailed {
		t.Errorf("no machine-id: %v", err)
	}
}

func TestRunnerAddParamsJSON(t *testing.T) {
	b, err := json.Marshal(RunnerAddParams{Provider: "claude", Count: 2, Terminal: &Terminal{}, Interact: &recInteract{}})
	if err != nil || string(b) != `{"provider":"claude","count":2}` {
		t.Errorf("json = %s, %v", b, err)
	}
}

func TestRunnerRemoveParamsJSON(t *testing.T) {
	b, err := json.Marshal(RunnerRemoveParams{Provider: "claude", Count: 2, DeleteLogin: true})
	if err != nil || string(b) != `{"provider":"claude","count":2,"deleteLogin":true}` {
		t.Errorf("json = %s, %v", b, err)
	}
}

// TestRemoveRunnerREST checks the two REST calls against a fake GitHub: a
// runner that is gone already (404) is success.
func TestRepoPath(t *testing.T) {
	if repoPath("ghe.example/o/r") != "repos/o/r" || repoHost("ghe.example/o/r") != "ghe.example" {
		t.Error("repo path")
	}
}

// configureName runs runner add for one claude runner as the gh login of
// userID on a fresh fake host with the default probe, whose GitHub already
// lists regs, and returns the --name passed to configure.
