---
title: Quick start
description: Install gh nibfin, set up your Nibfin App and Worker, add Runners, log in, prepare a repository and run the first Issue.
---

This guide takes one repository from nothing to its first Issue running on your
own Runners.

## Requirements

- The [GitHub CLI](https://cli.github.com/), logged in with `gh auth login`.
  The login needs the `gist` scope; when it is missing, add it with
  `gh auth refresh -s gist`.
- Admin access to the repository you prepare.
- [Podman](https://podman.io/docs/installation). On Windows and macOS, also a
  `podman machine` (`podman machine init`); your Runners run in that machine.
- A Claude or Codex account for the agents' provider CLI.
- A [Cloudflare](https://dash.cloudflare.com/sign-up) account for `setup`, which
  deploys your Nibfin Worker there.
- To build gh nibfin from source: [Go](https://go.dev/dl/) and
  [Node.js](https://nodejs.org/) 24.

## 1. Install

gh nibfin has no release yet, so build it from source and install the checkout
as a local extension:

```sh
git clone https://github.com/taco3064/gh-nibfin.git
cd gh-nibfin/dashboard
npm ci
npm run build
cd ..
go build
gh extension install .
```

`npm run build` builds the Dashboard UI that `go build` embeds. `gh nibfin`
then runs the binary in this folder.

## 2. Set up your Nibfin App and Worker

Once per GitHub account:

```sh
gh nibfin setup
```

`setup` creates your account's **Nibfin App** on GitHub and deploys its **Nibfin
Worker** into your Cloudflare account, from the same attested image the Jobs
use. It shows its plan and asks before it changes anything. Then:

1. Approve the Cloudflare sign-in: open the URL `setup` shows. The sign-in lasts
   only for this run, so every run asks once and nothing is stored.
2. On GitHub's page, click **Create GitHub App** once.
3. On the App's install page, choose **All repositories** and click
   **Install**.

The App's private key and webhook secret go only into the Worker's secrets;
they are never written to your machine or printed. Running `setup` again
checks everything and fixes only what is missing. When the Cloudflare sign-in
sees several accounts, set `CLOUDFLARE_ACCOUNT_ID` to the one to use. For an
organization, see [Organization](../organization/).

## 3. Add Runners

On the machine where the agents should run, from any directory:

```sh
gh nibfin runner add claude
```

Use `codex` for Codex. A Runner is one agent slot of **nibfin-host**, the service
that runs Nibfin's Jobs on your machine; this adds two (`--count N` for another
number). The first run installs nibfin-host on the Linux host, or in the default
`podman machine` on Windows and macOS, and registers the host with your Worker. It
needs no Cloudflare sign-in. It shows its plan and asks before it changes anything.

Issues whose first Assignee is you run on these Runners. Collaborators set up their
own App, Worker and host; see
[Collaborators' Runners](../setup/#collaborators-runners).

## 4. Log in

```sh
gh nibfin login
```

This runs the provider CLI's own login where the Runners run, for every provider
with Runners that is not logged in yet. gh nibfin stores no token.

## 5. Prepare the repository

```sh
gh nibfin init -R OWNER/REPO
```

`init` registers the repository with your Worker and applies the settings Nibfin
needs: its labels, the pull request and merge settings, and a ruleset for the default
branch. It writes no file, Secret or variable into the repository.

Then open the Settings link `init` prints and set Issues "Creation allowed by" to
Collaborators only. GitHub offers this only in the web UI.

## 6. Run the first Issue

1. Create an Issue that states the outcome you want.
2. Add the `scope` label.
3. Assign one person who has set up Nibfin and registered the repository, for
   example yourself. Only the first Assignee counts.

Nibfin then shapes the Issue, delivers it as a pull request, reviews and merges
it, and closes it with `delivered` once CD passes. Follow it with:

```sh
gh nibfin status -R OWNER/REPO
gh nibfin dashboard
```

To stop an Issue, run `gh nibfin pause <issue>`; `gh nibfin resume <issue>`
continues it. [How it works](../how-it-works/) explains each stage and label.
