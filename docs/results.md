# The analyses in this repository

`results/` is demo data: a dashboard that is started from a checkout shows it without a run. The image leaves
the folder out (`.dockerignore`), so the server shows only what its own watcher computed into `/data/results`.

`results/checky` is Checky on its own repository (`config/repos/checky.yaml`), from the time when the core was
Python. The analysis reads Java, TypeScript, Go and PHP, so it holds the code of the dashboard only. A new run reads
the Go code too. The history, the pull requests and the decision records cover the whole repository.

`results/` holds one analysis per repository, each run on 2026-11-28 in mode `live` with the decision model
`jev-1.14.0`. The `model` of each run is in `manifest.json`.

- Artemis ran with `config/models.yaml`: `adr.retro`, `judge.finding`, `topic.cluster` and `briefing.today` with
  `claude-sonnet-5-5`, `answer.agent` with `claude-haiku-5-5`. It holds 292 derived decisions: 287 drafts and 5 that
  a reviewer confirmed. 285 name a reason that a pull request or issue states. `triage.change` sorted all 6,292
  changes for it. It has no scanner findings: the machine of this run has no SARIF file, so `import.scan` reports
  the repository as not analysed by a scanner.
- For Kafka and Hadoop the current runs of `judge.finding`, `topic.cluster`, `briefing.today` and `answer.agent`
  (for Kafka also `adr.retro`) were written by `claude-opus-5-5` (`deploy/models.yaml`). Both analyses are older
  than the record of decisions (`docs/adr/0231` to `0235`, `0266` to `0270`): Kafka holds one decision draft and
  Hadoop none. A new run writes them in the new form.

Artemis has four more snapshots with the full analysis: the commits before and after pull request 13013
(`3c318f8bfe64` and `f159eb7b90e7`), and the relative ones 30 days before the head and the day before it. The other
snapshots are quarter starts and the 13 days before the head, with metrics and drift only. Most of the tokens of
Artemis are the first sort of every change by the decision model, which costs 0.18 USD.

The token use of an analysis is in its `manifest.json`: `usage_analysis` is the sum over the runs the export shows.
`usage`, with `by_thinker` and `by_model`, is everything ever spent on the board, also by runs that a later run
replaced. The boards were run more than once, so the table in the [README](../README.md#results) states the runs that are current, and `usage`
states 8.703 USD (Artemis, of which 6.64 USD built the record of decisions), 2.698 USD (Kafka) and 2.357 USD (Hadoop) in all. Every entry of `runs` has its own tokens, cost
and model. The page "Runs and cost" of the dashboard shows the same numbers, and next to them the source at `head`
in estimated tokens (bytes over four): Checky sends a few percent of what putting every source file into a
model would (`head_source` in the manifest, docs/adr/0264). For Kafka and Hadoop most of the cost are the
judgments and the briefings of the day, written by `claude-opus-5-5`. With Haiku for every thinker an analysis costs
about 0.02 USD (`CHECKY_CLAUDE_MODEL=claude-haiku-5-5`, or the lines in `config/models.yaml`).
