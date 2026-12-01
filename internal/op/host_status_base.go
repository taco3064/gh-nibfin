package op

import (
	"context"

	"github.com/taco3064/gh-nibfin/internal/host"
)

// hostBase is the part of the host report every status path reads the same
// way: the host itself and its autostart entry, the latter read from the
// host scheduler or launchd, also on a stopped machine. A host that cannot
// be detected puts its error into every part, and a stopped machine puts
// machine_stopped into memory and the providers; running is false then.
// Runners stays empty, without an error; each path fills it.
func hostBase(ctx context.Context, h runnerHost, detectErr error) (rep HostReport, running bool) {
	rep = HostReport{Runners: RunnersReport{Runners: []RunnerState{}}, Providers: []ProviderReport{}}
	if detectErr != nil {
		e := AsError(detectErr)
		rep.Host.Error, rep.Memory.Error, rep.Autostart.Error = e, e, e
		for _, p := range providerTable {
			rep.Providers = append(rep.Providers, ProviderReport{Provider: p.name, Error: e})
		}
		return rep, false
	}
	rep.Host.Describe = h.Describe()
	rep.Host.Running = !h.NeedsStart()
	if hh, ok := h.(*host.Host); ok {
		rep.Host.Machine, rep.Host.VMType = hh.Machine, hh.VMType
	}
	if as, err := h.Autostart(ctx); err != nil {
		rep.Autostart = AutostartReport{Kind: as.Kind, Name: as.Name, Error: AsError(autostartError(ctx, err))}
	} else {
		rep.Autostart = AutostartReport{Kind: as.Kind, Name: as.Name, Present: as.Present, Current: as.Current}
	}
	if !rep.Host.Running {
		e := AsError(Errorf(CodeMachineStopped, "%s is stopped; status does not start it", h.Describe()))
		rep.Memory.Error = e
		for _, p := range providerTable {
			rep.Providers = append(rep.Providers, ProviderReport{Provider: p.name, Error: e})
		}
		return rep, false
	}
	if pr, err := probeHost(ctx, h, CodeRunnerInstallFailed); err != nil {
		rep.Memory.Error = AsError(err)
	} else {
		rep.Memory.TotalKB, rep.Memory.AvailableKB = pr.memKB, pr.memAvailKB
	}
	return rep, true
}
