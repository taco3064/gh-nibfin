package op

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/taco3064/gh-nibfin/internal/host"
)

// loginHome is the provider's config home inside the container, the mount
// point of the nibfin-home-<provider> volume.
const loginHome = "/nibfin/home"

type provider struct {
	name  string
	env   string
	login []string
	check []string
}

// providerTable lists the providers in login order.
var providerTable = []provider{
	{"claude", "CLAUDE_CONFIG_DIR", []string{"claude", "auth", "login"}, []string{"claude", "auth", "status"}},
	{"codex", "CODEX_HOME", []string{"codex", "login", "--device-auth"}, []string{"codex", "login", "status"}},
}

func lookupProvider(name string) (provider, bool) {
	for _, p := range providerTable {
		if p.name == name {
			return p, true
		}
	}
	return provider{}, false
}

func (p provider) volume() string { return "nibfin-home-" + p.name }

// LoginParams are the inputs of login. Exactly one of Terminal and Interact
// is set by the caller; neither is serialised.
type LoginParams struct {
	Provider string `json:"provider,omitempty"`
	// Terminal attaches the provider CLI to this TTY.
	Terminal *Terminal `json:"-"`
	// Interact receives the login as structured steps and supplies a pasted
	// code.
	Interact Interactor `json:"-"`
}

// Terminal is a TTY to attach the provider CLI to.
type Terminal struct {
	In, Out, Err *os.File
}

// Interactor is the structured side of a login, used when no TTY is
// attached (the Dashboard, or a CLI not on a terminal).
type Interactor interface {
	// Step reports one login step.
	Step(LoginStep)
	// Code returns the code the user pasted after a code_requested step.
	Code(ctx context.Context) (string, error)
}

// Login step kinds.
const (
	StepOpenURL       = "open_url"
	StepDeviceCode    = "device_code"
	StepCodeRequested = "code_requested"
	StepSucceeded     = "succeeded"
	StepFailed        = "failed"
)

// LoginStep is one structured login step.
type LoginStep struct {
	Provider string `json:"provider"`
	Kind     string `json:"kind"`
	URL      string `json:"url,omitempty"`
	Code     string `json:"code,omitempty"`
	Message  string `json:"message,omitempty"`
}

// runnerHost is the part of host.Host the operations use; tests replace
// detectHost.
type runnerHost interface {
	NeedsStart() bool
	Start(ctx context.Context) error
	Podman(ctx context.Context, args ...string) *exec.Cmd
	Shell(ctx context.Context, script string, args ...string) *exec.Cmd
	Local() bool
	WSL() bool
	Describe() string
	// The autostart entry and the .wslconfig key (see internal/host).
	Autostart(ctx context.Context) (host.Autostart, error)
	EnsureAutostart(ctx context.Context) (host.Autostart, error)
	StartViaAutostart(ctx context.Context) error
	RemoveAutostart(ctx context.Context) error
	IdleTimeoutSet() (bool, error)
	EnsureIdleTimeout() (bool, error)
	CheckWSL(ctx context.Context) error
	// TotalMemory is the memory of the computer that runs a podman machine.
	TotalMemory(ctx context.Context) (int64, error)
}

var detectHost = func(ctx context.Context) (runnerHost, error) {
	h, err := host.Detect(ctx)
	if err != nil {
		return nil, hostError(err)
	}
	return h, nil
}

func hostError(err error) error {
	for _, m := range []struct {
		target error
		code   string
	}{
		{host.ErrPodmanMissing, CodePodmanMissing},
		{host.ErrMachineMissing, CodeMachineMissing},
		{host.ErrMachineStart, CodeMachineStartFailed},
		{host.ErrUnsupported, CodeUnsupportedHost},
		{host.ErrPodman, CodePodmanFailed},
		{host.ErrAutostart, CodeAutostartFailed},
	} {
		if errors.Is(err, m.target) {
			return Wrap(m.code, err)
		}
	}
	return err
}

// Login is the entry point of login.
func Login(p LoginParams) Operation { return &login{p: p} }

