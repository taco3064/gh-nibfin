package op

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/taco3064/gh-nibfin/internal/runners"
)

// The fake runner host: the host scripts of nibfin-host's host items.

type shellCall struct {
	script string
	args   []string
}

// defaultProbe is a Linux host with every controller delegated.
const defaultProbe = "node my.host_01\nmachine 0123abcd\nlinger 0\ncgroup cpuset cpu io memory pids\nmemkb 16000000\nuid 1000\n"

var scriptNames = map[string]string{
	runners.HostReadScript: "hosts",
	probeScript:            "probe",
	lingerScript:           "linger",
}

// shellHelper is the child of a fake Shell: it saves its stdin to
// HELPER_STDIN_SAVE and checks it against HELPER_STDIN_SHA when set, prints
// HELPER_STDOUT (base64) and HELPER_STDERR and exits with HELPER_EXIT.
func shellHelper() {
	if save := os.Getenv("HELPER_STDIN_SAVE"); save != "" {
		in, _ := io.ReadAll(os.Stdin)
		os.WriteFile(save, in, 0o600)
	}
	if want := os.Getenv("HELPER_STDIN_SHA"); want != "" {
		in, _ := io.ReadAll(os.Stdin)
		sum := sha256.Sum256(in)
		if hex.EncodeToString(sum[:]) != want {
			fmt.Fprint(os.Stderr, "unexpected stdin")
			os.Exit(3)
		}
	}
	out, _ := base64.StdEncoding.DecodeString(os.Getenv("HELPER_STDOUT"))
	os.Stdout.Write(out)
	fmt.Fprint(os.Stderr, os.Getenv("HELPER_STDERR"))
	exit, _ := strconv.Atoi(os.Getenv("HELPER_EXIT"))
	os.Exit(exit)
}

func (f *fakeHost) Local() bool { return !f.vm }
func (f *fakeHost) WSL() bool   { return f.wsl }

func shaHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// hostListing is what HostReadScript prints: the layout and the lines of
// hostLines, none by default.
func (f *fakeHost) hostListing() string {
	b := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	return "dirs " + b("/h") + " " + b("/q") + " " + b("/run/user/1000") + " 1 active\n" + strings.Join(f.hostLines, "")
}

func flag(args []string, name string) string {
	for i, a := range args {
		if a == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// Shell simulates the runner-host scripts. Their effect on the fake host
// happens when the command is built.
func (f *fakeHost) Shell(ctx context.Context, script string, args ...string) *exec.Cmd {
	name, ok := scriptNames[script]
	if !ok {
		name = "unknown"
	}
	f.shells = append(f.shells, shellCall{name, args})
	stdout := ""
	exit := f.shellExit[name]
	switch name {
	case "hosts":
		stdout = f.hostListing()
	case "probe":
		stdout = f.probe
		if stdout == "" {
			stdout = defaultProbe
		}
	case "linger":
		f.events = append(f.events, "linger")
		f.linger = true
	}
	if out, ok := f.shellOut[name]; ok {
		stdout = out
	}
	c := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestLoginHelper$")
	c.Env = append(os.Environ(), "GO_WANT_LOGIN_HELPER=1", "HELPER_MODE=shell",
		"HELPER_STDOUT="+base64.StdEncoding.EncodeToString([]byte(stdout)),
		"HELPER_STDERR="+f.shellErr[name], "HELPER_EXIT="+strconv.Itoa(exit))
	return c
}

type yes struct{ plans []Plan }

func (y *yes) Confirm(p Plan) (bool, error) { y.plans = append(y.plans, p); return true, nil }

// items maps the read-back items of r by id.
func items(t *testing.T, r Result) map[string]Check {
	t.Helper()
	m := map[string]Check{}
	for _, c := range r[ResultItems].([]Check) {
		m[c.ID] = c
	}
	return m
}

// hostErr is a host error of the given kind.
type hostErr struct{ kind error }

func (e *hostErr) Error() string { return e.kind.Error() + ": details" }
func (e *hostErr) Unwrap() error { return e.kind }

// rewrite sends every request to the test server.
type rewrite struct{ u *url.URL }

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme, req.URL.Host = r.u.Scheme, r.u.Host
	return http.DefaultTransport.RoundTrip(req)
}

func (f *fakeHost) TotalMemory(context.Context) (int64, error) {
	if f.computer == 0 {
		return 0, errors.New("not read")
	}
	return f.computer, nil
}
