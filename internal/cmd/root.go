// Package cmd is the gh nibfin command tree. Each handler maps its arguments
// onto one entry point of the shared operation layer: internal/op, or a
// package of that layer such as internal/upgrade.
package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/cli/go-gh/v2/pkg/browser"
	"github.com/spf13/cobra"

	"github.com/taco3064/gh-nibfin/internal/dashboard"
	"github.com/taco3064/gh-nibfin/internal/image"
	"github.com/taco3064/gh-nibfin/internal/initrepo"
	"github.com/taco3064/gh-nibfin/internal/live"
	"github.com/taco3064/gh-nibfin/internal/op"
	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/setup"
	"github.com/taco3064/gh-nibfin/internal/status"
	"github.com/taco3064/gh-nibfin/internal/upgrade"
)

// ops holds the operation entry points the handlers and the Dashboard API
// call. Tests replace it.
var ops = dashboard.Ops{
	StationAdd:    op.StationAdd,
	StationRemove: op.StationRemove,
	Login:         op.Login,
	Init:          initrepo.New,
	Upgrade:       upgrade.New,
	Status:        status.New,
	Pause:         op.Pause,
	Resume:        op.Resume,
	Setup:         setup.New,
	HostCode:      setup.HostCode,
	HostList:      setup.HostList,
	HostRevoke:    setup.HostRevoke,
}

// station add, station remove and login reach the gh user and the Nibfin Worker
// through setup; the CLI and the Dashboard share the wiring.
func init() {
	op.Nibfin = setup.HostSide{}
}

var providers = []string{"claude", "codex"}

// providerArg declares the provider positional of station add, station
// remove and login.
func providerArg(required bool) dashboard.Arg {
	return dashboard.Arg{Name: "provider", Required: required, Allowed: providers, Param: "provider"}
}

// Execute runs gh nibfin with args and returns the process exit code. An
// error goes to stderr as "<code>: <message>"; with --json it is also written
// to stdout as {"code","message"}.
func Execute(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var jsonOut bool
	root := newRoot(stdin, stdout, stderr, &jsonOut)
	root.SetArgs(args)
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	if _, err := root.ExecuteC(); err != nil {
		// Every error from a handler carries a code; one without a code comes
		// from cobra's argument and flag parsing.
		if op.Code(err) == "" {
			err = op.Wrap(op.CodeInvalidArgument, err)
		}
		e := op.AsError(err)
		fmt.Fprintf(stderr, "%s: %s\n", e.Code, e.Error())
		if jsonOut {
			writeJSON(stdout, e)
		}
		return 1
	}
	return 0
}

// version is the release version, set only at build time with -ldflags -X. It
// is empty in a build from source.
var version string

// versionLine is what gh nibfin --version prints.
func versionLine() string {
	if d := image.Pinned(); d != "" {
		return fmt.Sprintf("gh nibfin %s (image %s@%s)", version, image.Repository, d)
	}
	return "gh nibfin development build (follows the latest signed main image on GHCR)"
}

