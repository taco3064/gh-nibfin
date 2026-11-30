package setup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/taco3064/gh-nibfin/internal/host"
	"github.com/taco3064/gh-nibfin/internal/op"
)

// podmanHost is the part of host.Host setup uses; tests replace detectHost.
type podmanHost interface {
	NeedsStart() bool
	Podman(ctx context.Context, args ...string) *exec.Cmd
	Describe() string
}

var detectHost = func(ctx context.Context) (podmanHost, error) {
	h, err := host.Detect(ctx)
	if err != nil {
		return nil, hostError(err)
	}
	return h, nil
}

// hostError maps host's errors to the codes the other commands use.
func hostError(err error) error {
	for _, m := range []struct {
		target error
		code   string
	}{
		{host.ErrPodmanMissing, op.CodePodmanMissing},
		{host.ErrMachineMissing, op.CodeMachineMissing},
		{host.ErrUnsupported, op.CodeUnsupportedHost},
	} {
		if errors.Is(err, m.target) {
			return op.Wrap(m.code, err)
		}
	}
	return op.Wrap(op.CodePodmanFailed, err)
}

// secretsDir is the tmpfs in the setup container that holds the deploy's
// secrets file for the moment wrangler reads it; it never reaches a disk.
const secretsDir = "/nibfin-secrets"

// command is one command run in the setup container. With term set it is
// attached to that TTY; otherwise stdin, stdout and stderr are used when
// set.
type command struct {
	argv   []string
	env    []string
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	term   *op.Terminal
}

// box is the setup container: it idles while each wrangler step runs in it,
// so the wrangler login lives only in its writable layer and ends with it.
type box interface {
	run(ctx context.Context, c command) error
	// remove removes the container; its outcome is ignored.
	remove(ctx context.Context)
}

// removeTimeout bounds the removal of the container, so a hung podman
// cannot keep setup from ending.
const removeTimeout = 30 * time.Second

// startBox starts the setup container name from the image ref, which
// PullImage has made present. Tests replace it.
var startBox = func(ctx context.Context, h podmanHost, ref, name string) (box, error) {
	var stderr bytes.Buffer
	c := h.Podman(ctx, boxArgs(ref, name)...)
	c.Stdout, c.Stderr = io.Discard, &stderr
	if err := c.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, op.Errorf(op.CodeCancelled, "cancelled")
		}
		return nil, op.Errorf(op.CodePodmanFailed, "podman could not start the setup container: %s", errText(err, &stderr))
	}
	return &podmanBox{h: h, name: name}, nil
}

// boxArgs starts the idle setup container. A container a crashed run left
// is replaced by name.
func boxArgs(ref, name string) []string {
	return []string{
		"run", "--detach", "--rm", "--replace", "--pull=never",
		"--name", name,
		"--tmpfs", secretsDir + ":rw,size=1m,mode=1777",
		"--env", "WRANGLER_SEND_METRICS=false",
		ref, "sleep", "infinity",
	}
}

type podmanBox struct {
	h    podmanHost
	name string
}

// execArgs is podman exec of c in the container.
func (b *podmanBox) execArgs(c command) []string {
	a := []string{"exec"}
	if c.term != nil || c.stdin != nil {
		a = append(a, "-i")
	}
	if c.term != nil {
		a = append(a, "-t")
	}
	for _, e := range c.env {
		a = append(a, "--env", e)
	}
	a = append(a, b.name)
	return append(a, c.argv...)
}

func (b *podmanBox) run(ctx context.Context, c command) error {
	x := b.h.Podman(ctx, b.execArgs(c)...)
	if t := c.term; t != nil {
		x.Stdin, x.Stdout, x.Stderr = t.In, t.Out, t.Err
	} else {
		x.Stdin, x.Stdout, x.Stderr = c.stdin, c.stdout, c.stderr
	}
	return x.Run()
}

func (b *podmanBox) remove(parent context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), removeTimeout)
	defer cancel()
	c := b.h.Podman(ctx, "rm", "--force", "--ignore", "--time", "0", b.name)
	c.Stdout, c.Stderr = io.Discard, io.Discard
	_ = c.Run()
}

// errText is a child's stderr, or its error when stderr is empty.
func errText(err error, stderr *bytes.Buffer) string {
	if s := strings.TrimSpace(stderr.String()); s != "" {
		const max = 2000
		if len(s) > max {
			s = "…" + s[len(s)-max:]
		}
		return s
	}
	return err.Error()
}

// exitCode is the child's exit status, or -1 when it did not exit.
func exitCode(err error) int {
	var e *exec.ExitError
	if errors.As(err, &e) {
		return e.ExitCode()
	}
	return -1
}

// childError is the error of a command run in the container: cancelled,
// podman's own failure, or code with the command's stderr kept.
func childError(ctx context.Context, err error, stderr *bytes.Buffer, code, what string) error {
	if ctx.Err() != nil {
		return op.Errorf(op.CodeCancelled, "cancelled")
	}
	switch n := exitCode(err); n {
	case -1, 125, 126, 127:
		return op.Errorf(op.CodePodmanFailed, "podman could not %s: %s", what, errText(err, stderr))
	default:
		return op.Errorf(code, "%s exited with status %d: %s", what, n, errText(err, stderr))
	}
}

// imagePresent reports whether ref is in local storage, without pulling.
func imagePresent(ctx context.Context, h podmanHost, ref string) bool {
	c := h.Podman(ctx, "image", "exists", ref)
	c.Stdout, c.Stderr = io.Discard, io.Discard
	return c.Run() == nil
}
