# gh nibfin reference

How each command behaves, the Dashboard API and the Live Worker, and how to
build and test them. For setup and everyday use, see
the [website](https://nibfin.com/). Published versions are on
the [Releases page](https://github.com/taco3064/gh-nibfin/releases); the
previous implementation remains in the Git history at commit `5aad9ea`.

## Commands

```
gh nibfin setup [--org ORG] [--yes]
gh nibfin station add claude [--jobs N|auto] [--memory SIZE|auto | --dedicated] [--verification-jobs N] [--code CODE|-] [--no-prompt] [--json] [--yes]
gh nibfin station remove claude [--delete-login] [--json] [--yes]
gh nibfin station code [--org ORG] [--repo OWNER/REPO]... [--yes]
gh nibfin station list [--org ORG] [--json]
gh nibfin station revoke <user id>:<name> [--org ORG] [--yes]
gh nibfin login [claude]
gh nibfin init [-R OWNER/REPO] [--yes]
gh nibfin upgrade [-R OWNER/REPO] [--json] [--yes]
gh nibfin status [-R OWNER/REPO] [--json]
gh nibfin pause <issue>... [-R OWNER/REPO]
gh nibfin resume <issue>... [-R OWNER/REPO] [--option N | --reply TEXT]
gh nibfin dashboard [--port N] [--no-browser]
```

`pause` adds the `pause` label to each Issue; `resume` removes `pause` and
`pending`. An `<issue>` is a number (`N` or `#N`, in the `-R` repository) or
an Issue URL, and several can be given at once. Both commands write all
changes in one GraphQL mutation, read them back, and ask no confirmation.

`resume <issue> --option N` and `resume <issue> --reply TEXT` answer the
repair record on one `pending` Issue in the `choose` state (`status` lists its
options, which are suggestions; Proposal R4.51, R9.54). `--option N` writes
the decision comment `<!-- nibfin:decision option=N -->` with the line
`Chose option N.`; `--reply` posts TEXT, trimmed, as one ordinary comment
without a marker, which Core's next Shape run takes as written (a reply that
is only a number is that option). For a long reply use the shell, for example
`--reply "$(cat reply.md)"`. Both read the repair state first and fail with
`invalid_argument`, writing nothing, for several Issues, another state, a
number that is not an option, an empty or blank reply, `--option` and
`--reply` together, or without write permission on the repository (R9.56).
Both work only on github.com: the Nibfin Worker reads the repair state, writes
the comment, removes `pause` and `pending` and reads both back, with the App
user token (see [Authorization](#authorization)). When the answer to that
request is lost, the labels are read again and the decision is reported not
confirmed.

Core takes as the decision the newest comment after the record's last update
by a Collaborator with write permission, skipping empty comments and Nibfin's
own marked ones. So the comment is confirmed only when it is the newest such
comment, by anyone (gh-nibfin does not check the other authors' permission);
when someone else comments meanwhile it is reported not confirmed, naming
their option or reply. If your own identical decision is already the newest,
it is not written again, so a rerun after a failed label change only removes
the labels. The preview marks a repeated `--option` (or a reply that is only a
number) as no change; a repeated reply in your own words shows as a change,
and the Worker still writes no second comment. The Worker reads the record
again just before writing and writes nothing when it changed. Without `--option` or `--reply`, `resume`
removing `pending` makes Core run the Issue once more (R4.52).

`setup` (see [Setup](#setup)), `login`, `init`, `upgrade`, `station add`,
`station remove`, `station code`, `station list`, `station revoke` (see
[Hosting](#hosting)), `status` and `dashboard` are also implemented (see [Dashboard](#dashboard)). The behaviour
of each command is tracked as a scope Issue in this repository.

`-R, --repo` defaults to the current directory's repository; for `status` it
selects the repository view instead (see [Status](#status)). `station code
--repo` is another option, without a short form or a default (see
[Hosting](#hosting)). A changing
command shows its plan and asks to confirm; `--yes` skips the question.
The plan lists every item the command considers, marking `[no change]` for
those already in place and `[after start]` for those only known while it
applies (after the machine starts, after `setup`'s authorization, or, for
`station add` and `init`, after the Nibfin App is authorized),
then its notes. While it applies, each item prints
`started:`, then `done:` or `failed:` on stderr. The result then lists each
item as `[confirmed]` or `[not confirmed]` with the reason, also when the
read-back fails; the error still follows on stderr as `<code>: <message>`
and the exit code is 1. These lines come from the same items the
[Dashboard API](#api) returns.

Every GitHub API call of gh-nibfin (the CLI, the Dashboard and the Live
Worker) is retried up to 3 times on any error,
whatever it is: no response, 5xx, 4xx, rate limit or a GraphQL error. It waits
as GitHub's `Retry-After` or `x-ratelimit-reset` asks (at most a minute, or
10 seconds in the Live Worker, whose retries count toward a check's request
budget), otherwise 1, 2 and 4 seconds, and writes one `nibfin: GitHub API <method>
<path> failed (<reason>); retry <n> of 3` line on stderr per retry, never a
query string, body or header. Only after the third retry fails is the error
reported as before. A GET or DELETE 404 or 410, the 403 of a plan without the feature
("Upgrade to GitHub Pro…"), and a GraphQL answer whose only errors are
`NOT_FOUND` mean "absent" and are not retried. A create (an Issue, a comment,
a pull request, a branch, a deploy key) re-reads before it is sent again, so a
create whose answer was lost is not duplicated; a label or variable create
that landed is found by its "already exists" answer.

A pull of the Nibfin image (the login and the login check, for example) is
retried the same way: on any error `podman pull <image>` is tried
again up to 3 times, after 1, 2 and 4 seconds, with one `nibfin: podman pull
<image> failed (<cause>); retry <n> of 3` line on stderr per retry, where the
cause is the last line of Podman's error. The container then starts with
`--pull=never`, so a container that started and failed is never run again.
Every pull is by digest, so an image already in local storage
(`podman image exists <image>`) is used without a pull. When all 4 tries
fail, the command fails with `podman_failed`, naming the image, the number of
tries and Podman's own error output.

## The shared Nibfin Worker

`init`, `station add`, `station remove`, `station code`, `list` and `revoke`,
`status` and `upgrade` use one
Nibfin Worker, whose URL is built into gh nibfin. User requests carry your
Nibfin App token and host requests that connection's host key; your gh login
token is never sent to it. A refused request is `worker_error`. When the
Worker's Cloudflare daily limit is used up (its quota answer, or Cloudflare's
error 1027) it is `worker_quota_exceeded`, with the time it recovers. A
command that needs the App on an account where it is not installed stops with
`app_not_installed` and the install link.

## Setup

`gh nibfin setup [--org ORG] [--yes]` installs the Nibfin App, which the Nibfin
owner runs, on the current gh account, or with `--org` on an organization the
gh login is an active admin of (Proposal R5.80, R5.25). It creates no App and no
Worker, signs in to no other service, needs no Podman and writes no gist. It
never switches the gh account. `--org` checks
`GET /user/memberships/orgs/ORG` before anything else: a member, a pending
admin or a non-member is refused with `not_org_admin`, and a gh login that
cannot read the membership gets `scope_missing` with
`gh auth refresh -s read:org`.

The plan lists the owner, the [authorization](#authorization) of the Nibfin App
and the App's installation. It reaches nobody: without a usable token the
installation is known only while it applies (`[after start]`). With nothing to
change, setup only reports. After confirmation (`--yes` skips it) it:

1. Authorizes the Nibfin App when there is no usable token.
2. Reads the installation from the Nibfin Worker
   (`GET /installed?account=<login>`).
3. When the App is not installed, opens its install page
   (`https://github.com/apps/nibfin/installations/new`): choose the account,
   choose the repositories, then Install.
4. Waits for the installation: it reads the Worker every 3 seconds, for up to
   15 minutes, and shows "waiting for you to install the App". A failed read
   does not end the wait. On the time limit, or Ctrl-C in a terminal (which
   stops only the wait; a second Ctrl-C stops setup), the install item stays
   "install page opened" and is not confirmed: finish installing and run
   `gh nibfin setup` again. In the Dashboard, a request that ends during the
   wait ends setup as `cancelled`.

The read-back reports the `account` (login and type), the `installation` (id and
`repository_selection`), the `repositories` it covers (`all`, or the names of
the selected ones, read from GitHub, at most 300, with `complete` false when
there are more) and, when the installation has not accepted some of the App's
permissions or events, `pending` with the `accept_url` where its admin accepts
them; a note says the same. The result never holds a token. Errors keep their
cause: `auth_unavailable` (the authorization), `github_api_failed` (GitHub) and
`worker_error` (the Worker's answer).

In the Dashboard, the Station view's "Nibfin App" card opens setup in the
operation dialog. The authorization and the install page show as steps with
their URL and code.

### Authorization

The Nibfin Worker answers for an account only to a user token of the Nibfin App,
so gh nibfin authorizes the App for your account with GitHub's device flow: it
shows a code and opens GitHub's device page, where you enter it. Authorize as
the account gh is signed in as; another account is refused with
`auth_unavailable` and nothing is stored. The token can do only what the App
may do, and your gh login token is never sent to the Nibfin Worker.

The token pair is kept in `nibfin/auth/<gh user id>.json` under your user
configuration directory (`~/.config` on Linux, `~/Library/Application
Support` on macOS, `%AppData%` on Windows), with mode 0600 in a directory with
mode 0700. With `NIBFIN_PROFILE` set, the file name ends in `-<profile>.json`.
The access token is refreshed when it is about to expire. A token GitHub issues
without an expiry is used until GitHub or the Worker refuses it. When a token
can no longer be refreshed, or GitHub or the Worker refuses it, the code is
shown again. A command that cannot ask you stops with `auth_unavailable`,
"authorization needed".

`station add --no-prompt` never starts the device flow: when the App is not
authorized it stops before any write with `auth_unavailable` and a `command`
(see [Running without a terminal](#running-without-a-terminal)).

## Running without a terminal

A caller without a terminal, such as the Claude Code plugin or a script,
uses these (Proposal R5.21, R14.3, R14.14, R14.15):

- A command that needs confirmation and runs without a terminal and without
  `--yes` writes its plan to stderr, the text a terminal shows, before it ends
  with `confirmation_required`. Nothing is written. Rerun with `--yes` to apply.
- `station add`, `station remove` and `upgrade` take `--json`. Each run writes
  exactly one JSON object to stdout: on success `{"plan", "result"}`, the plan
  that was applied (every item with `current`, `next`, `detail` and `noChange`)
  and the read-back (`items`, `notes` and the command's keys), the same layout
  as the Dashboard's apply answer; on failure `{"code", "message"}` with `plan`
  when the plan was computed and `command` when you must run something yourself.
  Progress and login output go to stderr. The exit code and the
  `<code>: <message>` stderr line do not change.
- `command` is also set on a failure that needs privileges: a linger that
  cannot be enabled is `station_install_failed` with `command` `sudo loginctl
  enable-linger $USER`. A caller tells such a failure apart by `command` and
  need not parse the message.
- `station add --no-prompt` stops with `auth_unavailable` or `login_needed`
  instead of prompting; see [Station](#station).
- `login claude` prints the URL to open and reads the pasted code from stdin;
  see [Login](#login).
- On a Linux host the [MCP command relay](#commands-from-mcp-linux) runs the commands MCP relays through these, as a plan and with `--yes` only for an apply, never prompting.

## Init

`gh nibfin init [-R OWNER/REPO] [--yes]` prepares one repository for Nibfin: it
registers with the shared Nibfin Worker that you use Nibfin there, has your
station on this machine serve the repository's installation, and applies the
repository settings Nibfin relies on (Proposal R5.35–R5.37, R5.87, R5.97). It
writes no file, Secret or variable and installs no station.

It works only with repositories on github.com, where the Nibfin App and Worker
exist; on another host it stops with `invalid_argument`. Its GitHub and Worker
steps run in the shared Nibfin Worker (Proposal R5.20), called with the App
user token (see [Authorization](#authorization)), so the Worker must be
reachable; the station join runs in gh nibfin afterwards. The App's
installation must cover the repository: otherwise init stops while it plans,
before any write, with `app_not_installed` and the install link
`https://github.com/apps/nibfin/installations/new`, asking you, when you are
not an admin of the repository, to have an admin install it.

The plan reaches nobody: without a usable token it has the item
`login:nibfin`, a placeholder `init` for the Worker's items and, with a
station, one for its join (`[after start]`). Applying it authorizes first; when
the Worker then plans any change besides the registration, init stops with
`not_applied` and writes nothing, so that you run it again and review the
plan.

Init applies a plan in this order:

1. [Authorizes](#authorization) the Nibfin App when there is no usable token.
2. The Worker registers the repository for you in its installation and, as an
   admin, applies the repository settings below where they differ.
3. As an admin, when any of the old Nibfin workflow files
   (`nibfin-issue.yml`, `nibfin-shared-runner.yml`, `nibfin-job.yml`,
   `nibfin-runner-request.yml` under `.github/workflows/`) are on the default
   branch, the Worker opens one PR "Remove old Nibfin workflows" from
   `nibfin-maint/remove-workflows` whose single commit, on the default branch's
   head, deletes exactly those files. A rerun keeps that branch and PR. When an
   open PR from the `nibfin/init` branch of older versions exists, a note asks to
   close it, since it would add the workflows again.
4. Has your station serve that installation. The station registers there and
   keeps the host key: the first installation of a station is its default
   connection (`host-key`), a further one a connection of kind `own`
   (`own-<installation id>`, key in `host-keys/own-<installation id>`). A
   running station is restarted once it runs no job. A rerun finishes a join
   that stopped before the restart. Nothing joins, and a note says why, when
   this machine has no station (add one with `gh nibfin station add`), its
   podman machine is stopped, the station is from before the shared Worker, or
   it already serves that installation for its admin (a hosting connection).

Changing settings or rulesets needs the installation to have accepted the App's
Administration write permission, and deleting old workflow files its Workflows
write permission (R5.106); otherwise init stops with `scope_missing` and the
installation's settings link, before any write. A write also needs your own
rights on the repository. When the repository or your rights changed since the
plan, apply stops with `not_applied`; run `gh nibfin init` again.

The repository settings are:

- the labels `request`, `scope`, `shaped`, `delivered`, `pause` and `pending` (an
  existing label keeps its colour and description; one that differs only in
  case is renamed);
- pull request creation limited to collaborators;
- "Automatically delete head branches" off;
- only rebase merge allowed (squash merge and merge commits off);
- "Require branches to be up to date before merging" off in every repository
  ruleset and in the branch protection that apply to the default branch, with
  every other rule, required check, condition and bypass actor kept as it is.
  When none applies, nothing is written for this item. A ruleset inherited
  from the organization or enterprise that requires it is not changed: init
  lists it as a note with its settings link;
- a repository ruleset that protects the default branch the way Nibfin relies
  on: a pull request before merging (0 approvals, stale approvals dismissed on
  push, every conversation resolved), force pushes blocked, deletion
  restricted and, in traditional delivery mode only, the repository's CI jobs
  as required status checks (without "up to date"). A rule
  or setting counts as present when any active rule on the default branch
  provides it, inherited ones included. When a repository ruleset applies,
  init adds only what is missing to the one with the lowest id and keeps
  everything else in it; otherwise it creates the ruleset "Nibfin protected
  default branch" on `~DEFAULT_BRANCH` with no bypass actors. It never
  restricts the allowed merge methods: the repository setting above decides
  them.
  - Required status checks are added only when `.nibfin/settings.json` on the
    default branch sets `"waitForCi": true` (traditional delivery mode). In after-merge
    mode, the default, init adds none and keeps any the repository already
    requires. A `.nibfin/settings.json` that cannot be parsed, or a `waitForCi`
    that is not a boolean, counts as after-merge mode and is reported in a note.
    The old root `.nibfin.json` is no longer read: a repository with only that
    file counts as after-merge mode, and init reports it with a note to move it
    to `.nibfin/settings.json`. The next two points apply to traditional mode.
  - The required checks are the job names, as GitHub reports them (matrix
    values expanded), of the latest pull request run of each active workflow
    that runs on every pull request into the default branch. A workflow with
    a `paths`, `paths-ignore` or `branches-ignore` filter, a `branches` filter
    without the default branch, or `types` without `synchronize` is not
    required, since GitHub can skip it and leave its check pending; init names
    it in a note. A workflow with no pull request run yet is named in a note
    too.
  - When no CI job is found, init requires no status checks, creates the other
    rules and says so in a note; run init again after CI has run on a pull
    request, or add the checks in the ruleset's settings.
  - On a private repository whose plan has no rulesets (GitHub answers 403),
    init creates no ruleset and no branch protection, says so in a note, and
    completes every other item.

GitHub offers Issues "Creation allowed by: Collaborators only" only in the web
UI, so init prints the repository's Settings link and asks you to set it there.

A collaborator without admin rights on the repository is only registered, and
their station serves the installation as above: init reads and changes no
repository setting and opens no PR, and a note says so. An admin of another
account's repository gets `install.url`,
`https://github.com/apps/nibfin/installations/new`, with a note to choose the
repository there, since the App reaches only the repositories its installation
covers (R5.57).

The read-back confirms the authorization when one was needed, the registration
("No change needed" when it was already listed), the station's items (the
Worker accepts the key, and the connection, unit and service are in place) and,
for an admin, the settings items and the cleanup PR or "none on <default
branch>". A rerun reads every item as "No change needed".
The result has `repo`, `workerUrl`, `visibility`, `installation`, `registered`, `station`
(`joined`, `already served`, `none on this machine` or `machine stopped`),
`admin`, `install` when present, `cleanupPr` when the PR is open, the settings
keys for an admin, `items` and `notes`; never a token or a host key.

## Upgrade

`gh nibfin upgrade [-R OWNER/REPO] [--json] [--yes]` takes no version: it moves this
host's nibfin-host to the latest attested image (Proposal R5.38, R5.93). In a
release build "latest" is the image digest that release pins (R8.7); see
[Release build](#release-build). It changes no repository and deploys no
Worker; a given `-R` only gets a plan note.

Without a station of the gh user on this machine, or with one `station remove`
took to 0 jobs (its last provider removed), it changes nothing: it says that there is nothing to update
here and shows the permissions below. A station registered with a Worker from
before the shared one stops it with `invalid_argument`, before any write: run
`gh nibfin station add claude`, which registers it again with the
latest image.

The plan reads the latest image and aligns nibfin-host with the current form:
`settings.json` gets the new `image`, keeping every provider except `codex`, `model`, the
`scripted` provider, the verification job count (`verificationSlots`) and your
choices (a fixed job count, the memory budget). A `codex` entry and the
`nibfin-home-codex` login volume are removed and listed in the preview
(`remove provider codex`, `delete volume nibfin-home-codex`), as described under
[Station](#station) (Proposal R5.107). Settings of the earlier form,
where each provider had its own job count, get one count: the sum, at most 64,
fixed, leaving out codex's jobs; providers with 0 jobs are left out and the order stays. An automatic
count follows the [resource budget](#concurrent-jobs-and-the-resource-budget),
and on Linux the slice is written and started when it is missing or differs.
The quadlet unit is rewritten when it differs, and the service is restarted when
its container runs another image or the settings or unit changed. The restart
waits until nibfin-host runs no job (it reads `nibfin host status --follow`; no
timer), pulls the image again if a job's cleanup removed it, then restarts;
running jobs keep their image. A station without any connection is updated but
not started. `upgrade` does not change other stations on the machine.

For each of your installations, `upgrade` notes the permissions and events the
Nibfin App asks for that the installation has not accepted, with the link where
its admin accepts them. It uses only the stored token and asks for no
authorization; without one, a note says to run `gh nibfin setup`.

On a Linux host `upgrade` also installs or aligns the [MCP command relay](#commands-from-mcp-linux); a missing or outdated relay changes `commands/runner.json`, which restarts nibfin-host once no job runs, and an aligned one changes nothing.

On a [station of a code with named repositories](#a-code-with-named-repositories)
`upgrade` needs no `gh` sign-in and uses the station's user, whether or not `gh`
is signed in. It installs no relay, makes no Worker request and, in place of the
pending permissions, gives a note that they are not checked there.

A plan with nothing to apply writes nothing. The read-back checks the image and
nibfin-host's settings, unit, service and running image.

## Station

Your station is the nibfin-host of your gh user on this machine.
`gh nibfin station add claude` adds the provider to it and sets the
station's concurrent jobs and the machine's resource budget; the station lives
on the Linux host, or in the default `podman machine` VM on Windows and macOS.
A provider is added after the ones the station already has; adding one it has
changes nothing unless an option is given. `station add`, `station remove` and
`login` act only on your station and the Nibfin Worker. `station add`,
`station remove`, `station code`, `station list` and `station revoke` replace
the commands of earlier releases, which are unknown commands now.

Codex is no longer supported (Proposal R5.107). When `station add` or `upgrade`
aligns the station's settings and finds a `codex` entry in `settings.json`, or the
`nibfin-home-codex` login volume, it removes them and lists both in the preview
(`remove provider codex`, `delete volume nibfin-home-codex`); nothing is listed
for a station that has neither. A codex entry of the older form adds nothing to the
station's jobs. The volume is deleted once no codex job runs, without
`--force`: if a container still uses it, the command ends with `podman_failed`
at that last item and the next `station add` or `upgrade` deletes it.

On a Linux host `station add` also installs the [MCP command relay](#commands-from-mcp-linux), which runs the commands MCP starts, and `station remove` of the last provider removes it.

`--verification-jobs N` sets how many verification jobs the station runs at
once. Verification jobs run verification work apart from the concurrent jobs and
are never counted with them. N is an integer from 0 to 64; any other value stops
with `invalid_argument` before anything is read. With 0 the station takes no
verification work. Without the option an existing count is kept; a new station
gets no field, and nibfin-host then uses 1. With it, the preview has the item
`set verification jobs` (the current count, shown as `1 (default)` when the
field is absent or `invalid` for a value nibfin-host refuses, → N), the count is
written with the jobs, the service's restart (or start) applies it and the
read-back checks that `settings.json` holds N. In the Dashboard the field starts
empty, which keeps the current count.

### Concurrent jobs and the resource budget

A station has one number of concurrent jobs, shared by its providers. The
machine has one resource budget, shared by every station of the same system
user (one per GitHub account, and test profiles).

- `--jobs N` (1 to 64) fixes the count; `--jobs auto` makes it automatic. A new
  station's count is automatic: the budget's memory ÷ 2 GiB, less the
  verification jobs, at least 1 and at most 64. An automatic count is recomputed
  when the budget changes.
- `--memory SIZE` (at least 2G, with a binary `K`, `M`, `G` or `T` suffix, such as
  `12G`) sets the memory budget; `--memory auto` returns to the default, the
  total memory less 4 GiB or 25% of it, whichever is larger (never below 2 GiB).
  `--dedicated`, for a host that only runs Nibfin, sets no memory limit. The two
  exclude each other.
- An option not given keeps its last value; the first run uses the defaults.
- Each station computes its automatic count from the whole budget. To share the
  machine between stations, give each one its own `--jobs`.

**Linux.** The budget is the systemd user slice `nibfin.slice`
(`~/.config/systemd/user/nibfin.slice`, under `XDG_CONFIG_HOME` when set) with
`MemoryMax` (none with `--dedicated`), `MemorySwapMax=0` and `CPUWeight=20`. Its
first comment line keeps the memory choice. `station add` writes and starts it
when it is missing or differs, and applies a change at once without stopping the
jobs in it. When a run changes the budget, every other station of the user with
an automatic count gets its new count, and its running nibfin-host restarts
(running jobs keep running). Fixed counts are left alone.

When the `memory` or `cpu` cgroup controller is not delegated to the user, no
slice is written: the memory check before each agent run is the only protection,
and `--memory` and `--dedicated` have no effect and are not kept. The automatic
count then follows the default budget. `containerLimits` is true only when
`cpu` and `pids` are delegated. Delegate the controllers as
[rootlesscontaine.rs](https://rootlesscontaine.rs/getting-started/common/cgroup2/)
describes.

**Windows and macOS.** The budget is the podman machine, and nothing is applied
to it. The automatic count uses the machine's memory. When that memory is above
the computer's memory less the reserve, or below 2 GiB per job, the plan prints
the recommended size, which every station on the computer shares, and how to set
it: `[wsl2] memory=` in `%UserProfile%\.wslconfig` and `wsl --shutdown` on
Windows, `podman machine set --memory` on macOS. `--memory` and `--dedicated`
only change that recommendation.

### nibfin-host

`station add` manages the gh user's own nibfin-host, their station, on this
machine. The station belongs to the user, not to a repository.

`station remove` needs nibfin-host settings for the gh user on this host;
without them it stops with `no_stations` (add a station first:
`gh nibfin station add claude`), and on a stopped podman machine with
`machine_stopped`. A [station of a code with named
repositories](#a-code-with-named-repositories) needs no `gh` sign-in and is
removed as the station's user. A failed install, a station that is not running as asked and
a failed removal are `station_install_failed`, `station_missing` and
`station_remove_failed`.

Each GitHub user id `U`
has their own instance, so the stations of different users never replace each
other:

- `~/.local/share/nibfin/host/U` (under `XDG_DATA_HOME` when set) is its
  `NIBFIN_HOST_DIR`: `settings.json` (`worker`, `installation`, `user`,
  `name`, `image`, `connections` (`limited` is gh's own field: the connection
  came from a code with named repositories), the station's concurrent jobs (`slots`),
  `jobsAuto` (gh's own field: the count is automatic), `providers` in order
  (entries carry no job count; a file still in the old form, with a count per
  provider, is read as their sum and written back in the current form),
  `cgroupSlice`,
  `cgroupPath` and `containerLimits`, which gh writes;
  `verificationSlots`, which gh writes when `--verification-jobs` is given and
  otherwise keeps; every other field, such as a provider's `model` or
  `limits`, is kept, and so is a `scripted` provider), `host-key` and
  `host-keys/<connection id>` (mode 0600). A provider's `model` applies to that
  provider's jobs on this host and goes before the repository's `models` in
  `.nibfin/settings.json`; restart nibfin-host after changing it.
- `~/.config/containers/systemd/nibfin-host-U.container` (under
  `XDG_CONFIG_HOME` when set) is its rootless Podman quadlet: container
  `nibfin-host-U`, the image by digest, `nibfin host run`,
  `UserNS=keep-id:uid=1000,gid=1000`, `SecurityLabelDisable=true`, the
  directory mounted at the same path, the user's Podman socket
  (`/podman/podman.sock`) as `CONTAINER_HOST`, and
  `WantedBy=default.target`, so it starts at boot. The service has 5 minutes
  to start (`TimeoutStartSec=300`), since the first start of a new image can
  take longer than the systemd default of 90 s. It sets no pull policy and
  no `Restart=`. The service is `nibfin-host-U.service`.

`station add` plans the host items below (the `.wslconfig` key and the
autostart entry), linger, `podman.socket` (enabled and active), the
`nibfin-tools` volume, the image (the attested latest digest on a first
install; an installed nibfin-host keeps its image, which `upgrade` changes),
the provider login when it is not logged in, in that image, the registrations,
the resource budget (item `budget`, where the slice applies), the settings (the
count and whether it is automatic), the unit, the service (start, or restart to
apply the settings; running job containers keep running) and, when the budget
changes, the other stations' counts and restarts (items `jobs:<key>` and
`restart:<key>`). A Podman
without a Quadlet generator stops it before any write with
`unsupported_host`: install or upgrade Podman (Quadlet needs cgroup v2).

The station registers, with your Nibfin App token, in every installation where
you registered a repository with `gh nibfin init`, and in those it already
serves as yours. The default connection (`worker` and `installation`, key in
`host-key`, item `host-key`) serves the first; each further one is a
connection of kind `own` named `own-<installation id>` (items
`host-key:<id>` and `connection:<id>`). Without a usable token the plan has the
item `login:nibfin`, and `station add` authorizes while it applies. With no
installation yet, nibfin-host is installed but not started, and not started at
boot; it connects when `gh nibfin init` runs in a repository.

`station add --no-prompt`, for a caller that must not prompt, never starts the
App authorization or a provider login. When the plan has the item `login:nibfin`
it stops with `auth_unavailable`, and when only a `login:<provider>` item is a
change it stops with `login_needed`, in both before any write, with the plan and
a `command`: the `gh nibfin station add ...` line with the options given
(without `--yes`, `--json` and `--no-prompt`), which previews, asks and guides
the authorization and the login in your own terminal. On a stopped podman
machine the login is known only after the machine starts, so the host items and
the start are applied (both previewed, and shown as no change on a rerun) and
the command stops after the start. Without `--no-prompt`, logins behave as
before: without a terminal they print `open <URL>`, `enter code <CODE>` and the
paste prompt on stderr and read the code from stdin. The flag has no Dashboard
field. With a code that names repositories a missing login does not stop before
the writes; see [Hosting an installation](#hosting-an-installation).

A station registered with a Worker from before the shared one is registered
again by `station add`, with the latest image: its old connections leave
`settings.json`, their keys are deleted, and providers, jobs, models
and the verification job count are kept.

On a WSL podman machine, which cannot apply per-container limits,
`containerLimits` is false; a first install there also writes
`"limits": {"enabled": false}`, which an earlier nibfin-host reads.
The read-back checks the settings, the slice and its cgroup, the verification job count when the option was
given, the unit, an active service, that the Worker accepts the host key and
the login; the result has `jobs`, `jobsAuto`, `providers` (in order), `budget`
(`{memory, dedicated, slice, applied}`, memory in bytes), `verificationSlots` (the stored
count, 1 when absent; left out for an invalid stored value), the Worker URL,
the host name and the Worker link state from `nibfin host status`.

`gh nibfin station remove claude [--delete-login]` removes the provider
and restarts nibfin-host at once: the Worker sends no new job of it, and
running job containers keep running and finish. The station keeps its count for
the other providers. With the last provider (`scripted` included) it waits
until nibfin-host runs no job (it reads `nibfin host status --follow`; no
timer), then stops the service, removes the unit, revokes the key of every
connection under its installation (`DELETE /installations/<id>/hosts/self`; the
Worker requeues the host's unfinished jobs, and a key it no longer knows counts
as revoked), removes the user's job containers that are left and deletes the
keys. Hosting connections leave `settings.json`. `settings.json` stays without
providers, with your own connections and the verification job count, so a later
`station add` registers them again. `--delete-login` deletes
`nibfin-home-<provider>` once no job of that provider runs. `nibfin.slice` and
the autostart entry go when no other nibfin-host instance of the user needs
them; `.wslconfig` is kept. The read-back reports the remaining providers, each
with the station's count, and, after the last one, that the service is stopped,
the unit gone and the key refused.
Cancelling the wait, or a status feed that ends or fails before it reports no
running job (`podman_failed`), stops `station remove` before anything is
stopped or revoked; the provider is already removed, and running `station remove` for
any provider again finishes the removal.

On Windows and macOS the station is online only while the `podman machine`
VM runs, so `station add` also sets up the host to keep the machine up while
the host is on. Each change is listed in the plan, made only when it is
missing (a rerun changes nothing already set), and read back:

- Windows, WSL machine: `[wsl2] vmIdleTimeout=-1` in
  `%UserProfile%\.wslconfig`. Every other key and section is kept; the file or
  the section is created when missing. This needs WSL 2.x (`wsl --version`);
  an older WSL is refused (`unsupported_host`) with the hint to run
  `wsl --update`. A key set while the VM runs takes effect after the next
  `wsl --shutdown`; the command never shuts the VM down.
- Windows: the per-user Task Scheduler task `Nibfin podman machine`, which
  runs `podman machine start <machine>` without a window (through
  `conhost.exe --headless`) at the user's logon and on resume from sleep
  (System log, `Microsoft-Windows-Power-Troubleshooter` event 1). It runs with
  the user's normal privileges and on battery, without repetition, and ignores
  a new start while one runs. It needs no admin rights; a refused registration
  stops the command (`autostart_failed`) before any later step.
- macOS: the per-user LaunchAgent
  `~/Library/LaunchAgents/io.github.taco3064.nibfin.podman-machine.plist`
  (`RunAtLoad`), which runs `podman machine start <machine>` at login.
- A stopped machine is started through that task or LaunchAgent
  (`launchctl kickstart`), so the VM does not depend on the terminal or app
  that ran `gh`. The command continues once that start ends.

Linux needs none of this: nibfin-host is a systemd user service with linger.
Power and sleep settings are never changed.

### Commands from MCP (Linux)

MCP can start four commands for your station (Proposal R14.15): upgrade, set the
concurrent jobs, remove a provider and serve another installation. nibfin-host
runs in a container and cannot run `gh nibfin`, so on a Linux host `station add`
and `upgrade` install the MCP command relay, which runs them for you. Nothing is
installed on Windows or macOS, where the MCP tools keep answering with the
command to run.

The relay is, per station (`K` is the station's key, `<user id>` with `-<profile>`
for a test profile):

- the systemd user path unit `nibfin-relay-K.path` in
  `~/.config/systemd/user` (`XDG_CONFIG_HOME` when set). It watches
  `NIBFIN_HOST_DIR/commands` with inotify (`PathChanged=`), so nothing polls and
  no timer runs;
- the user service `nibfin-relay-K.service` the path unit starts, and that also
  starts when your user manager starts, which runs a request left from before a
  reboot. It has no `Restart=` and no start rate limit, as each result it writes
  triggers the path unit once more; a run with nothing to do writes nothing;
- its own copy of `gh-nibfin`, `~/.local/share/nibfin/relay/gh-nibfin-K` (mode
  0700, outside `NIBFIN_HOST_DIR`, so nibfin-host cannot change what runs), which
  `gh extension upgrade` can replace safely while the relay runs;
- `NIBFIN_HOST_DIR/commands/runner.json`,
  `{"version":"<gh-nibfin version>","starts":true}` (the version is
  `development` in a build from source). `starts` declares that the relay writes
  a start file for each command it runs. nibfin-host reads the file only when it
  starts, so a `station add` or `upgrade` that changes it restarts nibfin-host
  (`upgrade` once no job runs).

The service gets `GH_PATH`, the absolute path of gh at install time, and `PATH`,
`XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `GH_CONFIG_DIR` and `NIBFIN_PROFILE` when your
shell has them. No other variable and no token is copied. A value a unit file
cannot hold is left out, or, for a path, the relay is not installed and the plan
says why. The plan item is `relay` (`install MCP command relay`); an up-to-date
`upgrade` on a station without the relay, or with a different one, installs it
and restarts nibfin-host once idle, and with the relay in place it changes
nothing. The service is never restarted by the install, since it may be what runs
the `station add` or `upgrade`.

For each request `<id>.json` without a `<id>.result.json`, oldest first, the
relay first checks that gh's current account is the station's owner (R5.22; it
never switches the account), then runs one fixed command line without a shell,
each with `--json` and as a plan, and with `--yes` only for `apply`:

| Command | Plan | Apply |
| --- | --- | --- |
| upgrade | `gh extension upgrade nibfin --dry-run`, then `gh nibfin upgrade` | `gh extension upgrade nibfin`, then `gh nibfin upgrade --yes` |
| jobs (1 to 64 or `auto`) | `gh nibfin station add claude --jobs <N\|auto> --no-prompt` | the same with `--yes` |
| remove a provider (`claude`) | `gh nibfin station remove <provider>` | the same with `--yes` |
| serve an installation | `gh nibfin station add claude --no-prompt`, which must plan the installation's registration | that plan, then the same with `--yes` |

`<provider>` is the station's `claude` provider; the count of
jobs belongs to the station, so one run sets it. No command takes an installation
id: `station add` serves the installations where you registered a repository
with `gh nibfin init`. When the installation is not among them the result is
`refused` with `installation_not_served` and nothing is applied. The upgrade
preview is the current version's; after the extension upgrade the new version
plans again.

Just before the first command line of a request, the relay writes
`<id>.started.json`, `{"started_at":"<time>"}` (RFC 3339, UTC), through a
temporary file and a rename (`.<id>.started.json.tmp` is not a start file).
nibfin-host reads it to report that the command is running. A request the relay
refuses without running anything gets none. A start file that is already there
stays, so a command that runs again keeps its time. When the file cannot be
written, the relay only logs the cause and runs the command. nibfin-host deletes
the start file, at the latest together with the request and the result.

The relay never prompts, never reads stdin and never starts a device code or a
login. It writes `<id>.result.json` (at most 64 KiB, through a temporary file and
a rename, never holding a credential; `.<id>.result.json.tmp` is not a result)
and never deletes or changes `<id>.json`; nibfin-host posts the result and
deletes both files. A result has `state`, and optionally `command`, `output` (the
`--json` output; `upgrade` has `{"extension", "upgrade"}`), `code` and `message`:

| `state` | When |
| --- | --- |
| `done` | The command ran. Also a plan's preview (`confirmation_required`), and a `remove_provider` whose provider is already gone (`code` `no_stations` with its message, as after a rerun of a removal that was applied). |
| `auth_needed` | The Nibfin App authorization is needed (`auth_unavailable`), or gh has no login that GitHub accepts (a missing token or a 401), with `command` `gh nibfin setup` or `gh auth login`. |
| `login_needed` | A provider login is needed (`login_needed`), with `command` set to the `gh nibfin station add …` line to run in your own terminal. |
| `refused` | Nothing ran: `not_station_owner` (another gh account), `invalid_argument` (an unknown command or value, a provider other than `claude`, an id that is not the file's, a file over 64 KiB), `expired` (a request older than 24 hours, as long as the Nibfin Worker keeps a command), `installation_not_served`, or `no_stations` (no `claude` provider). |
| `failed` | The command ended with another `code`, with `message`, `command` when you must run something yourself (such as linger) and `output`. Also `github_api_failed` or `cancelled` when GitHub failed while the account was checked (nothing ran; issue the command again), `extension_upgrade_failed` (with the end of gh's output; `gh nibfin upgrade` does not run) and `relay_failed` (no JSON object). |

When the last provider is removed, by any route, `station remove` also removes the
relay's units, its copy of `gh-nibfin` and `runner.json`, without stopping the
relay's service, which may be running that removal and finishes writing its
result. A rerun after an interruption removes what is left.

## Hosting

An installation's admin can let a hosting operator run its verification work, or
every job of named repositories, on the operator's station (Proposal R5.97,
R5.99, R5.100, R5.102). Every command here is also in the Dashboard's Station
view and runs the same operation; only `station code --repo` is on the command
line alone.

### The admin's commands

These act on the App's installation on your account, or with `--org` on an
organization's. They use your stored Nibfin App token (`gh nibfin setup`
authorizes one), and the Worker accepts them only from the installation's
admin (`NOT_ADMIN` otherwise). Without the App installed there they stop with
`app_not_installed` and the install link.

- `station code` creates a registration code and shows it, as
  `<installation id>.<code>`, with its expiry and the operator's command line.
  The code works once, within one hour. It is shown only in that result: gh
  nibfin stores it nowhere. A lost code expires by itself; create another.
- `station code --repo OWNER/REPO`, repeatable, limits the code to
  repositories you registered with `gh nibfin init`; one you have not
  registered is refused before the plan is confirmed. The code is shown as
  `<installation id>.<your user id>.<code>`. Its station runs every job of
  those repositories and no others, with the customer's own Claude login; once
  it is registered their agent jobs go only to such stations and wait while
  these are offline. The list never grows. When the Worker does not confirm the
  names, the command ends with `worker_error` and shows no code.
- `station list` prints every station registered in the installation, one per line:
  `<user id>:<name>`, the login that registered it (or created its code),
  `code` or `gh`, `online` or `offline`, when it was created and, for a station
  limited to repositories, `repositories` with their names. `--json` prints them
  as `hosts` (`repos` only for a limited station). It changes nothing.
- `station revoke <user id>:<name>` revokes one: its key stops working and its
  unfinished jobs are queued again. A station that is already gone needs no
  change. Revoking this machine's own station stops that link until
  `station add` registers it again.

### Hosting an installation

`--code -` reads the code from standard input, one line, without surrounding
whitespace; later lines stay for a pasted login code. It keeps the code out of
process lists, so prefer it to `--code CODE` on a shared machine. On a terminal
it asks for the code on stderr. An empty line or no input stops with
`invalid_argument` before any write, and so does `--no-prompt` on a terminal. A
command line that the output suggests then holds `--code -`.

`gh nibfin station add claude --code CODE` makes sure the provider is on
your station and then connects the station to the installation that issued the
code. The add part follows the same rules and options as without `--code`: it
installs the station when there is none, adds the provider when it is missing,
and keeps the count unless `--jobs` is given.

A stopped podman machine is started first, as for any `station add`. While the
station is not installed yet, or its machine is stopped, the preview has one
item for the connection, marked `[after start]`. A malformed code is refused
before the plan is confirmed, without repeating it. An installation the station
already serves as yours is refused; what the add part already did is kept. For
the connection it:

1. registers the station under its existing name with the code, without sending
   any token;
2. keeps the key only in `host-keys/hosting-<installation id>` (mode 0600);
3. adds `{id, kind, worker, installation, user}` to `connections` in
   `settings.json`, with id `hosting-<installation id>` and kind `hosting`
   (and `limited` for a code with named repositories);
4. restarts nibfin-host; running jobs keep running.

A connection of kind `own` is another installation of the station's own user
and takes every job; one of kind `hosting` takes only verification jobs, in
this station's verification jobs: with 0 of them it gets no work. A code with
named repositories is the exception, [below](#a-code-with-named-repositories). The other
connections, providers, settings and image are kept. The read-back also reports
the connection's link, or `not reported` with an image that does not serve
connections (`gh nibfin upgrade`).

Running it again completes what an interrupted run left; a key the Worker
accepts is kept and the code is not used. When the key was lost after the
code registered the host, the code is spent and the name is taken: the admin
revokes that station (`station revoke`) and creates a new code. A revoked
station registers again with a new code.

#### A code with named repositories

The code `<installation id>.<user id>.<code>` sets up a station for one customer
on a system user that has no `gh` sign-in:
`gh extension install taco3064/gh-nibfin`, then
`gh nibfin station add claude --code CODE [--jobs N]`, then
`gh nibfin login claude`, where the customer signs in.

- No GitHub sign-in and no App authorization is asked for, and no installation
  is read. The station belongs to the user id in the code, and a new one is
  named `<host name>-<machine hash>-u<system user's uid>`, so that the
  customers of one machine get different names.
- Its connection is marked `limited` and runs every job of the named
  repositories, in the number that `--jobs` gives. With 0 verification jobs only
  their verification work waits. It installs no MCP command relay.
- One system user holds one customer's Claude login. So such a code is refused,
  before anything is written, on a station with another connection and on a
  system user with another station. Afterwards that system user takes no
  `station add` without such a code, and no further installation: `init` says
  so in a note and does the rest of its work. Every customer needs a system
  user of its own, also for codes from the same admin.
- A code already used by this station changes nothing: the repositories stay as
  registered. To change them, the admin revokes the station and gives a new
  code. When `claude` is logged in already, a note says that the customer's jobs
  will use that login.
- Without `--no-prompt` the login comes first, in the terminal or by URL and
  stdin. With `--no-prompt` and no login, the station is set up and connected
  and the command ends with `login_needed`, exit code 1 and the `command`
  `gh nibfin login claude`; any other failure is reported instead. An agent job
  that arrives before the login stops and marks its Issue `pending`, as on any
  station without a login.
- `upgrade`, `station remove` and `status` need no `gh` sign-in either. They use
  the station's user whether or not `gh` is signed in, and do not change that
  sign-in. When the host cannot be read, they go on as on any other station, and
  a failed sign-in says why the station could not be read.

`station remove` of the last provider revokes and removes its
hosting connections; connecting again takes a new code. On a station of named
repositories the connection leaves `settings.json` last, so running it again
finishes a removal that stopped. When the Worker cannot be told, everything on
the machine is still removed, the key included, and the command exits with 1:
the installation's admin then runs
`gh nibfin station revoke <user id>:<name>` (with `--org` for an organization).
A rerun that finds the key already deleted says to check `station list`.

## Login

`gh nibfin login [claude]` logs a provider CLI in where the station runs.
It offers only the providers on the gh user's nibfin-host on
this host, and runs that nibfin-host's image. On a station of a code with named
repositories it uses that station and needs no `gh` sign-in. Without a nibfin-host, without
any provider, or without the named one, it stops with `no_stations`
before it creates a volume or runs a container (add jobs first with
`station add`).
It creates the `nibfin-home-<provider>` Podman volume when it is missing and
runs the CLI's own login (`claude auth login`)
in the image the jobs run, with the jobs' user namespace and config home. It
then reads the state back with the CLI's own check (`claude auth status`). Without a provider it logs
in claude when it is not logged in. `station add` logs its provider in the
same way, before the jobs exist.

The image is the `image` of nibfin-host's `settings.json`, pinned by digest,
so the login and its checks run what the jobs run. Settings that name no image
stop the command with `image_unresolved`: run `gh nibfin station add`. Without
a terminal the login reports this as a `failed` step. The image is pulled only
when it is not in local storage, retried as described above.

On a terminal the CLI is attached to it. Otherwise the command prints the URL
to open, and reads a pasted code from stdin. A
cancelled login without a terminal removes its `nibfin-login-<provider>`
container.

Host requirements:

- [Podman](https://podman.io/docs/installation).
- On Windows and macOS, a `podman machine` (`podman machine init`). A stopped
  default machine is started, and commands use the machine's rootless
  connection, named as the machine.

gh nibfin stores no token; it uses only the exit status of the CLI's check.

## Status

`gh nibfin status [-R OWNER/REPO] [--json]` reports; it writes nothing. It
never starts the podman machine, pulls an image, creates a volume or writes to
GitHub, and it shows labels, comments and runs as GitHub returns them, without
deriving a cause or advice.

Status reads this host's nibfin-host and the Nibfin Worker (see
[nibfin-host and the Nibfin Worker](#nibfin-host-and-the-nibfin-worker)).

Every view shows the station host:

- the Podman host and whether its machine is running, with the host's total
  and available memory (`MemAvailable`);
- whether the task or LaunchAgent that starts the machine is present
  (`autostart: ... present`, marked outdated when it differs from the one
  `station add` registers; `absent`; or not needed on Linux), read also while
  the machine is stopped;
- each provider's login, from the CLI's own check run with `--pull=never` in
  the image of this host's nibfin-host settings, by digest (no
  `nibfin-home-<provider>` volume means not logged in). When there is no such
  image to run, the provider shows that error instead.

Without `-R` it shows the person view: the open Issues labelled `scope` or
`request` and assigned to you on gh's default host, across repositories (GitHub's issue
search, up to its 1,000 results), grouped by repository. Each Issue shows
`pause` and `pending`; a `pending` Issue links the oldest
`<!-- nibfin:pending -->` comment by the account that added the `pending`
label last, or shows `pending (no marked comment)`; for a Scope stop the link
is the `<!-- nibfin:scope-request -->` comment. It also shows the repair state
Core's repair stage records for the stop (`"repair"` in `--json`), as the
Nibfin Worker reads it with the Nibfin App user token, with or without a
nibfin-host on this machine:
`repairing` (the stage is retrying, waiting, running the repair agent,
rerunning CI or amending the Issue), `choose` (numbered options wait for your
choice; answer with `gh nibfin resume <issue> --option N` or `--reply TEXT`)
or `act` (follow the record's advice and steps, then `resume`), with its
one-line reason. The
record counts only when the account that added `pending` last wrote it for the
current `pending` comment; otherwise the state is `act` with the reason "No
repair record covers this stop yet; see the pending comment". `--json` also
gives the record's link, category, what was done, advice, options (with the
recommended one), steps, bug report and `canAnswer` (whether you have the write
permission an answer needs). Without a usable App token (status asks nobody to
authorize), for a repository on another host, or when the Worker fails, the
Issue has no `repair` and `pendingCommentError` says why; the rest of the
Issue is shown. After a decision, while Core's
`<!-- nibfin:choice -->` comment (by the account that added `pending` last)
is applying or applied and lists `Not applied:` parts, `--json` gives them
as `"needsPerson"` with that comment's link, for pending and other open
Issues alike: Nibfin did not do them, a person does. An open Issue without
comments is not read for it, and a failed read of an Issue without `pending`
shows nothing.

With `-R` it shows the repository view: all open Issues of that repository,
whether you registered it (`registered`, with `registration`: by whom) and
`lastJob`, the newest job record of the repository, with its result. The text
of both views shows the result `ISSUE_CLOSED` (the Issue was closed by someone
else while its Job ran; not a failure) as `stopped: Issue closed`; `--json`
keeps the code.

Both views also read, for the Dashboard and `--json`:

- each Issue's native `Blocked by` Issues, open and closed, in any
  repository (repository, number, title, state, URL), read in batches; the
  text output shows only the open ones (`blocked by: OWNER/REPO#N Title`);
- each Issue's Nibfin jobs (`jobs`, below);
- the gh account's permission on each listed repository, as GitHub names it
  (`permission`);
- the repositories that use Nibfin (`nibfinRepos`): those registered with the
  Workers read that your gh login can read, each with its URL, visibility and
  permission.

Each of these reports its own error (`blockedByError`, `jobsError`,
`permissionError`, `nibfinReposError`), never an empty list in its place.
Stages are what the labels show; nothing is derived from jobs.

[`schema/status.schema.json`](../schema/status.schema.json) (JSON Schema draft
2020-12) describes the `status --json` output of both views, which is also
the `result` of the Dashboard's `status` route. It is generated from the Go
types; after changing them, regenerate it with
`go test ./internal/status -run TestSchemaFile -update` (the tests fail while
it is stale). A command-level failure prints the `{code, message}` error
object, which this schema does not describe.

A part that cannot be read (no Podman, a stopped machine, a Worker that does
not answer, an image that cannot be verified, an unreadable repository)
shows its own `<code>: <message>`, and the rest of the report is still
printed. Only an invalid `-R` (`invalid_repo`) or no gh login
(`auth_unavailable`) fails the command. `--json` prints the same report as a
JSON object.

On a [station of a code with named repositories](#a-code-with-named-repositories)
status needs no `gh` sign-in, and reports the same whether or not `gh` is signed
in: the host, memory, logins, the station's jobs and counts, the link of its
connection, the Worker's build and the latest image, with a note
(`nibfin.note`). It reads no Issues, registrations, repository permissions or
Worker queue, so the Dashboard's person view and repository list on that system
user are empty. In `--json`, `nibfin.limited` is true, `nibfin.source` is `host`
and `nibfin.workers` has one entry with the Worker's URL and the installation.
Every part that was not read has the `auth_unavailable` error "not read on a
station of named repositories, where gh nibfin status uses no GitHub account":
that entry's `reposError`, `queueError` and `statusError`, `nibfinReposError`,
`userError` and `issuesError` without `-R`, and `issuesError`, `permissionError`
(with `permission` null), `registeredError` and `lastJobError` with it.

### nibfin-host and the Nibfin Worker

Status first reads the gh user and this host's nibfin-host, and gives the host
one of three states (`nibfin.host`):

- `present`: the host was read and has nibfin-host settings for your gh user
  id;
- `absent`: the host was read and has none for you (none, or only other
  users');
- `unknown`: the host could not be read: Podman is missing or fails, the
  podman machine is stopped (`machine_stopped`; status never starts it), or
  the nibfin-host read failed. `nibfin.hostError` gives the error with its
  code. An unknown host is never reported as one without nibfin-host.

The Worker is the shared one whose URL is built into gh nibfin; `nibfin.build`
is the commit it was built from (`GET /live`, without a credential;
`nibfin.buildError` when that fails). The state picks the source
(`nibfin.source`):

- **`host`**, for a `present` host: one report for each installation the
  station serves as yours, the default connection first, each read with that
  connection's host key.
- **`gist`**, otherwise (the value keeps its name for the format): one report
  for each of your installations, with your registrations and its queue count
  (`queue`, read with the stored Nibfin App token; `queueError` when that read
  fails). Job records, jobs and diagnostics are not read; `nibfin.note` says
  why: "this machine has no station yet; run gh nibfin station add to see the
  job records, the queued and running jobs and the Worker's diagnostics" for an
  absent host,
  or that this machine's nibfin-host could not be read, with the error, for an
  unknown one. When the gh user cannot be read, the host is `unknown` and
  `nibfin.error` says why.

Your installations and registrations are read with the stored Nibfin App token;
status asks for no authorization, and without a token `reposError` says so.

The report holds:

- in the host part, `host.nibfinHost`: whether nibfin-host is installed
  (`null` when the host could not be read), its service state, image, Worker
  URL and host name, its link to the Worker (`connecting`, `connected` or
  `key-refused`, with `since`), the station's concurrent jobs (`shared`:
  `{total, busy}`; `jobsAuto` when the total is automatic), each provider's busy
  count (the field `slots`: each provider with the shared total, busy from
  nibfin-host's `status.json`) and its running and held
  jobs (job id, repository, Issue or commit, stage, provider, state, held
  code, start, and for a held job `reason`: why it is held and the next step,
  on one line, absent when nibfin-host recorded none; a `verify` job has no
  Issue or commit and names only its
  repository). `waitingJobs` are the jobs the station holds but has not
  started because it has no free place, with the same fields; their state is
  `waiting`, their start is when they arrived, they are not in `jobs` or in
  any busy count, and the field is absent when there is none. A job whose
  fields are not valid is left out and counted in
  `nibfinHost.error`. `host.nibfinHost.verification` is this host's
  verification jobs (`{total, busy}`, from nibfin-host's `status.json`);
- in `nibfin.workers`, each report: the Worker's URL, `installation`, owner,
  on the host source `queue` (queued, running, hosts online and in total),
  `hosts` and `records` (repository, Issue or commit, stage, host name, start,
  end, result; a `verify` record names only its repository), and `repos` (your registrations in the installation), each with
  its own error (`queueError`, `statusError`, `reposError`), and on
  the host source `jobs`, `diagnostics` and `jobsError` (see
  [Queued and running jobs](#queued-and-running-jobs) and
  [The offline limit](#the-offline-limit)). `queue.verification` is the
  Worker's verification jobs (`{total, busy}`), and `hosts[].verification`
  a host's number of them. `queue.shared` and `hosts[].shared` are the
  concurrent jobs (`{total, busy}`) of the stations online and of each one.
  These are the numbers of the installation's account. `hosts[].jobLimit` is
  the whole station's job limit over all the accounts it serves, and
  `hosts[].sharesPlaces` says whether another account shares its places; both
  are absent when the station is offline or has not sent them, and from an
  earlier Worker. `queue.sharedStations` lists the online stations with shared
  places (`name`, `login`, `shared` and `jobLimit` as far as known) and is
  absent without any. To count over several accounts, add up the busy jobs of
  a shared station and count its `jobLimit` once;
- on each Issue, `jobs`, newest first: this host's running and held jobs of
  the Issue (with their job id, whose log the Dashboard opens, and a held
  job's `reason`, absent when nibfin-host recorded none) and the
  Worker's records of the Issue (`done`, with the result and host).
  `jobsError` says why records are missing. status reads no Actions runs:
  `runs` is empty, and only the
  [public live data Worker](#public-live-data-worker) fills it.

Records name the host that ran a job only by its name, so this host's
records are those with its nibfin-host name; the records carry no job id, so
only the jobs nibfin-host lists open a log.

Each of the three `verification` fields is absent when nibfin-host or the
Worker does not report it; nothing is then shown, never 0. Verification jobs
are never counted with the providers' jobs.

The text output shows nibfin-host (service, image, link, `station: N concurrent
jobs (automatic|fixed), B busy (claude b1)` and jobs (a held job with a
recorded reason has a `reason: <text>` line below it, here and under its
Issue); for
an unknown host `nibfin-host: unknown: <code>: <message>`), each Worker with
its queue, the queue's jobs, its diagnostics and registrations, the note,
each Issue's jobs and, in the repository view, the registration and the last
job. When reported, the nibfin-host block adds
`verification jobs: B busy of T` after the provider jobs, and the Worker's
`queue:` line ends with `; concurrent jobs: B busy of T` and
`; verification jobs: B busy of T`. The nibfin-host block prints each waiting
job as `waiting since <time>: waits for a free place on this station`. Below
the `queue:` line, each shared station has a line such as
`station box: 3 busy of 4 concurrent jobs for this account; places shared with
another account; job limit of the whole station: 5`, without the parts that are
not known.

#### Queued and running jobs

On the host source, `jobs` of a Worker lists every job in its queue
(Proposal R5.43), queued and running together in the Worker's order,
including those on an offline host. Each has `repo`, `issue` or `sha` (a
`verify` job has neither and names only its repository), `stage` and `state` (`queued` or `running`); a running job adds `host` (the
host's name) and `online`. `waiting` is the code of why the job waits: every
queued job has one, and so does a running job whose host is offline. A queued
job with `STATION_FULL` is held by a station that has no free place for it yet;
it adds `station`, that station's name, and has no `host` or `online`. The name
is left out when the Worker sends none or one that is not well formed.

| `waiting` | In the text and the Dashboard |
| --- | --- |
| `EARLIER_JOB` | waits for an earlier job of the same Issue, commit or verification line |
| `NO_HOST` | waits for a station that may run it to connect |
| `NO_FREE_SLOT` | waits for a free job on a connected station |
| `HOST_OFFLINE` | waits for this station to come back, or to be taken back after the offline limit |
| `NEXT_EVENT` | starts with the next event the Worker handles |
| `STATION_FULL` | waits for a free place on this station (the text shows `queued on <station>: …`) |

A later Worker may add codes; an unknown one is shown as the code. `--json`
holds only the code. The text lists the jobs below the Worker's `queue:` line:

```text
Nibfin Worker https://nibfin.example.workers.dev (build 1111111111111111111111111111111111111111)
installation 1234567 (octo)
  queue: 3 queued, 2 running; stations: 1 of 2 online
  job acme/app#5  deliver  running on laptop (offline): waits for this station to come back, or to be taken back after the offline limit
  job acme/app#5  route  queued: waits for an earlier job of the same Issue, commit or verification line
  job acme/app#6  shape  running on desktop (online)
  job acme/app@0123456789ab  route  queued: waits for a station that may run it to connect
  job acme/app  verify  queued: waits for an earlier job of the same Issue, commit or verification line
  diagnostic acme/app: offlineRequeueMinutes in .nibfin/settings.json must be a whole number of minutes, 1 or more. The default of 60 minutes applies. (OFFLINE_REQUEUE_INVALID)
```

`jobs` is `[]` for an empty queue. It is absent on the gist source, after a
failed `GET /status` (`queueError` and `statusError` say why) and from a Worker
built before the list; the counts are then
shown without an error and nothing says that the queue is empty. A job or
diagnostic with a field that is not valid is left out and counted in
`jobsError` (`worker_error`); the job records and each Issue's jobs are not
affected. status only reports the queue and offers no action on its jobs.

#### The offline limit

A job whose host goes offline while running it waits for that host. A host
that stays offline past the limit loses the job: it returns to its place in
the queue and goes to another connected host of the same member, never to
someone else, and the old host is told to stop its run when it reconnects
(Proposal R4.23, R4.62). The limit is `offlineRequeueMinutes` at the top level
of the repository's `.nibfin/settings.json` (Proposal R7.14):

```json
{ "offlineRequeueMinutes": 90 }
```

- It is a whole number of minutes, 1 or more, and 60 by default. The Worker
  reads it from the repository's default branch.
- An invalid value, or a file that cannot be used, means 60 minutes, and the
  Worker reports a diagnostic. An invalid value alone stops no Job.
- The limit is checked when the Worker handles another event (it has no
  timer, Proposal R4.63), so taking a job back can take longer.
- With a value below 60 minutes, another host can get the job while the old
  host still holds a valid token.
- An earlier Nibfin image rejects the setting as an unknown key, so everyone
  whose hosts work on the repository runs `gh nibfin upgrade` before it is
  added.

On the host source, `diagnostics` of a Worker lists what it found wrong in
registered repositories' settings, whether or not a job is in the queue: each
with `repo`, `code` and `message`, which says what is wrong and that the
default of 60 minutes applies. The text prints one
`diagnostic <repo>: <message> (<code>)` line each. Like `jobs`, it is `[]` when
there is nothing to report and absent when it was not read. The Worker reads
the settings in the background, so right after its upgrade the list can still
be empty.

`schemaVersion` is `3` (the output before it was versioned counts as 1).
`nibfin` holds `path` (always `worker`), `source`, `host`, `hostError`,
`note`, `error` and `workers`.

## Dashboard

`gh nibfin dashboard [--port N] [--no-browser]` runs a local server in the
foreground until Ctrl-C (or SIGTERM). It listens on `127.0.0.1` only, on port
`N` or any free port (`listen_failed` when the port is taken).

It prints `Dashboard: http://127.0.0.1:<port>/` and opens your browser (gh's
launcher: `GH_BROWSER`, the gh `browser` setting, `BROWSER`, then the system
default) on the session URL `http://127.0.0.1:<port>/#proof=<proof>`. With
`--no-browser`, or when no browser can be opened, it prints the session URL
instead.

The proof in the URL works once. The first page or client that exchanges it
gets the run's only session, which gives the same access as your gh login on
this machine; keep the URL private until then. The terminal prints
`session opened` when that happens. If it appears when you did not open the
URL, stop the server: that ends the session. A reload, a second tab or a
copied URL finds the proof used (`proof_invalid`); restart the server for a
new session URL. Nothing is stored: the proof, the session and the plans live
in the server's memory.

The page is the Dashboard UI, built from `dashboard/` and embedded in the
binary. It removes the proof from the address bar, exchanges it and keeps the
session in memory only. It then opens the live stream below, which keeps the
person view current without reloading (see [Live updates](#live-updates)). It
shows three views: Person (your open Issues with `scope` or `request`, grouped by
repository), Repositories and Station. The Repositories view picks a
repository from a searchable list of your repositories that use Nibfin on the
current host (the person read's host, or the open repository's), or by
`[HOST/]OWNER/REPO` entered by hand, and reads its repository-view `status`
once, and again on Refresh; it has no live updates. Both views show each
section as soon as it is read, with its own loading state until then: among
them the Workers, the open Issues, their pending comments, blockers and jobs,
the permission, the registration, the last job, the host and the repository
list. A Refresh keeps the data shown until the new read is complete. A
freshness indicator shows the time of the data shown (the open repository's
read on the Repositories view) and turns stale after five minutes. Its Dark,
Light and System theme choice is the only thing it stores (in the browser).

What the views show comes from `status` (see
[nibfin-host and the Nibfin Worker](#nibfin-host-and-the-nibfin-worker)):

- the Person view's Needs you tile shows two numbers: the Issues waiting for
  you (`pending` that Nibfin is not repairing) and the paused ones (`pause`,
  not counted as waiting). `Show waiting` and `Show paused` limit the list to
  one group at a time;
- the Person view's Station tile counts the station's concurrent jobs online and
  busy
  (unknown, with why, when the host could not be read), and each Issue's run
  strip and history show its jobs; a local job opens its log;
- the Repositories view shows whether the repository is registered and three
  lights: Nibfin runs (the last job's result; `ISSUE_CLOSED` is a neutral
  "Stopped: Issue closed", not a failure), Image (nibfin-host's image
  against the latest; a release build's latest is its pinned image) and Worker connection (nibfin-host's link, or whether
  the Nibfin Worker answered). It offers `init` with the repository filled in,
  through the operation dialog, and shows a dependency graph of its open
  Issues: each points to its blockers, including closed ones and those in
  other repositories. Search and stage, paused, pending and blocked filters
  hide Issues but keep the blockers of those shown visible as context;
- the Station view shows the host (the podman machine state and its free
  memory), this host's nibfin-host (link, image), each provider's login and
  one card per concurrent job: idle, busy with the Issue, stage and time of its job and
  an Open log action, or offline when the service is not active or not
  connected. It counts the jobs waiting for a free place apart from the busy
  ones, and says when another account shares the station's places, as does the
  Person view's Station tile. A Worker's card lists its shared stations with the
  job limit of each whole station, and a job waiting for a free place shows its
  station's name. It shows each Worker's queue and hosts online, with the queued
  and running jobs (repository and Issue or commit, the repository alone for a
  `verify` job, stage, state, host with
  online or offline, and the waiting reason in words) and a warning per
  diagnostic, as [status](#queued-and-running-jobs) reads them and with no
  action on a job, and the busy periods of the last 24 hours from the host
  Worker's records of this host, one lane per job running at the same time
  (`route`, `finish` and `verify` run no agent and are left out). Without records (the
  gist source, or a failed `GET /status`) it says why and shows the local
  state only. A host that could not be read shows its error instead of cards.
  It offers `setup`, `station add`, `station remove`, `login` and `upgrade`; each
  installation's report, under its account, offers `station code`, `station list` and
  `station revoke` (an organization's with `org` filled in), and an installed
  station offers to host an installation (see [Hosting](#hosting));
- the page opens on the Station view, with a guide to `setup`, `station add`
  and `init`, when this host has no nibfin-host or one without a provider (never
  for a host that could not be read), and on the Person view otherwise.

The Station view opens its commands in the operation dialog, built from
`/api/commands` and the plan and apply routes below, and reads the status
again after the dialog closes. A login, also one `station add` runs, shows the
CLI's URL and a field for the pasted code, then Waiting for authorization, Verifying and Done once the
read-back confirms it. Closing the dialog while a login waits, or 15 minutes
without authorization, ends the request; the server then cancels the apply and
removes the login container.

A binary
built without the UI serves a placeholder page whose only script does the same
exchange. The page and its files need no session; they keep the Host and Origin
checks below, and other paths outside `/api/` are `not_found`.

### API

Every request must carry `Host: 127.0.0.1:<port>` exactly (`forbidden_host`,
also for `localhost`), and an `Origin` header, when present, must be exactly
`http://127.0.0.1:<port>` (`forbidden_origin`). No CORS header is ever sent.

- `POST /api/session` with `X-Nibfin-Proof: <proof>` returns
  `{"session": "<value>"}` once. Every other `/api/` request needs
  `X-Nibfin-Session: <value>` (`session_required`).
- `GET /api/commands` returns `{"commands": [...]}`: every runnable command's
  `path` (such as `station add`), `short` and `long` descriptions, `flags`
  (`name`, `shorthand`, `type`, `default`, `usage`, `required`, `allowed`) and
  positional `args` (`name`, `required`, `repeatable`, `allowed`), built at
  start from the CLI's own command definition. `api` is the command's name in
  the plan route below (absent for `station` and `dashboard`), and each input's
  `param` is its request field there; it is empty for CLI-only inputs such as
  `--yes`, `--json`, `--port` and `--no-browser`.
- `POST /api/commands/<command>/plan` with the command's parameters as JSON:
  - `station-add` `{"provider", "jobs", "memory", "dedicated", "verificationJobs", "code"}` (`jobs`, `memory` and `dedicated` are optional, `jobs` is a text, `N` or
    `auto`; an absent field keeps the current value; `verificationJobs` likewise;
    `code` is optional and connects the station to an installation);
  - `station-code`, `station-list` `{"org"}`, `station-revoke` `{"org", "station"}`;
  - `station-remove` `{"provider", "deleteLogin"}`;
  - `login` `{"provider"}` (empty: every provider that needs it);
  - `init`, `upgrade` `{"repo"}` (empty: the directory the server started in);
  - `status` `{"repo"}` (empty: the person view; set: the repository view);
  - `pause` `{"repo", "issues"}`, `resume` `{"repo", "issues", "option", "reply"}`.

  A plan is `{"operation", "repo", "steps", "notes", "confirm",
  "readOnly"}`. Every changing command lists each item it considers in
  `steps`, including those already in place. A step is `{"id", "action",
  "target", "detail", "current", "next", "noChange", "afterStart"}`: `id`
  names the item in the plan, its progress and its read-back; `current` is
  the state read at plan time (absent when unknown) and `next` the resulting
  state; `noChange` marks an item already in place, which nothing applies;
  `afterStart` marks an item whose target or state is only known while the
  plan applies: after the machine starts (such as the jobs `station add`
chooses), after `setup`'s authorization, or once `init` registers the
  repository. The dialog marks it "Known
  during apply". A step may also carry `blocked: {"code", "next"}`: a change
  this session does not apply, because only a person can (no operation of
  this build reports one); `code` names why and `next` is the step to take. The
  dialog marks it "Needs you" and, when the read-back does not confirm it,
  shows a failure with the code and next step. A step without it has no
  `blocked` key. A Secret's states
  are only `set` or `absent`. `notes` are advice and steps only you can take,
  such as the web-UI setting of `init`, absent when there are none; they are
  not items.

  A read-only plan returns `{"plan", "result"}` and is read back at once:
  `status`, whose result is the object `status --json` prints, and a
  changing command with no changing item (`upgrade` when the Workers and this
  host's nibfin-host are current, `login` with nothing to do, `station remove`
  when every item is kept). When that read-back fails, the response is the
  error body with `plan` and, when the read-back returned one, `result`,
  status `422`. Any other plan returns `{"id", "plan"}`.
- `POST /api/commands/<command>/plan/stream` plans as the plan route does
  and answers NDJSON while it plans: `{"event":"checking","check":"..."}`
  when the plan starts a check (such as `latest image`, `pull request` or
  `read back` before a read-only plan is read back) and
  `{"event":"checked","steps":[...]}` for items whose values are final, each
  item once and with the same values as in the final plan. Then one final
  line with the plan route's body: `{"event":"planned","id","plan"}`,
  `{"event":"result","plan","result"}` for a read-only plan, or
  `{"event":"error","error":{"code","message"},"plan","result"}` (`plan` and
  `result` as in the plan route's error). An unknown command, a bad body or
  a bad repository fails before the stream with the plan route's status and
  error. Closing the request cancels the plan, and then no plan is stored.
  The CLI and `--json` do not report planning progress.
- `POST /api/commands/status/read` with `{"repo"}` (empty: the person view)
  reads `status` as the plan route does and answers NDJSON while it reads:
  `{"event":"partial","result":{...},"loading":[...]}` each time a section is
  read while others are still being read, then one
  `{"event":"result","result":{...}}` or
  `{"event":"error","error":{"code","message"},"result":{...}}`. A partial
  `result` holds the sections read so far; `loading` names those still being
  read, by their key in the result (`host`, `latestImage`, `nibfin`, `issues`,
  `permission`, `registered`, `lastJob`, `nibfinRepos`, `user`, `repos`) or by
  the Issue field still being read (`pendingComment`, `blockedBy`, `jobs`).
  The last `result` is the object `status --json` prints. Closing the request cancels
  the read.

  The result of every changing command has `items` and `notes` next to its
  command keys. `items` holds one `{"id", "action", "target", "confirmed",
  "state", "reason"}` per item, including the no-change ones, which are read
  again: `state` is the state read back and `reason` says why an item is not
  confirmed. An item a failed read never reached is not confirmed, with that
  error as its reason.
- `POST /api/plans/<id>/apply` with `{"confirm": true}` applies a stored plan
  once. A plan with `"confirm": true` that is applied without it fails with
  `confirmation_required`, writes nothing and stays stored. The response is
  NDJSON: `{"event":"progress","progress":{"id","action","target","phase",
  "code","message"}}` for each item as it is `started`, then `done` or
  `failed` (with the error's `code` and `message`; an Issue of `pause` or
  `resume` whose outcome is unknown after a failed mutation is `failed`, never
  `done`); `{"event":"login_step","step":{...}}` for each login step
  (`open_url`, `device_code`, `code_requested`, `succeeded`, `failed`),
  between the `started` and `done` of its log-in item; then one
  `{"event":"result","result":{...}}` or
  `{"event":"error","error":{"code","message"},"result":{...}}`, where
  `result` is present when the read-back returned one. Closing the request
  cancels the apply, as Ctrl-C cancels a command.
- `POST /api/plans/<id>/code` with `{"code": "..."}` hands a pasted code to the
  login that asked for it. It is accepted once the `code_requested` line has
  been sent, and `409` means no code is requested.
- `DELETE /api/plans/<id>` drops a stored plan.
- `GET /api/job-log?id=<job id>` reads one job's log on this host through
  nibfin-host's own `nibfin host log <job id>` in your `nibfin-host-<user id>`
  container. The id must be a UUID (`400` otherwise). The answer is
  `text/plain`; above 1 MiB only the end is kept, the answer starts with a
  line saying so and carries `X-Nibfin-Log-Cut: true`. A log nibfin-host
  does not have (unknown, or older than its 7 days) is `404`
  `host_log_missing`; a stopped machine (`machine_stopped`, never started) or
  a Podman failure is `502`. The log holds agent output: the page shows it as
  text only.

One apply runs at a time; another is refused with `operation_running`. Errors
are `{"error": {"code", "message"}}` with the codes the CLI prints: `400` for
a malformed request, `401`/`403` for the checks above, `404` for an unknown
command, route or plan, `409` for a conflict, and `422` for an error from the
operation itself.

### Live updates

The page stays current by itself; nothing is pushed by GitHub and no Job ever
connects to the Dashboard. Dispatch is unchanged: it stays event-driven in
Core.

- **Local Jobs.** With this host's nibfin-host the server follows
  nibfin-host's own push feed (`nibfin host status --follow`, no timer). Each
  new `status.json` is sent as a `nibfinHost` event. A job that starts at once
  re-reads its Issue; a job that ends or changes state first re-reads the
  Workers once (a `nibfin` event), then its Issue, which gets the new record.
  The same happens when a job begins to wait for a free place, starts after
  waiting or is stopped while waiting. A held job whose reason alone changes
  re-reads only its Issue. When a waiting job starts, the Worker read can
  arrive just before the station's own message to the Worker: the Concurrent
  jobs card then shows the job as running while the Worker card still shows it
  as queued on the station, until the next read of the Workers (another local
  job change that reads them, a full read, Refresh, or at the latest the end of
  this job).
  When the feed ends the page says local changes are not live, with why; it is
  not restarted until the next stream. Without nibfin-host here nothing is
  followed; with a host that could not be read the page says why.
- **GitHub:** the open `scope` and the open `request` Issues assigned to you
  (labels, state, assignment, title) are checked every 30 seconds or more with
  conditional requests (`ETag`, `If-None-Match`), honouring `x-poll-interval`
  and `Retry-After`. An unchanged answer is a `304`, which does not count
  against the primary rate limit. A changed Issue list reads the whole view
  again.
- **Not live:** jobs on other hosts, the latest image release, permissions, the
  Nibfin repository list and blockers changed in other repositories update on
  the next full read or on Refresh.

The freshness time is the last successful check, or the last read. A failed
check shows its error and stops the time, which turns stale after five
minutes. When the stream ends the page shows "Live updates off" with the
reason; Refresh reconnects it. Without a stream the page reads once, as
Refresh does.

`GET /api/live` (session header required, like every `/api/` route; the
session never goes in the URL) answers `text/event-stream`. Each event is one
`data: <json>` frame with `event` and, by event:

- `partial` `{at, result, loading}`: before the stream's first `snapshot`
  only, the part of the first person-view read done so far, with `loading` as
  in the status read route above;
- `snapshot` `{at, result}`: the whole person view, `result` being the object
  `status --json` prints;
- `issue` `{at, repo, issue}`: one re-read Issue of `repo`;
- `checked` `{at}`: every check succeeded and found nothing new up to `at`;
- `nibfinHost` `{watching, nibfinHost, error}`: whether nibfin-host's feed is
  followed, its new report (as `host.nibfinHost`) or why it is not followed;
- `nibfin` `{nibfin}`: the Workers read again after a local job ended, changed
  state or began to wait for a free place (as `nibfin` in the snapshot);
- `error` `{source, error}`: a failed GitHub check (`github`) or read
  (`status`). A first read that fails as a command, such as no gh login, ends
  the stream with this frame.

`at` is the server's RFC 3339 time. A session has one stream: a new request
ends the one before. The stream ends when the page leaves or the server stops.

### Public live data Worker

`dashboard/src/worker/` is a Cloudflare Worker that plays the Dashboard
server's role for the public read-only site. One Durable Object serves every
visitor at `wss://<worker>/live` (a WebSocket upgrade is required, otherwise
`426`; other paths are `404`). It reads `taco3064/nibfin-core`,
`taco3064/gh-nibfin` and `taco3064/nibfin-e2e` with a read-only fine-grained
token (Issues and Actions read) held only as the Worker secret
`GITHUB_TOKEN`; the token never reaches a page, a message or the stored state.
It never writes to GitHub. `.github/workflows/worker.yml` deploys it from
`dashboard/src/worker/wrangler.jsonc` and sets the secret. The Worker is declared at the Custom Domain `live.nibfin.com`, and its workers.dev URL stays enabled.

The station capacity comes from the shared Nibfin Worker instead of GitHub:
each check sends `GET <url>/live` to it, without any credential and without
following a redirect, where `<url>` is the Worker secret `NIBFIN_WORKER_URL`
(the shared Nibfin Worker's URL, an https origin, whose `/live` carries the
summary of the Owner's own installation, Proposal R9.57). The Owner sets it once
with `wrangler secret put NIBFIN_WORKER_URL`; it is not kept in the
repository. Without it, or when it is not a plain `https://` origin (no user info, path,
query or fragment), no request is made and
`runners.error` is `config_missing`; a failed read keeps the last counts and
job details with `runners.error`. The read takes one request of the check's budget. The
token only needs Issues and Actions read; a token that still has
Administration read keeps working.

A Durable Object alarm checks GitHub every 30 seconds or more, only while a
page is connected, with conditional requests (`ETag`, `If-None-Match`),
honouring `x-poll-interval` and `Retry-After`. GitHub usage is the same for
one page or many. When anything changed, every page receives the same message.
Each WebSocket text message is one event of the [Live updates](#live-updates)
format: `snapshot` `{at, result}`, `checked` `{at}` and `error`
`{source: "github", error}`; `issue` and `podman` are not sent. A new page
first gets the stored `checked` or the last errors, then the last snapshot; a
`checked` or `error` after that snapshot answers a check. A failed
check keeps the last good data, sends `error` and stops the `checked` time.
Before the secret is set, pages get `auth_unavailable` and no request is made.

`result` (`LiveData`, typed in `dashboard/src/worker/messages.ts`) holds:

- `repos`: per repository `repo` (`github.com/OWNER/REPO`), `issues` and
  `issuesError`, as in `status --json`'s repo view: the open Issues with
  labels, `pause`, `pending`, blockers and the Nibfin runs from each
  workflow's newest 100 runs (`runsTruncated` when older ones may exist).
  `pendingComment`, image, init-run, permission and repository-list data are
  not included;
- `summary`: `created`, the Issues created since 2026-11-21 (Asia/Taipei),
  and `delivered`, the Issues closed since then with `delivered` whenever they
  were created, summed over the three repositories from search totals;
- `runners`: the Owner's own installation, from the shared Worker: `online` and `total` hosts, `slots`
  per provider (`total` and `busy`, online hosts only), `queued`, `running`,
  `jobs` and `error`. `jobs` holds the work of the busy `slots`, each
  `{provider, repo, issue, title, stage}` with `repo` as `OWNER/REPO`. It is
  absent when the answer has no job list, such as when the Worker can give no
  summary; `title` is absent when the Worker has none. Only
  these fields are kept, an invalid entry is dropped, and no host or station
  name is sent. The page shows one card per online job, busy or idle, and the
  number of hosts offline. A busy card shows its provider, the repository, the
  Issue number and title and the stage; without details it only says that the
  job is working on an Issue.

### Release build

`gh nibfin --version` prints the version and the pinned image, or says it is a
development build that follows the latest signed `main` image on GHCR.

```sh
scripts/build-release.sh <version> <image digest> <out dir>
# scripts/build-release.sh v1.2.3 sha256:<64 hex> ./out
```

`<version>` is `vX.Y.Z`, `<image digest>` is `sha256:` and 64 lowercase hex
characters, and `<out dir>` is absent or empty. It builds the Dashboard UI (as
below), then compiles one executable into `<out dir>` for each platform in
`scripts/release-targets.sh`:

- `gh-nibfin_<version>_linux-amd64`
- `gh-nibfin_<version>_linux-arm64`
- `gh-nibfin_<version>_darwin-amd64`
- `gh-nibfin_<version>_darwin-arm64`
- `gh-nibfin_<version>_windows-amd64.exe`

`gh extension install` picks the asset whose name ends in `<os>-<arch>[.exe]`.
The version and digest are set at build time with `-ldflags -X`.

v0.1.0 was built before `linux-arm64` and `darwin-amd64` were added, so it has
only the other three. A Release has the files the script built at the commit its
evidence names (Proposal R8.36).

The nibfin-e2e release flow runs it at the commit its evidence names, with the
image digest the full e2e run verified, and publishes the files as a Release
(Proposal R8.7, R8.8, R8.36); gh-nibfin itself never tags or publishes.

A pinned build uses only that digest in `station add` and `upgrade`, and
`status`'s `latestImage` is the pinned image. The digest is still verified with `gh attestation verify`.
Without a `gh` login, where that command exits with status 4, gh nibfin reads
the digest's attestations from GitHub's public API without a credential and
runs the same verification on them with `--bundle`; when they cannot be read,
the image is `image_unverified`.
A build without a pinned digest (`go build`, `gh extension install .`, the CI
builds) is a development build and takes the latest signed `main` image from
GHCR, as before (R8.38).

CI should run `scripts/build-release.sh` with a placeholder version and digest
in an empty temporary directory; that step lives in `.github/workflows/ci.yml`,
a protected path, so the repository owner adds it through the maintenance route.

### Building the Dashboard UI

The UI is a Vite, React, TypeScript, Tailwind and shadcn/ui project in
`dashboard/`. Node is needed only to build it; the binary embeds the output and
runs without Node. Build it before `go build` to embed it:

```sh
cd dashboard
npm ci
npm run build   # writes internal/dashboard/dist/
cd ..
go build
```

`internal/dashboard/dist/` is not committed; only its `.gitignore` is, so
`go build` and `go test` work without a build (the placeholder page is served).
In `dashboard/`, `npm run typecheck`, `npm run lint` and `npm test` (unit tests,
no browser) check the project; CI runs them with the build before the Go steps.

`npm run lint` runs ESLint and then `knip --production`, configured in
`dashboard/knip.jsonc`. knip fails on a file, export or production dependency
that nothing reachable from the Dashboard, the site or the Live Worker uses;
code that only tests use counts as unused.
Delete what it reports. A test seam that must stay is marked
`/** @internal <reason> */`, which knip skips in production mode.

`scripts/deadcode.sh` does the same for Go: it runs the `deadcode` tool pinned
in `go.mod` (`go tool deadcode`) for every release platform in
`scripts/release-targets.sh`, without test files, and fails when it reports any
function no production code reaches, or when the code does not compile for one
of those platforms. To fix a finding, delete the function, or move a helper that
only tests use into a `_test.go` file. CI runs the script.

The Go tests include native fuzz targets (`FuzzXxx`) for the code that parses
outside input. `go test ./...` runs each on its seed corpus, so the input is
the same every run. To search for new input, run one target in one package, for
example `go test ./internal/op -run '^$' -fuzz '^FuzzParseCode$'`. Input that a
fuzz run finds failing is written under that package's `testdata/fuzz/`;
commit it to keep it as a regression seed.

The same project holds the public site, an Astro and Starlight site in
`dashboard/src/app/` that shares `src/components`, `src/lib`, `src/styles`,
`src/assets` and `public/` with the Dashboard (whose entry is
`src/dashboard/`). `npm run build` also writes it to the ignored
`dashboard/dist-site/`, under the base path `WEBSITE_BASE` (default
`/`) of the origin `WEBSITE_SITE` (default
`https://nibfin.com`). Its Live page and the live summary on Home
read the public live data Worker, read-only, at `WEBSITE_LIVE_URL` (default
`wss://live.nibfin.com/live`); the Live page reuses the
Dashboard's repository view with its operations removed. `npm run build` and
`npm run typecheck` first run `astro sync`, which generates the ignored `dashboard/.astro/` types that
`tsc` checks the site with. `.github/workflows/website.yml` builds and deploys
it to GitHub Pages.

For search engines and link previews, every page has a title, description,
canonical URL and Open Graph and Twitter tags, and the build writes
`sitemap-index.xml`. It also writes `robots.txt`, which lets every crawler read
the whole site and names that sitemap index under the build's `WEBSITE_SITE`
and `WEBSITE_BASE`.

- Each page's `description` frontmatter is a single line of 100 to 160
  characters that no other page uses; the build fails and names the pages
  otherwise.
- A page whose sidebar label alone does not name its topic sets `searchTitle`
  in its frontmatter. It replaces the title in `<title>` (before ` | Nibfin`),
  `og:title` and `twitter:title`; the heading and the sidebar keep `title`.
- The Home page's title is `homeTitle` in `dashboard/src/app/llms/site.ts`,
  used by `<title>`, `og:title`, `twitter:title`, its JSON-LD and `llms.txt`.
  Its `og:type` is `website`; other pages keep `article`.
- The Home page's JSON-LD is a `SoftwareApplication`. Its `operatingSystem` is a
  constant in `dashboard/src/app/structured-data.ts` that a test compares with
  `scripts/release-targets.sh`. Every other docs page carries a
  `BreadcrumbList` built from the sidebar in `astro.config.mjs`.

- `WEBSITE_GITHUB_TOKEN` lets the build read the Changelog page's data from
  `https://api.github.com`: the releases of gh-nibfin and nibfin-core, and the
  Issues the four Nibfin repositories closed with `delivered` in the last 8
  weeks. The deploy workflow passes its `github.token` to the build step only.
  The token is sent only to the GitHub API and is never written to the site.
  Unset or blank (CI, screenshots, local builds) shows fixed sample data,
  labelled as such. When the read fails or takes more than about a minute, the
  build warns and passes, and the page links to GitHub Releases instead.
- `WEBSITE_GOOGLE_SITE_VERIFICATION` is the public Google Search Console
  verification code (the tag's `content` value, not the whole tag). When the
  build's environment sets it, every page has the `google-site-verification`
  meta tag; unset or blank adds none. The deploy workflow must pass the
  repository variable of that name to the build step, otherwise setting the
  variable changes nothing on the published site.
- The website's favicon is `dashboard/public/favicon-144.png`. Search engines
  need it square, with a side that is a multiple of 48 px.
  `dashboard/public/favicon.png` (32×32) is the Dashboard's.
- The default share image is `dashboard/public/share-image.png` (1200×630). A
  page with its own image sets `og:image` and `twitter:image`, as absolute
  URLs, and that image's `og:image:width`, `og:image:height` and
  `og:image:alt`, in its frontmatter `head`.
- `dashboard/src/app/search-output.test.ts` checks the built pages and sitemap
  against the docs content folder, so a page cannot silently drop out. It also
  checks that `robots.txt` blocks no path and names that sitemap index. To test
  a build made with a verification code, set the same value for `npm test`.

The site build also writes the site's text version for AI agents from the
`llms*.txt.ts` endpoints in `dashboard/src/app/pages/`, and publishes it at the
site root:

- `llms.txt`: the Home page's title and the site's summary, then one
  `- [<title>](<absolute URL>): <description>` line per docs page.
- `llms-full.txt`: the full text of every docs page, the Home page first. Each
  page is one block, and blocks are separated by a blank line:

  ```text
  <!-- page: https://nibfin.com/setup/stations/ -->
  # <title>

  <description>

  <page body>
  ```

  Every section heading in a body carries the anchor the site gives it, as in
  `## Add a station {#add-a-station}`, and links are absolute. No MDX import,
  JSX or unevaluated expression remains; the build fails otherwise. Tables are
  written without column padding. The build also fails when the file is larger
  than the 320 KiB that the docs tools of nibfin-core accept.

nibfin-core's docs tools parse `llms-full.txt` (Proposal R14.24), so changing
its format is a contract change.

What a page draws with a React component is written by a text module beside the
component (`<Name>.text.ts`), from the same data, and appears only in the text
version. A new component on a docs page needs such a module and an entry in
`dashboard/src/app/llms/equivalents.ts`; the build fails without one.

Home's intro video is a YouTube video. Its player from youtube-nocookie.com
loads only after a click, and its cover image comes from YouTube's image host.
Its URLs, title, the length shown on the page and the link to the nfex-intro
repository live in `dashboard/src/app/lib/intro-video.ts`. The length is a
constant to update if the video changes.

The site's CLI commands page renders `dashboard/src/app/data/commands.json`,
the command schema of the cobra tree that `/api/commands` also serves. After
changing a command, its flags or its arguments, regenerate it with
`go test ./internal/cmd -run TestCommandReferenceFile -update`; the Go tests
fail while it is stale.

The Setup and management page shows images of the Dashboard's person, repo
and Station views from `dashboard/src/app/assets/dashboard/`. They are captured
with fictional fixture data, at 1280 × 800 px in the dark theme, by
`npm run docs-screenshots`, which builds like `npm run screenshots` and runs
only the Playwright project `docs`. Rerun it and commit the images when those
views change.

`npm run screenshots` builds the page and a separate harness of the shared
Issue element (`screenshots.html`) into the ignored `dashboard/.screenshots-dist/`,
starts `go run -tags dashboardscreenshots . dashboard` on port 4790, which serves
that folder instead of the embedded UI, with a mocked API, captures the pages
at 375, 768, 1280 and 1920 px in the dark and light themes into the ignored
`dashboard/.screenshots/`, and stops the server. It also builds the site and
serves `dist-site/` with `vite preview` on port 4791 under `/`, and
captures its pages, its mobile menu and its search the same way. It also checks
every site page on a 390x844 phone screen, with collapsible blocks open: no
sideways scroll, tables of three or more columns shown as one card per row, and
diagrams without crossing lines or overlapping labels. It checks that the
Home page is at most four screens tall on that phone screen with its collapsible
blocks closed, and that the Plan work in a chat, Stations, Tools and FAQ pages
are each at most ten screens tall there. It also checks that every other page is
at most ten; the CLI page, the privacy policy and the listed exceptions in
`site-length.spec.ts` are left out. A page with live data is measured
once that data has loaded; on a phone the Live page keeps its dependency graph in
a closed block for this, and a failed read is still marked while it is closed.
No other build has the tag, so
the harness never reaches `internal/dashboard/dist/` or a product binary.
The site's script-driven animations are captured on one fixed frame: the specs
make the reduced-motion query of `matchMedia` report a match, which leaves CSS
media queries as they are. Only each animation's own tests
(`site-home-animation.spec.ts`, `site-plan-chat-animation.spec.ts`,
`site-verification-animation.spec.ts` and `site-station-animation.spec.ts`)
leave motion on, and they pause at a set step before a capture that shows the
pause button.
It fails on a console error or a Content-Security-Policy violation. Install its
browser first with `npx playwright install --only-shell chromium`; the
lockfile's Playwright version decides the build.

The page's Content-Security-Policy allows only same-origin files. Scripts have
no inline exception; `<style>` elements are allowed only with a nonce that the
server makes fresh for every page response. The build marks the page with the
placeholder `NIBFIN_CSP_NONCE` (Vite's `html.cspNonce`); the server replaces it
in `meta[property=csp-nonce]` and in the policy's `style-src`, and the client
passes it to the scroll lock of shadcn/ui dialogs, menus and selects through
`get-nonce`'s `setNonce`.

### The MCP App

`dashboard/` also builds an MCP App for Claude: one self-contained HTML file
that Claude on the web, on the desktop and in the phone app shows in the chat.
It reuses the Dashboard's components, but shows only three compact cards.
`npm run build` writes it with `vite build --mode mcp-app`, after Astro has
filled `dist-site/`, to `dist-site/mcp-app/dashboard.html`, which the site
deploy publishes at `<site>/mcp-app/dashboard.html`. The Go binary
does not embed it. Its entry is `dashboard/mcp-app/dashboard.html` with
`src/mcp-app/`; `npm run screenshots` builds it into `.screenshots-dist/`
too (mode `mcp-app-screenshots`).

- **Readable code.** Claude's connector directory refuses a page it cannot
  read or that seems to take payments. Both MCP App modes therefore build the
  script and style without minification and keep imported JSON as object
  literals. A comment right after the doctype says what the page is and where
  its source is. Of the command definition `src/app/data/commands.json`, only
  the commands the view can run (`resume`) are put into the page; the committed
  file, which the CLI reference and the website use, is not changed. Both modes
  also shorten the condition of Tailwind's placeholder color rule to
  `(contain-intrinsic-size: 1px)`, because the original names the Apple Pay
  button; the `tailwindcss` package is not changed.
- **Limits of the page.** `src/mcp-app/page-check.ts` runs inside the build and
  fails it, writing no page, when the page: is over 1,500,000 bytes; has a line
  over 2,500 characters (embedded `data:image` text not counted); contains, in
  any letter case and outside embedded images, `credit card`, `credit_card`,
  `card number`, `payment`, `IBAN`, `currency code`, `currency_code`,
  `apple-pay`, `apple pay`, `applepay`, `google pay`, `googlepay`, `paypal`,
  `stripe`, `checkout`, `cardholder`, `card-number`, `cardnumber`, `cc-number`,
  `cc-csc` or `cc-exp`, or `cvv` or `cvc` as a whole word (a name such as
  `cvClass` is allowed); has `cvv`, `cvc` or `iban`, in any letter case,
  anywhere inside the base64 text of an embedded image; holds a module of
  `zod` or `@modelcontextprotocol`, or names no module at all (a minified
  build); lacks the source comment; or lacks, in its head, the contract tag or
  a string table that is valid JSON of at most 65,536 characters.
- **The host connection.** `src/mcp-app/host-app.ts` speaks the part of the MCP
  Apps protocol (2026-01-26) the view uses, as JSON-RPC over `postMessage` with
  the parent window: the `ui/initialize` handshake and its `initialized`
  notification, the opening tool's input and result, host context changes,
  `tools/call` (60 seconds, started again on progress), `ui/open-link`,
  `size-changed` when the content grows or shrinks, and answers to `ping` and
  `ui/resource-teardown`. Other requests get "Method not found"; messages from
  another window, or that are not JSON-RPC, are ignored. The page holds no SDK.
  `@modelcontextprotocol/ext-apps` is a development dependency: its
  `AppBridge` is the host of the screenshot harness.
- **What it shows.** One card, with no tabs. The **status card** follows the
  tool that opened the view: yourself (`view_person`, also without a view
  tool), that repository (`view_repo`) or the stations (`view_hosts`). It
  shows the summary numbers that tool returns (open Issues by stage, busy and
  total station jobs, queued jobs), says when another account shares some of
  those places (for stations it also names each shared station with its job
  limit, at most five, and counts the rest) and shows two sections of Issues, each with its
  number in the heading. The first holds those that need you: a waiting
  choice, other `pending` that Nibfin is not repairing, and, without `pause`
  and not being repaired, a failed newest job. The second holds the paused
  ones: `pause` without a `pending` that waits for you. The two list at most
  five Issues together, those that need you first; the rest are counted, and a
  section without Issues is not shown. With only paused Issues the card says
  that no Issue needs you (that no Issue that was read needs you, after an
  incomplete read), and says neither above a list of manual Issues. For
  stations it lists no Issues, only running and queued jobs. Opened by
  `view_person`, it has another section for your **manual Issues**
  (`manualIssues`), apart from the other two and not counted with them. They keep the Worker's order, those that
  can be done now first; at most five are listed and the rest are counted.
  Each row shows the number, title, repository, whether it can be done now or
  is waiting (with the number of open blockers, or paused or pending) and how
  many open Issues wait for it, and opens its GitHub page through the host.
  Without any, or with a Worker that does not send the field, there is no
  section. A note says when they were not read (`manualIssuesError`) or more
  may exist (`manualIssuesTruncated`). Choosing an Issue replaces it with the
  **Issue card**: title and link, stage, open blockers, running, queued and
  newest finished jobs (as text, with no run bars), and why it waits. The **delivered-trend card**, opened
  by `view_delivered`, shows the period total and, below it, one bar per day of
  the period (1 to 14) stacked by repository, today or the period's last day
  last, with each day's total, weekday and date, a legend of the repositories'
  period totals and the per-repository counts of the hovered or focused day.
  With more than six repositories the smallest share one color; every name
  stays in each day's text for screen readers. Days not read completely are
  marked, with the reason the tool gives, and no count is estimated. Its header
  also shows the period and the time zone. The frame follows the card's height
  and shrinks with it.
- **What it offers.** Only answering a waiting choice, for a user with write
  permission or higher: an option, sent at once, or a reply, which stops at a
  preview of the exact comment; both are read back, and the opening tool is
  then read again. A choice without that permission, a repair Nibfin is doing
  and one that needs your action are read-only. `pause`, `resume`, `init`,
  `setup`, station codes and revocation, full Issue lists, the dependency
  graph and the Proposal are left to the conversation.
- **Tools it calls.** The tool that opened it (`view_person`, `view_repo`,
  `view_hosts` or `view_delivered`), with the same arguments on Refresh except
  `labels` (see Translation), and `exclusion` for the answer. The opening result is the first read. The header says the card is
  refreshed by hand; nothing updates itself.
- **Translation (`labels`).** The cards keep only English text, in one string
  table (`src/lib/card-strings.ts`): a stable key such as `stage.shape` or
  `app.refresh` and its English text, for every fixed text a card shows,
  including its stage and state words, accessible names and `title`s. The
  opening tool takes an optional `labels` argument, an object that maps keys
  to translated texts, which the user's Claude fills in the user's language.
  Claude gets the keys and their English text from the read-only tool
  `card_text`, once in a conversation when the user does not write in English,
  and leaves `labels` out for English. When `card_text` answers no text,
  `labels` is left out too and the cards show English. The view reads `labels`
  from the tool input the host sends. For each key the view
  shows the translation when its value is a non-empty string, and the English
  text when the key is missing or its value is empty or not a string. A text
  may hold `{name}` places for values from the data (a count, a name, an
  error); a translation that leaves out a place its English text has shows the
  English text for that string, so a value from the data is never hidden, and
  an unknown `{…}` stays as written. A `labels` of any other shape (not an
  object, an array, `null`) gives English everywhere and never breaks the
  card. The view keeps the translation in memory for as long as the card is
  open, so it stays through opening an Issue card, Back and Refresh, and it
  never sends `labels` back: its own calls use the opening arguments without
  it, so `contractVersion` stays 2. Data stays as written: Issue titles,
  repository names, users, hosts, comments, repair records, error codes and
  the messages of the tools. A translation is rendered as text only (never as
  a link, HTML or tool argument) and is stored nowhere. The cards' stylesheet
  lets buttons and badges wrap and break long words, truncates the compact
  stage name with its full text as `title`, and keeps numbers beside their
  labels, so a translation of any length fits, on a narrow phone too.
- **The embedded string table.** The build writes the table into the file's
  `<head>` as `<script type="application/json" id="nibfin-mcp-app-strings">`:
  one JSON object of every key and its English text, with `<` written as
  `\u003c`. It is generated at build time by `stringsTag()` in
  `vite.config.ts` from `buildCardStrings` in `src/lib/card-strings.ts`, on
  several lines, so a
  new string is published with no other change. The Worker reads the table from
  the file it already fetches and answers it through `card_text`; the tool
  descriptions do not list the strings.
  The `resume` command's text ("About this command") comes from the CLI's
  command definition, `src/app/data/commands.json`, not from a copy.
- **No local data.** The cards show nothing of a machine (memory, podman
  machine, provider logins, image, job logs).
- **Contract version.** The file's `<head>` holds
  `<meta name="nibfin-mcp-app-contract" content="2">`, written by the build from
  `contractVersion` in `src/mcp-app/contract.ts`. Raise it whenever a tool name,
  an argument or a result field that `mcpSource` reads changes in a way an older
  Worker or view would misread. nibfin-core serves the file as a `ui://`
  resource only when its own tools speak the same version.
- **No connection, no Sentry.** An MCP App runs under a policy that allows no
  outside connection, font, script or image but `data:`. The file makes no
  request of its own, contains no Sentry code, uses the host's font when it
  gives one (else the system font; the brand fonts cannot load) and follows
  Claude's light or dark theme. Links open through the host's `ui/open-link`;
  without it the address is shown as text.

`npm run screenshots` also runs the Playwright project `mcp-app`: a harness
host page (`mcp-host.html`, never shipped) embeds the built file in an
iframe under that policy through `AppBridge`, answers its tool calls with
fictional results (the delivered trend over 1, 7 and 14 days, with incomplete
days and with many repositories), captures the cards and the answer, and checks that the
frame takes the height of its card, makes no request, and that the file has
the contract tag, the embedded string table (equal to the table) and no Sentry
code. A long-translation check opens the cards with every key translated to a
much longer text that starts with a long unbroken word, at 320 and 1920 px: the
frame still fits, and no button, badge or number cell goes outside the frame,
is clipped or overlaps a sibling.
