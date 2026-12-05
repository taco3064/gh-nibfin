package runners

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

type localShell struct{ env []string }

func (l localShell) Shell(ctx context.Context, script string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, "sh", append([]string{"-c", script, "nibfin"}, args...)...)
	c.Env = append(os.Environ(), l.env...)
	return c
}

// A failed read keeps the script's error output and its exit status.
func TestReadError(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	_, err := ReadHosts(context.Background(), failShell{})
	var e *Error
	if err == nil || !strings.Contains(err.Error(), "boom") || !errors.As(err, &e) || e.ExitCode() != 4 {
		t.Errorf("err = %v", err)
	}
}

type failShell struct{}

func (failShell) Shell(ctx context.Context, _ string, _ ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "sh", "-c", "echo boom >&2; exit 4")
}
