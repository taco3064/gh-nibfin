package op

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/runners"
)

// The nibfin-host scripts (see internal/runners for the layout). They are
// constants; only data travels as their arguments, and $1 is always the key
// of the instance (runners.HostKey): the GitHub user id, digits only, with
// "-<profile>" after it for a test profile.
const (
	// nfWriteScript writes stdin as the instance file $2 (settings.json,
	// host-key or host-keys/<connection id>), readable by the user only,
	// atomically.
	nfWriteScript = `set -e
umask 077
d="${XDG_DATA_HOME:-$HOME/.local/share}/nibfin/host/$1"
mkdir -p "$(dirname "$d/$2")"
cat > "$d/$2.tmp"
mv -f "$d/$2.tmp" "$d/$2"
`
	// nfKeyReadScript prints the host key.
	nfKeyReadScript = `cat "${XDG_DATA_HOME:-$HOME/.local/share}/nibfin/host/$1/host-key"
`
	// nfConnectionKeyScript prints the host key of the connection $2, and
	// nothing when it has none.
	nfConnectionKeyScript = `f="${XDG_DATA_HOME:-$HOME/.local/share}/nibfin/host/$1/host-keys/$2"
if [ -f "$f" ]; then cat "$f"; fi
`
	// nfKeyDeleteScript deletes the host key.
	nfKeyDeleteScript = `rm -f "${XDG_DATA_HOME:-$HOME/.local/share}/nibfin/host/$1/host-key"
`
	// nfUnitScript writes stdin as the instance's quadlet file, atomically,
	// and has systemd generate its service again.
	nfUnitScript = `set -e
q="${XDG_CONFIG_HOME:-$HOME/.config}/containers/systemd"
mkdir -p "$q"
cat > "$q/nibfin-host-$1.container.tmp"
mv -f "$q/nibfin-host-$1.container.tmp" "$q/nibfin-host-$1.container"
systemctl --user daemon-reload
`
	// nfUnitRemoveScript removes the quadlet file and its service.
	nfUnitRemoveScript = `set -e
rm -f "${XDG_CONFIG_HOME:-$HOME/.config}/containers/systemd/nibfin-host-$1.container"
systemctl --user daemon-reload
`
	// nfSocketScript enables and starts the user's Podman API socket,
	// which nibfin-host starts the job containers through.
	nfSocketScript = `systemctl --user enable --now podman.socket
`
	// nfServiceScript runs systemctl --user $2 (start, restart or stop) on
	// the instance's service.
	nfServiceScript = `systemctl --user "$2" "nibfin-host-$1.service"
`
	// nfStatusScript prints nibfin-host's status through its own CLI in
	// its container; further arguments (--follow) are passed on.
	nfStatusScript = `u=$1
shift
exec podman exec "nibfin-host-$u" nibfin host status "$@"
`
	// nfLeftoverScript removes the job containers of the instance that are
	// left once nibfin-host has stopped and the host key is revoked. $2 is
	// the label that selects them (runners.JobLabel).
	nfLeftoverScript = `podman ps -aq --filter "label=$2" | while read -r c; do
  podman rm -f "$c" >/dev/null || exit 1
done
`
)

// nfHost is one GitHub user's nibfin-host on a host.
type nfHost struct {
	h    runnerHost
	user int64
	inv  *runners.HostInventory
}

// readHosts reads the nibfin-host layout of h.
func readHosts(ctx context.Context, h runnerHost) (*runners.HostInventory, error) {
	Checking(ctx, "nibfin-host on "+h.Describe())
	inv, err := runners.ReadHosts(ctx, h)
	if err != nil {
		if ctx.Err() != nil {
			return nil, Errorf(CodeCancelled, "cancelled")
		}
		return nil, Errorf(CodePodmanFailed, "%s: %w", h.Describe(), err)
	}
	return inv, nil
}

// loadHost reads the layout and the user's instance.
func loadHost(ctx context.Context, h runnerHost, user int64) (*nfHost, error) {
	inv, err := readHosts(ctx, h)
	if err != nil {
		return nil, err
	}
	return &nfHost{h: h, user: user, inv: inv}, nil
}

// inst is the user's instance as last read; ok is false without one.
func (n *nfHost) inst() (runners.HostInstance, bool) { return n.inv.Find(n.user) }

// settings is the instance's settings.json, nil when it has none. A file
// that cannot be read stops with its reason.
func (n *nfHost) settings() (*runners.HostSettings, error) {
	in, ok := n.inst()
	if !ok {
		return nil, nil
	}
	if in.SettingsErr != "" {
		return nil, Errorf(CodeInvalidArgument, "%s/settings.json: %s; fix or delete it, then run the command again", n.dir(), in.SettingsErr)
	}
	return in.Settings, nil
}