const (
	actStart        = "start"
	actCreateVolume = "create volume"
	actLogIn        = "log in"
)

type login struct {
	p    LoginParams
	host runnerHost
	// ifNeeded is station add's login: a named provider logs in only when its
	// check says it is not logged in, and it needs no slot yet.
	ifNeeded bool
	// ref is the image the login and its checks run, set once per operation
	// so Plan, Apply and ReadBack use one digest.
	ref string
	// nf are the providers with slots on the gh user's nibfin-host, once
	// hostLogin found it.
	nf map[string]bool
}

// allowed returns the providers that have slots in the gh user's
// nibfin-host on this host, which are the only ones login acts on; nil when
// the rule does not apply, as in station add's own login. A named provider
// without slots, or no slots at all, is no_runners.
func (l *login) allowed(ctx context.Context) (map[string]bool, error) {
	if l.ifNeeded {
		return nil, nil
	}
	return l.hostLogin(ctx)
}

func filterProviders(ps []provider, have map[string]bool) []provider {
	if have == nil {
		return ps
	}
	var out []provider
	for _, p := range ps {
		if have[p.name] {
			out = append(out, p)
		}
	}
	return out
}

func (l *login) detect(ctx context.Context) error {
	if l.host != nil {
		return nil
	}
	h, err := detectHost(ctx)
	if err != nil {
		return err
	}
	l.host = h
	return nil
}

// targets are the providers this login acts on: the named one, or all.
func (l *login) targets() ([]provider, error) {
	if l.p.Provider == "" {
		return providerTable, nil
	}
	p, ok := lookupProvider(l.p.Provider)
	if !ok {
		return nil, Errorf(CodeInvalidArgument, "unknown provider %q; use claude or codex", l.p.Provider)
	}
	return []provider{p}, nil
}

// hostStep is the host item: a start when the machine is stopped, no change
// when it runs.
func hostStep(where string, stopped bool) Step {
	s := Step{ID: "host", Action: actStart, Target: where, Current: "running", Next: "running", NoChange: !stopped}
	if stopped {
		s.Current = "stopped"
	}
	return s
}

// volumeStep and loginStep name a provider's login items.
func volumeStep(volume string) Step {
	return Step{ID: "volume:" + volume, Action: actCreateVolume, Target: volume, Next: "present"}
}

func loginStep(p provider) Step {
	return Step{ID: "login:" + p.name, Action: actLogIn, Target: p.name, Next: "logged in"}
}

func (l *login) Plan(ctx context.Context) (Plan, error) {
	plan := Plan{Operation: "login", Steps: []Step{}}
	targets, err := l.targets()
	if err != nil {
		return plan, err
	}
	Checking(ctx, "host")
	if err := l.detect(ctx); err != nil {
		return plan, err
	}
	where := l.host.Describe()
	// A stopped machine cannot be asked yet: every target is planned and
	// Apply checks again after the start.
	stopped := l.host.NeedsStart()
	plan.Steps = append(plan.Steps, hostStep(where, stopped))
	Checked(ctx, plan.Steps...)
	if !stopped {
		have, err := l.allowed(ctx)
		if err != nil {
			return plan, err
		}
		targets = filterProviders(targets, have)
	}
	for _, p := range targets {
		has := false
		if !stopped {
			if has, err = volumeExists(ctx, l.host, p.volume()); err != nil {
				return plan, err
			}
		}
		vs := volumeStep(p.volume())
		vs.Detail, vs.NoChange, vs.AfterStart = where, has, stopped
		if !stopped {
			vs.Current = presence(has)
		}
		plan.Steps = append(plan.Steps, vs)
		// A named provider always logs in: the request may re-login or
		// switch accounts. Station add's login is only done when needed.
		forced := l.p.Provider != "" && !l.ifNeeded
		need := forced || !has
		ls := loginStep(p)
		ls.Detail, ls.AfterStart = where, stopped
		switch {
		case !stopped && !has:
			ls.Current = "not logged in"
		case !need:
			in, err := l.check(ctx, p)
			if err != nil {
				return plan, err
			}
			need = !in
			ls.Current = loggedIn(in)
		}
		if forced {
			ls.Detail += "; logs in again when already logged in"
		}
		ls.NoChange = !need
		plan.Steps = append(plan.Steps, ls)
		Checked(ctx, vs, ls)
	}
	plan.ReadOnly = len(plan.Changes()) == 0
	return plan, nil
}

