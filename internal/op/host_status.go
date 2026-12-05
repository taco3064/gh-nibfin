package op

import (
	"context"
	"strings"

	"github.com/taco3064/gh-nibfin/internal/runners"
)

// HostReport is the runner-host part of status. Each part carries its own
// error; reading it never fails as a whole.
type HostReport struct {
	Host      HostInfo         `json:"host"`
	Memory    MemoryReport     `json:"memory"`
	Runners   RunnersReport    `json:"runners"`
	Providers []ProviderReport `json:"providers"`
	Autostart AutostartReport  `json:"autostart"`
	// NibfinHost is the gh user's nibfin-host on this host, read on status's
	// Worker path only.
	NibfinHost *NibfinHostReport `json:"nibfinHost,omitempty"`
}

// AutostartReport is the entry that starts the podman machine at logon (a
// Task Scheduler task on Windows, a LaunchAgent on macOS). Kind is empty on
// the local Linux host, which needs none.
type AutostartReport struct {
	Kind    string `json:"kind"`
	Name    string `json:"name,omitempty"`
	Present bool   `json:"present"`
	// Current is true when the entry is the one runner add registers.
	Current bool   `json:"current"`
	Error   *Error `json:"error,omitempty"`
}

// HostInfo is the runner host itself.
type HostInfo struct {
	// Describe names the host, as in the other commands' results.
	Describe string `json:"describe,omitempty"`
	// Machine is the podman machine name; empty for the local Linux host.
	Machine string `json:"machine,omitempty"`
	VMType  string `json:"vmType,omitempty"`
	Running bool   `json:"running"`
	Error   *Error `json:"error,omitempty"`
}

// MemoryReport is the runner host's memory from /proc/meminfo, in kB.
type MemoryReport struct {
	TotalKB     int64  `json:"totalKB"`
	AvailableKB int64  `json:"availableKB"`
	Error       *Error `json:"error,omitempty"`
}

// RunnersReport is every runner slot on the host, joined with GitHub's list
// of the repository the runners serve.
type RunnersReport struct {
	Repo    string        `json:"repo,omitempty"`
	Runners []RunnerState `json:"runners"`
	// GitHubError is set when GitHub's runner list could not be read; the
	// local fields are still reported.
	GitHubError *Error `json:"githubError,omitempty"`
	// GitHubNeedsAdmin is set when GitHub's runner list (online/busy) was
	// not read because the gh login is not admin of Repo; the local fields
	// are reported.
	GitHubNeedsAdmin bool   `json:"githubNeedsAdmin,omitempty"`
	Error            *Error `json:"error,omitempty"`
}

// RunnerState is one runner of the host as read back: its local slot and
// service joined with what GitHub lists under its name.
type RunnerState struct {
	runners.Runner
	// Listed is true when GitHub lists a runner of this name.
	Listed bool   `json:"listed"`
	Status string `json:"status,omitempty"`
	Busy   bool   `json:"busy"`
}

// ProviderReport is one provider's login on the host.
type ProviderReport struct {
	Provider string `json:"provider"`
	LoggedIn bool   `json:"loggedIn"`
	Error    *Error `json:"error,omitempty"`
}

// ReadHost reads the runner host for status. It only reads: a stopped
// machine is reported, not started; the login check runs the Jobs' image
// by digest and never pulls it; no volume is created.
func ReadHost(ctx context.Context) HostReport {
	h, err := detectHost(ctx)
	rep, running := hostBase(ctx, h, err)
	if !running {
		// Without a running host the Runners cannot be read either.
		rep.Runners.Error = rep.Memory.Error
		return rep
	}
	rep.Runners = readRunners(ctx, h)
	// The check runs the image of the Jobs of the Runners' repository,
	// resolved once and only when a provider has a login volume to check.
	resolved := false
	var ref string
	var refErr error
	image := func() (string, error) {
		if !resolved {
			resolved = true
			ref, refErr = hostImage(ctx, h, rep.Runners.Repo)
		}
		return ref, refErr
	}
	for _, p := range providerTable {
		rep.Providers = append(rep.Providers, readProvider(ctx, h, p, image))
	}
	return rep
}

