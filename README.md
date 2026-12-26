<p align="center">
  <img src="assets/nibfin-logo.png" alt="Nibfin" width="360">
</p>

<h1 align="center">gh nibfin</h1>

<p align="center">The GitHub CLI extension of Nibfin: set up your station, set up repositories and watch delivery.</p>

<p align="center">
  <a href="https://github.com/taco3064/nibfin-core">Core</a> ·
  <a href="https://github.com/taco3064/gh-nibfin"><b>gh nibfin</b></a> ·
  <a href="https://github.com/taco3064/nibfin-e2e">e2e</a> ·
  <a href="https://github.com/taco3064/nibfin-plugin">Plus</a> ·
  <a href="https://nibfin.com/">Website</a> ·
  <a href="https://claude.ai/directory/nibfin">Claude connector</a>
</p>

<p align="center">
  <a href="https://mcptry.com/servers/io.github.taco3064/nibfin"><img src="https://mcptry.com/badge/io.github.taco3064/nibfin" alt="mcptry"></a>
  <a href="https://scorecard.dev/viewer/?uri=github.com/taco3064/gh-nibfin"><img src="https://api.scorecard.dev/projects/github.com/taco3064/gh-nibfin/badge" alt="OpenSSF Scorecard"></a>
</p>

## Nibfin

Nibfin delivers software from a Proposal without anyone watching: it opens Issues for
the rules, designs and builds each change, reviews and merges it, and checks the result
end to end against the Proposal. All state lives in Git and GitHub.
The [Nibfin connector](https://claude.ai/directory/nibfin) lets people plan work and follow delivery from Claude.

| Repository | Role |
| --- | --- |
| [nibfin-core](https://github.com/taco3064/nibfin-core) | Delivery engine: the Scope, Shape, Deliver and Accept roles, the stages, the Nibfin Worker, Nibfin MCP, the Claude Code plugins and the Job image |
| [gh-nibfin](https://github.com/taco3064/gh-nibfin) | `gh nibfin`, the GitHub CLI extension: stations, repository setup, status and the Dashboard; also the docs website |
| [nibfin-e2e](https://github.com/taco3064/nibfin-e2e) | End-to-end acceptance of Core and gh nibfin against the Proposal |
| [nibfin-plugin](https://github.com/taco3064/nibfin-plugin) | Nibfin Plus, the optional App that files alerts, upgrades and errors as Issues |

## This repository

`gh nibfin` is how people use Nibfin. It is a GitHub CLI extension that sets up the
station that runs the agents, prepares a repository for Nibfin, pauses and resumes
Issues, and opens the Dashboard to watch delivery. It also builds the website and
its Live page.

## Documentation

Usage, setup and how Nibfin works are on the [website](https://nibfin.com/).
Details for contributors, such as each command's exact behaviour and the Dashboard API,
are in [docs/reference.md](docs/reference.md).

## License

[FSL-1.1-ALv2](LICENSE.md): free to use, change and share for any purpose except
offering a competing commercial product or service. Each version becomes Apache 2.0
two years after its release.
