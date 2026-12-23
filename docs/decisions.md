# Decisions nobody wrote down

Most repositories hold no record of their architecture decisions. The decisions were made all the same: in pull
requests, in issues, in restructurings. Checky reads that history, writes a draft for each decision it finds, and
lets the people who know the code say whether a draft is right.

This page explains the whole of it: the words, how a draft comes to be, how to run it, how to review, where things
are stored, and what it cannot do. The design decisions behind it are the records `docs/adr/0231` to `0235` and
`0266` to `0270`.

## In one minute

1. A cheap model sorts every change of the history: does it make an architecture decision, a feature decision, or
   none?
2. A larger model reads only the changes that may hold an architecture decision, with the text of their pull
   requests and issues, and writes drafts. Each draft says what was decided, why, and where that is written.
3. A program checks every draft against what the model was shown. A draft that cites something it did not see is
   refused.
4. A person confirms or rejects a draft on the page "Decisions". A confirmed decision keeps its text for good.

Nothing is asked twice. The first run reads the whole history, later runs read only what is new.

## Words

| Word | Meaning |
|---|---|
| decision | A note of the kind `adr` on the board: one choice the team made that could have been made otherwise. |
| documented | A decision the team wrote down itself, as a file in the repository. Checky only reads it. |
| derived | A decision Checky wrote from the history. It is a draft: a reasoned guess. |
| confirmed | A derived decision that a person accepted. |
| change | A pull request with its commits, or a lone commit (kind `change`). |
| occasion | One question to the larger model. Either a step or a batch. |
| step | The time between two neighbouring snapshots in which the module graph changed. |
| batch | Up to 20 changes of one quarter. Changes of one module or of one issue stay together. |
| marker | A note that remembers that an occasion was asked and what came of it (kind `adr.occasion`). |
| verdict | What a person says about a draft: confirmed, corrected, rejected, or withdrawn. |

## How a draft comes to be

```mermaid
flowchart LR
  git[feed.git, feed.github] --> change[link.change]
  change --> triage[triage.change]
  drift[drift.diff] --> retro
  triage --> retro[adr.retro]
  docs[feed.docs] --> adr((adr notes))
  retro --> adr
  log[review log] --> reviews[feed.reviews] --> retro
  adr --> relate[relate.adr]
```

Each box is a thinker. A thinker reads notes from the board and writes notes back, and every note records what it
was derived from (`docs/thinkers.md`).

| Thinker | Who works | What it does |
|---|---|---|
| `feed.docs` | no model | Reads decision files in folders named `adr`, `adrs`, `decisions` or `architecture-decisions`. A file the team removed since an earlier snapshot is read too, and marked as removed. |
| `link.change` | no model | Joins commits, pull requests and issues into changes. |
| `triage.change` | decision model (Jev) | Sorts every change from its title and the start of its pull request text: architecture, feature, none, unclear. |
| `adr.retro` | Claude (Sonnet) | Reads the changes sorted as architecture or unclear, and writes the drafts. |
| `feed.reviews` | no model | Reads the verdicts of people from the review log. |
| `relate.adr` | decision model (Jev) | Relates decisions: one supersedes, patches or relates to another, or two drafts state the same decision. |

### Two sorts of occasions

`adr.retro` asks about a **step** when the module graph changed between two snapshots. The model then gets the
20 largest measured differences and up to 8 changes of that time that touch the changed modules. It may return up
to 3 decisions.

It asks about a **batch** for the other changes: up to 20 of one quarter, each with the text of its pull request
and of the issues it links. The changes of one module stay in one batch, and so do changes that link the same
issue. It may return up to 7 decisions. Before the first snapshot there is no module graph, so there every draft
rests on these texts alone.

Of a pull request or an issue the model reads the whole text, without what a template adds: comments, check boxes
and the sections about testing and review. After that the text is cut to 3,000 characters.