func (n *nfHost) uid() string     { return runners.HostKey(n.user) }
func (n *nfHost) dir() string     { return n.inv.HostDir(n.user) }
func (n *nfHost) service() string { return runners.HostService(n.user) }

// unitPath is the instance's quadlet file.
func (n *nfHost) unitPath() string {
	return n.inv.QuadletDir + "/" + runners.HostName(n.user) + ".container"
}

// script runs a nibfin-host script for the instance; a failure is code
// with the child's output, secret masked.
func (n *nfHost) script(ctx context.Context, code, what, script string, stdin io.Reader, secret string, args ...string) (string, error) {
	out, _, err := hostScriptOutput(ctx, n.h, code, what, script, stdin, secret, append([]string{n.uid()}, args...)...)
	return out, err
}

// write writes the instance file name.
func (n *nfHost) write(ctx context.Context, code, name string, data []byte, secret string) error {
	_, err := n.script(ctx, code, "write "+name+" of "+runners.HostName(n.user), nfWriteScript, strings.NewReader(string(data)), secret, name)
	return err
}

// readKey reads the host key into memory.
func (n *nfHost) readKey(ctx context.Context, code string) (string, error) {
	out, _, err := hostScript(ctx, n.h, code, "read the host key of "+runners.HostName(n.user), nfKeyReadScript, nil, "", n.uid())
	return strings.TrimSpace(out), err
}

// quadlet is the instance's quadlet unit for the image.
func (n *nfHost) quadlet(image string) (string, error) {
	return runners.Quadlet(runners.QuadletSpec{User: n.user, Image: image, Dir: n.dir(), Socket: n.inv.SocketPath()})
}

// systemctl runs systemctl --user verb on the service.
func (n *nfHost) systemctl(ctx context.Context, code, verb string) error {
	_, err := n.script(ctx, code, verb+" "+n.service(), nfServiceScript, nil, "", verb)
	return err
}

// status reads nibfin-host's status; ok is false when the service is not
// running or does not answer.
func (n *nfHost) status(ctx context.Context) (runners.HostStatus, bool) {
	if in, ok := n.inst(); !ok || !in.Running() {
		return runners.HostStatus{}, false
	}
	Checking(ctx, "nibfin-host status")
	out, _, err := hostScript(ctx, n.h, CodePodmanFailed, "read nibfin-host status", nfStatusScript, nil, "", n.uid())
	if err != nil {
		return runners.HostStatus{}, false
	}
	st, err := runners.DecodeStatus([]byte(out))
	return st, err == nil
}

// waitIdle waits until nibfin-host runs no job of provider ("" for any).
// It reads nibfin-host's own push feed (nibfin host status --follow); there
// is no timer. A service that is not running at the start runs no job
// through nibfin-host. Only a status with no such job ends the wait: a feed
// that ends first, or fails, is podman_failed, so nothing that follows (a
// stop, the removal of job containers or of a login volume) runs while a
// job may still run. Cancellation ends the wait.
func (n *nfHost) waitIdle(ctx context.Context, step Step, provider string) error {
	if in, ok := n.inst(); !ok || !in.Running() {
		return nil
	}
	what := "running jobs"
	if provider != "" {
		what = "running " + provider + " jobs"
	}
	c := n.h.Shell(ctx, nfStatusScript, n.uid(), "--follow")
	out, err := c.StdoutPipe()
	if err != nil {
		return Errorf(CodePodmanFailed, "read nibfin-host status: %v", err)
	}
	var stderr bytes.Buffer
	c.Stderr = &limitedWriter{w: &stderr, n: 4096}
	if err := c.Start(); err != nil {
		return Errorf(CodePodmanFailed, "read nibfin-host status: %v", err)
	}
	waited := false
	werr := runners.WatchStatus(out, func(s runners.HostStatus) bool {
		if s.Running(provider) == 0 {
			return true
		}
		if !waited {
			Waiting(ctx, step, "waiting for "+what+" to end")
			waited = true
		}
		return false
	})
	if c.Process != nil {
		_ = c.Process.Kill()
	}
	_, _ = io.Copy(io.Discard, out)
	_ = c.Wait()
	switch {
	case ctx.Err() != nil:
		return Errorf(CodeCancelled, "cancelled while waiting for %s", what)
	case werr == nil:
		return nil
	case errors.Is(werr, io.EOF):
		return Errorf(CodePodmanFailed, "nibfin host status --follow of %s ended before %s ended: %s; run the command again", runners.HostName(n.user), what, stderrText(werr, &stderr))
	}
	return Wrap(CodePodmanFailed, werr)
}

// limitedWriter keeps the first n bytes written to w and drops the rest.
type limitedWriter struct {
	w *bytes.Buffer
	n int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if room := l.n - l.w.Len(); room > 0 {
		l.w.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