func readRunners(ctx context.Context, h runnerHost) RunnersReport {
	rep := RunnersReport{Runners: []RunnerState{}}
	inv, err := listRunners(ctx, h)
	if err != nil {
		rep.Error = AsError(err)
		return rep
	}
	rep.Runners = joinRunners(inv.Runners, nil)
	repo, err := runners.Repo(inv.Runners)
	if err != nil {
		rep.Error = AsError(Wrap(CodeRunnerRepoConflict, err))
		return rep
	}
	rep.Repo = repo
	if repo == "" {
		return rep
	}
	gh, err := newGitHub(repoHost(repo))
	var perms repoPerms
	if err == nil {
		perms, err = gh.RepoPermissions(ctx, repo)
	}
	if err != nil {
		rep.GitHubError = AsError(err)
		return rep
	}
	// GitHub's runner list needs admin; a collaborator's runners are
	// reported from the host only.
	if !perms.Admin {
		rep.GitHubNeedsAdmin = true
		return rep
	}
	list, err := gh.ListRunners(ctx, repo)
	if err != nil {
		rep.GitHubError = AsError(err)
		return rep
	}
	rep.Runners = joinRunners(inv.Runners, list)
	return rep
}

// JobImage returns the image the Jobs of repo (HOST/OWNER/REPO) run, as
// ghcr.io/taco3064/nibfin@sha256:<digest>, never a tag. Only status's login
// check uses it: it runs the provider CLI in that image, so the host reads
// the login the Jobs read and pulls only by digest (Proposal R8.2).
// internal/cmd sets it, because the code that reads the workflows and the
// registry imports op; tests replace it.
var JobImage func(ctx context.Context, repo string) (string, error)

// jobImage calls JobImage for status's login check; without one the image is
// unknown, and nothing falls back to a tag.
func jobImage(ctx context.Context, repo string) (string, error) {
	if JobImage == nil {
		return "", Errorf(CodeImageUnresolved, "no image resolver is configured, so the Jobs' image of %s is unknown", repo)
	}
	return JobImage(ctx, repo)
}

// hostImage is the image status's login check runs: the Jobs' image of the
// repository the Runners serve. Without Runners status names no repository,
// so the image is unknown and no check runs.
func hostImage(ctx context.Context, h runnerHost, repo string) (string, error) {
	if repo == "" {
		return "", Errorf(CodeImageUnresolved, "the repository of the Runners on %s is unknown, so the Jobs' image the login check runs cannot be read", h.Describe())
	}
	return jobImage(ctx, repo)
}

func readProvider(ctx context.Context, h runnerHost, p provider, image func() (string, error)) ProviderReport {
	rep := ProviderReport{Provider: p.name}
	has, err := volumeExists(ctx, h, p.volume())
	if err == nil && has {
		var ref string
		if ref, err = image(); err == nil {
			rep.LoggedIn, err = runCheck(ctx, h, p, statusCheckArgs(p, ref))
		}
	}
	if err != nil {
		rep.Error = AsError(err)
	}
	return rep
}

// joinRunners joins the host's runners with GitHub's list by runner name,
// which GitHub compares without case.
func joinRunners(rs []runners.Runner, list []ghRunner) []RunnerState {
	listed := map[string]ghRunner{}
	for _, g := range list {
		listed[strings.ToLower(g.Name)] = g
	}
	out := make([]RunnerState, 0, len(rs))
	for _, r := range rs {
		st := RunnerState{Runner: r}
		if g, ok := listed[strings.ToLower(r.Name)]; ok && r.Name != "" {
			st.Listed, st.Status, st.Busy = true, g.Status, g.Busy
		}
		out = append(out, st)
	}
	return out
}