func newRoot(stdin io.Reader, stdout, stderr io.Writer, jsonOut *bool) *cobra.Command {
	root := &cobra.Command{
		Use:         "nibfin",
		Annotations: map[string]string{cobra.CommandDisplayNameAnnotation: "gh nibfin"},
		Short:       "Run and manage Nibfin from the GitHub CLI",
		Long: "Run and manage Nibfin from the GitHub CLI.\n\n" +
			"Every GitHub API call is retried up to 3 times on any error, with one\n" +
			"\"nibfin: GitHub API ... retry N of 3\" line on stderr per retry; the last\n" +
			"attempt's error is the one reported. A 404 that means \"absent\" is an\n" +
			"answer, not an error, and is not retried.",
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       versionLine(),
	}
	root.SetVersionTemplate("{{.Version}}\n")
	// Every command checks the profile of the environment before it reads or
	// writes anything (internal/profile). --help and argument errors come
	// first and read nothing.
	root.PersistentPreRunE = func(*cobra.Command, []string) error {
		if err := profile.Check(); err != nil {
			return op.Wrap(op.CodeInvalidArgument, err)
		}
		return nil
	}
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return op.Wrap(op.CodeInvalidArgument, err)
	})
	root.CompletionOptions.DisableDefaultCmd = true

	// run executes a changing operation through op.Run with the CLI Confirmer.
	run := func(c *cobra.Command, o op.Operation, yes bool) error {
		// Each item's progress is one line on stderr.
		ctx := op.WithProgress(c.Context(), func(e op.Event) { fmt.Fprintln(stderr, progressLine(e)) })
		_, r, err := op.Run(ctx, o, confirmer{yes: yes, stdin: stdin, stderr: stderr})
		// The items read back are printed also when the read-back fails.
		if r != nil {
			writeResult(stdout, r, false)
		}
		return err
	}

	station := &cobra.Command{
		Use:   "station",
		Short: "Manage your station and the stations registered to the Nibfin Worker",
		// Without RunE cobra shows help and exits 0 for an unknown
		// subcommand, so a missing one fails
		// here and the declared NoArgs refuses an unknown one.
		RunE: func(c *cobra.Command, _ []string) error {
			return op.Errorf(op.CodeInvalidArgument, "%q requires a subcommand: add, remove, code, list or revoke", c.CommandPath())
		},
	}
	declareArgs(station)

	var addJobs int
	var addYes bool
	var addCode string
	var addVerification optionalInt
	stationAdd := &cobra.Command{
		Use:   "add <claude|codex>",
		Short: "Add a provider's concurrent jobs to your station",
		Long: "Add concurrent jobs of a provider to your station on this host (the Linux host, or the\n" +
			"podman machine VM):\n\n" +
			"  station add <claude|codex> [--jobs N] [--verification-jobs N] [--code CODE]\n\n" +
			"station add adds --jobs concurrent jobs of the provider to your station, the nibfin-host of\n" +
			"your gh user, which belongs to you and not to a repository. It registers the station with\n" +
			"the shared Nibfin Worker, with the Nibfin App's authorization (it shows a device code when\n" +
			"it has no usable token), in every installation where you have registered a repository with\n" +
			"gh nibfin init. With none yet, nibfin-host is installed but not started; it connects when\n" +
			"gh nibfin init runs in a repository.\n\n" +
			"The first run installs nibfin-host from the latest attested image as a rootless Podman\n" +
			"quadlet, the systemd user service nibfin-host-<user id>.service (unit\n" +
			"~/.config/containers/systemd/nibfin-host-<user id>.container; settings and host key in\n" +
			"~/.local/share/nibfin/host/<user id>, under XDG_CONFIG_HOME and XDG_DATA_HOME when set),\n" +
			"enables podman.socket and linger so it runs after logout and reboot, and registers the\n" +
			"station with the Nibfin Worker. A host key goes only into host-key, or into\n" +
			"host-keys/<connection id> for a further installation (mode 0600). A station registered with\n" +
			"a Worker from before the shared one is registered again, with the latest image.\n" +
			"Each GitHub user on the host has their own station; they never replace each other.\n" +
			"A Podman without Quadlet stops station add before any write: install or upgrade Podman.\n" +
			"Settings you added, such as a provider's model, limits or other providers, are kept.\n" +
			"--verification-jobs sets how many verification jobs the station runs at once, apart from\n" +
			"the providers' jobs (0 to 64): without it the current count is kept, and a new station\n" +
			"has 1.\n\n" +
			"A provider's model in nibfin-host's settings.json applies to every kind of work of that\n" +
			"provider's jobs on this host, ahead of the repository's models entry in .nibfin/settings.json;\n" +
			"restart nibfin-host after changing it.\n\n" +
			"With --code the station also serves an installation as a hosting operator: the code, shown\n" +
			"as <installation id>.<code> by gh nibfin station code, comes from that installation's admin\n" +
			"and works once, within one hour. station add first makes sure the provider is on the\n" +
			"station, installing the station when there is none, and gives a provider that has no jobs\n" +
			"yet --jobs of them; a provider that already has jobs keeps its count (to add more, run\n" +
			"station add without --code). Then it registers the station under its name with the code,\n" +
			"keeps the key only in host-keys/hosting-<installation id> (mode 0600), adds one hosting\n" +
			"connection to settings.json and restarts nibfin-host. That connection runs verification\n" +
			"jobs only; your own connections and settings are kept. It refuses an installation the\n" +
			"station already serves as yours. When a run lost the key (the code is then spent), the\n" +
			"admin revokes the station (gh nibfin station revoke) and gives a new code.",
		RunE: func(c *cobra.Command, args []string) error {
			if err := checkCount(addJobs); err != nil {
				return err
			}
			// An empty --code would read as the form without one.
			if c.Flags().Changed("code") && addCode == "" {
				return op.Errorf(op.CodeInvalidArgument, "--code is empty")
			}
			p := op.StationAddParams{Provider: args[0], Jobs: addJobs, Code: addCode}
			if c.Flags().Changed("verification-jobs") {
				p.VerificationJobs = addVerification.n
			}
			p.Terminal, p.Interact = loginIO(stdin, stdout, stderr)
			return run(c, ops.StationAdd(p), addYes)
		},
	}
	declareArgs(stationAdd, providerArg(true))
	declareAPI(stationAdd, "station-add")
	stationAdd.Flags().IntVar(&addJobs, "jobs", op.DefaultRunnerAddCount, "number of the provider's concurrent jobs to add; with --code, the provider's jobs when it has none on the station yet")
	declareParam(stationAdd, "jobs", "jobs")

	stationAdd.Flags().Var(&addVerification, "verification-jobs", "verification jobs the station runs at once, apart from the providers' jobs (default 1 on a new station; without the flag the current count is kept)")
	declareParam(stationAdd, "verification-jobs", "verificationJobs")
	stationAdd.Flags().StringVar(&addCode, "code", "", "one-time registration code of an installation's admin: after making sure the provider is on the station, register the station in that installation for verification jobs; a provider that already has jobs keeps its count")
	declareParam(stationAdd, "code", "code")
	addYesFlag(stationAdd, &addYes)

	// Each of code, list and revoke acts on the installation of the caller's
	// account, or with --org of an organization's.
	addHostOrgFlag := func(c *cobra.Command, v *string) {
		c.Flags().StringVar(v, "org", "", "act on the stations of this organization, which you are an active admin of (default: your own account's)")
		declareParam(c, "org", "org")
	}
	const ownerNote = "\n\nIt acts on the Nibfin App's installation on your account, or with --org on that of an\norganization you are an admin of, and needs the Nibfin App's authorization (gh nibfin setup).\nWhere the App is not installed it stops with app_not_installed and the install link."

	var codeOrg string
	var codeYes bool
	hostCode := &cobra.Command{
		Use:   "code",
		Short: "Create a one-time station registration code",
		Long: "Create a one-time station registration code of the installation and show it as\n" +
			"<installation id>.<code>, with its expiry and the command the hosting operator runs. The\n" +
			"code works once, within one hour. It is\n" +
			"shown only in this result: gh nibfin stores it nowhere. The operator does not need to be a\n" +
			"member of your organization. A station registered with it runs verification jobs only." + ownerNote,
		RunE: func(c *cobra.Command, _ []string) error {
			return run(c, ops.HostCode(setup.HostCodeParams{Org: codeOrg}), codeYes)
		},
	}
	declareArgs(hostCode)
	declareAPI(hostCode, "station-code")
	addHostOrgFlag(hostCode, &codeOrg)
	addYesFlag(hostCode, &codeYes)

	var listOrg string
	hostList := &cobra.Command{
		Use:   "list",
		Short: "List the stations registered to the Nibfin Worker",
		Long: "List every station registered in the installation: <user id>:<name>, the login that\n" +
			"registered it (or created its code), code or gh for how it registered, online or offline,\n" +
			"and when it was created. It only reads." + ownerNote,
		RunE: func(c *cobra.Command, _ []string) error {
			_, res, err := op.ReadBack(c.Context(), ops.HostList(setup.HostListParams{Org: listOrg}))
			if err != nil {
				return err
			}
			if *jsonOut {
				writeResult(stdout, res, true)
			} else {
				writeHosts(stdout, res)
			}
			return nil
		},
	}
	declareArgs(hostList)
	declareAPI(hostList, "station-list")
	addHostOrgFlag(hostList, &listOrg)
	addJSONFlag(hostList, jsonOut)

	var revokeOrg string
	var revokeYes bool
	hostRevoke := &cobra.Command{
		Use:   "revoke <user id>:<name>",
		Short: "Revoke a station registered to the Nibfin Worker",
		Long: "Revoke a station registered in the installation, named as gh nibfin station list shows it.\n" +
			"Its key stops working, the Worker closes its connections and queues its unfinished jobs\n" +
			"again. A station that is already gone needs no change. Revoking this machine's own station\n" +
			"stops its link until station add registers it again." + ownerNote,
		RunE: func(c *cobra.Command, args []string) error {
			return run(c, ops.HostRevoke(setup.HostRevokeParams{Org: revokeOrg, Host: args[0]}), revokeYes)
		},
	}
	declareArgs(hostRevoke, dashboard.Arg{Name: "station", Required: true, Param: "station"})
	declareAPI(hostRevoke, "station-revoke")
	addHostOrgFlag(hostRevoke, &revokeOrg)
	addYesFlag(hostRevoke, &revokeYes)

	var removeJobs int
	var removeYes, deleteLogin bool
	stationRemove := &cobra.Command{
		Use:   "remove <claude|codex>",
		Short: "Remove a provider's concurrent jobs from your station",
		Long: "Remove concurrent jobs of a provider from your station on this host (the Linux host, or the\n" +
			"podman machine VM).\n\n" +
			"station remove lowers the provider's jobs of your gh user's station (without --jobs, all\n" +
			"of them) and restarts nibfin-host at once: running jobs keep running and finish, and no new\n" +
			"job beyond the new count starts. When no job of any provider remains, it waits until no job\n" +
			"runs (it reads nibfin-host's status feed; no timer), stops nibfin-host, removes its unit,\n" +
			"revokes the key of every connection with the Worker and deletes them. settings.json stays\n" +
			"with 0 jobs, its verification job count and your own connections, which a later station add\n" +
			"registers again; hosting connections are removed, as only a new code renews them.\n" +
			"--delete-login deletes the provider's login (the\n" +
			"nibfin-home-<provider> volume) once no job of it remains. The autostart entry goes\n" +
			"when no other nibfin-host on this host needs it.\n\n" +
			"Without a station of yours on this host it stops with no_stations; add one first with\n" +
			"gh nibfin station add <provider>. On a stopped podman machine it stops with machine_stopped.",
		RunE: func(c *cobra.Command, args []string) error {
			// Without --jobs, 0 removes them all.
			if c.Flags().Changed("jobs") {
				if err := checkCount(removeJobs); err != nil {
					return err
				}
			}
			return run(c, ops.StationRemove(op.StationRemoveParams{Provider: args[0], Jobs: removeJobs, DeleteLogin: deleteLogin}), removeYes)
		},
	}
	declareArgs(stationRemove, providerArg(true))
	declareAPI(stationRemove, "station-remove")
	stationRemove.Flags().IntVar(&removeJobs, "jobs", 0, "number of the provider's concurrent jobs to remove (default: all)")
	declareParam(stationRemove, "jobs", "jobs")
	stationRemove.Flags().BoolVar(&deleteLogin, "delete-login", false, "also delete the provider login when no job of it remains")
	declareParam(stationRemove, "delete-login", "deleteLogin")
	addYesFlag(stationRemove, &removeYes)
	station.AddCommand(stationAdd, stationRemove, hostCode, hostList, hostRevoke)

	login := &cobra.Command{
		Use:   "login [claude|codex]",
		Short: "Log in to a provider for your station",
		Long: "Log in to a provider for your station on this host, in the Nibfin image.\n\n" +
			"Only providers with jobs in your gh user's station on this host are offered, and the\n" +
			"login runs that nibfin-host's image. Without such a job it stops with no_stations: add\n" +
			"jobs first with gh nibfin station add <provider>.",
		RunE: func(c *cobra.Command, args []string) error {
			p := op.LoginParams{}
			if len(args) == 1 {
				p.Provider = args[0]
			}
			p.Terminal, p.Interact = loginIO(stdin, stdout, stderr)
			return run(c, ops.Login(p), false)
		},
	}
	declareArgs(login, providerArg(false))
	declareAPI(login, "login")

	var setupOrg string
	var setupYes bool
	setupCmd := &cobra.Command{
		Use:   "setup",
		Short: "Install the Nibfin App",
		Long: "Install the Nibfin App, which the Nibfin owner runs, on the current gh account, or with\n" +
			"--org on an organization you are an active admin of. setup creates no App and no Worker and\n" +
			"signs in to no other service.\n" +
			"\n" +
			"setup opens the App's install page: choose the account, choose the repositories it covers,\n" +
			"then click Install. It waits up to 15 minutes for the installation, reading it back through\n" +
			"the Nibfin Worker every few seconds; Ctrl-C stops only the wait. It then prints the account,\n" +
			"the repositories covered and any permission or event the installation has yet to accept,\n" +
			"with the link where its admin accepts them. Without the installation the install item is not\n" +
			"confirmed: finish installing and run setup again. When the App is already installed, running\n" +
			"setup again only reports.\n" +
			"\n" +
			"To read the installation back, setup authorizes the Nibfin App for your account the first\n" +
			"time: it shows a code and opens GitHub's device page, where you enter it. Authorize as the\n" +
			"account gh is signed in as; another account is refused and nothing is stored. The token, which\n" +
			"can do only what the App may do, is kept on this machine in a file with mode 0600 and\n" +
			"refreshed when it expires; when it can no longer be refreshed, the code is shown again. Your\n" +
			"gh login token is never sent to the Nibfin Worker.",
		RunE: func(c *cobra.Command, _ []string) error {
			p := setup.Params{Org: setupOrg}
			p.Terminal, p.Interact = loginIO(stdin, stdout, stderr)
			return run(c, ops.Setup(p), setupYes)
		},
	}
	declareArgs(setupCmd)
	declareAPI(setupCmd, "setup")
	setupCmd.Flags().StringVar(&setupOrg, "org", "", "install the App on this organization, which you are an active admin of (default: your account)")
	declareParam(setupCmd, "org", "org")
	addYesFlag(setupCmd, &setupYes)

	repoCmd := func(use, short string, entry func(repo string) op.Operation) *cobra.Command {
		var repo string
		var yes bool
		c := &cobra.Command{
			Use:   use,
			Short: short,
			RunE: func(c *cobra.Command, _ []string) error {
				r, err := repoResolver(repo)
				if err != nil {
					return err
				}
				return run(c, entry(r), yes)
			},
		}
		declareArgs(c)
		declareAPI(c, use)
		addRepoFlag(c, &repo)
		addYesFlag(c, &yes)
		return c
	}
	initCmd := repoCmd("init", "Set up Nibfin in a repository", func(repo string) op.Operation {
		p := initrepo.Params{Repo: repo}
		p.Terminal, p.Interact = loginIO(stdin, stdout, stderr)
		return ops.Init(p)
	})
	initCmd.Long = "Set up Nibfin in a repository.\n\n" +
		"init registers that you, the current gh user, use Nibfin in the repository, with the shared\n" +
		"Nibfin Worker, and writes no file, Secret or variable; it installs no station. It works only\n" +
		"with repositories on github.com (on another host it stops with invalid_argument). It uses\n" +
		"the Nibfin App's authorization (it shows a device code when it has no usable token). When\n" +
		"the App's installation does not cover the repository it stops before any write with\n" +
		"app_not_installed and the install link; without admin rights, ask an admin to install it.\n" +
		"When this machine has your station and it does not serve the repository's installation yet,\n" +
		"init registers it there, keeps the key in a file with mode 0600 and restarts nibfin-host\n" +
		"once no job is running.\n\n" +
		"Without admin rights init changes no repository setting: it only registers.\n" +
		"As an admin it also sets the labels request, scope, shaped, delivered, pause and\n" +
		"pending; pull request creation limited to collaborators; \"Automatically delete head\n" +
		"branches\" off; only rebase merge allowed; \"Require branches to be up to date before\n" +
		"merging\" off in the repository rulesets and the branch protection on the default branch,\n" +
		"with every other rule kept (it lists inherited organization or enterprise rulesets as a\n" +
		"note with their link); and a repository ruleset on the default branch that requires a\n" +
		"pull request (0 approvals, stale approvals dismissed on push, conversations resolved)\n" +
		"and blocks force pushes and deletion: it creates one when none applies and otherwise\n" +
		"adds only what is missing to the repository ruleset, keeping everything else (on a\n" +
		"private repository whose plan has no rulesets it writes nothing and says so).\n\n" +
		"Only when .nibfin/settings.json on the default branch sets \"waitForCi\": true does it\n" +
		"also add the CI jobs that ran on the latest pull request as required status checks,\n" +
		"without up to date (with no CI job found it adds none and says so). Otherwise\n" +
		"(after-merge mode, the default) it adds no required status check and keeps those the\n" +
		"repository already has; a .nibfin/settings.json that cannot be parsed counts as\n" +
		"after-merge mode and is reported. The old root .nibfin.json is no longer read: a\n" +
		"repository with only that file counts as after-merge mode, and init reports it with a\n" +
		"note to move it to .nibfin/settings.json.\n\n" +
		"When old Nibfin workflow files are on the default branch, init opens one PR from\n" +
		"nibfin-maint/remove-workflows that only deletes them (deleting them needs the workflow\n" +
		"scope: gh auth refresh -s workflow).\n\n" +
		"GitHub offers Issues \"Creation allowed by: Collaborators only\" only in the web UI;\n" +
		"init prints the Settings link to set it there."
	var upgradeRepo string
	var upgradeYes bool
	upgradeCmd := &cobra.Command{
		Use:   "upgrade",
		Short: "Upgrade Nibfin on this host",
		RunE: func(c *cobra.Command, _ []string) error {
			p := upgrade.Params{Repo: upgradeRepo}
			p.Terminal, p.Interact = loginIO(stdin, stdout, stderr)
			return run(c, ops.Upgrade(p), upgradeYes)
		},
	}
	declareArgs(upgradeCmd)
	declareAPI(upgradeCmd, "upgrade")
	addRepoFlag(upgradeCmd, &upgradeRepo)
	addYesFlag(upgradeCmd, &upgradeYes)
	upgradeCmd.Long = "Upgrade Nibfin. It takes no version: it moves to the latest attested image: the one this\n" +
		"release pins, or GHCR's latest attested main image in a build from source.\n\n" +
		"It changes no repository; -R is ignored. It updates only this machine:\n\n" +
		"- nibfin-host on this host gets the latest image and the current quadlet unit; its\n" +
		"  providers, jobs, models, scripted jobs, verification jobs and limits are kept. It is\n" +
		"  restarted only\n" +
		"  once no job runs (upgrade waits on nibfin-host's status feed); running jobs keep their\n" +
		"  image. A machine without a station has nothing to update. A station from before the shared\n" +
		"  Worker is refused: run gh nibfin station add.\n" +
		"- No Worker is deployed and no App is changed. For an installation that has yet to accept\n" +
		"  new permissions of the App it prints the link where its admin accepts them."

	var statusRepo string
	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Show your station, logins and the Issues Nibfin works on",
		Long: "Show your station, logins and the Issues Nibfin works on. It only reads.\n\n" +
			"Always: the podman machine and its free memory, this machine's nibfin-host with its\n" +
			"jobs, each provider's login, the Nibfin Worker's build commit and, per\n" +
			"installation of the Nibfin App, your registered repositories. With a station here, each\n" +
			"installation it serves is read with its host key: stations, queue, queued and running jobs,\n" +
			"job records and diagnostics. Without one, status shows only your installations and\n" +
			"registrations, read with the Nibfin App's authorization (gh nibfin setup), and says that\n" +
			"this machine has no station yet.\n\n" +
			"Without -R (the person view): your open scope or request Issues across\n" +
			"repositories, with pause/pending, the pending comment, blockers and Nibfin jobs.\n" +
			"With -R (the repository view): all open Issues of that repository the same way,\n" +
			"whether the repository is registered with a Worker and its last Nibfin job.",
		RunE: func(c *cobra.Command, _ []string) error {
			// Without -R the person view needs no repository.
			var r string
			if statusRepo != "" {
				var err error
				if r, err = repoResolver(statusRepo); err != nil {
					return err
				}
			}
			_, res, err := op.ReadBack(c.Context(), ops.Status(op.RepoParams{Repo: r}))
			if err != nil {
				return err
			}
			if *jsonOut {
				writeResult(stdout, res, true)
			} else {
				writeStatus(stdout, res)
			}
			return nil
		},
	}
	declareArgs(statusCmd)
	declareAPI(statusCmd, "status")
	statusCmd.Flags().StringVarP(&statusRepo, "repo", "R", "", "show the repository view of [HOST/]OWNER/REPO (default: the person view)")
	declareParam(statusCmd, "repo", "repo")
	addJSONFlag(statusCmd, jsonOut)

	issuesCmd := func(use, short, long string, entry func(*cobra.Command, op.IssuesParams) (op.Operation, error)) *cobra.Command {
		var repo string
		c := &cobra.Command{
			Use:   use + " <issue>...",
			Short: short,
			Long: short + ".\n\nAn issue is a number (N or #N) in the -R repository, or an Issue URL.\n" +
				"Several issues can be given at once; there is no confirmation step." + long,
			RunE: func(c *cobra.Command, args []string) error {
				// Only numbers need a repository, so URL-only calls work
				// outside a checkout.
				var r string
				if repo != "" || op.HasIssueNumber(args) {
					var err error
					if r, err = repoResolver(repo); err != nil {
						return err
					}
				}
				o, err := entry(c, op.IssuesParams{Repo: r, Issues: args})
				if err != nil {
					return err
				}
				return run(c, o, false)
			},
		}
		declareArgs(c, dashboard.Arg{Name: "issue", Required: true, Repeatable: true, Param: "issues"})
		declareAPI(c, use)
		addRepoFlag(c, &repo)
		return c
	}
	pause := issuesCmd("pause", "Pause Nibfin work on Issues", "", func(_ *cobra.Command, p op.IssuesParams) (op.Operation, error) {
		return ops.Pause(p), nil
	})
	var option int
	var reply string
	resume := issuesCmd("resume", "Resume Nibfin work on Issues",
		"\n\nOn one pending Issue whose repair record waits for a choice (gh nibfin status\n"+
			"shows its options, which are suggestions), it first writes the decision, then\n"+
			"removes pause and pending, and reads both back:\n"+
			"  --option N      writes the marked decision comment for option N.\n"+
			"  --reply TEXT    posts TEXT, trimmed, as one ordinary comment without a marker;\n"+
			"                  Nibfin's next Shape run takes it as written. For a long reply\n"+
			"                  use the shell, for example --reply \"$(cat reply.md)\".\n"+
			"Use one of them, not both.",
		func(c *cobra.Command, p op.IssuesParams) (op.Operation, error) {
			if c.Flags().Changed("option") && option < 1 {
				return nil, op.Errorf(op.CodeInvalidArgument, "--option must be 1 or more, got %d", option)
			}
			// An empty --reply would read as no reply at all, a plain
			// resume, so it is refused here.
			if c.Flags().Changed("reply") && strings.TrimSpace(reply) == "" {
				return nil, op.Errorf(op.CodeInvalidArgument, "--reply is empty; write the decision in your own words")
			}
			return ops.Resume(op.ResumeParams{IssuesParams: p, Option: option, Reply: reply}), nil
		})
	resume.Flags().IntVar(&option, "option", 0, "answer the repair record's options with option N (one Issue)")
	declareParam(resume, "option", "option")
	resume.Flags().StringVar(&reply, "reply", "", "answer the repair record in your own words; posted as written (one Issue)")
	declareParam(resume, "reply", "reply")

	var port int
	var noBrowser bool
	dashboard := &cobra.Command{
		Use:   "dashboard",
		Short: "Start the local Dashboard",
		Long: "Start the local Dashboard server in the foreground; Ctrl-C stops it.\n\n" +
			"It listens on 127.0.0.1 only and opens your browser on a session URL. The proof in\n" +
			"that URL works once: the first page or client that opens it gets the run's only\n" +
			"session, with the same access as your gh login on this machine, and the terminal\n" +
			"prints \"session opened\". Keep the URL private until then; restart for a new one.\n" +
			"--no-browser prints the session URL instead of opening a browser.\n\n" +
			"The page is the Dashboard UI built from dashboard/; a binary built without it serves\n" +
			"a placeholder page. The API is under /api/.",
		// dashboard starts the server that serves the Dashboard API, so it
		// has no API equivalent and runs no operation through op.Run.
		RunE: func(c *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(c.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			// Ready, the browser goroutine and SessionOpened write concurrently.
			var mu sync.Mutex
			out, errOut := syncWriter{&mu, stdout}, syncWriter{&mu, stderr}
			return dashboardServe(ctx, dashboard.Options{
				Port:        port,
				Ops:         ops,
				ResolveRepo: repoResolver,
				Ready: func(sessionURL string) {
					if noBrowser {
						fmt.Fprintf(out, "Dashboard session URL (works once; Ctrl-C stops the server):\n%s\n", sessionURL)
						return
					}
					base, _, _ := strings.Cut(sessionURL, "#")
					fmt.Fprintf(out, "Dashboard: %s (opening your browser; Ctrl-C stops it)\n", base)
					// The launcher is waited on; serving must not wait for it.
					go func() {
						if err := openBrowser(sessionURL, out, errOut); err != nil {
							fmt.Fprintf(out, "cannot open a browser: %v\nopen the session URL (works once):\n%s\n", err, sessionURL)
						}
					}()
				},
				SessionOpened: func() { fmt.Fprintln(out, "session opened") },
				Commands:      commandSchema(c.Root()),
				Watch:         watchPerson,
				JobLog:        readJobLog,
				RepairJob:     repairJob,
			})
		},
	}
	declareArgs(dashboard)
	dashboard.Flags().IntVar(&port, "port", 0, "port to listen on (default: any free port)")
	dashboard.Flags().BoolVar(&noBrowser, "no-browser", false, "do not open a browser")

	root.AddCommand(setupCmd, station, login, initCmd, upgradeCmd, statusCmd, pause, resume, dashboard)
	root.SetContext(context.Background())
	return root
}