The oldest quarter is asked first, and the occasions of one quarter at the same time. Each request also names up to 15 decisions that are already on record for the
same modules or topics: records the team wrote, confirmed decisions and the drafts of earlier occasions. A choice
one of them states gets no second draft. A draft that extends or replaces one of them names it in `continues`,
and `relate.adr` then always asks how the two relate.

A snapshot that moves with the head (30 days back, the day before) is no step. Otherwise the record would shift
with every new commit.

### Architecture or feature

The larger model decides again whether a change holds an architecture decision. A draft must be one of four kinds:

| Kind | What it is about |
|---|---|
| structure | Which modules exist, what they may know of each other, where boundaries lie. |
| technology | A framework, a library, a build or runtime means is chosen or replaced. |
| convention | A rule later code must follow: an API style, a path scheme, a layering. |
| cross-cutting | A property of the whole system: authorisation, persistence, scaling, security. |

A choice that is none of the four is a feature decision. It gets no draft, and it is not dropped silently: the
marker counts it, so the page can say how many changes were checked and what they were.

### What a draft holds

A real draft from Artemis:

| Field | Content |
|---|---|
| `adr_id` | `derived-pr-11666` |
| `title` | Tighten Sentry sampling and privacy handling |
| `kind`, `kind_reason` | cross-cutting: "Controlling what telemetry is collected and scrubbing PII is a system-wide privacy and observability property across client and server." |
| `context` | Many traces collected by the Sentry SDK were noise, and the SDK use needed stricter handling of personally identifiable information. |
| `decision` | The changes suggest that the team decided to apply custom trace sampling on client and server, and later to scrub all Sentry messages, disable the default DSN and disable PII collection. |
| `reason` | PR #11666 states many traces were noise and that filtering keeps the data relevant. PR #12357 states PII must be handled with the utmost care to prevent exposure in error reports. |
| `alternatives` | empty: no pull request discusses another option |
| `consequences` | Noisy transactions such as GET /api/core/public/time are filtered out of Sentry. Both changes touched `client-core` and `core`. |
| `date` | 2026-01-12, the merge date of the first change it cites |
| `signals` | `moved_graph`: false, `build_files`: false |
| `confidence` | 0.9 |

The id names the first change a draft cites. So the same decision has the same id in every later run, and a
verdict on it holds.

### What the program checks, without a model

A draft is a guess, so everything around it is checked by code:

- **Sources.** A draft can cite only notes that were sent to the model. The answer format lists their ids, and no
  other id is possible.
- **References.** Every pull request, issue and commit in the text must be one of those notes. A name of a class,
  file or module must stand in them, word for word. For a decision the text of a pull request counts for that.
- **Reason.** A reason is accepted only when a change, pull request or issue is named that states it. A reason
  without such a source is refused. No source, no reason: the field stays empty.
- **Kind.** A draft of the kind structure whose changes moved no module is marked as unsure.
- **Confidence.** It is computed from the sources, no model states it: 0.4 for a draft that passed the checks,
  plus 0.3 when its reason is stated by a source, plus 0.2 when it rests on two changes or more, plus 0.1 when a
  measured difference of the module graph backs it.

When a check fails, the model is asked once more with the reason. What fails again is recorded as refused and
shown on the page "Runs and cost".

A derived decision never causes a rule violation. Only a documented or a confirmed one can stand behind a rule.

## Run it

Set up the repository as `README.md` describes ("Get the data", "Add a repository"). Then:

```sh
bin/checky fetch artemis             # pull requests and issues: the drafts rest on their texts
bin/checky run artemis --llm off     # no model, no cost: checks the configuration
bin/checky run artemis               # with models, when the keys are set
```

One run of `adr.retro` may use 5,000,000 tokens, enough for the whole history of Artemis since 2023. When they are used
up the run ends as `partial` and the next run goes on where it stopped. That is the normal way, not an error. For a
longer history, set `CHECKY_ADR_BUDGET_TOKENS`, or a smaller number to spread the cost over several runs.

What it cost on Artemis (6,292 changes since 2023, measured on 2026-11-28):

