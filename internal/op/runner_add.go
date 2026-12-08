package op

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/host"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// RunnerAddParams are the inputs of runner add. Terminal and Interact are
// handed to the provider login when it is needed; neither is serialised.
type RunnerAddParams struct {
	Provider string `json:"provider"`
	Count    int    `json:"count"`
	// Org registers the host with the organization's Nibfin Worker, which the
	// caller is an active member of.
	Org string `json:"org,omitempty"`
	// Worker is the organization's Worker URL, for a member who cannot read
	// the record in the admin's gist, given with Org; or with Code the URL of
	// the customer's Worker to host.
	Worker string `json:"worker,omitempty"`
	// Code is a one-time host registration code of the Worker's owner. With
	// it runner add adds no Runners: it connects this host's nibfin-host to
	// Worker as a hosting connection. It is never part of a plan or an error.
	Code string `json:"code,omitempty"`
	// VerificationSlots sets how many verification slots the host's
	// nibfin-host has, apart from Runners; nil keeps the current count.
	VerificationSlots *int       `json:"verificationSlots,omitempty"`
	Terminal          *Terminal  `json:"-"`
	Interact          Interactor `json:"-"`
}

const (
	actLinger     = "enable linger"
	actAddRunners = "add runners"

	toolsVolume = "nibfin-tools"
	// memoryPerRunnerGB is the VM memory one Runner slot is counted with
	// in the memory advice.
	memoryPerRunnerGB = 3
)

// The runner-host scripts of runner add's host items. They are constants;
// only data travels as their arguments.
const (
	// lingerScript keeps the user's systemd manager running after logout.
	lingerScript = `loginctl enable-linger`
)

// runnerAdd is the part of runner add that concerns the host and the
// provider login: the inputs, the .wslconfig key, the autostart entry and
// the login. hostAdd embeds it.
type runnerAdd struct {
	p    RunnerAddParams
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
		return Errorf(CodeInvalidArgument, "runner add needs a provider (claude or codex), or --worker with --code")
	}
	if !ok {
		return Errorf(CodeInvalidArgument, "unknown provider %q; use claude or codex", a.p.Provider)
	}
	if a.p.Count < 1 {
		return Errorf(CodeInvalidArgument, "count must be at least 1, got %d", a.p.Count)
	}
	if v := a.p.VerificationSlots; v != nil && (*v < 0 || *v > runners.MaxSlots) {
		return Errorf(CodeInvalidArgument, "verification slots must be from 0 to %d, got %d", runners.MaxSlots, *v)
	}
	a.prov = p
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

// login is runner add's login of its provider. It is kept for the whole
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

// loginSteps are the login plan's items runner add keeps: all but the
// machine start, which runner add plans itself. The nested plan reports its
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

// The item steps of runner add that runner remove and the read-back share.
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

// hostSteps are the host items that keep the machine and its runners up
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
			s.Detail += "; takes effect after the next wsl --shutdown; runner add does not shut down the VM"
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

// cgroupAdvice says that container limits will fail on a Linux host whose
// cgroup v2 controllers are not delegated to the user, with how to delegate
// them and the other remedy; "" when they are.
func cgroupAdvice(pr hostProbe, remedy string) string {
	var missing []string
	for _, c := range []string{"cpu", "memory", "pids"} {
		if !pr.controllers[c] {
			missing = append(missing, c)
		}
	}
	what := ""
	switch {
	case !pr.cgroupRead:
		what = "the delegated cgroup controllers cannot be read"
	case len(missing) > 0:
		what = "the cgroup v2 controllers " + strings.Join(missing, ", ") + " are not delegated to this user"
	}
	if what == "" {
		return ""
	}
	return what + ", so container limits will fail: " +
		"delegate them with /etc/systemd/system/user@.service.d/delegate.conf containing " +
		"\"[Service]\" and \"Delegate=cpu cpuset io memory pids\", then run sudo systemctl daemon-reload and log in again or reboot " +
		"(https://rootlesscontaine.rs/getting-started/common/cgroup2/), " + remedy
}

// wslMemoryAdvice is the VM memory cap a WSL podman machine needs for n
// Runner slots.
func wslMemoryAdvice(pr hostProbe, n int) string {
	need := n * memoryPerRunnerGB
	msg := fmt.Sprintf("cap the VM memory with [wsl2] memory= in %%UserProfile%%\\.wslconfig, leaving at least %d GB for %d Runner slots (%d GB each), then run wsl --shutdown", need, n, memoryPerRunnerGB)
	if pr.memKB > 0 {
		gb := float64(pr.memKB) / (1 << 20)
		if pr.memKB < int64(need)<<20 {
			msg += fmt.Sprintf("; the VM has %.1f GB, below that minimum", gb)
		} else {
			msg += fmt.Sprintf("; the VM has %.1f GB", gb)
		}
	}
	return msg
}

func (a *runnerAdd) probe(ctx context.Context) (hostProbe, error) {
	return probeHost(ctx, a.host, CodeRunnerInstallFailed)
}

// script runs a runner-host script; a failure is runner_install_failed with
// the child's exit status and the masked end of its stderr and stdout.
func (a *runnerAdd) script(ctx context.Context, what, script string, stdin io.Reader, secret string, args ...string) (string, error) {
	out, _, err := hostScriptOutput(ctx, a.host, CodeRunnerInstallFailed, what, script, stdin, secret, args...)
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
