package op

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/host"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// StationAddParams are the inputs of station add. Terminal and Interact are
// handed to the provider login when it is needed; neither is serialised.
type StationAddParams struct {
	Provider string `json:"provider"`
	// Jobs is the station's concurrent jobs: "" keeps the current count,
	// "auto" follows the resource budget, and 1 to 64 fixes it.
	Jobs string `json:"jobs,omitempty"`
	// Memory is the memory budget, "auto" or a size; "" keeps it. Dedicated
	// sets no memory limit. They exclude each other.
	Memory    string `json:"memory,omitempty"`
	Dedicated bool   `json:"dedicated,omitempty"`
	// Code is <installation id>.<code>, the one-time host registration code
	// an installation's admin made with station code. With it station add makes
	// sure the provider is on the station and connects the station to that installation as a hosting
	// connection. The code is never part of a plan or an error.
	Code string `json:"code,omitempty"`
	// CodeFromStdin says the code was read from standard input, so no command
	// line shown to the person repeats it.
	CodeFromStdin bool `json:"-"`
	// VerificationJobs sets how many verification jobs the host's
	// nibfin-host runs at once, apart from the providers' jobs; nil keeps the
	// current count.
	VerificationJobs *int `json:"verificationJobs,omitempty"`
	// NoPrompt makes station add never start the Nibfin App authorization or a
	// provider login: when either is needed it stops before any write with
	// auth_unavailable or login_needed and the command to run in a terminal.
	NoPrompt bool       `json:"-"`
	Terminal *Terminal  `json:"-"`
	Interact Interactor `json:"-"`
}

const (
	actLinger  = "enable linger"
	actAddJobs = "add jobs"

	toolsVolume = "nibfin-tools"
)

// The scripts of station add's host items. They are constants;
// only data travels as their arguments.
const (
	// lingerScript keeps the user's systemd manager running after logout.
	lingerScript = `loginctl enable-linger`
)

// runnerAdd is the part of station add that concerns the host and the
// provider login: the inputs, the .wslconfig key, the autostart entry and
// the login. hostAdd embeds it.
type runnerAdd struct {
	p    StationAddParams
	prov provider
	host runnerHost
	// entry is the autostart entry as Plan read it.
	entry host.Autostart
	// wslPending is true when Apply set the .wslconfig key while the VM
	// ran, so it takes effect after the next wsl --shutdown.
	wslPending bool
	// lg is the provider's login, see login.
	lg *login
}

func (a *runnerAdd) validate() error {
	p, ok := lookupProvider(a.p.Provider)
	if a.p.Provider == "" {
		return Errorf(CodeInvalidArgument, "station add needs a provider (claude)")
	}
	if !ok {
		return Errorf(CodeInvalidArgument, "unknown provider %q; use claude", a.p.Provider)
	}
	if err := CheckStationAdd(a.p); err != nil {
		return err
	}
	a.prov = p
	return nil
}

// CheckStationAdd checks the options of station add before anything is read.
func CheckStationAdd(p StationAddParams) error {
	if j := p.Jobs; j != "" && j != "auto" {
		if n, err := strconv.Atoi(j); err != nil || n < 1 || n > runners.MaxSlots || strconv.Itoa(n) != j {
			return Errorf(CodeInvalidArgument, "jobs must be auto or from 1 to %d, not %q", runners.MaxSlots, j)
		}
	}
	if p.Memory != "" {
		if p.Dedicated {
			return Errorf(CodeInvalidArgument, "--memory and --dedicated exclude each other")
		}
		if _, err := parseMemory(p.Memory); err != nil {
			return err
		}
	}
	if v := p.VerificationJobs; v != nil && (*v < 0 || *v > runners.MaxSlots) {
		return Errorf(CodeInvalidArgument, "verification jobs must be from 0 to %d, got %d", runners.MaxSlots, *v)
	}
	return nil
}

func (a *runnerAdd) detect(ctx context.Context) error {
	if a.host != nil {
		return nil
	}
	h, err := detectHost(ctx)
	if err != nil {
		return err
	}
	a.host = h
	return nil
}

// login is station add's login of its provider. It is kept for the whole
// operation, so Plan, Apply and ReadBack run one resolved image.
func (a *runnerAdd) login() *login {
	if a.lg == nil {
		a.lg = &login{
			p:        LoginParams{Provider: a.prov.name, Terminal: a.p.Terminal, Interact: a.p.Interact},
			ifNeeded: true,
		}
	}
	if a.host != nil {
		a.lg.host = a.host
	}
	return a.lg
}

// loginSteps are the login plan's items station add keeps: all but the
// machine start, which station add plans itself. The nested plan reports its
// checks only; the kept items are reported here.
func (a *runnerAdd) loginSteps(ctx context.Context) ([]Step, error) {
	lp, err := a.login().Plan(withoutChecked(ctx))
	if err != nil {
		return nil, err
	}
	steps := []Step{}
	for _, s := range lp.Steps {
		if s.Action != actStart {
			steps = append(steps, s)
		}
	}
	Checked(ctx, steps...)
	return steps, nil
}

// The item steps of station add that station remove and the read-back share.
func wslStep() Step {
	return Step{ID: "wslconfig", Action: actSetWSLConfig, Target: host.WSLConfig, Next: "set"}
}

func autostartStep(action string, as host.Autostart) Step {
	return Step{ID: "autostart", Action: action, Target: entryName(as)}
}

func lingerStep(where string) Step {
	return Step{ID: "linger", Action: actLinger, Target: where, Next: "enabled"}
}

// entryState names an autostart entry's state.
func entryState(as host.Autostart) string {
	switch {
	case as.Current:
		return "current"
	case as.Present:
		return "outdated"
	}
	return "absent"
}

