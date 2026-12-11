package host

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func TestTotalMemory(t *testing.T) {
	oldCmd, oldOS := command, goos
	t.Cleanup(func() { command, goos = oldCmd, oldOS })
	out := "17179869184\n"
	var ran string
	command = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		ran = name + " " + strings.Join(args, " ")
		return exec.CommandContext(ctx, "printf", "%s", out)
	}
	h := &Host{Machine: "m"}
	for os, tool := range map[string]string{"windows": "powershell.exe -NoProfile", "darwin": "sysctl -n hw.memsize"} {
		goos = os
		if n, err := h.TotalMemory(context.Background()); err != nil || n != 16<<30 || !strings.HasPrefix(ran, tool) {
			t.Errorf("%s: %d %v, ran %s", os, n, err, ran)
		}
	}
	out = "unknown"
	if _, err := h.TotalMemory(context.Background()); err == nil {
		t.Error("not a number")
	}
	command = func(ctx context.Context, _ string, _ ...string) *exec.Cmd { return exec.CommandContext(ctx, "false") }
	if _, err := h.TotalMemory(context.Background()); err == nil {
		t.Error("a failing tool")
	}
	goos = "linux"
	if _, err := h.TotalMemory(context.Background()); err == nil {
		t.Error("read on Linux")
	}
}