func presence(has bool) string {
	if has {
		return "present"
	}
	return "absent"
}

func loggedIn(in bool) string {
	if in {
		return "logged in"
	}
	return "not logged in"
}

func (l *login) Apply(ctx context.Context, plan Plan) error {
	if err := l.detect(ctx); err != nil {
		return err
	}
	recheck := false
	// The runner rule is applied once the host runs, before any volume or
	// login step.
	var have map[string]bool
	ruled := false
	rule := func() error {
		if ruled {
			return nil
		}
		var err error
		have, err = l.allowed(ctx)
		ruled = err == nil
		return err
	}
	for _, s := range plan.Changes() {
		switch s.Action {
		case actStart:
			err := Track(ctx, s, func() error {
				if err := l.host.Start(ctx); err != nil {
					return hostError(err)
				}
				return nil
			})
			if err != nil {
				return err
			}
			recheck = l.p.Provider == "" || l.ifNeeded
		case actCreateVolume:
			p, ok := providerOfVolume(s.Target)
			if !ok {
				return Errorf(CodeInvalidArgument, "unknown login volume %q", s.Target)
			}
			if err := rule(); err != nil {
				return err
			}
			if have != nil && !have[p.name] {
				continue
			}
			if err := Track(ctx, s, func() error { return createVolume(ctx, l.host, p.volume()) }); err != nil {
				return err
			}
		case actLogIn:
			p, ok := lookupProvider(s.Target)
			if !ok {
				return Errorf(CodeInvalidArgument, "unknown provider %q", s.Target)
			}
			if err := rule(); err != nil {
				return err
			}
			if have != nil && !have[p.name] {
				continue
			}
			err := Track(ctx, s, func() error {
				if recheck {
					in, err := l.check(ctx, p)
					if err != nil || in {
						return err
					}
				}
				return l.runLogin(ctx, p)
			})
			if err != nil {
				return err
			}
		default:
			return Errorf(CodeInvalidArgument, "unknown login step %q", s.Action)
		}
	}
	return nil
}

// ReadBack reads the host and, per target, its volume and login. The items
// read so far are returned also with an error.
func (l *login) ReadBack(ctx context.Context, plan Plan) (Result, error) {
	targets, err := l.targets()
	if err != nil {
		return nil, err
	}
	if err := l.detect(ctx); err != nil {
		return nil, err
	}
	where := l.host.Describe()
	var checks Checks
	expect := func(ps []provider) {
		for _, p := range ps {
			checks.Expect(volumeStep(p.volume()), loginStep(p))
		}
	}
	hs := hostStep(where, false)
	checks.Expect(hs)
	r := Result{"host": where}
	fail := func(err error) (Result, error) { return checks.Fill(r, nil, err), err }
	if l.host.NeedsStart() {
		expect(targets)
		checks.Set(hs, false, "stopped", where+" is not running")
		return fail(Errorf(CodePodmanFailed, "%s is not running", where))
	}
	checks.Set(hs, true, "running", "")
	have, err := l.allowed(ctx)
	if err != nil {
		expect(targets)
		return fail(err)
	}
	targets = filterProviders(targets, have)
	expect(targets)
	planned := map[string]bool{}
	for _, s := range plan.Changes() {
		if s.Action == actLogIn {
			planned[s.Target] = true
		}
	}
	states := map[string]any{}
	r["providers"] = states
	var missing []string
	for _, p := range targets {
		has, err := volumeExists(ctx, l.host, p.volume())
		if err != nil {
			return fail(err)
		}
		checks.Set(volumeStep(p.volume()), has, presence(has), "the volume does not exist")
		in := false
		if has {
			if in, err = l.check(ctx, p); err != nil {
				return fail(err)
			}
		}
		checks.Set(loginStep(p), in, loggedIn(in), p.name+" is not logged in")
		states[p.name] = map[string]bool{"loggedIn": in}
		if !in && planned[p.name] {
			missing = append(missing, p.name)
		}
	}
	checks.Fill(r, nil, nil)
	if len(missing) > 0 {
		return r, Errorf(CodeNotLoggedIn, "%s is not logged in after login", strings.Join(missing, ", "))
	}
	return r, nil
}

