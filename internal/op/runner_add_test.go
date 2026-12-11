package op

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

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
	if Code(err) != CodeStationInstallFailed || !strings.Contains(err.Error(), "exit status 3; stderr: no [token] here; stdout: out") {
		t.Errorf("script: %v", err)
	}
	f.vm, f.shellExit = true, map[string]int{"linger": 125}
	if _, err := a.script(context.Background(), "enable linger", lingerScript, nil, ""); Code(err) != CodePodmanFailed {
		t.Errorf("ssh: %v", err)
	}
	f.shellOut = map[string]string{"probe": "bogus line\n"}
	if _, err := a.probe(context.Background()); Code(err) != CodeStationInstallFailed {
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
	if _, err := registerName(hostProbe{node: "x"}); Code(err) != CodeStationInstallFailed {
		t.Errorf("no machine-id: %v", err)
	}
}

func TestStationAddParamsJSON(t *testing.T) {
	b, err := json.Marshal(StationAddParams{Provider: "claude", Jobs: "2", Terminal: &Terminal{}, Interact: &recInteract{}})
	if err != nil || string(b) != `{"provider":"claude","jobs":"2"}` {
		t.Errorf("json = %s, %v", b, err)
	}
}

func TestStationRemoveParamsJSON(t *testing.T) {
	b, err := json.Marshal(StationRemoveParams{Provider: "claude", DeleteLogin: true})
	if err != nil || string(b) != `{"provider":"claude","deleteLogin":true}` {
		t.Errorf("json = %s, %v", b, err)
	}
}

func TestRepoPath(t *testing.T) {
	if repoPath("ghe.example/o/r") != "repos/o/r" {
		t.Error("repo path")
	}
}