// hostSteps are the host items that keep the machine and its station up
// while the host is on: the .wslconfig key on a WSL machine and the
// autostart entry, each no change when in place. They only read.
func (a *runnerAdd) hostSteps(ctx context.Context) ([]Step, error) {
	steps := []Step{}
	if a.host.WSL() {
		Checking(ctx, host.WSLConfig)
		if err := a.host.CheckWSL(ctx); err != nil {
			return nil, autostartError(ctx, err)
		}
		set, err := a.host.IdleTimeoutSet()
		if err != nil {
			return nil, autostartError(ctx, err)
		}
		s := wslStep()
		s.Detail, s.Current, s.NoChange = wslConfigValue, "not set", set
		if set {
			s.Current = "set"
		} else if !a.host.NeedsStart() {
			s.Detail += "; takes effect after the next wsl --shutdown; station add does not shut down the VM"
		}
		steps = append(steps, s)
	}
	Checking(ctx, "autostart entry")
	as, err := a.host.Autostart(ctx)
	if err != nil {
		return nil, autostartError(ctx, err)
	}
	a.entry = as
	if as.Kind != "" {
		s := autostartStep(actRegisterAutostart, as)
		s.Detail, s.Current, s.Next, s.NoChange = entryTriggers(as.Kind), entryState(as), "current", as.Current
		if as.Present && !as.Current {
			s.Detail += "; replaces the registered one: " + as.Outdated
		}
		steps = append(steps, s)
	}
	return steps, nil
}

// applyHostSteps applies the plan's changing host steps.
func (a *runnerAdd) applyHostSteps(ctx context.Context, steps []Step) error {
	for _, s := range steps {
		var err error
		switch s.Action {
		case actSetWSLConfig:
			err = Track(ctx, s, func() error {
				changed, err := a.host.EnsureIdleTimeout()
				if err != nil {
					return autostartError(ctx, err)
				}
				if changed && !a.host.NeedsStart() {
					a.wslPending = true
				}
				return nil
			})
		case actRegisterAutostart:
			err = Track(ctx, s, func() error {
				as, err := a.host.EnsureAutostart(ctx)
				if err != nil {
					return autostartError(ctx, err)
				}
				if as.Kind != "" && !as.Current {
					return Errorf(CodeAutostartFailed, "%s was registered, but reads back different: %s", entryName(as), as.Outdated)
				}
				return nil
			})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *runnerAdd) probe(ctx context.Context) (hostProbe, error) {
	return probeHost(ctx, a.host, CodeStationInstallFailed)
}

// script runs a runner-host script; a failure is runner_install_failed with
// the child's exit status and the masked end of its stderr and stdout.
func (a *runnerAdd) script(ctx context.Context, what, script string, stdin io.Reader, secret string, args ...string) (string, error) {
	out, _, err := hostScriptOutput(ctx, a.host, CodeStationInstallFailed, what, script, stdin, secret, args...)
	return out, err
}

// findStep returns the first step with action.
func findStep(steps []Step, action string) (Step, bool) {
	for _, s := range steps {
		if s.Action == action {
			return s, true
		}
	}
	return Step{}, false
}

// promptStop returns the error that ends a station add run with --no-prompt
// when the plan needs the Nibfin App authorization or a provider login, which
// only a person can complete in their own terminal; it returns nil otherwise.
// The authorization is reported first, as the one command guides both. The
// error carries the command and the plan; nothing has been written for it.
func (a *runnerAdd) promptStop(plan Plan) error {
	if !a.p.NoPrompt {
		return nil
	}
	var auth bool
	var logins []string
	for _, s := range Appliable(plan.Steps) {
		switch {
		case s.ID == idAuth:
			auth = true
		case strings.HasPrefix(s.ID, "login:"):
			logins = append(logins, strings.TrimPrefix(s.ID, "login:"))
		}
	}
	if !auth && len(logins) == 0 {
		return nil
	}
	command := StationAddCommand(a.p)
	var err *Error
	switch {
	case auth && len(logins) > 0:
		err = &Error{Code: CodeAuthUnavailable, Err: fmt.Errorf("authorization needed: authorize the Nibfin App and log in to %s in your own terminal: run %s", strings.Join(logins, ", "), command)}
	case auth:
		err = &Error{Code: CodeAuthUnavailable, Err: fmt.Errorf("authorization needed: authorize the Nibfin App in your own terminal: run %s", command)}
	default:
		err = &Error{Code: CodeLoginNeeded, Err: fmt.Errorf("%s is not logged in: log in in your own terminal: run %s", strings.Join(logins, ", "), command)}
	}
	err.Command, err.Plan = command, &plan
	return err
}

// StationAddCommand is the station add command line that reproduces p in a
// person's own terminal: the provider and the options given, without --yes,
// --json or --no-prompt, so it previews, asks and guides the authorization
// and the login.
func StationAddCommand(p StationAddParams) string {
	parts := []string{"gh", "nibfin", "station", "add", shellWord(p.Provider)}
	if p.Jobs != "" {
		parts = append(parts, "--jobs", shellWord(p.Jobs))
	}
	if p.Memory != "" {
		parts = append(parts, "--memory", shellWord(p.Memory))
	}
	if p.Dedicated {
		parts = append(parts, "--dedicated")
	}
	if p.VerificationJobs != nil {
		parts = append(parts, "--verification-jobs", strconv.Itoa(*p.VerificationJobs))
	}
	switch {
	case p.CodeFromStdin:
		parts = append(parts, "--code", "-")
	case p.Code != "":
		parts = append(parts, "--code", shellWord(p.Code))
	}
	return strings.Join(parts, " ")
}

// shellWord single-quotes s unless it only has characters a shell leaves
// alone.
func shellWord(s string) string {
	safe := s != ""
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_.,:/=@%+", r)) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