| Step | Result | Cost | Time |
|---|---|---|---|
| `triage.change`, every change | 859 architecture, 1,233 feature, 4,168 none, 32 unclear | 0.18 USD | 19 min |
| `adr.retro`, 891 changes in 61 occasions | 290 drafts, 285 with a stated reason | 5.65 USD | 23 min |
| `relate.adr` | 396 relations, 5 pairs that state the same decision | 0.04 USD | 3 min |
| a run after that | asks nothing, keeps every draft | 0 | under 1 s |

Later runs read only new changes and new steps. `bin/checky usage` shows what was spent and what is left.

## Review a draft

A draft becomes worth something when a person who knows the code looks at it. On the page "Decisions" every
derived decision has one row: your name, one optional note, and the buttons.

| Button | Verdict | What happens |
|---|---|---|
| Confirm, no note | confirmed | The decision is accepted as it stands. |
| Confirm, with a note | corrected | The decision is accepted, and your note is kept as the reason in your words, next to the text of the model. |
| Reject | rejected | The decision is taken off the time line and listed under "Rejected". With a note, the note is the comment. |
| Not architecture | rejected, ground `not_architecture` | As Reject. It also records that the first sort was wrong: the choice is a feature decision. |
| Take back | withdrawn | The earlier verdicts on this decision no longer hold. |

The same on the command line:

```sh
bin/checky review artemis derived-pr-11666 --verdict confirmed --reviewer "Ada Example"
bin/checky review artemis derived-pr-11666 --verdict corrected --reviewer "Ada Example" --reason "Support asked for it after an incident."
bin/checky review artemis derived-pr-11666 --verdict rejected --reviewer "Ada Example" --comment "Only a clean-up."
bin/checky review artemis derived-pr-11666 --verdict rejected --reviewer "Ada Example" --ground not_architecture
bin/checky review artemis derived-pr-11666 --verdict withdrawn --reviewer "Ada Example"
```

### What a verdict changes

- A **confirmed** decision is frozen. It keeps the text the reviewer saw in every later run, whatever a model
  would write now, and no model is asked about it again. It may stand behind a rule (`adr: derived-pr-11666` in a
  rule of the repo file).
- A **rejected** decision is not written again.
- To get a new draft for a confirmed decision, take the verdict back.

### When the rest of the analysis follows

A verdict is shown at once and calls no model, so a reviewer can go through many drafts in a row. What depends on
decisions (rule checks, drift verdicts, judgments, topics) does not run with it. Until it has, the page warns:
"3 reviewed decisions are not applied to the rest of the analysis yet."

It follows in one of these ways:

- the button "Apply now" in that warning,
- `bin/checky apply-reviews artemis`,
- the next `bin/checky run artemis`,
- `checky watch`, with the next commit of the repository. While verdicts wait and nothing new was committed, the
  watcher leaves these thinkers alone.

`CHECKY_REVIEW_APPLY=now` brings the earlier behaviour back: every verdict runs the rest at once, which takes
minutes and calls models.

### Who may review

Without a login everyone who can open the dashboard may. With the login of the public deployment only an admin
may. The name is free text: nobody checks who it is, so a reader weighs a verdict by its name.

## The page "Decisions"

- **What was checked:** how many changes were sorted, how many stand behind a decision, how many are feature
  decisions, per year, and which steps were read.
- **A time strip** with three lanes: reviewed, reason stated, guesses. It zooms and scrolls.
- **The list, by year.** First the decisions that are documented, confirmed, or drafts with a stated reason. A
  draft without a stated reason is a guess and sits in a fold: the history shows that something changed, not why.
  A reviewer who knows the reason can confirm it with a note.
- **Same decision.** A draft that restates another decision is folded into it.
- **Rejected:** a list with who rejected and why.
- **Search and sort** over title, decision, reason and pull request number.

## Where things are stored

