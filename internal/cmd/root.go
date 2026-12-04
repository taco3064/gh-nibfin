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
	"strings"
	"sync"
	"syscall"

	"github.com/cli/go-gh/v2/pkg/browser"
	"github.com/spf13/cobra"

	"github.com/taco3064/gh-nibfin/internal/dashboard"
	"github.com/taco3064/gh-nibfin/internal/initrepo"
	"github.com/taco3064/gh-nibfin/internal/jobimage"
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
}

// The login, its checks and status run the image of the Jobs by digest, and
// runner add, runner remove and login reach the gh user's setup and Nibfin
// Worker through setup; the CLI and the Dashboard share both.
func init() {
	op.JobImage = jobimage.Resolve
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
	}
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
	var addOrg, addWorker string
	runnerAdd := &cobra.Command{
		Use:   "add <claude|codex>",
		Short: "Add Runners for a provider on this host",
		Long: "Add Runners for a provider on this host (the Linux host, or the podman machine VM).\n\n" +
			"After gh nibfin setup (your own Nibfin App exists), with --org, or when this host already\n" +
			"runs nibfin-host for your gh user, a Runner is one agent slot of nibfin-host: runner add\n" +
			"adds --count slots for the provider to it. The first run installs nibfin-host from the\n" +
			"latest attested image as a rootless Podman quadlet, the systemd user service\n" +
			"nibfin-host-<user id>.service (unit ~/.config/containers/systemd/nibfin-host-<user\n" +
			"id>.container; settings and host key in ~/.local/share/nibfin/host/<user id>, under\n" +
			"XDG_CONFIG_HOME and XDG_DATA_HOME when set), enables podman.socket and linger so it runs\n" +
			"after logout and reboot, and registers the host with your Nibfin Worker using the gh\n" +
			"login. The Worker comes from the record gh nibfin setup wrote into your secret gist, so\n" +
			"no Cloudflare sign-in is needed. The host key goes only into host-key (mode 0600).\n" +
			"Each GitHub user on the host has their own nibfin-host; they never replace each other.\n" +
			"A Podman without Quadlet stops runner add before any write: install or upgrade Podman.\n" +
			"Settings you added, such as a provider's model, limits or other providers, are kept.\n\n" +
			"With --org ORG the host registers with the organization's Worker, which accepts active\n" +
			"members: an admin who ran setup --org finds it in their gist; a member gives its URL once\n" +
			"with --worker https://nibfin-<organization id>.<subdomain>.workers.dev, which is kept in\n" +
			"this host's settings and reused. Another Worker than the one this host's nibfin-host is\n" +
			"registered with is refused while it has Runners: remove them first, then add again.\n\n" +
			"Without setup, --org or nibfin-host, runner add adds GitHub Actions runners as below.\n\n" +
			"The first Runner on the host registers to the current directory's repository; later\n" +
			"Runners reuse the repository the existing Runners use. Each Runner carries the label\n" +
			"nibfin-<user id> (and nibfin when you are admin of the repository), names its provider\n" +
			"as NIBFIN_PROVIDER in its .env, and runs as a systemd user service.\n\n" +
			"A Runner's .env may also set NIBFIN_MODEL=<model> for that Runner only. It\n" +
			"applies to every kind of work; without it, the repository's models entry in .nibfin.json\n" +
			"for the Runner's provider and that kind of work applies, and without that entry, Core's\n" +
			"default for the provider. A provider's model in nibfin-host's settings ranks the same as\n" +
			"NIBFIN_MODEL. runner add does not write the NIBFIN_MODEL line, and runner add and upgrade\n" +
			"keep it. Restart the Runner after changing its .env. An old NIBFIN_MODEL repository\n" +
			"variable is unused and can be deleted.\n\n" +
			"An admin registers directly. A collaborator with write access gets the registration\n" +
			"token through a \"Nibfin runner request\" Issue, encrypted to an SSH key of their GitHub\n" +
			"account that is in ~/.ssh; the command waits up to 10 minutes for the answer. On a\n" +
			"private repository the request also carries a read-only deploy key, created once per\n" +
			"repository at ~/.local/share/nibfin/deploy-keys/<host>/<owner>/<name>/id_ed25519\n" +
			"(under XDG_DATA_HOME when set); the owner removes the deploy key nibfin-runner-<login>\n" +
			"under Settings > Deploy keys together with your Runners.\n\n" +
			"A collaborator's Runners get a job-started hook in ~/.local/share/nibfin/hook (under\n" +
			"XDG_DATA_HOME when set), so they run only official Nibfin Jobs for you. The hook checks\n" +
			"that nibfin-shared-runner.yml started the Job for your user id, that it and\n" +
			"nibfin-job.yml at that commit match the official files except the image digest and\n" +
			"the nibfin-core Action commit, that the image's Sigstore signature and signer\n" +
			"(nibfin-core's image.yml on main) verify on the host, and that the Action commit is\n" +
			"the commit the image was built from. runner add renders the official files with\n" +
			"nibfin render-workflows in the latest attested image on this host's Podman. A\n" +
			"refused Job fails before any step, with the reason under \"Set up\n" +
			"runner\" in its log. A private repository is read with the deploy key and needs git and\n" +
			"ssh on the runner host. Each Job reads the attestation API without a credential (60\n" +
			"requests per hour per IP). After the owner upgrades the repository, run runner add\n" +
			"again; after Sigstore's root changes, update gh-nibfin and run runner add again.",
		RunE: func(c *cobra.Command, args []string) error {
			if err := checkCount(addCount); err != nil {
				return err
			}
			p := op.RunnerAddParams{Provider: args[0], Count: addCount, Org: addOrg, Worker: addWorker}
			p.Terminal, p.Interact = loginIO(stdin, stdout, stderr)
			return run(c, ops.RunnerAdd(p), addYes)
		},
	}
	declareArgs(runnerAdd, providerArg(true))
	declareAPI(runnerAdd, "runner-add")
	runnerAdd.Flags().IntVar(&addCount, "count", op.DefaultRunnerAddCount, "number of Runners")
	declareParam(runnerAdd, "count", "count")
	runnerAdd.Flags().StringVar(&addOrg, "org", "", "register with this organization's Nibfin Worker (you are an active member)")
	declareParam(runnerAdd, "org", "org")
	runnerAdd.Flags().StringVar(&addWorker, "worker", "", "the organization's Nibfin Worker URL, given once with --org when your gists have no record of it")
	declareParam(runnerAdd, "worker", "worker")
	addYesFlag(runnerAdd, &addYes)

	var removeCount int
	var removeYes, deleteLogin bool
	runnerRemove := &cobra.Command{
		Use:   "remove <claude|codex>",
		Short: "Remove Runners for a provider on this host",
		Long: "Remove Runners for a provider on this host (the Linux host, or the podman machine VM).\n\n" +
			"When this host runs nibfin-host for your gh user, runner remove lowers the provider's\n" +
			"slots (without --count, all of them) and restarts nibfin-host at once: running jobs keep\n" +
			"running and finish, and no new job beyond the new count starts. When no slot of any\n" +
			"provider remains, it waits until no job runs (it reads nibfin-host's status feed; no\n" +
			"timer), stops nibfin-host, removes its unit, revokes the host key with the Worker and\n" +
			"deletes it. settings.json stays with 0 slots, so a later runner add reuses its Worker.\n" +
			"--delete-login deletes the provider's login volume once no job of it runs. The autostart\n" +
			"entry goes when no other nibfin-host or Actions runner is left.\n\n" +
			"Otherwise runner remove removes GitHub Actions runners as below.\n\n" +
			"Without --count every Runner of the provider is removed. Idle Runners go first. A busy\n" +
			"Runner loses its nibfin labels, so it takes no new nibfin Job, and its GitHub registration\n" +
			"is deleted once its Job ends; the command waits for it and never cancels the Job. Each\n" +
			"removal deletes the GitHub registration, then the service and the Runner's directory. A\n" +
			"count above the number of Runners is refused.\n\n" +
			"One Runner's failure does not stop the others, and the remaining Runners are read back\n" +
			"even after a failure. A Runner that GitHub reports offline while its Job still runs fails\n" +
			"alone: run runner remove again once it is back or its Job is resolved.\n\n" +
			"When you are not admin of the Runners' repository (a collaborator's Runners), the removal\n" +
			"is local: it waits for a running Job, then deletes the service and the directory only.\n" +
			"The GitHub registration stays; the repository's owner deletes it under Settings → Actions →\n" +
			"Runners, and GitHub removes a runner offline for more than 14 days.\n\n" +
			"When the host's last Runner of any provider goes, the job-started hook of a\n" +
			"collaborator's Runners goes with it.\n\n" +
			"--delete-login deletes the provider's login (the nibfin-home-<provider> volume) only\n" +
			"when no Runner of the provider remains on this host.",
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
			"Only providers with Runners here are offered: the slots of your gh user's nibfin-host,\n" +
			"whose image the login runs, or else the GitHub Actions runners, whose Jobs' image it runs.",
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
		"After gh nibfin setup (your Nibfin App exists under its default name \"Nibfin <login>\"),\n" +
		"init registers the repository with your own Nibfin Worker and writes no file, Secret or\n" +
		"variable. It finds the Worker nibfin-<user id> in the record setup wrote into your own\n" +
		"secret gist, read with your gh login, so it starts no container and signs in to Cloudflare\n" +
		"nowhere. Without a usable record it stops with worker_missing before any write: run gh\n" +
		"nibfin setup, which writes it. A gh login without the gist scope stops with scope_missing:\n" +
		"run gh auth refresh -s gist. As an admin it then applies the labels, pull\n" +
		"request creation, head-branch auto-delete, merge methods, up-to-date and ruleset settings\n" +
		"described below, and, when old Nibfin workflow files are on the default branch, opens one\n" +
		"PR from nibfin-maint/remove-workflows that only deletes them (deleting them needs the\n" +
		"workflow scope). Without admin rights init changes no repository setting: it only registers\n" +
		"the repository with your Worker and prints your App's install link for an admin. For an\n" +
		"admin of another account's repository it prints the link too. An App that was renamed is\n" +
		"not recognised, and init then behaves as below.\n\n" +
		"Without setup init keeps its earlier behaviour: it sets up the repository and opens one PR\n" +
		"that imports Nibfin's workflows.\n\n" +
		"It sets the labels request, scope, shaped, delivered, pause and pending; pull request\n" +
		"creation limited to collaborators; approval required for fork PR workflows (all\n" +
		"external contributors on a public repository, \"Require approval for fork pull\n" +
		"request workflows\" on a private one); \"Automatically delete head branches\" off; only\n" +
		"rebase merge allowed; \"Require branches to be up to date before merging\" off in\n" +
		"the repository rulesets and the branch protection on the default branch, with\n" +
		"every other rule kept (it lists inherited organization or enterprise rulesets as a\n" +
		"note with their link); a repository ruleset on the default branch that requires a\n" +
		"pull request (0 approvals, stale approvals dismissed on push, conversations\n" +
		"resolved), the CI jobs that ran on the latest pull request as required status\n" +
		"checks (without up to date), and blocks force pushes and deletion: it creates one\n" +
		"when none applies and otherwise adds only what is missing to the repository\n" +
		"ruleset, keeping everything else (with no CI job found it requires no checks and\n" +
		"says so; on a private repository whose plan has no rulesets it writes nothing and\n" +
		"says so); the\n" +
		"variable NIBFIN_EXECUTION_REPO; and the Secret NIBFIN_GITHUB_TOKEN from the current\n" +
		"gh login, which needs the workflow scope (gh auth refresh -s workflow). It neither\n" +
		"writes nor reads NIBFIN_PROVIDER: each Runner names its provider in its .env.\n\n" +
		"The PR on branch nibfin/init holds the execution set when this host's Runners serve\n" +
		"the repository, the peer set otherwise. Without Runners it stops and points to\n" +
		"gh nibfin runner add. For the peer set the gh login must be admin of the Runners'\n" +
		"repository too; otherwise init stops before any write. An initialized repository\n" +
		"gets no PR; use gh nibfin upgrade.\n\n" +
		"The workflow files are rendered by nibfin render-workflows in the latest attested\n" +
		"Nibfin image, run with this host's Podman; they pin that image by digest and call\n" +
		"nibfin-core's Action at the commit the image was built from.\n\n" +
		"GitHub offers Issues \"Creation allowed by: Collaborators only\" only in the web UI;\n" +
		"init prints the Settings link to set it there."
	var upgradeRepo string
	var upgradeYes bool
	upgradeCmd := &cobra.Command{
		Use:   "upgrade",
		Short: "Upgrade Nibfin on this host, your Workers, or a repository",
		RunE: func(c *cobra.Command, _ []string) error {
			p := upgrade.Params{Repo: upgradeRepo, Resolve: repoResolver}
			p.Terminal, p.Interact = loginIO(stdin, stdout, stderr)
			return run(c, ops.Upgrade(p), upgradeYes)
		},
	}
	declareArgs(upgradeCmd)
	declareAPI(upgradeCmd, "upgrade")
	addRepoFlag(upgradeCmd, &upgradeRepo)
	addYesFlag(upgradeCmd, &upgradeYes)
	upgradeCmd.Long = "Upgrade Nibfin. It takes no version: it moves to the latest attested image.\n\n" +
		"For an account set up with gh nibfin setup it changes no repository and ignores -R. It\n" +
		"takes this path when this host runs nibfin-host for your gh user, when your own Nibfin\n" +
		"App exists, or when your secret gist holds a Nibfin Worker record (setup and setup --org\n" +
		"write one; an organization admin without a personal setup gets this path too). Then:\n\n" +
		"- nibfin-host on this host gets the latest image and the current quadlet unit; its\n" +
		"  providers, slots, models, scripted slots and limits are kept. It is restarted only\n" +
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
		"  Both read back as not confirmed until done.\n\n" +
		"An account without setup, a Worker record or nibfin-host keeps the repository upgrade\n" +
		"below. When the gh login cannot read gists, upgrade says so before it asks to confirm: if\n" +
		"you ran setup, stop, run gh auth refresh -s gist and run upgrade again.\n\n" +
		"The repository upgrade brings this host's Runners to the current spec too. Its\n" +
		"repository part renders the workflows with nibfin render-workflows in the latest\n" +
		"attested image, run with this host's Podman (a stopped podman machine stops upgrade\n" +
		"before any write: start it and run upgrade again), and opens one PR on branch\n" +
		"nibfin/upgrade when they differ from the default branch.\n\n" +
		"The host part runs whether or not the workflows are current. Each configured\n" +
		"Runner on this host gets what runner add sets up today: NIBFIN_PROVIDER in its\n" +
		".env (other lines, such as NIBFIN_MODEL, are kept), the current systemd user unit, enabled and active, and, when the gh login\n" +
		"is admin of the Runners' repository, the labels nibfin and nibfin-<user id>.\n" +
		"Without admin the labels are left as they are. Runners are changed one at a\n" +
		"time; a Runner running a Job is restarted only after the Job ends, so the\n" +
		"others keep taking work. A stopped podman machine is not started."

	var statusRepo string
	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Show the runner host, logins and the Issues Nibfin works on",
		Long: "Show the runner host, logins and the Issues Nibfin works on. It only reads.\n\n" +
			"Always: the podman machine and its free memory, each Runner's service against\n" +
			"GitHub's online/busy, and each provider's login.\n\n" +
			"Without -R (the person view): your open scope or request Issues across\n" +
			"repositories, with pause/pending, the pending comment and whether each repository\n" +
			"uses the latest image.\n" +
			"With -R (the repository view): all open Issues of that repository, its image and\n" +
			"whether a Nibfin run succeeded after the init PR merged.",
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
				Activity:      dashboardActivity(),
				JobLog:        readJobLog,
			})
		},
	}
	declareArgs(dashboard)
	dashboard.Flags().IntVar(&port, "port", 0, "port to listen on (default: any free port)")
	dashboard.Flags().BoolVar(&noBrowser, "no-browser", false, "do not open a browser")

	root.AddCommand(setupCmd, runner, login, initCmd, upgradeCmd, statusCmd, pause, resume, dashboard)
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

// watchPerson keeps the Dashboard's person view current over the same
// status entry point the CLI calls.
func watchPerson(ctx context.Context, send func(any)) error {
	return live.Watch(ctx, live.Deps{Status: ops.Status, ReadIssue: status.ReadIssue, ReadWorkerIssue: status.ReadWorkerIssue, FollowHost: followHost, ReadNibfin: status.ReadNibfin},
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

// dashboardActivity is the Dashboard's Runner activity read. It reads the
// Actions runners, which belong to no profile, so with a profile there is
// none; the page asks for it only on status's earlier path, which a profile
// never takes.
func dashboardActivity() func(context.Context, string) (any, error) {
	if profile.Name() != "" {
		return nil
	}
	return readActivity()
}

// readActivity returns the Runner activity read of one dashboard command:
// one reader, whose in-memory cache and reads in flight live as long as the
// server. part "current" reads only the Runners' current Jobs.
func readActivity() func(context.Context, string) (any, error) {
	a := status.NewActivityReader()
	return func(ctx context.Context, part string) (any, error) {
		if part == "current" {
			return a.Current(ctx)
		}
		return a.Read(ctx)
	}
}
