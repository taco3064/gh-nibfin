package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
)

// NIBFIN_PROFILE selects a test profile for every command. A value that is
// no profile name stops each command before it does anything.
func TestInvalidProfileStopsEveryCommand(t *testing.T) {
	for _, v := range []string{"E2E", "a-b", "../x", "a b", "abcdefgh"} {
		t.Setenv(profile.Env, v)
		for _, args := range [][]string{
			{"setup"}, {"runner", "add", "claude"}, {"runner", "remove", "claude"}, {"login"}, {"init"},
			{"upgrade"}, {"status"}, {"pause", "1"}, {"resume", "1"}, {"dashboard"},
		} {
			code, stdout, stderr := execute(t, args...)
			if code == 0 || !strings.Contains(stdout+stderr, "1 to 7 characters of a-z and 0-9") || !strings.Contains(stdout+stderr, op.CodeInvalidArgument) {
				t.Errorf("%q %v: exit %d\n%s%s", v, args, code, stdout, stderr)
			}
		}
		_, stdout, _ := execute(t, "status", "--json")
		var out op.Error
		if err := json.Unmarshal([]byte(stdout), &out); err != nil || out.Code != op.CodeInvalidArgument {
			t.Errorf("%q status --json: %v %s", v, err, stdout)
		}
		if code, stdout, _ := execute(t, "status", "--help"); code != 0 || stdout == "" {
			t.Errorf("%q --help: exit %d", v, code)
		}
	}
}

// The variable is for testing Nibfin: no command text mentions it.
func TestProfileIsInNoCommandText(t *testing.T) {
	schema, err := json.Marshal(commandSchema(testRoot()))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(schema), profile.Env) {
		t.Error("the command schema names it")
	}
	for _, args := range [][]string{{"--help"}, {"setup", "--help"}, {"runner", "add", "--help"}, {"runner", "remove", "--help"}, {"login", "--help"}, {"init", "--help"}, {"upgrade", "--help"}, {"status", "--help"}, {"dashboard", "--help"}} {
		code, stdout, stderr := execute(t, args...)
		if code != 0 || strings.Contains(stdout+stderr, profile.Env) {
			t.Errorf("%v: exit %d\n%s%s", args, code, stdout, stderr)
		}
	}
}

// The Dashboard's Runner activity reads the Actions runners, which no
// profile has.
func TestProfileDashboardHasNoActionsActivity(t *testing.T) {
	t.Setenv(profile.Env, "e2e")
	if dashboardActivity() != nil {
		t.Error("activity with a profile")
	}
	t.Setenv(profile.Env, "")
	if dashboardActivity() == nil {
		t.Error("no activity without one")
	}
}
