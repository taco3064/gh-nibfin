package op

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/host"
)

func TestErrorJSONCommandAndPlan(t *testing.T) {
	plain, _ := json.Marshal(AsError(Errorf(CodeNotFound, "gone")))
	if string(plain) != `{"code":"not_found","message":"gone"}` {
		t.Errorf("plain = %s", plain)
	}
	err := ErrorWithCommand(CodeStationInstallFailed, "sudo x", "failed; run sudo x")
	wrapped := Wrap(CodeInvalidArgument, errors.Join(errors.New("ctx"), err))
	if Code(wrapped) != CodeStationInstallFailed && Code(wrapped) != CodeInvalidArgument {
		t.Errorf("code %q", Code(wrapped))
	}
	err = Wrap(CodeInvalidArgument, err)
	if CommandOf(err) != "sudo x" || Code(err) != CodeStationInstallFailed {
		t.Errorf("command %q code %q", CommandOf(err), Code(err))
	}
	err = WithPlan(err, Plan{Operation: "station add", Steps: []Step{{ID: "a"}}})
	if WithPlan(err, Plan{Operation: "other"}) != err {
		t.Error("a second plan replaced the first")
	}
	b, _ := json.Marshal(AsError(err))
	var got struct {
		Code, Message, Command string
		Plan                   *Plan
	}
	if json.Unmarshal(b, &got) != nil || got.Command != "sudo x" || got.Plan == nil || got.Plan.Operation != "station add" || got.Message != "failed; run sudo x" || got.Code != CodeStationInstallFailed {
		t.Errorf("json %s", b)
	}
}

func TestStationAddCommand(t *testing.T) {
	v := 0
	got := StationAddCommand(StationAddParams{Provider: "claude", Jobs: "auto", Memory: "12G", VerificationJobs: &v, Code: "7.a b'c", Interact: nil, NoPrompt: true})
	if want := `gh nibfin station add claude --jobs auto --memory 12G --verification-jobs 0 --code '7.a b'\''c'`; got != want {
		t.Errorf("command = %s", got)
	}
	if got := StationAddCommand(StationAddParams{Provider: "claude", Dedicated: true}); got != "gh nibfin station add claude --dedicated" {
		t.Errorf("command = %s", got)
	}
}

func TestHostAddNoPromptStops(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name       string
		loggedIn   bool
		needAuth   bool
		code       string
		mentions   string
		proceeds   bool
		wantInPlan string
	}{
		{"authorization", true, true, CodeAuthUnavailable, "authorize the Nibfin App", false, idAuth},
		{"login", false, false, CodeLoginNeeded, "claude is not logged in", false, "login:claude"},
		{"both", false, true, CodeAuthUnavailable, "log in to claude", false, idAuth},
		{"neither", true, false, "", "", true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": c.loggedIn}}
			n := newNFFake(t, f)
			side := useSide(t)
			side.valid, side.needAuth = map[int64]string{}, c.needAuth
			params := StationAddParams{Provider: "claude", Jobs: "1", NoPrompt: true}
			o := StationAdd(params)
			p, err := o.Plan(ctx)
			if c.proceeds {
				if err != nil {
					t.Fatalf("plan: %v", err)
				}
				if _, err := Finish(ctx, o, p, true); err != nil {
					t.Fatalf("apply: %v", err)
				}
				return
			}
			if Code(err) != c.code || !strings.Contains(err.Error(), c.mentions) {
				t.Fatalf("plan error = %v (%s)", err, Code(err))
			}
			if CommandOf(err) != "gh nibfin station add claude --jobs 1" || strings.Contains(CommandOf(err), "prompt") {
				t.Errorf("command %q", CommandOf(err))
			}
			pl := PlanOf(err)
			if pl == nil || len(pl.Steps) == 0 || len(p.Steps) != len(pl.Steps) {
				t.Fatalf("plan not carried: %+v", pl)
			}
			if s, ok := findID(pl.Steps, c.wantInPlan); !ok || s.NoChange {
				t.Errorf("plan lacks %s: %+v", c.wantInPlan, pl.Steps)
			}
			if _, err := os.Stat(filepath.Join(n.hostDir(), "settings.json")); err == nil {
				t.Error("settings written")
			}
		})
	}
}

func TestHostAddNoPromptWithCode(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": false}}
	newNFFake(t, f)
	useSide(t)
	o := StationAdd(StationAddParams{Provider: "claude", Code: "7.abc", NoPrompt: true})
	_, err := o.Plan(context.Background())
	if Code(err) != CodeLoginNeeded || CommandOf(err) != "gh nibfin station add claude --code 7.abc" {
		t.Errorf("err %v command %q", err, CommandOf(err))
	}
}

func TestHostAddNoPromptStoppedMachine(t *testing.T) {
	f := &fakeHost{vm: true, wsl: true, idleSet: true, stopped: true, computer: 16 << 30, volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": false},
		entry: host.Autostart{Kind: host.KindTask, Name: "Nibfin", Present: true, Current: true}}
	n := newNFFake(t, f)
	useSide(t)
	o := StationAdd(StationAddParams{Provider: "claude", Jobs: "2", NoPrompt: true})
	p, err := o.Plan(context.Background())
	if err != nil {
		t.Fatalf("a stopped machine knows no login yet: %v", err)
	}
	_, err = Finish(context.Background(), o, p, true)
	if Code(err) != CodeLoginNeeded || PlanOf(err) == nil {
		t.Fatalf("apply = %v", err)
	}
	if f.autoStarts != 1 {
		t.Error("the machine was not started")
	}
	if _, err := os.Stat(filepath.Join(n.hostDir(), "settings.json")); err == nil {
		t.Error("settings written")
	}
}

func TestLingerFailureCarriesTheCommand(t *testing.T) {
	f := &fakeHost{volumes: map[string]bool{"claude": true}, loggedIn: map[string]bool{"claude": true},
		shellExit: map[string]int{"linger": 1}, shellErr: map[string]string{"linger": "no polkit"}}
	newNFFake(t, f)
	useSide(t)
	_, _, err := Run(context.Background(), StationAdd(StationAddParams{Provider: "claude", Jobs: "1"}), &yes{})
	if Code(err) != CodeStationInstallFailed || CommandOf(err) != "sudo loginctl enable-linger $USER" || !strings.Contains(err.Error(), "; enable it with: sudo loginctl enable-linger $USER") {
		t.Errorf("err %v (%s) command %q", err, Code(err), CommandOf(err))
	}
}