func providerOfVolume(v string) (provider, bool) {
	for _, p := range providerTable {
		if p.volume() == v {
			return p, true
		}
	}
	return provider{}, false
}

// pullNever is the pull policy of every container login and check runs:
// login and its check pull the digest image first with PullImage when it is
// not in local storage, which retries a failed pull, and status never pulls.
const pullNever = "never"

// runArgs is the one argv builder for every container login and check runs.
func runArgs(p provider, pull, name, image string, interactive, tty bool, argv []string) []string {
	a := []string{
		"run", "--rm", "--pull=" + pull,
		"--userns=keep-id:uid=1000,gid=1000",
		"--name", name, "--replace",
		"--volume", p.volume() + ":" + loginHome,
		"--env", p.env + "=" + loginHome,
	}
	if interactive {
		a = append(a, "-i")
	}
	if tty {
		a = append(a, "-t")
	}
	a = append(a, image)
	return append(a, argv...)
}

// loginName is the container name of a provider's login.
func loginName(p provider) string { return "nibfin-login-" + p.name }

func loginArgs(p provider, image string, tty bool) []string {
	return runArgs(p, pullNever, loginName(p), image, true, tty, p.login)
}

// removeTimeout bounds the removal of a cancelled login's container, so a
// hung podman cannot keep the server from stopping.
const removeTimeout = 30 * time.Second

// removeLogin removes a cancelled structured login's container. Killing the
// podman client is not documented to end the container, and on a machine
// host the client is remote, so it is removed by name. The outcome is
// ignored: the login's own error stays the result, and the next login's
// --replace removes a container this left.
func removeLogin(parent context.Context, h runnerHost, p provider) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), removeTimeout)
	defer cancel()
	_, _, _ = quiet(ctx, h, "rm", "--force", "--ignore", "--time", "0", loginName(p))
}

func checkArgs(p provider, image string) []string {
	return runArgs(p, pullNever, "nibfin-check-"+p.name, image, false, false, p.check)
}

// statusCheckArgs is status's login check: it never pulls the image and has
// its own container name, so it never replaces a check login or station add
// is running.
func statusCheckArgs(p provider, image string) []string {
	return runArgs(p, pullNever, "nibfin-status-"+p.name, image, false, false, p.check)
}

// exitCode returns the child's exit status, or -1 when it did not exit.
func exitCode(err error) int {
	var e *exec.ExitError
	if errors.As(err, &e) {
		return e.ExitCode()
	}
	return -1
}

func stderrText(err error, stderr *bytes.Buffer) string {
	if s := strings.TrimSpace(stderr.String()); s != "" {
		return s
	}
	return err.Error()
}

// quiet runs a podman command on h with its output discarded and stderr kept for
// the error message. It returns the exit status.
func quiet(ctx context.Context, h runnerHost, args ...string) (int, *bytes.Buffer, error) {
	var stderr bytes.Buffer
	c := h.Podman(ctx, args...)
	c.Stdout = io.Discard
	c.Stderr = &stderr
	err := c.Run()
	if err == nil {
		return 0, &stderr, nil
	}
	if ctx.Err() != nil {
		return -1, &stderr, Errorf(CodeCancelled, "cancelled")
	}
	code := exitCode(err)
	if code < 0 {
		return code, &stderr, Errorf(CodePodmanFailed, "podman %s: %s", args[0], stderrText(err, &stderr))
	}
	return code, &stderr, nil
}

