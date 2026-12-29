<div align="center">

<img src="dashboard/public/checky/a/waving.svg" alt="Checky, the small blue mascot, waving" width="170" />

<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="dashboard/public/checky/logo-white.svg" />
    <img src="dashboard/public/checky/logo-ink.svg" alt="Checky" width="260" />
  </picture>
</h1>

**Checky reads a Git repository and tells you what to fix first.**<br />
Every statement it makes leads back to the lines of code behind it.

[![CI](https://github.com/Project-Checky/Checky/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Project-Checky/Checky/actions/workflows/ci.yml)
[![Demo](https://img.shields.io/badge/demo-try%20it-17222c)](https://project-checky.github.io/Checky/)

[Quick start](#quick-start) ·
[Screenshots](#screenshots) ·
[How it works](#how-it-works) ·
[Dashboard](#dashboard) ·
[Results](#results) ·
[Docs](docs/)

</div>

![The briefing of the day for Artemis: a headline, key figures with sparklines, and what to keep an eye on](docs/screenshots/briefing.png)

Checky started at hackaTUM 2026, as an entry to the CHECK24 challenge "Visualise and judge a codebase".

## What it does

- Every finding leads down to the lines of code behind it, because each note records what it was derived from.
- Most of the 52 thinkers use no model. A model is used only where a deterministic approach cannot do the job,
  and it never decides the order of the findings.
- An analysis of Kafka, Hadoop or Artemis costs 1 to 1.60 USD with the models used here, about 0.02 USD with
  Haiku for every thinker, and nothing with `--llm off`.
- It drafts the architecture decisions that nobody wrote down from the history, and the people who know the code
  confirm or reject them. On Artemis that gave 290 drafts, 285 with a reason that a pull request or issue states.
- `checky watch` picks up new commits, and an open dashboard page shows the new export within 30 seconds.
- Checky, the small blue figure, walks you through a page, tours the tabs and answers questions.

## Screenshots

All of them show the analysis of [Artemis](https://github.com/ls1intum/Artemis) on 29 Nov 2026. You can click through it
in the [demo](https://project-checky.github.io/Checky/). A dashboard started from a checkout shows the analysis in `results/` without a run.

| | |
|---|---|
| **One finding**<br />The statement, the graph behind it, Checky's review, then the lines.<br />![One finding: a cycle of 32 modules with its graph and Checky's review](docs/screenshots/finding.png) | **Findings**<br />Every finding as a dot on the score axis, then the list to fix first.<br />![153 findings placed by score in four bands](docs/screenshots/findings.png) |
| **Map**<br />Modules on a ring, references as chords, cycles marked.<br />![The module graph of client and server as two rings](docs/screenshots/map.png) | **Drift**<br />What differs between two snapshots, and whether it was planned.<br />![The dependencies between modules at every snapshot, with the unusual steps marked](docs/screenshots/drift.png) |
| **Decisions**<br />The decisions found in the history, as an agenda for the team meeting.<br />![The agenda for the team meeting: the decisions found since Friday, each with the reason stated](docs/screenshots/decisions.png) | **Runs and cost**<br />The pipeline of thinkers by level, with the state and cost of every run.<br />![The pipeline as a graph from the first inputs to the topics](docs/screenshots/runs.png) |

A recording of Checky leading from the briefing to a finding:

![Checky greets, leads from the briefing to the finding and opens its graph and its code](docs/checky-leads.gif)

## How it works

Checky is a blackboard. Feeders write observations (commits, pull requests, files). Thinkers derive notes
from them level by level: models of the code, signals, insights, topics. Each note records what it was
derived from, so a click on any finding walks down to the code.

```mermaid
flowchart LR
    S["Sources<br/>git clone, GitHub cache,<br/>scanner reports, questions"] --> E0["E0 observation<br/>commits, pull requests,<br/>files, CI runs"]
    E0 --> E1["E1 model<br/>symbols, imports,<br/>history, API surface"]
    E1 --> E2["E2 signal<br/>metrics, detectors,<br/>finding candidates"]
    E2 --> E3["E3 insight<br/>ranking, drift,<br/>decisions, verdicts"]
    E3 --> E4["E4 topic<br/>briefing, topics,<br/>answers"]
    E4 --> D["Export<br/>results/ and the dashboard"]
```

`bin/checky catalog` lists every thinker with its level and what it reads and writes. `docs/thinkers.md` is
the contract.

## Quick start

The analyses in this repository open in the dashboard without a run and without a key:

```sh
cd dashboard
pnpm install
pnpm dev             # http://localhost:3000, reads ../results
```

To run an analysis yourself, follow [Set up](#set-up), [Get the data](#get-the-data) and
[Run an analysis](#run-an-analysis). The short form, without any model:

```sh
go build -trimpath -o bin/checky ./cmd/checky
export CHECKY_DATA=~/checky-data
git clone https://github.com/apache/kafka.git $CHECKY_DATA/repos/kafka
bin/checky run kafka --llm off
```

## Contents

| Use it | Understand it | Extend it |
|---|---|---|
| [Set up](#set-up) | [How it works](#how-it-works) | [Add a repository](#add-a-repository) |
| [Get the data](#get-the-data) | [Decisions nobody wrote down](#decisions-nobody-wrote-down) | [Add a source](#add-a-source) |
| [Run an analysis](#run-an-analysis) | [Tests that are switched off](#tests-that-are-switched-off) | [Write a plugin](#write-a-plugin) |
| [Keep it up to date](#keep-it-up-to-date) | [Results](#results) | [Add a thinker](#add-a-thinker) |
| [Ask a question](#ask-a-question) | [Bonus comparison](#bonus-comparison) | [Layout](#layout) |
| [Dashboard](#dashboard) | [Public deployment](#public-deployment) | |
| [Demo](#demo) | | |

## Set up

Requirements: [Go](https://go.dev/dl/) 1.27, Git, and Node 22 or newer with pnpm for the dashboard.
The GitHub command line tool `gh` is optional: `checky fetch` uses its login when it has one.

Checky is one program in one file. It needs no C compiler (`CGO_ENABLED=0`) and no runtime. `just build-cli` runs the
build below.

```sh
go build -trimpath -tags grpcnotrace -o bin/checky ./cmd/checky
bin/checky catalog       # the 52 thinkers in run order, and a check that the note kinds form no cycle
go test ./...            # runs every thinker on two small example repositories, no network, no model
```

Commands find the checkout around the folder they run in, so call `bin/checky` from inside it, or set `CHECKY_ROOT`.
Build it again after a change: the dashboard starts the same file. `go run ./cmd/checky` is no replacement in scripts,
because it loses the exit code.

## Get the data

Clones, boards and caches are large and live outside this repository, under `CHECKY_DATA`.

```sh
export CHECKY_DATA=~/checky-data
git clone https://github.com/ls1intum/Artemis.git $CHECKY_DATA/repos/artemis
git clone https://github.com/apache/kafka.git $CHECKY_DATA/repos/kafka
git clone https://github.com/apache/hadoop.git $CHECKY_DATA/repos/hadoop
bin/checky fetch kafka    # pull requests, issues, CI runs, releases, deployments, reviews, discussions -> $CHECKY_DATA/github-cache/kafka
```

`fetch` sends only the public repository name to the GitHub API. Without `gh` and without `GITHUB_TOKEN` the
anonymous rate limit stops it early, and the reviews and discussions of pull requests need a login: without one
the review views stay empty. A run without the cache works: changes then come from the commit messages. The first
fetch of a long history may stop at the hourly limit of GitHub once; the next one asks only what is missing and
what is new. The text of the discussions never reaches the export
([ADR 0255](docs/adr/0255-the-fetch-reads-once-whether-a-merged-pull-request-was-approved.md),
[ADR 0280](docs/adr/0280-reviews-come-from-the-graphql-api-into-a-file-and-a-feeder-of-their-own.md),
[ADR 0313](docs/adr/0313-discussions-get-their-own-file-and-feeder-and-their-text-never-leaves-the-board.md)).

## Run an analysis

```sh
bin/checky run kafka --llm off     # no model: the model thinkers are skipped, everything else runs
bin/checky run kafka --llm fake    # model thinkers answer with the fixed answer each of them builds itself
bin/checky run kafka               # live when a key is set, else off
bin/checky status kafka            # notes per kind on the board. "checky usage": the cost of the models so far
bin/checky doctor kafka            # check that the tables of the board agree. Reads only, code 1 on a broken rule
```

The same for `artemis` and `hadoop`. A run from an empty board takes about one minute per repository on the
development machine (18 cores). A second run does only what has new input. `--only a,b` and `--max-stage N`
run a part. A board of an older version is refused, and so is every board the earlier Python version wrote:
`bin/checky rebuild kafka` sets it aside and starts a new one. That asks every model again.

| Mode | Model thinkers | Use |
|---|---|---|
| `off` | skipped, the run record says so | findings, ranking, drift and briefing without any model |
| `fake` | answer from their own deterministic function | tests, and a full run without a key |
| `live` | call Claude and the decision model Jev | the real analysis, with a budget per provider |

Keys, models, budgets and proxy settings are environment variables. `docs/models.md` lists them. Put them in
a file `.env` in the repository root. It is not checked in and never printed.

| Variable | Meaning | Default |
|---|---|---|
| `CHECKY_DATA` | clones, boards, caches, usage log | `./.checky` |
| `CHECKY_REPOS` | folder with the clones | `$CHECKY_DATA/repos` |
| `CHECKY_BOARDS` | folder with one board file per repository | `$CHECKY_DATA/boards` |
| `CHECKY_RESULTS_DIR` | export folder as an absolute path, also read by the dashboard | `./results` |
| `CHECKY_LOG_FILE` | the log of every command: each round, each run with its full error, each refusal of the write gate, each fetch; rotated at 10 MB, five files kept | `<data dir>/logs/checky.log` |
| `CHECKY_LOG_LEVEL` | the level of that log | `INFO` |
| `CHECKY_ROOT`, `CHECKY_CONFIG` | the checkout, and the folder of the configuration | the checkout around the working folder, `<root>/config` |
| `CHECKY_FEATURES` | the list of features to switch off ([docs/features.md](docs/features.md)) | `<config>/features.yaml` |
| `CHECKY_PLUGINS` | the list of plugins ([docs/plugins.md](docs/plugins.md)) | `<config>/plugins.yaml` |
| `CHECKY_THINKER_TIMEOUT_SECONDS` | seconds one run of a thinker may take; a run past it ends as failed and the round goes on. A thinker can state its own (`Timeout`) | `1800` |
| `CHECKY_LLM_MODE` | `off`, `fake` or `live` | `live` with a key, else `off` |

To leave parts of the analysis out, for example the team analysis, see [docs/features.md](docs/features.md).

## Keep it up to date

```sh
bin/checky watch kafka                        # a round every 60 s, the sources every hour
bin/checky watch kafka hadoop                 # several repositories, one after the other
bin/checky watch kafka --fetch-interval 120   # `git fetch` every two minutes, for a demonstration
bin/checky watch kafka --once                 # one round with a fetch of every source, then end
bin/checky rebuild kafka                      # set the board aside and compute everything again
bin/checky restore kafka                      # list the boards that were set aside
bin/checky restore kafka 20261128T201500Z     # switch back to one of them
bin/checky demo-step artemis-demo             # a demo: the next real commit, then one round
bin/checky demo-reset artemis-demo            # the demo ten commits back, then one round
```

A rebuild keeps the clone, the GitHub cache, the verdicts of reviewers and the usage log, and it deletes
nothing: the board goes to `<data dir>/backup/<repo>/`
([ADR 0293](docs/adr/0293-a-rebuild-sets-the-board-aside-and-a-restore-switches-back.md)).

`checky watch` is `checky run` in a loop: one process, no server and nothing else to install. A round runs every
thinker that has new input and writes the export when something changed. Every new commit on the default branch
asks the model thinkers again, so set `CHECKY_BUDGET_ANTHROPIC_PER_DAY_USD` for a long run.
[`docs/watch.md`](docs/watch.md) has the fetch intervals and the same in containers.

## Ask a question

```sh
bin/checky ask kafka "Which modules depend on each other in a cycle?" --persona engineer --llm fake
```

The question becomes a note, `answer.agent` builds a view from notes on the board, and the export is written
again. `--json` prints what the dashboard reads. `docs/views.md` describes views, queries and answers.
A question never waits for the analysis: it runs beside a round of `checky watch`, `run` or `review`, and
several questions run at once. While another command holds the board (such a round, or another question
that writes the export), the question skips the export. A later export holds the answer; the next round of
the watcher writes one ([ADR 0290](docs/adr/0290-a-question-never-waits-for-the-analysis.md)).
The roles are `cto` and `engineer`; `docs/roles.md` defines them by the questions they ask.

## Decisions nobody wrote down

Most repositories hold no record of their architecture decisions. Checky reads the history, writes a draft for
each decision it finds, and lets the people who know the code confirm or reject it. **`docs/decisions.md` explains
all of it**: the words, how a draft comes to be, what is checked, how to review, the settings, and what it cannot do.

In short:

1. `triage.change` sorts every change with the decision model: architecture decision, feature decision, none,
   unclear.
2. `adr.retro` reads only the changes that may hold an architecture decision, with the texts of their pull
   requests and issues, and writes drafts. A draft says what was decided, which kind of decision it is (structure,
   technology, convention, cross-cutting), the reason a pull request or issue states, and its sources.
3. A program checks each draft against what the model was shown. A draft never causes a rule violation.
4. A person reviews a draft on the page "Decisions", or with `checky review`. A confirmed decision keeps its text
   in every later run and may stand behind a rule. A rejected one is not written again.

Every occasion is asked once, so the first run reads the whole history and later runs only what is new:

```sh
bin/checky run artemis                       # reads what is new, or goes on where the last run stopped
bin/checky review artemis derived-pr-11666 --verdict confirmed --reviewer "Ada Example"
bin/checky apply-reviews artemis             # let rules, drift verdicts and topics follow the verdicts
```

Measured on Artemis (6,292 changes since 2023): the first sort costs 0.18 USD, the drafts 5.65 USD, and they gave
290 drafts, 285 with a reason that a pull request or issue states. A run after that asks nothing.

## Tests that are switched off

`detector.disabled` writes one finding `disabled_tests` per module: how many tests are switched off there, since
which commit, and the text next to each marker (`@Disabled` or `@Ignore` in Java, `it.skip`, `xit`, `describe.skip`
and their relatives in TypeScript). A test that runs under a condition or is off by design does not count.
Measured at the newest snapshots, without models: Artemis 100 tests in 5 findings (98 of them since one commit of
March 2025), Kafka 5 in 3, Hadoop 65 in 14
([ADR 0321](docs/adr/0321-switched-off-tests-are-one-finding-per-module-dated-by-the-commit-that-switched-them-off.md)).

## Dashboard

```sh
cd dashboard
pnpm install
pnpm dev             # http://localhost:3000, reads ../results
pnpm dev:sample      # the same with the sample data in dashboard/sample-results
```

`dashboard/README.md` lists the pages. The dashboard reads only the export. Checky's chat runs `checky ask`.
An open page asks every 30 seconds when the export was written and loads its data again after a change.

### Checky

<img src="dashboard/public/checky/a/happy.svg" alt="Checky, happy" width="90" align="right" />

Checky, the small blue figure, is on every page of the dashboard
([ADR 0261](docs/adr/0261-checky-is-one-companion-in-the-root-layout-and-a-page-offers-him-a-place.md)).
The recording under [Screenshots](#screenshots) shows him at work.

- He greets you on the first page of a visit.
- He walks you through a page. On the briefing, "Walk me through this page" stops at every box of the page
  with one line each. He gets there by pressing the links and the tabs of the page
  ([ADR 0262](docs/adr/0262-checky-leads-by-pressing-the-real-controls-and-a-question-to-him-runs-the-existing-ask-action.md)).
- He answers questions. Click him and type. A view name such as "drift" or "show me the map" takes you
  to that view. Anything else is a question. Its answer opens on his desk: a large sheet over the page,
  with him and the chat on the left and the answer on the right. "Copy link" gives an address that opens
  the same answer, and "History" lists every question
  ([ADR 0320](docs/adr/0320-checky-s-desk-replaces-the-ask-page.md)). A saved question opens its stored
  answer at once.
- "Tour all tabs" is a tour of every tab the repository has data for, with one sentence at each stop.

Every reply says how he knows it: "from the board, no model" or "blocks chosen with a model, facts from the
board" ([ADR 0263](docs/adr/0263-checky-speaks-in-character-lines-and-fact-lines-and-at-most-once-per-page-unasked.md)).
An answer to a typed question takes about 7 seconds and costs about 0.05 USD, measured on Artemis with Opus
at effort `low` ([ADR 0260](docs/adr/0260-the-answer-agent-asks-opus-at-low-effort.md)).

## Demo

The [demo](https://project-checky.github.io/Checky/) is this dashboard with the analysis of Artemis, saved as files on GitHub
Pages. It is read-only: questions show their saved answers and call no model. Every push to `main` publishes it again.
[`demo/README.md`](demo/README.md) says how to build it on your machine.

## Public deployment

https://checky.rocks runs the dashboard for the presentation, behind a login with one password per role (`read`,
`ask`, `admin`). A merge to `main` does not deploy: only a manual run of CI on `main` or `just deploy` does.
[`deploy/README.md`](deploy/README.md) has the limits, the deploy steps, the files on the server and the watcher.

## Results

`checky run` writes `results/<repo>/`: `manifest.json` (snapshots, pairs, runs, tokens and cost, drift totals, and what was
left out of the export), `notes/<kind>.json`, `relations.json`, `attachments/`. `bin/checky export <repo>` writes it again
from the board. It holds what a view reads, not the whole board: see the rules in `docs/adr/0137`.

`results/` is demo data: one analysis per repository, each run on 2026-11-28 in mode `live`. A dashboard that is
started from a checkout shows it without a run. The table counts the current runs, typed questions included.

| Repository | Snapshot before the cutoff (`t0`) | Newest snapshot (`head`) | Snapshots | Runs | Findings at `head` | Tokens in | Tokens out | Cost |
|---|---|---|---|---|---|---|---|---|
| Artemis (`ls1intum/Artemis`) | `93eba08f0530`, 2025-02-28 | `dc9713efd8bf`, 2026-11-28 | 28 | 267 | 154 | 5,314,786 | 366,617 | 0.967 USD |
| Kafka (`apache/kafka`) | `45f932819e9c`, 2025-02-28 | `1eee080cdfbe`, 2026-11-27 | 28 | 234 | 204 | 477,035 | 41,101 | 1.564 USD |
| Hadoop (`apache/hadoop`) | `e5615d89da64`, 2025-02-28 | `429bf2ee95ad`, 2026-11-27 | 27 | 223 | 220 | 372,630 | 33,387 | 1.338 USD |

[`docs/results.md`](docs/results.md) says which models wrote each analysis, what the snapshots are and how the
cost is counted.

## Bonus comparison

For a snapshot pair that spans the cutoff, the bonus page compares change activity before and after
the date. It also compares later changes with a visible AI marker and without a visible marker.
The marker can be an explicit tool credit or a recognised AI bot account in a commit or pull request.
A change without a visible marker may still involve an AI tool.

![Before and after March 2025 on Artemis: changes per month, files per change, changes across modules and changes with a visible AI marker](docs/screenshots/bonus.png)

These measures describe observed differences. They establish no cause. [`docs/bonus.md`](docs/bonus.md) defines
the groups and the comparison of thinly reviewed changes.

## Add a repository

Write `config/repos/<name>.yaml`; `config/repos/hadoop.yaml` is the shortest example and
[`docs/repositories.md`](docs/repositories.md) lists the fields. Then clone it to `$CHECKY_REPOS/<name>`, run
`checky fetch <name>` and `checky run <name>`.

## Add a source

A new source of events is a file and a feeder ([ADR 0242](docs/adr/0242-a-new-source-is-a-file-in-the-cache-folder-and-a-feeder.md)):
whatever knows the events writes JSON lines into a file of its own in the cache folder of the repository
(`$CHECKY_DATA/github-cache/<repo>/`, whole file, then rename), and one feeder reads that file. `checky watch`
runs the feeder in the next round after the file changed. `docs/thinkers.md` has the steps.

## Write a plugin

Plugins add your own findings and metrics without rebuilding Checky. A plugin is a Go program that uses the module in
`sdk/`, plus an entry in `config/plugins.yaml`. See [docs/plugins.md](docs/plugins.md) for the guide and `sdk/examples/todo`
for a complete example. Plugins are not sandboxed, so only use ones you trust.

## Add a thinker

A built-in thinker is one type in a package of `internal/thinkers/`, one line in the list `Thinkers()` of that package,
and one test. It is compiled in. `docs/thinkers.md` is the contract, with a complete example: manifest, frames, run context, the rules of the
write gate, models.

## Layout

| Path | Content |
|---|---|
| `cmd/checky`, `internal/cli` | The program, and every command with its options |
| `internal/board`, `gate`, `runner`, `round` | The board (notes, relations, runs), the write gate, the run loop, and a round with its sources |
| `internal/kind`, `note` | One payload struct per note kind, and what every note has |
| `internal/thinker`, `thinkers`, `catalog` | The contract, the thinkers by topic, and the one list of all of them |
| `sdk`, `internal/plugin` | The Go module for plugins, and the code that runs them |
| `internal/syntax` | The parsers for Java, TypeScript, Go and PHP |
| `internal/llm` | The one door to the models: off, fake, live, budget and usage log |
| `internal/ask`, `review`, `demo`, `quicktext`, `github`, `backup` | What stands behind `ask`, `review`, the demo, `chat` and `explain`, `fetch`, `rebuild` and `restore` |
| `internal/export`, `view`, `retrieve` | The export, view specs and queries, finding notes for a question |
| `config` | `repos/` (one file per repository), `ranking.yaml`, `personas.yaml`, `models.yaml` |
| `dashboard`, `results` | The Next.js dashboard, and the export per repository that it reads |
| `demo` | The scripts that save the dashboard for GitHub Pages |
| `docs` | `thinkers.md`, `plugins.md`, `features.md`, `views.md`, `models.md`, `decisions.md`, `watch.md`, `results.md`, `bonus.md`, `repositories.md`, and one record per decision in `adr/` |
| `testdata` | Two example repositories, and what a run on them must give. The tests stand beside the code |

## License

Checky is free software under the [GNU Affero General Public License v3.0](LICENSE) (`AGPL-3.0-only`). You may run,
study, change and share it. Whoever offers a changed version to users over a network must offer those users its
source code under the same license.
