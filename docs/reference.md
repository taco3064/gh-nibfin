# gh nibfin reference

How each command behaves, the workflow files it writes, the Dashboard API and
the Live Worker, and how to build and test them. For setup and everyday use, see
the [website](https://taco3064.github.io/gh-nibfin/). There is no release yet; the
previous implementation remains in the Git history at commit `5aad9ea`.

## Commands

```
gh nibfin setup [--org ORG] [--yes]
gh nibfin runner add <claude|codex> [--count N] [--org ORG [--worker URL]] [--yes]
gh nibfin runner remove <claude|codex> [--count N] [--delete-login] [--yes]
gh nibfin login [claude|codex]
gh nibfin init [-R OWNER/REPO] [--yes]
gh nibfin upgrade [-R OWNER/REPO] [--yes]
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
number that is not an option, an empty or blank reply, or `--option` and
`--reply` together. Then they remove `pause` and `pending` as `resume` does,
and read both back.

Core takes as the decision the newest comment after the record's last update
by a Collaborator with write permission, skipping empty comments and Nibfin's
own marked ones. So the comment is confirmed only when it is the newest such
comment, by anyone (gh-nibfin does not check the other authors' permission);
when someone else comments meanwhile it is reported not confirmed, naming
their option or reply. If your own identical decision is already the newest,
it is not written again, so a rerun after a failed label change only removes
the labels. Just before writing it reads the repair state again and writes
nothing when the record changed. Without `--option` or `--reply`, `resume`
removing `pending` makes Core run the Issue once more (R4.52).

`setup` (see [Setup](#setup)), `login`, `init`, `upgrade`, `runner add`,
`runner remove`, `status` and `dashboard` are also implemented (see [Dashboard](#dashboard)). The behaviour
of each command is tracked as a scope Issue in this repository.

`-R, --repo` defaults to the current directory's repository; for `status` it
selects the repository view instead (see [Status](#status)). A changing
command shows its plan and asks to confirm; `--yes` skips the question.
The plan lists every item the command considers, marking `[no change]` for
those already in place and `[after start]` for those only known while it
applies (after the machine starts, after `setup`'s Cloudflare sign-in, or, for
`init`'s registration, once it applies),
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

A pull of the Nibfin image (the login, the login check and the workflow
rendering) is retried the same way: on any error `podman pull <image>` is tried
again up to 3 times, after 1, 2 and 4 seconds, with one `nibfin: podman pull
<image> failed (<cause>); retry <n> of 3` line on stderr per retry, where the
cause is the last line of Podman's error. The container then starts with
`--pull=never`, so a container that started and failed is never run again.
Every pull is by digest, so an image already in local storage
(`podman image exists <image>`) is used without a pull. When all 4 tries
fail, the command fails with `podman_failed`, naming the image, the number of
tries and Podman's own error output.

## Workflow templates

gh-nibfin keeps no copy of the workflows `init` and `upgrade` write into a
repository: the execution set (`nibfin-issue.yml`, `nibfin-shared-runner.yml`,
`nibfin-job.yml`, `nibfin-runner-request.yml`) and the peer set
(`nibfin-issue.yml`). Core is their only source. `init` and `upgrade` take the
latest attested main image, `ghcr.io/taco3064/nibfin@sha256:<digest>`, read
the nibfin-core commit it was built from out of the verified attestation
(the signing certificate's Source Repository Digest), check the image with
`podman image exists <image>`, pull it with `podman pull <image>` when it is
not in local storage (retried as above), and run

```text
podman run --rm --pull=never --network=none <image> nibfin render-workflows --set=<execution|peer>
  --channel=user --image=<image> --commit=<commit> --default-branch=<branch>
  --workflow=<name>...
```

on this host's Podman (the podman machine's rootless connection on Windows
and macOS), so both need Podman and a running machine. The container gets no
network, mount or environment; only its stdout, one JSON object of files, is
read, and it must hold exactly the files of the set, each starting with
`# Generated by gh nibfin`. Core validates the branch and workflow names; its
refusal is `invalid_template_input` with Core's reason, and a Podman failure,
or a pull that failed 4 times, is `podman_failed` with Podman's message.

The files pin the image by digest and call nibfin-core's JavaScript Action,
`taco3064/nibfin-core/action@<commit>`, at the commit the image was built
from; they call no other repository. An Actions policy of the repository or
its organization that limits which actions may run must allow
`taco3064/nibfin-core`. The points below describe what Core's files do.

- The stage Job runs on any Runner labelled `nibfin-<user id>` of the Issue's
  first Assignee and takes the provider from that Runner: its `.env` sets
  `NIBFIN_PROVIDER` to `claude` or `codex` (the runner reads it when it
  starts). Without a valid value the Job stops before any container starts.
  No repository variable or input chooses the provider; an old
  `NIBFIN_PROVIDER` repository variable is unused and can be deleted.
- The stage Job takes the model from the same Runner: its `.env` may set
  `NIBFIN_MODEL=<model>`, which applies to that Runner only and is read when
  the runner starts, so restart the Runner after changing it. The Job passes
  `--model` only when the value is set, and that model then applies to every
  kind of work. Without it, the repository's `models` entry in `.nibfin.json`
  for the Runner's provider and that kind of work applies, and without that
  entry, Core's default for the provider (Claude: Opus; Codex: the Codex CLI's
  own default). No repository variable or input chooses the model, so Claude
  and Codex Runners can serve one execution repository side by side; an old
  `NIBFIN_MODEL` repository variable is unused and can be deleted.
- Event text, inputs and repository variables reach every script only as
  quoted environment variables, never as `${{ }}` inside a `run:` script.
- `nibfin-issue.yml` also runs when a review is submitted on a pull request.
  A review on a `nibfin/issue-*` pull request from the same repository wakes
  its Issue by branch when the reviewer has admin or write permission, the same
  check as for Issue events. Reviews on other branches or from forks are not
  routed, and edited or dismissed reviews start no run.
