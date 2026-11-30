<p align="center">
  <img src="assets/nibfin-logo.png" alt="Nibfin" width="360">
</p>

<h1 align="center">gh nibfin</h1>

<p align="center">The GitHub CLI extension of Nibfin: install runners, set up repositories and watch delivery.</p>

<p align="center">
  <a href="https://github.com/taco3064/nibfin-core">Core</a> ·
  <a href="https://github.com/taco3064/gh-nibfin"><b>gh nibfin</b></a> ·
  <a href="https://github.com/taco3064/nibfin-e2e">e2e</a> ·
  <a href="https://taco3064.github.io/gh-nibfin/">Website</a> ·
  <a href="https://taco3064.github.io/gh-nibfin/live/">Live</a>
</p>

## Nibfin

Nibfin delivers software from a Proposal without anyone watching: it opens Issues for
the rules, designs and builds each change, reviews and merges it, and checks the result
end to end against the Proposal. All state lives in Git and GitHub.

| Repository | Role |
| --- | --- |
| [nibfin-core](https://github.com/taco3064/nibfin-core) | Delivery engine: the Scope, Shape, Deliver and Accept roles, the stages, the workflows and the Job image |
| [gh-nibfin](https://github.com/taco3064/gh-nibfin) | `gh nibfin`, the GitHub CLI extension: runners, repository setup, status and the Dashboard |
| [nibfin-e2e](https://github.com/taco3064/nibfin-e2e) | End-to-end acceptance of Core and gh nibfin against the Proposal |

## Status

No release yet. The previous implementation remains in the Git history at commit
`5aad9ea`.

## Get started

```sh
gh nibfin runner add claude   # Runners on this host
gh nibfin login               # the agents' provider login
gh nibfin init                # prepare the current repository
```

Then create an Issue, add the `scope` label and assign yourself. The
[Quick start](https://taco3064.github.io/gh-nibfin/quick-start/) covers the requirements
and installing from source (there is no release yet).

## Commands

```
gh nibfin runner add <claude|codex> [--count N] [--yes]
gh nibfin runner remove <claude|codex> [--count N] [--delete-login] [--yes]
gh nibfin login [claude|codex]
gh nibfin init [-R OWNER/REPO] [--yes]
gh nibfin upgrade [-R OWNER/REPO] [--yes]
gh nibfin status [-R OWNER/REPO] [--json]
gh nibfin pause <issue>... [-R OWNER/REPO]
gh nibfin resume <issue>... [-R OWNER/REPO] [--option N | --reply TEXT]
gh nibfin dashboard [--port N] [--no-browser]
```

See the [CLI reference](https://taco3064.github.io/gh-nibfin/cli/) for every flag.

## Documentation

- [Website](https://taco3064.github.io/gh-nibfin/): quick start, how it works, setup and
  the CLI.
- [docs/reference.md](docs/reference.md): how each command behaves, the workflow
  templates, the Dashboard API and Live Worker, building and testing.

## Development

Use Go and Node.js 24.

```sh
(cd dashboard && npm ci && npm run build)   # the Dashboard UI that go build embeds
go build
go test ./...
```
