package op

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"testing"
)

// localHost runs the scripts with the local sh, as host.Host does on Linux.
type localHost struct {
	fakeHost
	env []string
}

func (l *localHost) Shell(ctx context.Context, script string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, "sh", append([]string{"-c", script, "nibfin"}, args...)...)
	c.Env = append(os.Environ(), l.env...)
	return c
}

// TestScriptsUnderSh runs the real probe script with the local sh.
func TestScriptsUnderSh(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the scripts run on the Linux runner host")
	}
	a := &runnerAdd{host: &localHost{}}
	if _, err := a.probe(context.Background()); err != nil {
		t.Fatalf("probe: %v", err)
	}
}