func wrapArgs(v cobra.PositionalArgs) cobra.PositionalArgs {
	return func(c *cobra.Command, args []string) error {
		return op.Wrap(op.CodeInvalidArgument, v(c, args))
	}
}

func checkCount(n int) error {
	if n < 1 {
		return op.Errorf(op.CodeInvalidArgument, "--jobs must be at least 1, got %d", n)
	}
	return nil
}

// optionalInt is an integer flag without a default value: it stays nil when
// the flag is not given. Its schema type is int, with an empty default, so
// the Dashboard form starts empty and leaves the field out.
type optionalInt struct{ n *int }

func (o *optionalInt) Set(s string) error {
	v, err := strconv.Atoi(s)
	if err != nil {
		return err
	}
	o.n = &v
	return nil
}

func (o *optionalInt) String() string {
	if o.n == nil {
		return ""
	}
	return strconv.Itoa(*o.n)
}

func (o *optionalInt) Type() string { return "int" }

func writeJSON(w io.Writer, v any) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fmt.Fprintf(w, "{\"code\":\"error\",\"message\":%q}\n", err.Error())
		return
	}
	fmt.Fprintln(w, string(b))
}

func writeResult(w io.Writer, r op.Result, asJSON bool) {
	if asJSON {
		if r == nil {
			r = op.Result{}
		}
		writeJSON(w, r)
		return
	}
	items, _ := r[op.ResultItems].([]op.Check)
	notes, hasNotes := r[op.ResultNotes].([]string)
	keys := make([]string, 0, len(r))
	for k := range r {
		switch {
		case k == op.ResultItems, k == op.ResultNotes:
		case k == "advice" && hasNotes:
			// The advice is printed as the notes.
		default:
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var manual map[string]string
	for _, k := range keys {
		if m, ok := r[k].(map[string]string); ok && k == "manual" {
			manual = m
			continue
		}
		fmt.Fprintf(w, "%s: %v\n", k, r[k])
	}
	writeChecks(w, items)
	// A step only the user can take stands on its own lines; it is the
	// note, so the notes are not repeated.
	if manual != nil {
		fmt.Fprintf(w, "\nSet in the web UI: %s\n  %s\n", manual["url"], manual["instruction"])
		return
	}
	writeNotes(w, notes)
}

// writeHosts prints station list: one line per station of the Worker.
func writeHosts(w io.Writer, r op.Result) {
	hosts, _ := r["hosts"].([]setup.RegisteredHost)
	for _, h := range hosts {
		fmt.Fprintln(w, h.ID()+"  "+h.Line())
	}
	notes, _ := r[op.ResultNotes].([]string)
	for _, n := range notes {
		fmt.Fprintln(w, n)
	}
}

// watchPerson keeps the Dashboard's person view current over the same
// status entry point the CLI calls.
func watchPerson(ctx context.Context, send func(any)) error {
	return live.Watch(ctx, live.Deps{Status: ops.Status, ReadIssue: status.ReadIssue, FollowHost: followHost, ReadNibfin: status.ReadNibfin},
		func(e live.Event) { send(e) })
}

// readCaller reads the gh user the nibfin-host reads are for. Tests replace
// it.
var readCaller = func(ctx context.Context) (op.Caller, error) { return setup.HostSide{}.Caller(ctx) }

// followHost follows the gh user's nibfin-host feed on this host for the
// Dashboard's live updates.
func followHost(ctx context.Context, send func(op.NibfinHostReport)) error {
	c, err := readCaller(ctx)
	if err != nil {
		return err
	}
	return op.FollowNibfinHost(ctx, c.ID, send)
}

// readJobLog reads the log of one of the gh user's nibfin-host jobs on this
// host for the Dashboard.
func readJobLog(ctx context.Context, id string) (string, bool, error) {
	c, err := readCaller(ctx)
	if err != nil {
		return "", false, err
	}
	return op.JobLog(ctx, c.ID, id)
}

// dashboardServe runs the Dashboard server. Tests replace it.
var dashboardServe = dashboard.Serve

// openBrowser opens url with gh's browser launcher (GH_BROWSER, the gh
// browser setting, BROWSER, then the platform's default). Tests replace it.
var openBrowser = func(url string, stdout, stderr io.Writer) error {
	return browser.New("", stdout, stderr).Browse(url)
}

// syncWriter serialises writes that share mu.
type syncWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (s syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

// repairJob is the job id a choose or act Issue names as its run record
// (status.RepairJob), for the Dashboard's run log route.
func repairJob(ctx context.Context, repo string, number int) (string, error) {
	id, err := status.RepairJob(ctx, repo, number)
	if err != nil {
		return "", err
	}
	return id, nil
}
