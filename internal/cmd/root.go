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
	RunnerAdd:    op.RunnerAdd,
	RunnerRemove: op.RunnerRemove,
	Login:        op.Login,
	Init:         initrepo.New,
	Upgrade:      upgrade.New,
	Status:       status.New,
	Pause:        op.Pause,
	Resume:       op.Resume,
	Setup:        setup.New,
	HostCode:     setup.HostCode,
	HostList:     setup.HostList,
	HostRevoke:   setup.HostRevoke,
}

// The login, its checks and status run the image of the Jobs by digest, and
// runner add, runner remove and login reach the gh user's setup and Nibfin
// Worker through setup; the CLI and the Dashboard share both.
func init() {
	op.Nibfin = setup.HostSide{}
}

var providers = []string{"claude", "codex"}

// providerArg declares the provider positional of runner add, runner remove
// and login.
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

	runner := &cobra.Command{
		Use:   "runner",
		Short: "Add or remove local Runners",
		// Without RunE cobra shows help and exits 0 for an unknown
		// subcommand, so a missing one fails
		// here and the declared NoArgs refuses an unknown one.
		RunE: func(c *cobra.Command, _ []string) error {
			return op.Errorf(op.CodeInvalidArgument, "%q requires a subcommand: add or remove", c.CommandPath())
		},
	}
	declareArgs(runner)

	var addCount int
	var addYes bool
	var addOrg, addWorker, addCode string
	var addVerification optionalInt
	runnerAdd := &cobra.Command{
		Use:   "add <claude|codex> | --worker URL --code CODE",
		Short: "Add Runners on this host, or connect it to a Worker to host",
		Long: "Add Runners for a provider on this host (the Linux host, or the podman machine VM).\n" +
			"It has two forms:\n\n" +
			"  runner add <claude|codex> [--count N] [--verification-slots N] [--org ORG [--worker URL]]\n" +
			"  runner add --worker URL --code CODE\n\n" +
			"A Runner is one agent slot of nibfin-host: runner add adds --count slots for the provider to\n" +
			"the nibfin-host of your gh user. Run gh nibfin setup first (once per account), or give --org.\n" +
			"Without setup, --org or a nibfin-host of yours already on this host, runner add stops before\n" +
			"any write with worker_missing; on a stopped podman machine without setup or --org it stops\n" +
			"with machine_stopped: start the machine or give --org.\n\n" +
			"The first run installs nibfin-host from the latest attested image as a rootless Podman\n" +
			"quadlet, the systemd user service nibfin-host-<user id>.service (unit\n" +
			"~/.config/containers/systemd/nibfin-host-<user id>.container; settings and host key in\n" +
			"~/.local/share/nibfin/host/<user id>, under XDG_CONFIG_HOME and XDG_DATA_HOME when set),\n" +
			"enables podman.socket and linger so it runs after logout and reboot, and registers the host\n" +
			"with your Nibfin Worker using the gh login. The Worker comes from the record gh nibfin setup\n" +
			"wrote into your secret gist, so no Cloudflare sign-in is needed. The host key goes only into\n" +
			"host-key (mode 0600).\n" +
			"Each GitHub user on the host has their own nibfin-host; they never replace each other.\n" +
			"A Podman without Quadlet stops runner add before any write: install or upgrade Podman.\n" +
			"Settings you added, such as a provider's model, limits or other providers, are kept.\n" +
			"--verification-slots sets how many verification slots the nibfin-host has, apart from\n" +
			"Runners (0 to 64): without it the current count is kept, and a new host has 1.\n\n" +
			"With --org ORG the host registers with the organization's Worker, which accepts active\n" +
			"members: an admin who ran setup --org finds it in their gist; a member gives its URL once\n" +
			"with --worker https://nibfin-<organization id>.<subdomain>.workers.dev, which is kept in\n" +
			"this host's settings and reused. Another Worker than the one this host's nibfin-host is\n" +
			"registered with is refused while it has Runners: remove them first, then add again.\n\n" +
			"A provider's model in nibfin-host's settings.json applies to every kind of work of that\n" +
			"provider's Runners on this host, ahead of the repository's models entry in .nibfin.json;\n" +
			"restart nibfin-host after changing it.\n\n" +
			"With --worker and --code this host serves another Worker as a hosting operator: the code\n" +
			"comes from that Worker's owner (gh nibfin host code) and works once, within one hour. Your\n" +
			"nibfin-host must already be installed here (runner add <claude|codex>), otherwise it stops\n" +
			"with no_runners. It registers the host under its name with the code, never sending your gh\n" +
			"token there, keeps the key only in host-keys/<connection id> (mode 0600), adds one\n" +
			"connection to settings.json and restarts nibfin-host. That connection runs verification\n" +
			"jobs only; your own Worker, other connections and settings are kept. It takes no provider,\n" +
			"--org, --verification-slots or other --count. A nibfin-host image that serves connections\n" +
			"is needed; gh nibfin upgrade updates it. When a run lost the key (the code is then spent),\n" +
			"the owner revokes the host (gh nibfin host revoke) and gives a new code.",
		RunE: func(c *cobra.Command, args []string) error {
			if err := checkCount(addCount); err != nil {
				return err
			}
			// An empty --code would read as the form that adds Runners.
			if c.Flags().Changed("code") && addCode == "" {
				return op.Errorf(op.CodeInvalidArgument, "--code is empty")
			}
			p := op.RunnerAddParams{Count: addCount, Org: addOrg, Worker: addWorker, Code: addCode}
			if len(args) == 1 {
				p.Provider = args[0]
			}
			if c.Flags().Changed("verification-slots") {
				p.VerificationSlots = addVerification.n
			}
			p.Terminal, p.Interact = loginIO(stdin, stdout, stderr)
			return run(c, ops.RunnerAdd(p), addYes)
		},
	}
	declareArgs(runnerAdd, providerArg(false))
	declareAPI(runnerAdd, "runner-add")
	runnerAdd.Flags().IntVar(&addCount, "count", op.DefaultRunnerAddCount, "number of Runners")
	declareParam(runnerAdd, "count", "count")
	runnerAdd.Flags().StringVar(&addOrg, "org", "", "register with this organization's Nibfin Worker (you are an active member)")
	declareParam(runnerAdd, "org", "org")
	runnerAdd.Flags().StringVar(&addWorker, "worker", "", "the organization's Nibfin Worker URL, given once with --org when your gists have no record of it; with --code, the Worker URL to host")
	declareParam(runnerAdd, "worker", "worker")
	runnerAdd.Flags().Var(&addVerification, "verification-slots", "verification slots of this host's nibfin-host, apart from Runners (default 1 on a new host; without the flag the current count is kept)")
	declareParam(runnerAdd, "verification-slots", "verificationSlots")
	runnerAdd.Flags().StringVar(&addCode, "code", "", "one-time host registration code of the --worker owner: connect this host's nibfin-host to that Worker for verification jobs, adding no Runners")
	declareParam(runnerAdd, "code", "code")
	addYesFlag(runnerAdd, &addYes)

	hostCmd := &cobra.Command{
		Use:   "host",
		Short: "Manage the hosts registered to your Nibfin Worker",
		// As for runner: a missing or unknown subcommand fails.
		RunE: func(c *cobra.Command, _ []string) error {
			return op.Errorf(op.CodeInvalidArgument, "%q requires a subcommand: code, list or revoke", c.CommandPath())
		},
	}
	declareArgs(hostCmd)
	// Each host command acts on the caller's Worker, or with --org on an
	// organization's.
	addHostOrgFlag := func(c *cobra.Command, v *string) {
		c.Flags().StringVar(v, "org", "", "the Nibfin Worker of this organization, which you are an active admin of (default: your own)")
		declareParam(c, "org", "org")
	}
	const ownerNote = "\n\nThe Worker is found in the record gh nibfin setup wrote into your secret gist; it needs\n" +
		"no Cloudflare sign-in. Only the Worker's owner, or with --org an active admin, can run it."

	var codeOrg string
	var codeYes bool
	hostCode := &cobra.Command{
		Use:   "code",
		Short: "Create a one-time host registration code",
		Long: "Create a one-time registration code of your Nibfin Worker and show it, with its expiry\n" +
			"and the command the hosting operator runs. The code works once, within one hour. It is\n" +
			"shown only in this result: gh nibfin stores it nowhere. The operator does not need to be a\n" +
			"member of your organization. A host registered with it runs verification jobs only." + ownerNote,
		RunE: func(c *cobra.Command, _ []string) error {
			return run(c, ops.HostCode(setup.HostCodeParams{Org: codeOrg}), codeYes)
		},
	}
	declareArgs(hostCode)
	declareAPI(hostCode, "host-code")
	addHostOrgFlag(hostCode, &codeOrg)
	addYesFlag(hostCode, &codeYes)

	var listOrg string
	hostList := &cobra.Command{
		Use:   "list",
		Short: "List the hosts registered to your Nibfin Worker",
		Long: "List every host registered to your Nibfin Worker: <user id>:<name>, the login that\n" +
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
	declareAPI(hostList, "host-list")
	addHostOrgFlag(hostList, &listOrg)
	addJSONFlag(hostList, jsonOut)

	var revokeOrg string
	var revokeYes bool
	hostRevoke := &cobra.Command{
		Use:   "revoke <user id>:<name>",
		Short: "Revoke a host of your Nibfin Worker",
		Long: "Revoke a host registered to your Nibfin Worker, named as gh nibfin host list shows it.\n" +
			"Its key stops working, the Worker closes its connections and queues its unfinished jobs\n" +
			"again. A host that is already gone needs no change. Revoking this machine's own host stops\n" +
			"its link until runner add registers it again." + ownerNote,
		RunE: func(c *cobra.Command, args []string) error {
			return run(c, ops.HostRevoke(setup.HostRevokeParams{Org: revokeOrg, Host: args[0]}), revokeYes)
		},
	}
	declareArgs(hostRevoke, dashboard.Arg{Name: "host", Required: true, Param: "host"})
	declareAPI(hostRevoke, "host-revoke")
	addHostOrgFlag(hostRevoke, &revokeOrg)
	addYesFlag(hostRevoke, &revokeYes)
	hostCmd.AddCommand(hostCode, hostList, hostRevoke)

	var removeCount int
	var removeYes, deleteLogin bool
	runnerRemove := &cobra.Command{
		Use:   "remove <claude|codex>",
		Short: "Remove Runners for a provider on this host",
		Long: "Remove Runners for a provider on this host (the Linux host, or the podman machine VM).\n\n" +
			"runner remove lowers the provider's slots of your gh user's nibfin-host (without --count, all\n" +
			"of them) and restarts nibfin-host at once: running jobs keep running and finish, and no new\n" +
			"job beyond the new count starts. When no slot of any provider remains, it waits until no job\n" +
			"runs (it reads nibfin-host's status feed; no timer), stops nibfin-host, removes its unit,\n" +
			"revokes the host key with the Worker and deletes it. settings.json stays with 0 slots and\n" +
			"its verification slot count, so a later runner add reuses its Worker. --delete-login deletes the provider's login (the\n" +
			"nibfin-home-<provider> volume) once no slot or job of it remains. The autostart entry goes\n" +
			"when no other nibfin-host on this host needs it.\n\n" +
			"Without a nibfin-host of yours on this host it stops with no_runners; add Runners first with\n" +
			"gh nibfin runner add <provider>. On a stopped podman machine it stops with machine_stopped.",
		RunE: func(c *cobra.Command, args []string) error {
			// Without --count, Count 0 removes them all.
			if c.Flags().Changed("count") {
				if err := checkCount(removeCount); err != nil {
					return err
				}
			}
			return run(c, ops.RunnerRemove(op.RunnerRemoveParams{Provider: args[0], Count: removeCount, DeleteLogin: deleteLogin}), removeYes)
		},
	}
	declareArgs(runnerRemove, providerArg(true))
	declareAPI(runnerRemove, "runner-remove")
	runnerRemove.Flags().IntVar(&removeCount, "count", 0, "number of Runners (default: all)")
	declareParam(runnerRemove, "count", "count")
	runnerRemove.Flags().BoolVar(&deleteLogin, "delete-login", false, "also delete the provider login when no Runner of it remains")
	declareParam(runnerRemove, "delete-login", "deleteLogin")
	addYesFlag(runnerRemove, &removeYes)
	runner.AddCommand(runnerAdd, runnerRemove)

	login := &cobra.Command{
		Use:   "login [claude|codex]",
		Short: "Log in to a provider for the Runners",
		Long: "Log in to a provider for the Runners on this host, in the Nibfin image.\n\n" +
			"Only providers with slots in your gh user's nibfin-host on this host are offered, and the\n" +
			"login runs that nibfin-host's image. Without such a slot it stops with no_runners: add\n" +
			"Runners first with gh nibfin runner add <provider>.",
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
		Short: "Create your Nibfin App and deploy your Nibfin Worker",
		Long: "Create the Nibfin App of the current gh account, or with --org of an organization you\n" +
			"are an active admin of, and deploy its Nibfin Worker into your Cloudflare account. Run it\n" +
			"once per account or organization; running it again fills in only what is missing.\n\n" +
			"Every run starts the latest attested Nibfin image on this host's Podman and signs in to\n" +
			"Cloudflare there with wrangler's device approval: open the URL it shows and approve. The\n" +
			"sign-in lives only in that container and ends with the run, so each run asks for one\n" +
			"approval and nothing is stored. When the login sees several Cloudflare accounts, set\n" +
			"CLOUDFLARE_ACCOUNT_ID to the one the Worker goes to.\n\n" +
			"On the first run setup creates the account's workers.dev subdomain when it has none,\n" +
			"opens GitHub's page that creates the Nibfin App from a manifest (click Create GitHub App\n" +
			"once), deploys the Worker nibfin-<owner id> with the App's private key and webhook secret\n" +
			"as Worker secrets, and opens the App's install page: choose All repositories and click\n" +
			"Install. The key and the secret are never written to this host, printed or logged.\n" +
			"After the install page opens and the Worker record is written, setup waits up to 15\n" +
			"minutes for the installation, reading the Worker's status every few seconds; Ctrl-C\n" +
			"stops only the wait. Without the installation the install item is not confirmed:\n" +
			"finish installing and run setup again.\n\n" +
			"A run again leaves what is in place as it is and reads it back as \"No change needed\".\n" +
			"A missing subdomain or Worker is created again; a webhook URL or secret that differs\n" +
			"from the Worker's is set again by the Worker; an App that is not installed gets its\n" +
			"install page again and the same wait. A Worker without a usable private key cannot get it\n" +
			"back: setup stops with app_key_lost and the App's settings link; delete the App there\n" +
			"and run setup again. When the App recorded in the Worker cannot be found by its slug\n" +
			"(renamed or deleted), setup names it before it opens the create page: if it still exists,\n" +
			"close the create page without clicking Create, delete that App and run setup again.\n\n" +
			"Once the Worker is ready, setup records its URL and the App's slug, id and client id in\n" +
			"your own secret gist \"Nibfin Worker record (gh nibfin setup; no secrets)\", one file\n" +
			"nibfin-worker-<owner id>.json per account or organization; a run again updates the same\n" +
			"gist. It holds no key, secret or token. init and the other commands read it with your gh\n" +
			"login instead of signing in to Cloudflare. The gh login needs the gist scope; without it\n" +
			"setup stops with scope_missing before any write: run gh auth refresh -s gist.",
		RunE: func(c *cobra.Command, _ []string) error {
			p := setup.Params{Org: setupOrg}
			p.Terminal, p.Interact = loginIO(stdin, stdout, stderr)
			return run(c, ops.Setup(p), setupYes)
		},
	}
	declareArgs(setupCmd)
	declareAPI(setupCmd, "setup")
	setupCmd.Flags().StringVar(&setupOrg, "org", "", "set up for this organization, which you are an active admin of (default: your account)")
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
		"init registers the repository with your own Nibfin Worker and writes no file, Secret or\n" +
		"variable; it installs no Runner. It works only with repositories on github.com (on another\n" +
		"host it stops with invalid_argument), and needs gh nibfin setup first: without your Nibfin\n" +
		"App under its default name \"Nibfin <login>\" it stops with worker_missing before any write\n" +
		"(an App that was renamed is not recognised). It finds the Worker nibfin-<user id> in the\n" +
		"record setup wrote into your own secret gist, read with your gh login, so it starts no\n" +
		"container and signs in to Cloudflare nowhere. Without a usable record it stops with\n" +
		"worker_missing before any write: run gh nibfin setup, which writes it. A gh login without\n" +
		"the gist scope stops with scope_missing: run gh auth refresh -s gist. Without admin rights\n" +
		"init changes no repository setting: it only registers the repository with your Worker and\n" +
		"prints your App's install link for an admin. For an admin of another account's repository\n" +
		"it prints the link too.\n\n" +
		"As an admin it then sets the labels request, scope, shaped, delivered, pause and\n" +
		"pending; pull request creation limited to collaborators; \"Automatically delete head\n" +
		"branches\" off; only rebase merge allowed; \"Require branches to be up to date before\n" +
		"merging\" off in the repository rulesets and the branch protection on the default branch,\n" +
		"with every other rule kept (it lists inherited organization or enterprise rulesets as a\n" +
		"note with their link); and a repository ruleset on the default branch that requires a\n" +
		"pull request (0 approvals, stale approvals dismissed on push, conversations resolved)\n" +
		"and blocks force pushes and deletion: it creates one when none applies and otherwise\n" +
		"adds only what is missing to the repository ruleset, keeping everything else (on a\n" +
		"private repository whose plan has no rulesets it writes nothing and says so).\n\n" +
		"Only when .nibfin.json on the default branch sets \"waitForCi\": true does it also add\n" +
		"the CI jobs that ran on the latest pull request as required status checks, without up\n" +
		"to date (with no CI job found it adds none and says so). Otherwise (after-merge mode,\n" +
		"the default) it adds no required status check and keeps those the repository already\n" +
		"has; a .nibfin.json that cannot be parsed counts as after-merge mode and is reported.\n\n" +
		"When old Nibfin workflow files are on the default branch, init opens one PR from\n" +
		"nibfin-maint/remove-workflows that only deletes them (deleting them needs the workflow\n" +
		"scope: gh auth refresh -s workflow).\n\n" +
		"GitHub offers Issues \"Creation allowed by: Collaborators only\" only in the web UI;\n" +
		"init prints the Settings link to set it there."
	var upgradeRepo string
	var upgradeYes bool
	upgradeCmd := &cobra.Command{
		Use:   "upgrade",
		Short: "Upgrade Nibfin on this host and your Workers",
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
		"It changes no repository; -R is ignored. It works when this host runs nibfin-host for\n" +
		"your gh user, when your own Nibfin App exists, or when your secret gist holds a Nibfin\n" +
		"Worker record (setup and setup --org write one, so an organization admin without a\n" +
		"personal setup can upgrade too). With none of them it stops with worker_missing before\n" +
		"any write: run gh nibfin setup or gh nibfin runner add first. A gh login without the\n" +
		"gist scope that needs the gists to decide this stops with scope_missing: run gh auth\n" +
		"refresh -s gist. Then:\n\n" +
		"- nibfin-host on this host gets the latest image and the current quadlet unit; its\n" +
		"  providers, slots, models, scripted slots, verification slots and limits are kept. It is\n" +
		"  restarted only\n" +
		"  once no job runs (upgrade waits on nibfin-host's status feed); running jobs keep their\n" +
		"  image.\n" +
		"- Each Nibfin Worker of this host and of your gist records is compared with the image:\n" +
		"  its /live build against the image's nibfin-core commit. A Worker you own (an admin, for\n" +
		"  an organization) that is behind is redeployed from the image with its settings and\n" +
		"  secrets kept. That is the only Cloudflare sign-in: with CLOUDFLARE_API_TOKEN set its API\n" +
		"  token is used without a device approval, otherwise one device approval; set\n" +
		"  CLOUDFLARE_ACCOUNT_ID when the login sees several accounts. A member's upgrade updates\n" +
		"  only their own host and says when the Worker is behind: ask an admin to run upgrade.\n" +
		"- When this version's App needs a permission or event the App lacks, upgrade prints the\n" +
		"  App's settings page (GitHub has no API for it): tick them under Permissions & events.\n" +
		"  When only the installation has not approved them, it prints the installations page.\n" +
		"  Both read back as not confirmed until done."

	var statusRepo string
	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Show the runner host, logins and the Issues Nibfin works on",
		Long: "Show the runner host, logins and the Issues Nibfin works on. It only reads.\n\n" +
			"Always: the podman machine and its free memory, this machine's nibfin-host with its\n" +
			"Runner slots and jobs, each provider's login, and your Nibfin Workers with their\n" +
			"queue, their queued and running jobs and the registered repositories. Without\n" +
			"nibfin-host here, the Workers come from your gists and the job records are not read.\n" +
			"Without setup and without nibfin-host, status says to run gh nibfin setup or\n" +
			"gh nibfin runner add.\n\n" +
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

	root.AddCommand(setupCmd, runner, hostCmd, login, initCmd, upgradeCmd, statusCmd, pause, resume, dashboard)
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
		return op.Errorf(op.CodeInvalidArgument, "--count must be at least 1, got %d", n)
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

// writeHosts prints host list: one line per host of the Worker.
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