func volumeExists(ctx context.Context, h runnerHost, volume string) (bool, error) {
	Checking(ctx, volume+" volume")
	code, stderr, err := quiet(ctx, h, "volume", "exists", volume)
	switch {
	case err != nil:
		return false, err
	case code == 0:
		return true, nil
	case code == 1:
		return false, nil
	}
	return false, Errorf(CodePodmanFailed, "podman volume exists %s exited with status %d: %s", volume, code, strings.TrimSpace(stderr.String()))
}

func createVolume(ctx context.Context, h runnerHost, volume string) error {
	code, stderr, err := quiet(ctx, h, "volume", "create", "--ignore", volume)
	if err != nil {
		return err
	}
	if code != 0 {
		return Errorf(CodePodmanFailed, "podman volume create %s exited with status %d: %s", volume, code, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// imageRef is the image of the gh user's nibfin-host, which the jobs run;
// hostLogin or station add set it before the first check or login, so one
// digest serves the whole operation. Settings without an image leave it
// unknown.
func (l *login) imageRef(context.Context) (string, error) {
	if l.ref == "" {
		return "", Errorf(CodeImageUnresolved, "the nibfin-host settings%s on %s name no image; run gh nibfin station add", ofProfile(), l.host.Describe())
	}
	return l.ref, nil
}

// pullImage pulls the login image when it is not in local storage; a
// digest reference cannot change, so a present image is used as it is.
func (l *login) pullImage(ctx context.Context, purpose string) (string, error) {
	ref, err := l.imageRef(ctx)
	if err != nil {
		return "", err
	}
	if err := PullImage(ctx, l.host.Podman, ref, purpose, PullMissing); err != nil {
		return "", err
	}
	return ref, nil
}

// check runs the provider CLI's own login check. Only its exit status is
// used; its output can carry account fields and is discarded.
func (l *login) check(ctx context.Context, p provider) (bool, error) {
	ref, err := l.pullImage(ctx, "for the "+p.name+" login check")
	if err != nil {
		return false, err
	}
	return runCheck(ctx, l.host, p, checkArgs(p, ref))
}

// runCheck runs the login check argv on h; only its exit status is used.
func runCheck(ctx context.Context, h runnerHost, p provider, argv []string) (bool, error) {
	Checking(ctx, p.name+" login")
	code, stderr, err := quiet(ctx, h, argv...)
	switch {
	case err != nil:
		return false, err
	case code == 0:
		return true, nil
	case code == 1:
		return false, nil
	case code == 125:
		return false, Errorf(CodePodmanFailed, "podman could not run the %s login check: %s", p.name, strings.TrimSpace(stderr.String()))
	}
	return false, Errorf(CodeLoginCheckFailed, "%s login check exited with status %d", p.name, code)
}

func (l *login) runLogin(ctx context.Context, p provider) error {
	if l.p.Terminal == nil && l.p.Interact == nil {
		return Errorf(CodeInvalidArgument, "login needs a terminal or an interactor")
	}
	// The image is resolved and pulled, with retries, before the login
	// container starts with --pull=never, so a failed login is never run a
	// second time.
	ref, err := l.pullImage(ctx, "for the "+p.name+" login")
	if err != nil {
		if l.p.Terminal == nil {
			l.p.Interact.Step(LoginStep{Provider: p.name, Kind: StepFailed, Message: err.Error()})
		}
		return err
	}
	switch {
	case l.p.Terminal != nil:
		t := l.p.Terminal
		c := l.host.Podman(ctx, loginArgs(p, ref, true)...)
		c.Stdin, c.Stdout, c.Stderr = t.In, t.Out, t.Err
		return loginExit(ctx, p, c.Run())
	case l.p.Interact != nil:
		return l.structured(ctx, p, ref)
	}
	return Errorf(CodeInvalidArgument, "login needs a terminal or an interactor")
}

func loginExit(ctx context.Context, p provider, err error) error {
	return loginExitWith(ctx, p, err, "")
}

// loginNext is the next step every failed login names.
func loginNext(p provider) string {
	return "Next step: start the login again, or run gh nibfin login " + p.name + " in a terminal."
}

// withAnswer appends the CLI's own last words, when there are any.
func withAnswer(msg, answer string) string {
	if answer == "" {
		return msg
	}
	return msg + ": " + answer
}

// loginExitWith maps the login's exit to an error; answer is what the CLI
// printed after the last relayed event, already masked.
func loginExitWith(ctx context.Context, p provider, err error, answer string) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return Errorf(CodeCancelled, "%s login cancelled", p.name)
	}
	switch code := exitCode(err); code {
	case -1:
		return Errorf(CodePodmanFailed, "%s", withAnswer("podman could not run the "+p.name+" login: "+err.Error(), answer))
	case 125:
		return Errorf(CodePodmanFailed, "%s", withAnswer("podman could not run the "+p.name+" login (exit status 125)", answer))
	default:
		return Errorf(CodeLoginFailed, "%s. %s", withAnswer(fmt.Sprintf("%s login exited with status %d", p.name, code), answer), loginNext(p))
	}
}

// codeAnswerWait bounds how long the CLI may keep running after the pasted
// code was written to it. A CLI that refuses the code can wait for another
// line instead of exiting; the login then ends as a failure.
var codeAnswerWait = 60 * time.Second

// structured runs the login without a TTY and turns the CLI's output into
// steps. After the code is sent, the CLI's output is quoted in a failure
// with the code masked; it is never logged.
func (l *login) structured(parent context.Context, p provider, ref string) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	c := l.host.Podman(ctx, loginArgs(p, ref, false)...)
	stdin, err := c.StdinPipe()
	if err != nil {
		return Errorf(CodePodmanFailed, "podman could not run the %s login: %v", p.name, err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		return Errorf(CodePodmanFailed, "podman could not run the %s login: %v", p.name, err)
	}
	defer r.Close()
	c.Stdout, c.Stderr = w, w
	err = c.Start()
	w.Close()
	if err != nil {
		return Errorf(CodePodmanFailed, "podman could not run the %s login: %v", p.name, err)
	}

	sc := &loginScanner{provider: p.name, emit: l.p.Interact.Step}
	var codeErr error
	var timedOut atomic.Bool
	var bound *time.Timer
	defer func() {
		if bound != nil {
			bound.Stop()
		}
	}()
	buf := make([]byte, 4096)
	for {
		n, rerr := r.Read(buf)
		if n > 0 && sc.feed(buf[:n]) && codeErr == nil {
			code, err := l.p.Interact.Code(ctx)
			if err != nil {
				codeErr = err
				cancel()
			} else {
				// A failed write means the CLI has exited; its status decides.
				_, _ = io.WriteString(stdin, code+"\n")
				sc.codeSent(code)
				bound = time.AfterFunc(codeAnswerWait, func() {
					timedOut.Store(true)
					cancel()
				})
			}
			stdin.Close()
		}
		if rerr != nil {
			break
		}
	}
	stdin.Close()
	werr := c.Wait()
	if bound != nil {
		bound.Stop()
	}
	// A cancelled login (the request closed, Ctrl-C or the code wait ended)
	// removes its container.
	if ctx.Err() != nil {
		removeLogin(parent, l.host, p)
	}

	if codeErr == nil {
		answer := sc.answer()
		if werr != nil && timedOut.Load() && parent.Err() == nil {
			if answer == "" {
				answer = fmt.Sprintf("the CLI gave no answer within %s", codeAnswerWait)
			}
			codeErr = Errorf(CodeLoginFailed, "%s login did not accept the code: %s; the login container was stopped and the existing login is unchanged. Next step: start the login again and paste the whole code the sign-in page shows, or run gh nibfin login %s in a terminal.", p.name, answer, p.name)
		} else {
			codeErr = loginExitWith(parent, p, werr, answer)
		}
	}
	if codeErr != nil {
		l.p.Interact.Step(LoginStep{Provider: p.name, Kind: StepFailed, Message: codeErr.Error()})
		return codeErr
	}
	l.p.Interact.Step(LoginStep{Provider: p.name, Kind: StepSucceeded, Message: p.name + " login finished"})
	return nil
}

var (
	ansiRE       = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]`)
	urlRE        = regexp.MustCompile(`https://[^\s"'<>]+`)
	deviceCodeRE = regexp.MustCompile(`^[A-Z0-9]{4}-[A-Z0-9]{4,}$`)
)