- Required approvals: when a branch protection rule or Ruleset requires
  approving reviews, Nibfin waits for a member's approval, and submitting
  that approval wakes the Issue. Nibfin's pull requests are authored by the
  login `init` stored as `NIBFIN_GITHUB_TOKEN` (the Owner's), and the author
  cannot approve their own pull request. So in an Owner-only repository
  that requires approvals, Nibfin's pull requests cannot merge. Existing
  repositories get the review trigger with `gh nibfin upgrade`.
- Adding `pending` wakes the Issue like any other label change by a sender
  with admin or write permission, so Core's repair stage looks at the stop
  as soon as Nibfin stops. Only Nibfin's own `shaped` and `delivered` changes
  are not routed. `nibfin-shared-runner.yml` accepts the `repair` stage, the
  Job Core dispatches for the repair agent. Existing repositories get both
  with `gh nibfin upgrade`; a Runner whose job-started hook holds older
  official files refuses Jobs until its owner runs `gh nibfin runner add`
  again.

### Runner request

`nibfin-runner-request.yml` gives a collaborator of the execution repository
a runner registration token for it. Making someone a collaborator with write
access approves their Runners. It runs on a GitHub-hosted runner when an
Issue is opened and answers only Issues whose body has the request marker.

The request is an Issue opened by the requester with:

- the title `Nibfin runner request`;
- a body with the line `<!-- nibfin:runner-request -->` and exactly one line
  `ssh-key-id: <id>`, the id of one of the author's SSH keys in
  `GET /users/{login}/keys` (`ssh-ed25519` or `ssh-rsa`). Other text is
  ignored. The requester is always the Issue's author;
- for a private execution repository, at most one line
  `deploy-key: ssh-ed25519 <base64>`, the public key of the requesting
  host's dedicated deploy key.

When the body has a `deploy-key` line and the request is otherwise valid, the
workflow adds that key, before it creates the registration token, to
the repository as a read-only deploy key titled `nibfin-runner-<login>` (the
author's login), with `NIBFIN_GITHUB_TOKEN`. A key that is already a deploy
key of this repository is accepted. Several `deploy-key` lines, or a line that
is not an `ssh-ed25519` public key, is a refusal; any other failure to add the
key is a workflow failure: no token is created, and the Issue gets the failure
comment and is closed. The Owner removes the deploy key under Settings →
Deploy keys together with the collaborator's runner registrations.

When the author is a user with write or admin permission, the workflow
creates a registration token with `NIBFIN_GITHUB_TOKEN`, masks it, encrypts it
with [age](https://github.com/FiloSottile/age) to that SSH key and comments:

````text
<!-- nibfin:runner-registration -->
requester: <login>
ssh-key-id: <id>
expires-at: <time>

<a sentence>

```text
-----BEGIN AGE ENCRYPTED FILE-----
…
-----END AGE ENCRYPTED FILE-----
```
````

Otherwise (another title, zero or several `ssh-key-id` lines, an unknown key
or another key type, read or no permission, a non-user author) and when the
workflow fails, it comments

```text
<!-- nibfin:runner-request-refused -->
reason: <why>

<what to do next>
```

and closes the Issue as not planned. Both comments are written by the
workflow's `GITHUB_TOKEN`; a rerun updates the workflow's earlier comment of
the same kind instead of adding one, and stops when the Issue is closed. Only
`opened` starts the workflow, so editing a request does nothing. The token
expires after an hour. `internal/runnerreq` holds the same
contract for `gh nibfin runner add`.

## Setup

`gh nibfin setup [--org ORG] [--yes]` gives the current gh account, or with
`--org` an organization the gh login is an active admin of, its own Nibfin
App and Nibfin Worker (Proposal R5.80–R5.86). It is run once per account or
organization; running it again fills in only what is missing. It never
switches the gh account. `--org` checks `GET /user/memberships/orgs/ORG`
before anything else: a member, a pending admin or a non-member is refused
with `not_org_admin`, and a gh login that cannot read the membership gets
`scope_missing` with `gh auth refresh -s read:org`.

Next, before the image, setup reads the Worker record in the caller's gists
(see [The Worker record](#the-worker-record)). A gh login whose
`X-OAuth-Scopes` lacks `gist` stops here with `scope_missing` and
`gh auth refresh -s gist`, before any write; a token whose scopes GitHub does
not report goes on.

The plan lists the owner, the image and, known only while it applies
(`[after start]`), the Cloudflare sign-in, the `workers.dev` subdomain, the
Worker, the App, the Worker secrets, the App's webhook, its installation and
the Worker record (present, absent, or not usable and to be rewritten).
After confirmation (`--yes` skips it) it:

1. Pulls the latest attested Nibfin image (by digest, as `init` pins it)
   when it is not in local storage and starts one idle container,
   `nibfin-setup-<owner id>`, on this host's Podman. Every wrangler step runs
   in it with `podman exec`, and it is removed at the end, on failure and on
   cancel; a container a crash left is replaced by the next run. A stopped
   podman machine stops setup before any write (`machine_stopped`).
2. Signs in to Cloudflare with `wrangler login --device` in that container:
   open the URL it shows and approve. The sign-in lives only in the
   container, so every run, a run again included, asks for one approval and
   nothing is stored; its read-back item says "signed in for this run;
   nothing stored". setup then reads the login's token with
   `wrangler auth token --json`, keeps it in memory and uses it only for
   Cloudflare's API. When the login sees several accounts,
   `CLOUDFLARE_ACCOUNT_ID` must name one of them; otherwise setup stops with
   `cloudflare_account_ambiguous` and lists them.
   With `CLOUDFLARE_API_TOKEN` set in gh's environment (Proposal R5.92),
   setup skips the device login: it hands the token to the container through
   stdin into its in-memory `/nibfin-secrets` (readable by the container user
   only; never an argument or a file on this host), each wrangler step reads
   it from there, and setup uses it for Cloudflare's API. The plan's sign-in
   item then says "API token from the environment; no device approval". So a
   run again completes its Cloudflare steps unattended; the first setup still
   needs a person to create and install the App. The token needs to edit
   Workers scripts and read the account and its `workers.dev` subdomain;
   Cloudflare's own error code is kept when it refuses.
   The Cloudflare account must have a verified email address; Cloudflare
   refuses Workers deploys on an account whose email is not verified.
3. Creates the account's `workers.dev` subdomain when it has none, trying the
   owner's login, then `<login>-nibfin`, then `<login>-<4 hex digits>` when a
   name is taken.
4. Reads the Worker `nibfin-<owner id>` (its plain-text vars and the names of
   its secrets) and decides:
   - A Worker that records an App (`NIBFIN_APP_CLIENT_ID`) gets a new
     `NIBFIN_WEBHOOK_SECRET` when it has none, and is deployed again, keeping
     its secrets, when its owner vars differ from the current owner. Then
     setup asks the Worker's owner-only `GET /app/status` (R5.88) with the gh
     login's token.
   - A Worker that is absent or records no App leads to a new App, unless an
     App of this owner exists under the default slug: no Worker holds its key,
     so setup stops with `app_key_lost`.
5. When a new App is needed, deploys the Worker first, before any App
   exists: from the image's bundle (`/opt/nibfin/worker`) with
   `wrangler deploy --no-bundle --name nibfin-<owner id>`, its owner vars
   `NIBFIN_OWNER`, `NIBFIN_OWNER_ID` and `NIBFIN_OWNER_TYPE` (plus the
   `NIBFIN_APP_CLIENT_ID` and `NIBFIN_APP_SLUG` a Worker already records) and
   no secrets. A Cloudflare account that refuses Workers deploys, for example
   one whose email address is not verified (Cloudflare code 10034), stops
   setup here with `worker_deploy_failed`, Cloudflare's reason and "No App
   was created": fix it and run setup again; nothing needs deleting.
6. Creates the App: a page on `http://localhost:<port>`
   posts the App manifest to GitHub's create page
   (`https://github.com/settings/apps/new`, or the organization's), you click
   Create GitHub App once, and GitHub redirects to the local callback, which
   accepts only its random `state`, once. The code is converted at once with
   `POST /app-manifests/{code}/conversions`. The App is called
   `Nibfin <login>` (`Nibfin <id>` when that is longer than 34 characters),
   is public, sends its webhook to `<Worker URL>/webhook` and asks for
   Contents, Issues, Pull requests and Workflows read and write; Actions,
   Checks, Commit statuses, Metadata and Administration read; and the events
   `issues`, `issue_comment`, `pull_request`, `pull_request_review`, `push`,
   `workflow_run`, `check_suite`, `status` and `issue_dependencies`.
7. Deploys the Worker again right after the conversion, with the owner vars,
   the new App's `NIBFIN_APP_CLIENT_ID` and `NIBFIN_APP_SLUG`, and both
   secrets in the same deployment. When that deploy fails, it is retried
   once at once, while the key is still in memory. The private key and the webhook secret
   pass from memory through `podman exec`'s stdin into a file on the
   container's tmpfs that wrangler's `--secrets-file` reads and that is
   removed right after. They are never in an argument, printed, logged or
   written to this host (R1.17).
8. Opens the App's install page: choose All repositories and click Install.
9. Once the Worker is ready, records it in the caller's secret gist (below).
   When setup stops before that, for example with `app_key_lost`, the record
   is not written.
10. After the record, waits for the installation: every 3 seconds it reads
    the Worker's owner `GET /app/status` with the gh login, for up to 15
    minutes, and shows "waiting for you to install the App". A failed read
    does not end the wait. The wait ends when the Worker reports the App as
    installed: on All repositories the install item reads "installed on all
    repositories"; on selected repositories it is confirmed with a note that
    Nibfin expects All repositories and where to change the installation's
    Repository access (R5.82). On the time limit, or Ctrl-C in a terminal
    (which stops only the wait; a second Ctrl-C stops setup), the install
    item stays "install page opened" and is not confirmed, with "finish
    installing the App at … then run gh nibfin setup again". In the
    Dashboard, a request that ends during the wait ends setup as `cancelled`.

A run again leaves what is in place as it is, and the read-back reports each
such item as "No change needed":

- When the Worker's key is usable, a webhook URL or secret that differs from
  the Worker's, or a secret the App lacks, is set by the Worker's
  `POST /app/sync` (item "updated"). When GitHub hides the App's secret
  (`hidden`), no difference can be seen, so setup syncs anyway; that writes
  the values the App already has, and the item stays "No change needed".
- An App that is not installed gets its install page again, and setup waits
  for the installation as in step 10.
- A Worker without a usable key (`missing`, `invalid` or `rejected`) cannot
  get it back. When the recorded App still exists, setup stops with
  `app_key_lost`, the App's settings link and the advice to delete the App
  (Advanced → Delete GitHub App) and run setup again.

`NIBFIN_APP_SLUG` is the only state setup adds: the gh login cannot list the
owner's Apps and `/app/status` does not report the slug. setup uses it only
after `GET /apps/<slug>` returns the recorded client id. When it does not (a
404, a 403 or another client id), the App may have been renamed or deleted,
so setup never opens an install link from that slug and never takes it as
proof that the App is gone: with a usable key, the install item is not
confirmed and points to the App settings list
(`https://github.com/settings/apps`, or the organization's); with an
unusable key, setup names the recorded App (client id and last known slug)
before it opens the create page. If that App still exists under another
name, close the create page without clicking Create, delete that App, and
run setup again. An App renamed on the create page whose Worker was lost
later cannot be recognized either; the same advice applies.

The result has `app` (the client id, and the slug and settings URL once
verified), `workerUrl`, `record` (`gist`: the record gist's URL), `items` and
`notes`; never a key, a secret or a token. Errors keep their cause: `cloudflare_login_failed` (wrangler's login
or token read), `cloudflare_api_failed` (with Cloudflare's own code),
`app_manifest_failed` (the callback or the conversion), `worker_deploy_failed`
(with wrangler's error output), `worker_error` (with the Worker's code, such
as `NOT_OWNER` or `NOT_ADMIN`) and `app_key_lost`. A deploy that fails before the App
is created says that no App was created. Only when the deploy right after a
new App was created fails twice does setup say to delete that App, whose key
then exists nowhere.

In the Dashboard, the Runner view's "Nibfin App and Worker" card opens setup
in the operation dialog. Its Cloudflare sign-in and its GitHub pages (the
create page and the install page) show as steps with their URL and code.

### The Worker record

setup records where the owner's Worker is in one secret gist of the gh login
(Proposal R5.89), so `init` and the other commands find it with the gh login
alone instead of a Cloudflare sign-in. The gist has the description
`Nibfin Worker record (gh nibfin setup; no secrets)` and one file per owner,
`nibfin-worker-<owner id>.json`, so `setup` and `setup --org` share it and an
update of one owner's file leaves the others as they are. A file holds:

```json
{
  "version": 1,
  "owner": { "login": "octo", "id": 42, "type": "User" },
  "workerUrl": "https://nibfin-42.octo.workers.dev",
  "app": { "slug": "nibfin-octo", "id": 9, "clientId": "Iv23..." }
}
```

`app.slug` and `app.id` are written only when verified: from the manifest
conversion, from the Worker's `/app/status`, or from `GET /apps/<slug>` with
the same client id. The record never holds the App's private key, the webhook
secret, a host key or a token (R1.17). A secret gist is unlisted but readable
by anyone with its link; everything in it is a public identifier.

setup finds the gist by listing `GET /gists?per_page=100&page=N` until a short
page, keeping the gh user's own secret gists with that description; with more
than one, the oldest is used and the read-back names the others in a note. The
first run creates the gist once with `POST /gists` (`public: false`), not
retried, so a lost answer never leaves two gists; the next run finds the gist
GitHub created. A run again writes nothing when the owner's file already
holds the same record ("No change needed") and otherwise updates that one
file with `PATCH /gists/{id}` ("updated"). A write refused with 403 or 404 is
`scope_missing` with `gh auth refresh -s gist`. Deleting the gist is safe: the
next `setup` writes it again; until then `init` stops with `worker_missing`.

## Init

`gh nibfin init [-R OWNER/REPO] [--yes]` prepares one repository for Nibfin.
It takes one of two paths.

### After setup: the Nibfin Worker

On github.com, init first reads the current gh user (`GET /user`) and
`GET /apps/<default slug>`, the slug of the App name `setup` proposes
(`Nibfin <login>`, lowercase with hyphens). When that App exists and the user
owns it, the account has run `setup` and init takes this path (Proposal
R5.35–R5.37, R5.87, R5.89). A 404 or 403, or an App of another owner, leads to
the earlier path below, unchanged; any other GitHub error stops init before any
write. An App renamed on the create page or later is not recognised, so that
account gets the earlier path too.

init finds the Worker while it plans, before anything is confirmed: it reads the
owner's record from the gh user's secret gist
(see [The Worker record](#the-worker-record)) with the gh login. It pulls no
image, starts no container and signs in to Cloudflare nowhere (R5.36), so it
runs unattended with `--yes` and from the Dashboard alike. A gh login whose
`X-OAuth-Scopes` lacks `gist` stops with `scope_missing` and
`gh auth refresh -s gist`. Without a record (no gist, or no file for the
account), init stops with `worker_missing` and the advice to run
`gh nibfin setup` first, which writes it; a record that cannot be used (bad
JSON, unknown fields, another owner, or a Worker URL other than
`https://nibfin-<user id>.<subdomain>.workers.dev`) stops the same way and
names the gist. Nothing is written before the Worker is found. An account set
up before the record existed gets the record by running `setup` again.

The plan lists the Worker, found with its URL (`[no change]`), the
registration (checked when init applies, `[after start]`) and, for an admin
of the repository, the settings items of the earlier path (labels, pull
request creation, "Automatically delete head branches" off, rebase merge
only, "up to date" off and the default branch ruleset, each as described
below) and the old workflow files. After confirmation (`--yes` skips it) it:

1. Asks the Worker's owner-only `GET /app/status` for the App's slug (R5.88),
   reads `GET /repos` and, when the repository is not listed, registers it with
   `PUT /repos/{owner}/{repo}`. The gh login's token goes only to the Worker's
   URL, never following a redirect.
2. As an admin, applies the settings items where they differ, exactly as the
   earlier path does. It writes no file, Secret or variable and no fork PR
   approval: the old `NIBFIN_GITHUB_TOKEN` Secret, `NIBFIN_EXECUTION_REPO`
   variable and fork PR approval setting are left as they are.
3. As an admin, when any of the old Nibfin workflow files
   (`nibfin-issue.yml`, `nibfin-shared-runner.yml`, `nibfin-job.yml`,
   `nibfin-runner-request.yml` under `.github/workflows/`) are on the default
   branch, opens one PR "Remove old Nibfin workflows" from
   `nibfin-maint/remove-workflows` whose single commit, on the default branch's
   head, deletes exactly those files. Deleting them needs the `workflow` scope;
   without it init stops before any write. A rerun keeps that branch and PR.
   When an open PR from the earlier `nibfin/init` branch exists, a note asks to
   close it, since it would add the workflows again.

A collaborator without admin rights on the repository gets only the Worker and
the registration with their own Worker: init reads and changes no repository
setting and opens no PR. The result carries
`install.url`, `https://github.com/apps/<slug>/installations/new`, the
collaborator's App install page, with a note asking an admin of the repository
to install it there (R5.57). An admin of another account's repository gets the
same link as a note, since the App reaches only repositories where it is
installed. When the Worker reports no slug (its key is not usable, or it is an
older Worker that does not report its App), init says why and to run
`gh nibfin setup` instead of guessing a link.

The read-back confirms the Worker with its URL, the registration from
`GET /repos` ("No change needed" when it was already listed) and, for an admin, the settings items and the cleanup PR or "none on <default
branch>". A rerun reads every item as "No change needed".
The result has `repo`, `workerUrl`, `registered`, `admin`, `install` when
present, `cleanupPr` when the PR is open, the settings keys of the earlier path
for an admin, `items` and `notes`; never a token.

### Without setup

For an account that has not run `setup`, or a host other than github.com,
init behaves as before: it prepares the repository and opens
one PR that imports its workflows. It needs admin access to the repository and
a gh login with the `workflow` scope; without that scope it stops before any
write and asks for `gh auth refresh -s workflow`.

It reads this host's Runners first. Without Runners it stops and points to
`gh nibfin runner add`. When the Runners serve the target repository it uses
the execution set; otherwise the peer set, which wakes the Runners'
repository. For the peer set the current gh login must be admin of the
Runners' repository too; otherwise (Runners of a collaborator) init stops
before any write (`runner_repo_not_admin`), so it never stores your login as
another repository's Secret. A stopped podman machine is started (through the autostart entry
when one is registered); init registers no entry, installs no Runner, logs
nothing in and creates no volume.

It then sets, only where they differ:

- the labels `request`, `scope`, `shaped`, `delivered`, `pause` and `pending` (an
  existing label keeps its colour and description; one that differs only in
  case is renamed);
- pull request creation limited to collaborators;
- approval required for fork PR workflows: on a public repository the policy
  "Require approval for all external contributors"; on a private repository
  "Require approval for fork pull request workflows" when fork PR workflows
  run (where they are off, they stay off). When an organization or enterprise
  manages this policy and GitHub refuses the change, init stops before the
  variables, the Secret and the PR; require approval there and run init again;
- "Automatically delete head branches" off;
- only rebase merge allowed (squash merge and merge commits off);
- "Require branches to be up to date before merging" off in every repository
  ruleset and in the branch protection that apply to the default branch, with
  every other rule, required check, condition and bypass actor kept as it is.
  When none applies, nothing is written for this item. A ruleset inherited
  from the organization or enterprise that requires it is not changed: init
  lists it as a note with its settings link;
- a repository ruleset that protects the default branch the way Nibfin relies
  on, so Nibfin waits for CI before it reviews and merges: a pull request
  before merging (0 approvals, stale approvals dismissed on push, every
  conversation resolved), the repository's CI jobs as required status checks
  (without "up to date"), force pushes blocked and deletion restricted. A rule
  or setting counts as present when any active rule on the default branch
  provides it, inherited ones included. When a repository ruleset applies,
  init adds only what is missing to the one with the lowest id and keeps
  everything else in it; otherwise it creates the ruleset "Nibfin protected
  default branch" on `~DEFAULT_BRANCH` with no bypass actors. It never
  restricts the allowed merge methods: the repository setting above decides
  them.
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
    completes every other item;
- the variable `NIBFIN_EXECUTION_REPO` (the Runners' repository). Init
  neither writes nor reads `NIBFIN_PROVIDER`; each Runner names its provider
  (see [Workflow templates](#workflow-templates)), and an existing variable is
  left as it is;
- the Secret `NIBFIN_GITHUB_TOKEN` from the current gh login, every time. The
  token goes to `gh secret set` on its standard input and is never printed.

The workflows, rendered by the latest attested image (see
[Workflow templates](#workflow-templates)), go to the branch
`nibfin/init` and one PR into the default branch; a rerun keeps that PR.
A repository that already has `nibfin-issue.yml` on its default branch gets
its prerequisites but no PR: use `gh nibfin upgrade`.

GitHub offers Issues "Creation allowed by: Collaborators only" only in the web
UI, so init prints the repository's Settings link and asks you to set it there.

## Upgrade

`gh nibfin upgrade [-R OWNER/REPO] [--yes]` takes no version: it moves to the
latest attested image. It has two paths, chosen while it plans:

- **After setup** (below): when this host runs nibfin-host for the gh user,
  when the user's own Nibfin App exists, or when the caller's secret gist
  holds any Nibfin Worker record file, usable or not (only `setup` and
  `setup --org` write one, so an organization admin without a personal setup
  or a host takes this path too). In that order; the first that holds
  decides.
- **Without setup**: the repository upgrade further below, which needs `-R`
  or a repository in the current directory, as before. When the gh login
  cannot read gists (its scopes lack `gist`, or GitHub refuses the listing),
  this path is taken and the plan's first note, shown before you confirm,
  says to stop, run `gh auth refresh -s gist` and run upgrade again if you
  ran setup. Any other error reading the gists stops upgrade with its code
  before anything is written.

### After setup: nibfin-host and the Workers

This path changes no repository; a given `-R` only gets a plan note. The plan
reads the latest image and the nibfin-core commit it was built from, then:

- **nibfin-host** (when this host runs it for you): `settings.json` gets the
  new `image`, keeping every provider, slot count, `model`, `scripted` slot
  and `limits`; the quadlet unit is rewritten when it differs; and the service
  is restarted when its container runs another image or anything changed. The
  restart waits until nibfin-host runs no job (it reads `nibfin host status
  --follow`; no timer), pulls the image again if a job's cleanup removed it,
  then restarts; running jobs keep their image. Without nibfin-host, or with
  one `runner remove` took to 0 slots (only its settings are left; its Worker
  is still checked), the plan notes that `runner add` installs one, and plans
  no host item. GitHub Actions
  runners left on the host get a note and are not touched.
- **Workers**: the Worker this host's nibfin-host names and every Worker in
  your gist records, once each. A record file that cannot be used gets a note
  naming the gist and the file and is skipped. upgrade reads each Worker's
  `GET /live` `build` (no credential) and compares it with the image's
  commit; a missing or `null` build counts as behind. Then `GET /app/status`
  with the gh login decides who you are to it: its owner (an admin, for an
  organization) gets the item `worker:<owner id>` to redeploy it from the
  image with its vars and secrets kept (`wrangler deploy` without a secrets
  file), only when it is behind; a member (403 `NOT_OWNER` or `NOT_ADMIN`)
  gets a note to ask the owner or an admin to run upgrade, and nothing on the
  Worker changes. upgrade never creates a Worker: one missing from the
  Cloudflare account stops with `worker_missing`.
- **Cloudflare**: only a redeploy signs in, in one idle container
  `nibfin-upgrade-<user id>` started from the image and removed at the end.
  With `CLOUDFLARE_API_TOKEN` set its API token is used with no device
  approval, as in [Setup](#setup); otherwise one device approval.
  `CLOUDFLARE_ACCOUNT_ID` picks the account when the login sees several.
- **Permissions** (owner or admin only): what this version's App asks for
  (the permissions and events `setup` creates the App with) is compared with
  the App (`GET /apps/{slug}`, public) and with what the installation
  approved (`/app/status` `permissions` and `events`). A permission is
  satisfied by an equal or higher level. When the App lacks one, a manual
  item names it and prints the App's settings page
  (`…/settings/apps/<slug>/permissions`): tick it under Permissions & events
  and save; GitHub has no API for this. When only the installation has not
  approved it, the manual item prints the installed-Apps page
  (`https://github.com/settings/installations`, or the organization's) to
  accept the new permissions. Manual items are read back as not confirmed
  until done, and make upgrade exit with `not_applied`; they write nothing.
  What a side does not report is a note.

The image is pulled only when nibfin-host is installed or a Worker is
redeployed. A plan with nothing to apply writes nothing. The read-back checks
the image, nibfin-host's settings, unit, service and running image, each
redeployed Worker's `/live` `build`, and the permissions again. Cloudflare can
answer with the old build for a while after a deploy, so a redeployed Worker's
`/live` is repeated until it reports the image's commit, for up to 3 minutes
shared by all redeployed Workers; only then is it `not_applied`. A redeploy
asks Cloudflare to move the Worker's Durable Object, which answers `/live`, to
the new code within 30 seconds instead of its 5-minute default. The
permissions are compared after that. The result lists each Worker's URL, build
and whether you own it, and the links printed; it holds no token or key.

### Without setup

`gh nibfin upgrade [-R OWNER/REPO]` renders the repository's Nibfin workflows
with `nibfin render-workflows` in the latest attested image (see
[Workflow templates](#workflow-templates)), so it needs Podman: without it,
upgrade stops with `podman_missing` and the install link, and with the podman
machine stopped it stops with `machine_stopped` before any write; start the
machine and run upgrade again. The
set is the execution set when the default branch has `nibfin-shared-runner.yml`,
`nibfin-job.yml` or `nibfin-runner-request.yml`, otherwise the peer set (an
execution repository set up before `nibfin-runner-request.yml` existed gets it
in the upgrade PR); a repository without
`nibfin-issue.yml` needs `gh nibfin init` first. When the result differs from
the default branch, it writes one commit to the branch `nibfin/upgrade`
(replacing that branch's earlier contents) and opens one PR into the default
branch, or keeps the one already open; merging it is up to you. An already
current repository gets no PR. Writing `.github/workflows` needs the
`workflow` scope (`gh auth refresh -s workflow`).

Then, whether or not the workflows are current, upgrade brings the Runners on
this host to what `runner add` sets up today. For each configured Runner the
plan shows its `.env` provider line (`NIBFIN_PROVIDER=<provider>`, other lines
such as `NIBFIN_MODEL` kept), its systemd user service (the current unit text, enabled and active)
and, when the gh login is admin of the Runners' repository, its custom labels
on GitHub (`nibfin` and `nibfin-<user id>`, set with GitHub's set-labels API;
GitHub's read-only labels stay), each "no change" when already current.
Without admin the labels are left as they are and the plan says so. Runners
are changed one at a time, idle ones first: a Runner running a Job keeps it;
its service is stopped only after the Job's `Runner.Worker` process ends, then
its files are written and it starts again, while the other Runners keep taking
Jobs. The read-back checks each Runner's files, service and (with admin) labels
and reports its online status; a Runner offline right after its restart is
reported, not failed. Upgrade does not start a stopped podman machine or finish
incomplete slots (`runner add` does); the plan notes incomplete slots. It does not update
the runner binary, which updates itself. The result holds the Runners under
`runners`.

## Runners

`gh nibfin runner add <claude|codex> [--count N]` adds N Runners (default 2)
where the Runners live: the Linux host, or the default `podman machine` VM on
Windows and macOS. `runner add` and `runner remove` have two paths:
nibfin-host (below) and, for accounts without setup, the GitHub Actions
runners further below.

### nibfin-host

`runner add` manages nibfin-host when `--org` or `--worker` is given, when the
gh user's own Nibfin App exists (`gh nibfin setup` ran), or when this host
already has nibfin-host settings for the gh user. `runner remove` manages it
when this host has those settings. A stopped podman machine cannot be asked,
so on one `runner remove` takes the Actions-runner path; `runner add` with
setup starts the machine first.

A Runner is one agent slot of nibfin-host (nibfin-core `src/host`), counted
per provider. Each GitHub user id `U` has their own instance, so the hosts of
different users never replace each other:

- `~/.local/share/nibfin/host/U` (under `XDG_DATA_HOME` when set) is its
  `NIBFIN_HOST_DIR`: `settings.json` (`worker`, `user`, `name`, `image` and
  `providers.<p>.slots`, which gh writes; every other field, such as a
  provider's `model`, a `scripted` provider or `limits`, is kept) and
  `host-key` (mode 0600). A provider's `model` ranks as the Runner's
  `NIBFIN_MODEL`: it goes before the repository's `models` in `.nibfin.json`
  (see [Workflow templates](#workflow-templates)).
- `~/.config/containers/systemd/nibfin-host-U.container` (under
  `XDG_CONFIG_HOME` when set) is its rootless Podman quadlet: container
  `nibfin-host-U`, the image by digest, `nibfin host run`,
  `UserNS=keep-id:uid=1000,gid=1000`, `SecurityLabelDisable=true`, the
  directory mounted at the same path, the user's Podman socket
  (`/podman/podman.sock`) as `CONTAINER_HOST`, and
  `WantedBy=default.target`, so it starts at boot. It sets no pull policy and
  no `Restart=`. The service is `nibfin-host-U.service`.

`runner add` plans the host items below (the `.wslconfig` key and the
autostart entry), linger, `podman.socket` (enabled and active), the
`nibfin-tools` volume, the image (the attested latest digest on a first
install; an installed nibfin-host keeps its image, which `upgrade` changes),
the provider login when it is not logged in, in that image, the host key, the
slots (current → current + N, at most 64), the unit and the service (start, or
restart to apply the slots; running job containers keep running). A Podman
without a Quadlet generator stops it before any write with
`unsupported_host`: install or upgrade Podman (Quadlet needs cgroup v2).

The host registers with the Nibfin Worker with `POST /hosts` and the gh token
under the name `<host name>-<hash of the machine id>`; the key the Worker
returns is written from stdin into `host-key` and never appears in an
argument, output or result. A key the Worker refuses (`GET /status` 401) is
registered again. The Worker is found without a Cloudflare sign-in:

- this host's `settings.json` names it (only a URL of the form
  `https://nibfin-<owner id>.<subdomain>.workers.dev` is used);
- otherwise your own record in your secret gist
  ([The Worker record](#the-worker-record));
- with `--org ORG`, the organization's Worker, which accepts active members of
  ORG: your own record for ORG (an admin who ran `setup --org`), else
  `--worker URL`, which must be `https://nibfin-<ORG id>.<subdomain>.workers.dev`
  and is checked before any request, else this host's settings. Without them
  it stops with `worker_missing`: ask an admin of ORG for the Worker URL. A
  member gives `--worker` once; it is kept in `settings.json` and reused.
  A caller who is not an active member gets `not_org_member`. `--worker`
  without `--org` is `invalid_argument`.

Another Worker than the one this host's nibfin-host is registered with is
refused with `invalid_argument` while it has slots or a host key: remove its
Runners first (`runner remove` down to 0 revokes and deletes the key), then
add them with the other Worker. On a first install
on a WSL podman machine, which cannot apply per-container limits,
`settings.json` gets `"limits": {"enabled": false}`; an existing `limits` is
never changed. The notes give the VM memory advice on WSL and, on Linux, how
to delegate the cgroup controllers or turn the limits off in `settings.json`.
The read-back checks the slots, the unit, an active service, that the Worker
accepts the host key and the login; the result has the slot count, the Worker
URL, the host name and the Worker link state from `nibfin host status`.

`gh nibfin runner remove <claude|codex> [--count N] [--delete-login]` lowers
the provider's slots (without `--count`, to 0) and restarts nibfin-host at
once: the Worker sends no new job beyond the new count, and running job
containers keep running and finish. When no slot of any provider (`scripted`
included) remains, it waits until nibfin-host runs no job (it reads `nibfin
host status --follow`; no timer), then stops the service, removes the unit, revokes the host key with
`DELETE /hosts/self` (the Worker requeues the host's unfinished jobs; a key it
no longer knows counts as revoked), removes the user's job containers that
are left and deletes `host-key`. `settings.json` stays with 0 slots, so a
later `runner add` reuses its Worker. `--delete-login` deletes
`nibfin-home-<provider>` once no job of that provider runs. The autostart
entry goes when no other user's nibfin-host and no Actions runner remain;
`.wslconfig` is kept. The read-back reports the remaining slots per provider
and, at 0, that the service is stopped, the unit gone and the key refused.
Cancelling the wait, or a status feed that ends or fails before it reports no
running job (`podman_failed`), stops `runner remove` before anything is
stopped or revoked; the slots are already 0, and running `runner remove` for
any provider again finishes the removal.

### GitHub Actions runners

- The first Runner on the host registers to the current directory's
  repository. Later Runners reuse the repository the existing Runners use, from
  any directory; Runners that disagree stop the command
  (`runner_repo_conflict`).
- Each Runner is the official GitHub Actions runner, checked against its
  published SHA-256. It is registered with the custom label `nibfin-<user id>`
  (the user id of the current gh login), which the stage Job of an Issue
  assigned to that user runs on, besides GitHub's default labels
  (`self-hosted` among them). Only an admin's Runners also get `nibfin`, which
  routing runs on while the execution repository is private, so routing never
  runs on a collaborator's host. When the execution repository is public,
  routing runs on a GitHub-hosted runner instead, and so does the finish stage
  (merging an already reviewed pull request, closing a delivered Issue, waking
  the Issues it blocked), which otherwise runs on the Assignee's Runners.
- Each Runner's `.env` holds `NIBFIN_PROVIDER=<provider>` before its service
  first starts; the stage Job reads the provider from it. The `.env` may also
  set `NIBFIN_MODEL=<model>` for that Runner only (see
  [Workflow templates](#workflow-templates)); `runner add` does not write that
  line, and `runner add` and `upgrade` keep it and every other line besides
  the provider line. `runner add` leaves
  Runners that were already complete as they are; `gh nibfin upgrade` brings
  existing Runners to this.
- The command takes one of two routes by the gh login's access to the
  repository:
  - **Admin**: the runner archive comes from the repository's runner
    downloads and the registration token from GitHub directly.
  - **Write collaborator** (the request route): the archive comes from the
    latest public `actions/runner` release (its asset `digest`), and the token
    through a request Issue that `nibfin-runner-request.yml` answers. The
    command needs a local SSH key pair in `~/.ssh` (`ssh-ed25519` or
    `ssh-rsa`) whose public key is on the user's GitHub account; otherwise it
    stops before any change (`ssh_key_missing`) and names the steps:
    `ssh-keygen -t ed25519`, then `gh ssh-key add ~/.ssh/id_ed25519.pub`
    (`gh auth refresh -s write:public_key` when gh asks), then run
    `runner add` again. A key with a passphrase is unlocked on the terminal
    without echo, in at most three tries, before the Issue is opened; without
    a terminal (the Dashboard, piped input) or after three wrong tries it
    stops (`ssh_key_locked`). The command then opens the Issue
    `Nibfin runner request`, waits up to 10 minutes for the workflow's
    encrypted answer, decrypts it in memory with the key and registers. Only
    a comment by `github-actions[bot]` for this user, this key and a future
    expiry counts. Afterwards it comments the registered runner names and
    closes the Issue as completed. A refusal stops with its reason
    (`runner_request_refused`); no answer in time closes the Issue as not
    planned (`runner_request_timeout`, run `runner add` again); an Issue
    closed by someone, a malformed answer or one that does not decrypt is
    `runner_request_failed`. Every other failure or a cancel also closes the
    Issue as not planned. On a private execution repository the request also
    carries a read-only deploy key, which the collaborator's runner hook uses
    to read the repository: before the Issue is opened, the command reuses or
    creates a dedicated ed25519 key without a passphrase at
    `${XDG_DATA_HOME:-~/.local/share}/nibfin/deploy-keys/<host>/<owner>/<name>/id_ed25519`
    (mode 0600 in a 0700 directory, with `id_ed25519.pub` beside it) and
    sends its public key in the `deploy-key` line; the private key never
    leaves the host. The workflow adds it as the read-only deploy key
    `nibfin-runner-<login>`. A public repository gets no key. The Owner
    removes that deploy key under Settings → Deploy keys together with the
    collaborator's Runners. A rerun that only finishes configured Runners opens
    no request. GitHub's runner list needs admin, so the read-back confirms a
    collaborator's Runners from the host only.
  - Without write access (also when the gh login cannot see the
    repository) the command stops before any change
    (`runner_request_refused`): the repository's owner must add the user as
    a collaborator with write access.
- A collaborator's Runners (the request route) get a job-started hook, so
  they run only official Nibfin Jobs for their owner. See
  [Collaborator job-started hook](#collaborator-job-started-hook). An admin's
  Runners get none.
- Each Runner lives in `${XDG_DATA_HOME:-~/.local/share}/nibfin/runners/<provider>-<n>`
  and runs as the systemd user service
  `${XDG_CONFIG_HOME:-~/.config}/systemd/user/nibfin-runner-<provider>-<n>.service`.
  The command enables linger (`loginctl enable-linger`) so the services keep
  running after logout. On a `podman machine` whose unit directory is
  root-owned (as podman's WSL provisioning creates it), it gives the VM user
  ownership of that directory and its `default.target.wants` with
  `sudo -n chown`, without recursing; a refused `sudo` stops the Runner
  (`runner_install_failed`) with the `chown` to run inside the VM.
- On a `podman machine` (Windows and macOS), before any Runner is configured,
  the command installs the official Runner's system dependencies inside the
  VM with the Runner's own `bin/installdependencies.sh`. It first checks for
  libicu the way the Runner's `config.sh` does, and for a libssl the Runner's
  .NET runtime can load (`libssl.so.3`, or an older `libssl.so.1.1`,
  `.1.0.2`, `.1.0.0`, `.10`, `.11` or `.111`; OpenSSL 4's `libssl.so.4` does
  not count). When both are found, as on the default macOS machine image,
  the plan shows `install runner dependencies` as no change and nothing runs.
  Otherwise, as on the default Windows (WSL) machine, it takes the script from
  the Runner archive (downloaded once per run, checked against its sha256 and
  reused for the Runners), runs it inside the VM with `sudo -n`, and checks
  again. When `libssl.so.3` is still missing, as on a Fedora 45 based machine
  whose `openssl-libs` is OpenSSL 4, it installs `openssl3-libs` with
  `sudo -n dnf install -y openssl3-libs`, or `openssl-libs` where the
  distribution has no `openssl3-libs`, and checks once more. Without these,
  the Runner's `config.sh` aborts (for example with
  `No usable version of libssl was found`). A refused `sudo`, a failed
  script, a missing `dnf`, a failed install, a library still missing or a
  failed download stops before any Runner is configured
  (`runner_install_failed`, or `runner_download_failed`). The error keeps
  the script's or dnf's output and names what to run inside the VM
  (`podman machine ssh <machine>`): `sudo ./bin/installdependencies.sh` from
  an extracted Runner directory, and `sudo dnf install -y openssl3-libs`
  where libssl.so.3 is still missing. A rerun installs only what is still
  missing. Nothing is installed on the host itself.
- On a Linux host the command installs no system software. After it unpacks a
  new Runner and before `config.sh`, it runs the same checks; when libicu or
  libssl.so.3 is missing, that Runner stops (`runner_install_failed`) naming
  the missing library and the command to run,
  `cd <runner directory> && sudo ./bin/installdependencies.sh`. The Runner
  stays unpacked but not configured, and the next `runner add` completes it.
- It creates the `nibfin-tools` Podman volume and runs `login` for the
  provider when it is not logged in.
- A rerun after an interruption completes the provider's unfinished slots
  first; they count toward N.

On Windows and macOS the Runners are online only while the `podman machine`
VM runs, so the command also sets up the host to keep the machine up while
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
  stops the command (`autostart_failed`) before any Runner step.
- macOS: the per-user LaunchAgent
  `~/Library/LaunchAgents/io.github.taco3064.nibfin.podman-machine.plist`
  (`RunAtLoad`), which runs `podman machine start <machine>` at login.
- A stopped machine is started through that task or LaunchAgent
  (`launchctl kickstart`), so the VM does not depend on the terminal or app
  that ran `gh`. The command continues once that start ends.

Linux needs none of this: the Runners are systemd user services with linger.
Power and sleep settings are never changed.

The command only advises, and writes nothing, about:

- On a Linux host, cgroup v2 delegation: when `cpu`, `memory` or `pids` is not
  delegated to the user, delegate them
  ([rootlesscontaine.rs](https://rootlesscontaine.rs/getting-started/common/cgroup2/))
  or set the repository variable `NIBFIN_CONTAINER_LIMITS=off`.
- On a WSL-based machine, which cannot apply per-container limits: set
  `NIBFIN_CONTAINER_LIMITS=off`, and cap `[wsl2] memory=` in
  `%UserProfile%\.wslconfig` to leave at least 3 GB (the `NIBFIN_MEMORY`
  default) per Runner, then run `wsl --shutdown`.

The registration token is fetched for each run and reaches the runner's
`config.sh` only on its stdin; it is never stored, printed or passed as an
argument. The SSH private key and its passphrase never leave the gh process.

### Collaborator job-started hook

On the request route `runner add` installs the runner's job-started hook in
`${XDG_DATA_HOME:-~/.local/share}/nibfin/hook/` (mode 0700, files 0600),
outside every Runner's directory, one per host. Each Runner it adds or
finishes gets `ACTIONS_RUNNER_HOOK_JOB_STARTED=<that dir>/job-started.sh` and
`NIBFIN_RUNNER_DIR=<the Runner's dir>` in its `.env` before its service
starts. The plan lists it as `install job-started hook` (no change when its
files are current).

Before any step of a Job, the hook lets the Job run only when all of these
hold:

- the workflow that started it (`GITHUB_WORKFLOW_REF`) is the execution
  repository's `nibfin-shared-runner.yml`, by `workflow_dispatch`, and the
  dispatch input `assignee` is the Runner owner's user id;
- at `GITHUB_WORKFLOW_SHA`, that file and `nibfin-job.yml` equal the official
  files byte for byte, except the image digest on the one `IMAGE_REF` line
  and the commit of the `uses: taco3064/nibfin-core/action@<commit>` lines,
  which must all name one commit. `runner add` renders the official files
  with `nibfin render-workflows` in the latest attested image on the host,
  with a zero digest and a zero commit, and keeps them in `official/`;
- that digest is a signed official image. The hook reads its attestations
  from `https://api.github.com/repos/taco3064/nibfin-core/attestations/`
  without a credential and verifies the Sigstore bundle on the host. It
  checks the Fulcio certificate chain and the Rekor signed entry timestamp
  against the Sigstore Public Good trusted root, the DSSE signature, and that
  the log entry names this signature. The signer must be nibfin-core's
  `image.yml` on `refs/heads/main`, run on a GitHub-hosted runner. The SLSA
  provenance must name `ghcr.io/taco3064/nibfin` with that digest. This is the
  same policy `init` and `upgrade` apply with `gh attestation verify`. The
  attestation store alone is not trusted: anyone with write access to
  nibfin-core can upload to it;
- the Action commit is that image's source commit: the signing certificate's
  Source Repository Digest (Fulcio extension 1.3.6.1.4.1.57264.1.13). So the
  Action code a Job runs is the code the signed image was built from.

Otherwise the Job fails before any step, and its **Set up runner** log shows
`Nibfin hook: refused: <reason>. <next step>`; an accepted Job shows
`Nibfin hook: accepted <owner>/<repo>@<sha>, image sha256:<digest>`. The hook
runs with the Node.js the runner ships (`externals/node*`), writes only a
temporary directory it removes, never reads the Job's workspace and never
prints a file's content. Each HTTP request is bounded to 30 seconds and a
git fetch to 120 seconds.

- A public execution repository is read from `raw.githubusercontent.com`
  without a credential.
- A private one is read with `git fetch` over SSH using the read-only deploy
  key described above, with GitHub's SSH host keys (from `GET /meta` at
  `runner add`) pinned in the hook's `known_hosts`. This needs `git` and the
  OpenSSH client on the runner host (inside the `podman machine` VM when
  there is one). Without them `runner add` stops before any change
  (`unsupported_host`). A missing deploy key, or a repository that became
  private, is refused with `run gh nibfin runner remove, then gh nibfin
  runner add`.
- Only execution repositories on github.com are supported; another host
  stops `runner add` (`unsupported_host`).
- The attestation read counts against GitHub's limit of 60 unauthenticated
  API requests per hour per IP address. A refused read (HTTP 403 or 429)
  names that limit.
- The trusted root is the Sigstore Public Good line of
  `gh attestation trusted-root` (no login needed), taken at `runner add`. A
  signature from a log or CA the hook does not know is refused with
  `update gh-nibfin and run gh nibfin runner add again`.
- After the Owner runs `gh nibfin upgrade` on the execution repository, its
  files may differ from the official files `runner add` rendered earlier.
  Jobs are then refused until the collaborator runs `gh nibfin runner add`
  again, which renders the official files from the latest image. A new
  image alone changes only the digest and the Action commit, which the hook
  accepts. `upgrade` does not refresh the hook, and a hook installed by an
  older gh-nibfin keeps its older official files until `runner add` runs
  again.
- Runners added through the request route before the hook existed keep
  running without it, and the `runner add` plan names them in a note. To
  give them the hook, run `gh nibfin runner remove` for their provider, then
  `gh nibfin runner add`.
- The hook protects the collaborator's host from other workflows routed to
  their label. It does not protect against code the official Job runs inside
  its container, which is the documented trust between team members.

`gh nibfin runner remove <claude|codex> [--count N] [--delete-login]` removes
N of the provider's Runners on this host, all of them without `--count`.

- Unfinished Runners (left by an interrupted `runner add` or `runner remove`)
  go first, then idle ones, then busy ones.
- The chosen Runners lose their custom labels first, so they take no new
  nibfin Job. GitHub can still give them a Job whose `runs-on` uses only the
  default labels (`self-hosted`, the OS, the architecture) in the same
  repository; removal waits for such a Job too.
- A busy Runner is removed after its Job ends: the command waits until no Job
  runs on it on the host, then asks GitHub to delete its registration. While
  GitHub refuses because the Runner is running a Job (HTTP 422 "currently
  running a job"), the command reads the Runner again every 15 seconds and
  prints `started: remove runner <slot> (waiting for its Job to end: <name> in
  <repo>)`. Its service keeps running until GitHub accepts the delete, so the
  running Job is never cancelled; then the service is stopped and the
  directory deleted. The wait uses GNU coreutils `tail --pid` on the host.
- Each removal deletes the GitHub registration (this needs admin access to
  the repository), the systemd user service and the Runner's directory. The
  command then reads back how many Runners of the provider remain.
- The command takes the same two routes as `runner add`, by the gh login's
  admin access to the Runners' repository (a repository the login cannot see
  counts as no access). For a collaborator (the request route) GitHub's runner
  list and registrations need admin, so the removal is local only: each
  chosen Runner (`local` in the plan, after unfinished ones) waits for a
  running Job to end, then its service and directory are deleted; nothing is
  read, changed or deleted on GitHub. The plan and the result name the
  registrations that stay: the repository's owner removes them under
  **Settings** → **Actions** → **Runners**
  (`https://<host>/<owner>/<repo>/settings/actions/runners`), and GitHub
  removes a runner that has been offline for more than 14 days. Without the
  labels step a Job GitHub gives the Runner just before its service stops
  may be interrupted.
- A count above the existing number is refused with that number.
- `--delete-login` deletes the `nibfin-home-<provider>` volume only when no
  Runner of the provider remains on this host; otherwise it is kept.
- When no Runner of any provider remains on the host, the command also
  removes the task or LaunchAgent that starts the machine. It leaves
  `%UserProfile%\.wslconfig` as it is, since other WSL users may rely on
  `vmIdleTimeout`, and says so. A Runner left after a failure keeps the entry.
- When no Runner of any provider remains on the host, the command also
  removes the job-started hook directory (`remove job-started hook`), on
  every host including Linux, after the Runners. When no Runner remains but
  the directory does, which happens after an interrupted removal,
  `runner remove <provider>` plans only that removal instead of
  `no_runners`. The deploy key stays on the host.
- An interrupted removal is finished by running `runner remove` again. Do that
  before `runner add`, which would otherwise restart a Runner whose
  registration is already gone.
- One Runner's failure does not stop the others, and the remaining Runners
  are read back even after a failure; the command then exits with the first
  failure's error. A Runner that GitHub reports offline while its Job still
  runs fails alone (`github_api_failed`, with GitHub's refusal in the
  message): it keeps its slot without its nibfin labels. Run `runner remove`
  again once the Runner is back or its Job is resolved.

## Login

`gh nibfin login [claude|codex]` logs a provider CLI in where the Runners run.
When the gh user's nibfin-host on this host has slots, the providers with
slots there are the ones it offers, and the login runs nibfin-host's image.
A provider without a slot there, or a nibfin-host without any slot, falls
back to the Actions runners' providers and their Jobs' image below.
It needs Runners of that provider on the host (`no_runners` otherwise; add
them with `runner add`).
It creates the `nibfin-home-<provider>` Podman volume when it is missing and
runs the CLI's own login (`claude auth login`, or `codex login --device-auth`)
in the image the Jobs run, with the Jobs' user namespace and config home. It
then reads the state back with the CLI's own check (`claude auth status`,
`codex login status`). Without a provider it logs in every provider with
Runners on the host that is not logged in.

The image is `ghcr.io/taco3064/nibfin@sha256:<digest>`, never a tag. The
digest is the single `IMAGE_REF` of `.github/workflows/nibfin-job.yml` on the
default branch of the repository the Runners serve (before the first Runner,
the current directory's repository, as for `runner add`). When that
repository has no `nibfin-job.yml` yet, it is the digest `init` would pin: the
latest attested main image. The digest is resolved once per command, and
`runner add`'s login and its checks use the same one. When it cannot be
read, the command fails before any pull or container and names the
repository, the file and the cause: `repo_unreadable` when the file cannot be
read, `image_unresolved` when it has no `IMAGE_REF`, more than one, or one
that is not the official image by digest, and `image_unresolved` or
`image_unverified` when the latest image cannot be resolved or its
attestation is not accepted. Without a terminal the login reports this as a
`failed` step. The image is pulled only when it is not in local storage,
retried as described above.

On a terminal the CLI is attached to it. Otherwise the command prints the URL
to open and the one-time code, and reads a pasted code from stdin. A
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

Status reads from one of two paths, which `nibfin.path` names in `--json`
(see [After setup: nibfin-host and the Nibfin Worker](#after-setup-nibfin-host-and-the-nibfin-worker)):
the **Worker path** when this host has your nibfin-host, when `setup` has run
for your account or when your gists hold a Nibfin Worker record; the
**earlier path** otherwise. The rest of this section until that heading
describes the earlier path.

Every view shows the runner host:

- the Podman host and whether its machine is running, with the host's total
  and available memory (`MemAvailable`);
- whether the task or LaunchAgent that starts the machine is present
  (`autostart: ... present`, marked outdated when it differs from the one
  `runner add` registers; `absent`; or not needed on Linux), read also while
  the machine is stopped;
- each Runner's systemd service (active or not) against GitHub's
  online/offline and busy, as listed for the repository the Runners serve.
  GitHub's runner list needs admin of that repository; for a collaborator the
  local service state is shown, GitHub as `needs admin`, with one line saying
  so (`"githubNeedsAdmin": true` in `--json`), not as an error;
- each provider's login, from the CLI's own check run with `--pull=never` in
  the same image by digest as `login` (no `nibfin-home-<provider>` volume
  means not logged in). When that image cannot be resolved, or no Runner names
  the repository to read it from, the provider shows that error instead.

Without `-R` it shows the person view: the open Issues labelled `scope` or
`request` and assigned to you on gh's default host, across repositories (GitHub's issue
search, up to its 1,000 results), grouped by repository. Each Issue shows
`pause` and `pending`; a `pending` Issue links the oldest
`<!-- nibfin:pending -->` comment by the account that added the `pending`
label last, or shows `pending (no marked comment)`. It also shows the
repair state Core's repair stage records for the stop (`"repair"` in `--json`):
`repairing` (the stage is retrying, waiting, running the repair agent,
rerunning CI or amending the Issue), `choose` (numbered options wait for your
choice; answer with `gh nibfin resume <issue> --option N` or `--reply TEXT`)
or `act` (follow the record's advice and steps, then `resume`), with its
one-line reason. The
record counts only when the account that added `pending` last wrote it for the
current `pending` comment; otherwise the state is `act` with the reason "No
repair record covers this stop yet; see the pending comment". `--json` also
gives the record's link, category, what was done, advice, options (with the
recommended one), steps and bug report. After a decision, while Core's
`<!-- nibfin:choice -->` comment (by the account that added `pending` last)
is applying or applied and lists `Not applied:` parts, `--json` gives them
as `"needsPerson"` with that comment's link, for pending and other open
Issues alike: Nibfin did not do them, a person does. An open Issue without
comments is not read for it, and a failed read of an Issue without `pending`
shows nothing. Each repository shows
whether its workflows pin the latest attested image (`execution` set), or
that it has the `peer` set or none.

With `-R` it shows the repository view: all open Issues of that repository,
its image, and whether a `Nibfin · ` run succeeded after `nibfin-issue.yml`
last changed on the default branch. A repository uses Nibfin when its default
branch has `.github/workflows/nibfin-issue.yml`, whether `gh nibfin init`
generated it or the repository maintains it by hand. The last change is the
newest commit that changed the file on the default branch, at the merge time
of its PR, or else at its commit time; the check reads that commit only and
never walks the file's history. A repository without the file shows that it
does not use Nibfin.

Both views also read, for the Dashboard and `--json`:

- each Issue's native `Blocked by` Issues, open and closed, in any
  repository (repository, number, title, state, URL), read in batches; the
  text output shows only the open ones (`blocked by: OWNER/REPO#N Title`);
- each Issue's Nibfin runs, the runs titled `Nibfin · OWNER/REPO#N · …` in
  its repository and in the execution repository (the one this host's
  Runners serve), newest first. Each repository's run list is scanned once,
  from the oldest listed Issue's creation time; `runsTruncated` marks Issues
  whose scan reached GitHub's 1,000-run window;
- the gh account's permission on each listed repository, as GitHub names it
  (`permission`);
- the account's repositories (owned, as a collaborator or through an
  organization) whose default branch has `nibfin-issue.yml` (`nibfinRepos`),
  each with its URL, visibility, permission and whether it is the execution
  repository.

Each of these reports its own error (`blockedByError`, `runsError`,
`permissionError`, `nibfinReposError`), never an empty list in its place.
Stages are what the labels show; nothing is derived from runs.

[`schema/status.schema.json`](../schema/status.schema.json) (JSON Schema draft
2020-12) describes the `status --json` output of both views, which is also
the `result` of the Dashboard's `status` route. It is generated from the Go
types; after changing them, regenerate it with
`go test ./internal/status -run TestSchemaFile -update` (the tests fail while
it is stale). A command-level failure prints the `{code, message}` error
object, which this schema does not describe.

A part that cannot be read (no Podman, a stopped machine, no admin access to
list runners, an image that cannot be verified, an unreadable repository)
shows its own `<code>: <message>`, and the rest of the report is still
printed. Only an invalid `-R` (`invalid_repo`) or no gh login
(`auth_unavailable`) fails the command. `--json` prints the same report as a
JSON object.

### After setup: nibfin-host and the Nibfin Worker

Status first reads the gh user (`setup` has run when your Nibfin App exists)
and this host's nibfin-host, and gives the host one of three states
(`nibfin.host`):

- `present`: the host was read and has nibfin-host settings for your gh user
  id;
- `absent`: the host was read and has none for you (none, or only other
  users');
- `unknown`: the host could not be read: Podman is missing or fails, the
  podman machine is stopped (`machine_stopped`; status never starts it), or
  the nibfin-host read failed. `nibfin.hostError` gives the error with its
  code. An unknown host is never reported as one without nibfin-host.

The first rule that holds picks the path and the source:

1. `present`: the Worker path, **source `host`**. The Worker this host's
   nibfin-host settings name is read with its host key (`GET /status`: the
   hosts, the queue with its jobs, the job records of the last 24 hours and the
   diagnostics) and with your gh token (`GET /repos`: the registered repositories). The host key is read
   into memory only, sent only to that Worker's URL and never printed.
2. `setup` has run for you, or your record gist holds a record file: the
   Worker path, **source `gist`**. Every Worker in your record gist is read
   without a host key: `GET /live` for the queue and the hosts online, and
   `GET /repos`. Job records, the queued and running jobs and the diagnostics
   are not read; `nibfin.note` says why: "this machine has no nibfin-host yet;
   run gh nibfin runner add to see the job records, the queued and running jobs
   and the Worker's diagnostics" for an absent host, or that this machine's nibfin-host could not be read, with the
   error, for an unknown one.
3. Otherwise the earlier path above, with its reads unchanged. A gh login
   without the `gist` scope, or another GitHub error while reading the gist,
   also takes the earlier path and is reported in `nibfin.error`.

Status never signs in to Cloudflare on either path.

On the Worker path:

- the host part has no Actions runners; it adds `host.nibfinHost`: whether
  nibfin-host is installed (`null` when the host could not be read), its
  service state, image, Worker URL and host name, its link to the Worker
  (`connecting`, `connected` or `key-refused`, with `since`), its slots per
  provider (total from the settings, busy from nibfin-host's `status.json`)
  and its running and held jobs (job id, repository, Issue or commit, stage,
  provider, state, held code, start). A job whose fields are not valid is
  left out and counted in `nibfinHost.error`. The login check runs the
  nibfin-host settings' image;
- `nibfin.workers` lists each Worker read: URL, owner, `queue` (queued,
  running, hosts online and in total), on the host source `hosts` and
  `records` (repository, Issue or commit, stage, host name, start, end,
  result), and `repos` (each registration with who registered it and when),
  each with its own error (`queueError`, `statusError`, `reposError`), and on
  the host source `jobs`, `diagnostics` and `jobsError` (see
  [Queued and running jobs](#queued-and-running-jobs) and
  [The offline limit](#the-offline-limit));
- each Issue has `jobs`, newest first: this host's running and held jobs
  of the Issue (with their job id, whose log the Dashboard opens) and the
  Worker's records of the Issue (`done`, with the result and host).
  `jobsError` says why records are missing. Actions runs are not read
  (`runs` is empty);
- the repository list (`nibfinRepos`) is the repositories registered with
  the Workers read that your gh login can read, with visibility and
  permission; `execution` is `null`;
- the repository view shows `registered` (with `registration`: by and at)
  and `lastJob`, the newest Worker record of the repository with its result,
  instead of the pinned image and the `nibfin-issue.yml` run; the person
  view shows no image per repository.

Records name the host that ran a job only by its name, so this host's
records are those with its nibfin-host name; the records carry no job id, so
only the jobs nibfin-host lists open a log.

The text output shows nibfin-host (service, image, link, slots and jobs; for
an unknown host `nibfin-host: unknown: <code>: <message>`), each Worker with
its queue, the queue's jobs, its diagnostics and registrations, the note,
each Issue's jobs and, in the repository view, the registration and the last
job.

#### Queued and running jobs

On the host source, `jobs` of a Worker lists every job in its queue
(Proposal R5.43), queued and running together in the Worker's order,
including those on an offline host. Each has `repo`, `issue` or `sha`,
`stage` and `state` (`queued` or `running`); a running job adds `host` (the
host's name) and `online`. `waiting` is the code of why the job waits: every
queued job has one, and so does a running job whose host is offline.

| `waiting` | In the text and the Dashboard |
| --- | --- |
| `EARLIER_JOB` | waits for an earlier job of the same Issue or commit |
| `NO_HOST` | waits for a host that may run it to connect |
| `NO_FREE_SLOT` | waits for a free slot on a connected host |
| `HOST_OFFLINE` | waits for this host to come back, or to be taken back after the offline limit |
| `NEXT_EVENT` | starts with the next event the Worker handles |

A later Worker may add codes; an unknown one is shown as the code. `--json`
holds only the code. The text lists the jobs below the Worker's `queue:` line:

```text
Worker https://nibfin-42.octo.workers.dev (octo)
  queue: 2 queued, 2 running; hosts: 1 of 2 online
  job acme/app#5  deliver  running on laptop (offline): waits for this host to come back, or to be taken back after the offline limit
  job acme/app#5  route  queued: waits for an earlier job of the same Issue or commit
  job acme/app#6  shape  running on desktop (online)
  job acme/app@0123456789ab  route  queued: waits for a host that may run it to connect
  diagnostic acme/app: offlineRequeueMinutes in .nibfin.json must be a whole number of minutes, 1 or more. The default of 60 minutes applies. (OFFLINE_REQUEUE_INVALID)
```

`jobs` is `[]` for an empty queue. It is absent on the gist source, after a
failed `GET /status` (`queueError` and `statusError` say why) and from a Worker
built before the list, which `gh nibfin upgrade` redeploys; the counts are then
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
of the repository's `.nibfin.json` (Proposal R7.14):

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

Both paths add `schemaVersion` (`2`; the output before it was versioned
counts as 1) and `nibfin`: `path`, `source`, `host`, `hostError`, `note`,
`error` and `workers`. On the earlier path every other key keeps its value.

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
repository, each with whether its workflows use the latest image),
Repositories and Runners. The Repositories view picks a repository from a
searchable list of your repositories that use Nibfin on the current host (the
person read's host, or the open repository's), or by `[HOST/]OWNER/REPO`
entered by hand, and reads its repository-view `status` once, and again on
Refresh; it has no live updates. Both views show each section as soon as it
is read, with its own loading state until then: the open Issues first, then
their blockers, runs and pending comments, the image, the Nibfin run, the
permission, the host and the repository list. A Refresh keeps the data shown
until the new read is complete. It shows the image its workflows pin, whether
a Nibfin run succeeded after `nibfin-issue.yml` last changed (or that the
repository does not use Nibfin), Init or Upgrade through the
operation dialog with the repository filled in, and a dependency graph of its
open Issues: each points to its blockers, including closed ones and those in
other repositories. Search and stage, paused, pending and blocked filters hide
Issues but keep the blockers of those shown visible as context. A freshness
indicator shows the time of the data shown (the open repository's read on the
Repositories view) and turns stale after five minutes. The page opens on the
Runners view, with a guide to `runner add` then `init`, when this host has no
complete Runner (or no Podman or machine), and on the Person view otherwise.
Its Dark, Light and System theme choice is the only thing it stores (in the
browser).

On status's Worker path (see [Status](#after-setup-nibfin-host-and-the-nibfin-worker)):

- the Runners view shows the host, this host's nibfin-host (link, image),
  each provider's login and one card per slot: idle, busy with the Issue,
  stage and time of its job and an Open log action, or offline when the
  service is not active or not connected. It shows each Worker's queue and
  hosts online, with the queued and running jobs (repository and Issue or
  commit, stage, state, host with online or offline, and the waiting reason
  in words) and a warning per diagnostic, as [status](#queued-and-running-jobs)
  reads them and with no action on a job, and the busy periods of the last 24 hours from the host
  Worker's records of this host, one lane per job running at the same time
  (`route` and `finish` run no agent and are left out). Without records (the
  gist source, or a failed `GET /status`) it says why and shows the local
  state only. A host that could not be read shows its error instead of
  cards. It offers `setup`, `runner add`, `runner remove`, `login` and
  `upgrade`;
- the page opens on the Runners view, with a guide to `setup`, `runner add`
  and `init`, when this host has no nibfin-host or one without slots; never
  for a host that could not be read;
- the Repositories view shows whether the repository is registered and three
  lights: Nibfin runs (the last job's result), Image (nibfin-host's image
  against the latest) and Worker connection (nibfin-host's link, or whether
  the gist's Worker answered). It offers `init` only;
- the Person view's Runners tile counts nibfin-host's slots online and busy
  (unknown, with why, when the host could not be read), and each Issue's run
  strip and history show its jobs; a local job opens its log.

The Runners view shows the host (the podman machine state and its free
memory), each Runner slot's local service against GitHub's online, offline and
busy state, and each provider's login. It opens `runner add`, `runner remove`
and `login` in the operation dialog, built from `/api/commands` and the plan
and apply routes below, and reads the status again after the dialog closes. A
login, also one `runner add` runs, shows the CLI's URL and either a field for
the pasted code (Claude) or the one-time code to copy (Codex), then Waiting for
authorization, Verifying and Done once the read-back confirms it. Closing the
dialog while a login waits, or 15 minutes without authorization, ends the
request; the server then cancels the apply and removes the login container.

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
  `path` (such as `runner add`), `short` and `long` descriptions, `flags`
  (`name`, `shorthand`, `type`, `default`, `usage`, `required`, `allowed`) and
  positional `args` (`name`, `required`, `repeatable`, `allowed`), built at
  start from the CLI's own command definition. `api` is the command's name in
  the plan route below (absent for `runner` and `dashboard`), and each input's
  `param` is its request field there; it is empty for CLI-only inputs such as
  `--yes`, `--json`, `--port` and `--no-browser`.
- `POST /api/commands/<command>/plan` with the command's parameters as JSON:
  - `runner-add` `{"provider", "count"}` (count defaults to 2);
  - `runner-remove` `{"provider", "count", "deleteLogin"}` (count 0 removes
    all);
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
  plan applies: after the machine starts (such as the slots `runner add`
  chooses), after `setup`'s Cloudflare sign-in, or once `init` registers the
  repository. The dialog marks it "Known
  during apply". A Secret's states
  are only `set` or `absent`. `notes` are advice and steps only you can take,
  such as the web-UI setting of `init`, absent when there are none; they are
  not items.

  A read-only plan returns `{"plan", "result"}` and is read back at once:
  `status`, whose result is the object `status --json` prints, and a
  changing command with no changing item (`upgrade` when both the workflows
  and this host's Runners are current, `login`
  with nothing to do, `runner remove` when every item is kept). When that
  read-back fails, the response is the error body with `plan` and, when the
  read-back returned one, `result`, status `422`. Any other plan returns
  `{"id", "plan"}`.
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
  read, by their key in the result (`host`, `latestImage`, `issues`, `image`,
  `nibfinRun`, `permission`, `nibfinRepos`, `user`, `repos`) or by the Issue
  field still being read (`pendingComment`, `blockedBy`, `runs`). The last
  `result` is the object `status --json` prints. Closing the request cancels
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

- **Local Jobs, Worker path.** On status's Worker path with this host's
  nibfin-host the server follows nibfin-host's own push feed (`nibfin host
  status --follow`, no timer) instead of `podman events`. Each new
  `status.json` is sent as a `nibfinHost` event. A job that starts re-reads
  its Issue; a job that ends or changes state first re-reads the Workers
  once (a `nibfin` event), then its Issue, which gets the new record. When the
  feed ends the page says local changes are not live, with why; it is not
  restarted until the next stream. Without nibfin-host here nothing is
  followed; with a host that could not be read the page says why.
- **Local Jobs, earlier path.** The server follows `podman events` on the Runners' store
  (the default machine's rootless store on Windows and macOS; it never starts a
  machine). The Job template labels each Job container with
  `io.github.taco3064.nibfin.repo` and `io.github.taco3064.nibfin.issue`;
  `gh nibfin upgrade` brings the label to existing execution repositories.
  When a labelled container of a listed Issue starts or ends, only that Issue
  is read again. Jobs of Issues not in the view cause no read. While Podman is
  missing or the machine is stopped the page says local Job events are not
  watched, and a later check picks Podman up again.
- **Everywhere else** (other runners, hosted CI, edits on github.com): GitHub
  is checked every 30 seconds or more with conditional requests (`ETag`,
  `If-None-Match`), honouring `x-poll-interval` and `Retry-After`. An
  unchanged answer is a `304`, which does not count against the primary rate
  limit. The checks are the open `scope` and the open `request` Issues assigned to you (labels,
  state, assignment, title), the Nibfin runs (`nibfin-issue.yml` of each
  listed repository, `nibfin-shared-runner.yml` of the execution repository)
  and each listed repository's workflow files. A changed Issue list or
  workflow folder reads the whole view again; newer Nibfin runs read only
  their Issues again.
- **Not live:** the latest image release, permissions, the Nibfin
  repository list and blockers changed in other repositories update on the
  next full read or on Refresh.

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
- `podman` `{watching, error}`: whether local Job events are followed (earlier
  path);
- `nibfinHost` `{watching, nibfinHost, error}`: on the Worker path, whether
  nibfin-host's feed is followed, its new report (as `host.nibfinHost`) or why
  it is not followed;
- `nibfin` `{nibfin}`: the Workers read again after a job ended (as
  `nibfin` in the snapshot);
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
`dashboard/src/worker/wrangler.jsonc` and sets the secret.

The Runner capacity comes from the Owner's Nibfin Worker instead of GitHub:
each check sends `GET <url>/live` to it, without any credential and without
following a redirect, where `<url>` is the Worker secret `NIBFIN_WORKER_URL`
(`https://nibfin-<owner id>.<subdomain>.workers.dev`). The Owner sets it once
with `wrangler secret put NIBFIN_WORKER_URL`; it is not kept in the
repository. Without it, or with another URL, no request is made and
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
first gets the last snapshot, then `checked` or the last errors. A failed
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
- `runners`: from the Owner's Worker: `online` and `total` hosts, `slots`
  per provider (`total` and `busy`, online hosts only), `queued`, `running`,
  `jobs` and `error`. `jobs` holds the work of the busy slots, each
  `{provider, repo, issue, title, stage}` with `repo` as `OWNER/REPO`. It is
  absent when the Owner's Worker reports no details (an older build, or the
  details turned off there); `title` is absent when the Worker has none. Only
  these fields are kept, an invalid entry is dropped, and no host or Runner
  name is sent. The page shows one card per online slot, busy or idle, and the
  number of hosts offline. A busy card shows its provider, the repository, the
  Issue number and title and the stage; without details it only says that the
  Runner is working on an Issue.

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
in `go.mod` (`go tool deadcode`) for linux/amd64, darwin/arm64 and
windows/amd64, without test files, and fails when it reports any function no
production code reaches. To fix a finding, delete the function, or move a
helper that only tests use into a `_test.go` file. CI does not run the script
yet; a separate maintenance change adds it to `.github/workflows/ci.yml`.

The same project holds the public site, an Astro and Starlight site in
`dashboard/src/app/` that shares `src/components`, `src/lib`, `src/styles`,
`src/assets` and `public/` with the Dashboard (whose entry is
`src/dashboard/`). `npm run build` also writes it to the ignored
`dashboard/dist-site/`, under the base path `WEBSITE_BASE` (default
`/gh-nibfin/`) of the origin `WEBSITE_SITE` (default
`https://taco3064.github.io`). Its Live page and the live summary on Home
read the public live data Worker, read-only, at `WEBSITE_LIVE_URL` (default
`wss://nibfin-live.tabacotaco.workers.dev/live`); the Live page reuses the
Dashboard's repository view with its operations removed. `npm run build` and
`npm run typecheck` first run `astro sync`, which generates the ignored `dashboard/.astro/` types that
`tsc` checks the site with. `.github/workflows/website.yml` builds and deploys
it to GitHub Pages.

The site's CLI commands page renders `dashboard/src/app/data/commands.json`,
the command schema of the cobra tree that `/api/commands` also serves. After
changing a command, its flags or its arguments, regenerate it with
`go test ./internal/cmd -run TestCommandReferenceFile -update`; the Go tests
fail while it is stale.

The Setup and management page shows images of the Dashboard's person, repo
and Runner views from `dashboard/src/app/assets/dashboard/`. They are captured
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
serves `dist-site/` with `vite preview` on port 4791 under `/gh-nibfin/`, and
captures its pages, its mobile menu and its search the same way. No other build has the tag, so
the harness never reaches `internal/dashboard/dist/` or a product binary.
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

### Host smoke test

`internal/op/hostsmoke_test.go` runs the host side of `runner add` and
`runner remove` against a real Windows `podman machine`: the real host layer
(`podman machine ssh`), slot layout, scripts and systemd units. Only what
needs GitHub is replaced: the registration token is a fixed test value, the
runner download is a stand-in archive (`internal/op/testdata/hostsmoke/`)
served from a local TLS server and checked by its sha256 as usual, and the
GitHub runner list holds one runner per configured slot. The faked gh login is
admin of the repository, so `runner add` takes the admin route and opens no
request Issue. Its `config.sh` writes `.runner`, `.env` and `.path` without
storing the token, and its `runsvc.sh` keeps running until the unit stops it.
No GitHub call is made and no gh login is read; the provider login is left
out, so `runner add`'s read-back may report only `not_logged_in`.

It checks, by reading the VM itself: `runner add claude --count 2` creates both
slots, their `.runner`, `.env` (holding `NIBFIN_PROVIDER=claude` once) and unit
files, enables and starts the units,
leaves the unit directory and `default.target.wants` owned by the VM user and
podman machine's own `podman-mnt-bindings.service` as it was, and registers the
autostart task; a rerun after an interrupted add (a configured slot without its
unit) completes that slot without a new download, registration token or
configure, and adds no slot; `runner remove claude` stops and removes both units
and slots and, with the last Runner, the autostart task.

The build tag `hostsmoke` keeps it out of `go test ./...` and `go vet ./...`.
Run it on Windows with WSL 2 and Podman, after `podman machine init --now`,
with the machine's name from `podman machine list`:

```powershell
$env:NIBFIN_HOST_SMOKE = "podman-machine-default"
go vet -tags hostsmoke ./internal/op
go test -tags hostsmoke -run TestHostSmoke -count=1 -v -timeout 20m ./internal/op
```

Without `NIBFIN_HOST_SMOKE`, or on another OS, it is skipped. Before it writes
anything it fails unless that name is the running default WSL machine, the
machine has no Runner slot of any provider, and the `Nibfin podman machine`
task does not exist, so it never touches a host with real Runners. A failed run
removes the slots it added. Afterwards the host keeps what `runner remove`
keeps: the `[wsl2] vmIdleTimeout=-1` key in `%UserProfile%\.wslconfig`, linger,
the official Runner's system dependencies in the VM and the `nibfin-tools`
volume. A CI job for it (a separate maintenance change) installs WSL 2 and
Podman, runs `podman machine init --now`, then the two commands above.
