// Package runners reads and writes the host-side state of gh nibfin's
// station: the nibfin-host instances on the host where they live, their
// settings, their systemd services and their status.
package runners

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"strings"
)

// Shell runs a fixed script where the station lives; host.Host satisfies it.
type Shell interface {
	Shell(ctx context.Context, script string, args ...string) *exec.Cmd
}

// Error is a failed read of the Runners; Stderr is the script's error
// output.
type Error struct {
	Err    error
	Stderr string
}

func (e *Error) Error() string {
	if e.Stderr != "" {
		return "cannot read the station: " + e.Stderr
	}
	return "cannot read the station: " + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// ExitCode is the script's exit status, or -1 when it did not exit.
func (e *Error) ExitCode() int {
	var x *exec.ExitError
	if errors.As(e.Err, &x) {
		return x.ExitCode()
	}
	return -1
}

func dirField(s string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	d := string(b)
	if err != nil || !path.IsAbs(d) || strings.ContainsAny(d, "\x00\n\r") {
		return "", fmt.Errorf("bad layout directory %q", d)
	}
	return path.Clean(d), nil
}