const (
	pastePrompt = "Paste code here"
	oneTimeCode = "one-time code"
	maxTail     = 64 << 10
)

// loginScanner extracts the URL, the device code and the paste prompt from
// the CLI's output. It reads chunks, so a prompt with no trailing newline is
// seen in the unterminated tail.
type loginScanner struct {
	provider string
	emit     func(LoginStep)
	tail     []byte

	sawURL, sawCode, afterOneTime, requested bool

	// lines is the cleaned output since the last relayed event; sent is the
	// pasted code, which is masked when the lines are quoted.
	lines []string
	sent  string
}

const (
	maxAnswerLines = 20
	maxAnswerBytes = 2 << 10
)

// codeSent marks the pasted code as written: the output before it was
// already shown or is not the CLI's answer.
func (s *loginScanner) codeSent(code string) {
	s.lines = nil
	s.tail = nil
	s.sent = code
}

// answer is the CLI's output since the last relayed event, with the pasted
// code masked, on one line.
func (s *loginScanner) answer() string {
	lines := append([]string(nil), s.lines...)
	if t := strings.TrimSpace(clean(s.tail)); t != "" {
		lines = append(lines, t)
	}
	out := strings.Join(lines, " / ")
	for _, c := range []string{s.sent, strings.TrimSpace(s.sent)} {
		if c != "" {
			out = strings.ReplaceAll(out, c, "[code]")
		}
	}
	if len(out) > maxAnswerBytes {
		out = strings.ToValidUTF8(out[len(out)-maxAnswerBytes:], "")
	}
	return out
}

