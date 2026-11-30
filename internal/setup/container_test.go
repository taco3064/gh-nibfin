package setup

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/host"
	"github.com/taco3064/gh-nibfin/internal/op"
)

func TestPodmanBoxRunsEveryStepInOneContainer(t *testing.T) {
	ctx := context.Background()
	h := &fakeHost{present: true}
	b, err := startBox(ctx, h, testRef, "nibfin-setup-42")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"run", "--detach", "--rm", "--replace", "--pull=never", "--name", "nibfin-setup-42",
		"--tmpfs", "/nibfin-secrets:rw,size=1m,mode=1777", "--env", "WRANGLER_SEND_METRICS=false", testRef, "sleep", "infinity"}
	if !slices.Equal(h.calls[0], want) {
		t.Errorf("start = %v", h.calls[0])
	}
	if err := b.run(ctx, command{argv: []string{"wrangler", "secret", "put", "K"}, env: []string{"A=B"}, stdin: strings.NewReader("v")}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"exec", "-i", "--env", "A=B", "nibfin-setup-42", "wrangler", "secret", "put", "K"}; !slices.Equal(h.calls[1], want) {
		t.Errorf("exec = %v", h.calls[1])
	}
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := b.run(ctx, command{argv: []string{"wrangler", "login"}, term: &op.Terminal{In: f, Out: f, Err: f}}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"exec", "-i", "-t", "nibfin-setup-42", "wrangler", "login"}; !slices.Equal(h.calls[2], want) {
		t.Errorf("attached exec = %v", h.calls[2])
	}
	if err := b.run(ctx, command{argv: []string{"wrangler", "auth", "token"}}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"exec", "nibfin-setup-42", "wrangler", "auth", "token"}; !slices.Equal(h.calls[3], want) {
		t.Errorf("plain exec = %v", h.calls[3])
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	b.remove(cctx)
	if want := []string{"rm", "--force", "--ignore", "--time", "0", "nibfin-setup-42"}; !slices.Equal(h.calls[4], want) {
		t.Errorf("remove = %v", h.calls[4])
	}

	h.exit = map[string]int{"run": 125}
	if _, err := startBox(ctx, h, testRef, "n"); op.Code(err) != op.CodePodmanFailed || !strings.Contains(err.Error(), "podman says no") {
		t.Errorf("failed start: %v", err)
	}
	if _, err := startBox(cctx, h, testRef, "n"); op.Code(err) != op.CodeCancelled {
		t.Errorf("cancelled start: %v", err)
	}
}

func TestChildErrors(t *testing.T) {
	ctx := context.Background()
	var stderr bytes.Buffer
	stderr.WriteString(strings.Repeat("e", 3000))
	err := childError(ctx, exited(t, 1), &stderr, op.CodeWorkerDeployFailed, "wrangler deploy")
	if op.Code(err) != op.CodeWorkerDeployFailed || !strings.Contains(err.Error(), "status 1") || len(err.Error()) > 2100 {
		t.Errorf("exit 1: %v", err)
	}
	if err := childError(ctx, exited(t, 127), &bytes.Buffer{}, op.CodeWorkerDeployFailed, "x"); op.Code(err) != op.CodePodmanFailed {
		t.Errorf("exit 127: %v", err)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := childError(cctx, errors.New("x"), &bytes.Buffer{}, op.CodeWorkerDeployFailed, "x"); op.Code(err) != op.CodeCancelled {
		t.Errorf("cancelled: %v", err)
	}
}

func TestHostErrorsMapToTheSharedCodes(t *testing.T) {
	for target, code := range map[error]string{
		host.ErrPodmanMissing:  op.CodePodmanMissing,
		host.ErrMachineMissing: op.CodeMachineMissing,
		host.ErrUnsupported:    op.CodeUnsupportedHost,
		host.ErrPodman:         op.CodePodmanFailed,
	} {
		if got := op.Code(hostError(target)); got != code {
			t.Errorf("%v: %s, want %s", target, got, code)
		}
	}
}