| What | Where |
|---|---|
| Decisions, markers, sorts, verdicts as notes | the board, `$CHECKY_DATA/boards/<repo>.sqlite`: kinds `adr`, `adr.occasion`, `adr.coverage`, `change.triage`, `adr.review` |
| The verdicts of people | the review log, `$CHECKY_DATA/reviews/<repo>.jsonl` |
| What the dashboard reads | the export, `results/<repo>/notes/adr.json` and `manifest.json` |

The review log is the one thing no run can make again. It is append-only: one line per verdict, with the name,
the time, the note, and the decision as the reviewer saw it. The last line about a decision holds, the earlier
ones are its history. Delete the data folder and the verdicts are gone, so back the file up.

The board remembers how far the analysis has followed the log (`reviews_followed`, a line number). The export
states what waits in `reviews` of `manifest.json`.

## Settings

| Setting | Meaning | Default |
|---|---|---|
| `CHECKY_ADR_BUDGET_TOKENS`, or the limit `adr_budget_tokens` of a repo | tokens one run of `adr.retro` may use | 5,000,000 |
| limit `adr_ask` | `false`: `adr.retro` keeps what it has and asks no new occasion | `true` |
| limit `relate_max_pairs` | pairs of decisions `relate.adr` asks about | 1,000 |
| `CHECKY_REVIEW_APPLY`, or the limit `review_apply` | when the analysis follows a verdict: `later` or `now` | `later` |
| `CHECKY_REVIEW_USAGE_LOG`, `CHECKY_REVIEW_BUDGET_ANTHROPIC_PER_DAY_USD`, `CHECKY_REVIEW_BUDGET_TYPESAFE_PER_DAY_USD` | a usage log and a budget per day of their own for what follows a verdict | the general ones |
| `claude_models` in `config/models.yaml` | the model of `adr.retro` | `claude-sonnet-5-5` |

Limits go under `limits:` in `config/repos/<repo>.yaml`. Keys, budgets and all other variables: `docs/models.md`.

## What it cannot do

- **A draft is a guess.** It says what the pull requests say. A decision made in a meeting and never written into
  a pull request shows as a draft without a reason, or not at all.
- **Nobody has read all drafts.** Of the 290 drafts of Artemis, people confirmed five. How many a reviewer would
  keep is not known.
- **The first sort is not measured.** There is no labelled set that says how often `triage.change` is right. The
  button "Not architecture" collects that over time.
- **Only the configured history is read.** Changes before `history_since` of the repo file are not sorted. For
  Artemis that is everything before 2023.
- **The sections left out of a pull request text are found by their heading.** The words fit the template of
  Artemis ("Steps for Testing", "Testserver States", "Screenshots"). A repository with other headings sends more
  text than needed.
- **A batch may give at most 7 decisions.** On Artemis four of five full batches gave exactly 7, so some may be cut.
- **An unconfirmed draft can change.** When the thinker gets a new version or another model, every occasion is
  asked again, and a model may then word a decision differently or leave it out. A confirmed decision does not
  change.
- **Between a verdict and "Apply now" the page is in between.** The decision shows as reviewed, while a rule behind
  it is not checked yet. The warning says so.
- **The page is large for a long history.** With 290 decisions the page of Artemis is about 9 MB.

## Where to read on

- Code: `adr_retro.go`, `triage_change.go` and `relate_adr.go` in `internal/thinkers/decisions/`,
  `internal/thinkers/docscan/feed_docs.go`, `internal/thinkers/feeds/feed_reviews.go`, `internal/reviews/` (the review
  log) and `internal/review/` (the commands). Each thinker starts with a description.
- Records: 0231 (one draft per decision), 0232 (Sonnet), 0234 (review), 0235 (removed files, same decision),
  0266 (markers and budget), 0267 (first sort), 0268 (steps, batches, kinds), 0342 (whole text, known decisions), 0269 (same decision, years),
  0270 (the analysis follows a verdict later).
- Page: `dashboard/src/app/[repo]/adrs/page.tsx`, described in `dashboard/README.md`.