// feed takes the next chunk and reports whether a code was just requested.
func (s *loginScanner) feed(b []byte) bool {
	s.tail = append(s.tail, b...)
	asked := false
	for {
		i := bytes.IndexAny(s.tail, "\r\n")
		if i < 0 {
			break
		}
		line := clean(s.tail[:i])
		s.tail = s.tail[i+1:]
		if s.line(line) {
			asked = true
		}
	}
	if len(s.tail) > maxTail {
		s.tail = append([]byte(nil), s.tail[len(s.tail)-maxTail:]...)
	}
	if s.prompt(clean(s.tail)) {
		asked = true
	}
	return asked
}

func clean(b []byte) string { return ansiRE.ReplaceAllString(string(b), "") }

func (s *loginScanner) line(l string) bool {
	if t := strings.TrimSpace(l); t != "" {
		s.lines = append(s.lines, t)
		if len(s.lines) > maxAnswerLines {
			s.lines = s.lines[len(s.lines)-maxAnswerLines:]
		}
	}
	if !s.sawURL {
		if u := urlRE.FindString(l); u != "" {
			s.sawURL = true
			s.fire(LoginStep{Provider: s.provider, Kind: StepOpenURL, URL: u, Message: "open this URL in a browser and sign in"})
		}
	}
	if t := strings.TrimSpace(l); s.afterOneTime && !s.sawCode && deviceCodeRE.MatchString(t) {
		s.sawCode = true
		s.fire(LoginStep{Provider: s.provider, Kind: StepDeviceCode, Code: t, Message: "enter this one-time code at the URL"})
	}
	if strings.Contains(strings.ToLower(l), oneTimeCode) {
		s.afterOneTime = true
	}
	return s.prompt(l)
}

func (s *loginScanner) prompt(l string) bool {
	if s.requested || !strings.Contains(l, pastePrompt) {
		return false
	}
	s.requested = true
	s.fire(LoginStep{Provider: s.provider, Kind: StepCodeRequested, Message: "paste the code shown in your browser"})
	return true
}

// fire relays a step; the output before it was shown with it, so only what
// follows is quoted as the CLI's answer.
func (s *loginScanner) fire(st LoginStep) {
	s.lines = nil
	s.emit(st)
}
