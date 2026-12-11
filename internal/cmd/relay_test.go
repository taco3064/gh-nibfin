package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/op"
)

// The relay subcommand is hidden: no command reference, Dashboard form or API
// route lists it (Proposal R5.23).
func TestRelayCommandIsHidden(t *testing.T) {
	for _, c := range commandSchema(testRoot()) {
		if strings.Contains(c.Path, "relay") {
			t.Errorf("the schema lists %q", c.Path)
		}
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "dashboard", "src", "app", "data", "commands.json"))
	if err != nil || strings.Contains(string(b), `"nibfin relay`) || strings.Contains(string(b), "gh nibfin relay") {
		t.Errorf("the command reference lists it: %v", err)
	}
	c, _, err := testRoot().Find([]string{"relay"})
	if err != nil || !c.Hidden || c.Name() != "relay" {
		t.Errorf("relay command %v %v", c, err)
	}
}

func TestRelayCommandRuns(t *testing.T) {
	run := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		code := Execute(args, strings.NewReader(""), &out, &errOut)
		return code, errOut.String()
	}
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("GH_PATH", "/usr/bin/gh")
	if code, msg := run("relay"); code == 0 || !strings.Contains(msg, op.CodeInvalidArgument) {
		t.Errorf("without --user: %d %s", code, msg)
	}
	if code, msg := run("relay", "--user", "42", "extra"); code == 0 || !strings.Contains(msg, op.CodeInvalidArgument) {
		t.Errorf("with an argument: %d %s", code, msg)
	}
	t.Setenv("GH_PATH", "gh")
	if code, msg := run("relay", "--user", "42"); code == 0 || !strings.Contains(msg, "GH_PATH") {
		t.Errorf("relative gh: %d %s", code, msg)
	}
	// With nothing to do it reads nothing from GitHub and writes nothing.
	t.Setenv("GH_PATH", "/usr/bin/gh")
	if code, msg := run("relay", "--user", "42"); code != 0 {
		t.Errorf("idle: %d %s", code, msg)
	}
}
