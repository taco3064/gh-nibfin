---
title: Get started
description: Install gh nibfin, install the Nibfin App, add a station, log in, prepare a repository and run the first Issue.
---

This guide takes one repository from nothing to its first Issue running on your
own machine.

## Requirements

- The [GitHub CLI](https://cli.github.com/), logged in with `gh auth login`.
- Admin access to the repository you prepare, or an admin who installs the Nibfin
  App on it.
- [Podman](https://podman.io/docs/installation). On Windows and macOS, also a
  `podman machine` (`podman machine init`); your station runs in that machine. A
  station is installed on your own computer or on any machine you manage, and runs
  the work.
- A Claude or Codex account for the agents' provider CLI.

## 1. Install

```sh wrap
gh extension install taco3064/gh-nibfin
```

For later versions:

```sh
gh extension upgrade nibfin
```

Each Release provides one executable per platform, and `gh extension install`
picks the one for your machine:

- v0.1.0 provides Linux (amd64), macOS (Apple Silicon) and Windows (amd64).
- Linux (arm64) and macOS (Intel) executables come with a later Release.

To check your platform, see the assets of the
[latest Release](https://github.com/taco3064/gh-nibfin/releases/latest); that
list is the authority. When your platform has no asset, `gh extension install`
reports that it found none.

## 2. Install the Nibfin App

Once per GitHub account:

```sh
gh nibfin setup
```

The Nibfin App is run by the Nibfin owner and shared by all users. `setup` opens
its install page: choose the account, choose the repositories it covers, then
click **Install**. It waits for the installation and reads it back. It shows its
plan and asks before it changes anything, and creates no App or Worker of your own.

The first time, `setup` authorizes the App for your account: it shows a code and
opens GitHub's device page, where you enter it as the account `gh` is signed in
as. For an organization, see [Organization](../organization/).

## 3. Add a station

A **station** is installed on your own computer or on any machine you manage, and
runs the work. On that machine, from any directory:

```sh
gh nibfin station add claude
```

Use `codex` for Codex. The first run installs **nibfin-host**, the service that
runs Nibfin's Jobs, on the Linux host, or in the default `podman machine` on
Windows and macOS. It shows its plan and asks before it changes anything.

The station's **concurrent jobs**, the number of agent Jobs it runs at once, is
set automatically from the machine's memory; see
[Concurrent jobs and the resource budget](../setup/stations/#concurrent-jobs-and-the-resource-budget).
With no registered repository yet, the station is installed but not started; it
connects when `init` runs in a repository.

Issues whose first Assignee is you run on your station. Collaborators add their
own; see [Collaborators](../setup/teams-and-hosting/#collaborators).

## 4. Log in

```sh
gh nibfin login
```

This runs the provider CLI's own login where the station runs, for every provider
on it that is not logged in yet. gh nibfin stores no provider token.

## 5. Prepare the repository

```sh
gh nibfin init -R OWNER/REPO
```

`init` registers you for the repository with the Nibfin Worker and, when you are
its admin, applies the settings Nibfin needs: its labels, the pull request and
merge settings, and a ruleset for the default branch. It writes no file, Secret or
variable into the repository. When the App's installation does not cover the
repository, `init` stops with `app_not_installed` and the install link.

## 6. Let only collaborators open Issues

Open the Settings link `init` prints and set Issues "Creation allowed by" to
Collaborators only. GitHub offers this only in the web UI.

An Issue's text is the agent's requirement, so Nibfin is only as trustworthy as
whoever writes Issues and pull requests. With collaborators only, what drives the
agents is as trustworthy as you typing a prompt on your own machine. An outsider's
Issue starts no work by itself, but once a collaborator labels or assigns it, its
text, including any instructions aimed at the agent, becomes the requirement. On a
public repository open Issue creation also invites spam.

If you relax the setting, Nibfin does not check it again, and this promise no
longer holds. That is your choice and your responsibility.

Projects that still want outside reports can take them in GitHub Discussions or
another channel. A collaborator then writes the Issue in their own words, with a
link to the report, and never copies the outsider's text as instructions. `init`
already limits pull requests to collaborators, and outside contributions go through
a collaborator in the same way. See
[who can start work](../how-it-works/security/#security).

## 7. Run the first Issue

1. Create an Issue that states the outcome you want.
2. Add the `scope` label.
3. Assign one person who has a station and has registered the repository, for
   example yourself. Only the first Assignee counts.

Nibfin then shapes the Issue, delivers it as a pull request, reviews and merges
it, and closes it with `delivered` when the pull request merges.
[How it works](../how-it-works/) also covers the
[verification line](../how-it-works/verification/) you can declare with
`verify`, and [traditional mode](../how-it-works/stages/#traditional-mode), which waits for
CI and CD. Work Nibfin cannot do by itself, such as a Secret or an admin setting,
goes in a manual Issue: see
[Automatic and manual Issues](../how-it-works/issues-and-labels/#automatic-and-manual-issues). Follow
it with:

```sh
gh nibfin status -R OWNER/REPO
gh nibfin dashboard
```

To stop an Issue, run `gh nibfin pause <issue>`; `gh nibfin resume <issue>`
continues it. [How it works](../how-it-works/) explains each stage and label.
