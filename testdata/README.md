# Reference data

What Checky writes for two example repositories, and vectors for single functions. The tests compare against it. The
first recording comes from the version of Checky that was written in Python, so the tests also show that nothing
changed since. "Recording again" says how to replace it.

- `shop/`: the small Java and TypeScript shop with every source switched on.
- `bazaar/`: what shop does not have, see its README.
- `vectors/`: input and result of single functions.
- `cli/`: what every command prints, writes and returns, see its README.
- `config/`: the ranking, the personas and the models of the recordings. It is a copy of `config/` from the day they were
  made, so tuning a weight there breaks no test.

## Files of an example

- `repo.bundle`: the repository. `git clone -b main repo.bundle <CHECKY_REPOS>/<name>`.
- `config.yaml`: the repo file. `CHECKY_REPOS` is the folder of the clone, `CHECKY_FIXTURE_CACHE` the cache folder. The
  ranking, the personas and the models come from `testdata/config/`, so a change there changes the results.
- `cache/`: the GitHub cache, the review log (`review-log.jsonl`) and the scanner reports.
- `golden/catalog.json`: the output of `checky catalog --pipeline`.
- `golden/<run>/`: one run. `off` and `fake` are full rounds with that model mode.

Every golden file is gzipped JSON lines. Keys are sorted, except in `requests`.

| File | One line is | Sorted by |
| --- | --- | --- |
| `notes` | a note as the export writes it, without `recorded_at`, with `attachment_hash`. Also notes that are no longer current | id |
| `attachments` | `hash` and `attachment` | hash |
| `relations` | a relation, and in `stated_by` the thinker and frame of every current run that states it | from, to, type, selector |
| `current` | thinker, frame and the ids of its current output | thinker, frame |
| `runs` | a run: status, counts, rejections, `seq` (order of the runs), first line of the error | thinker, frame, seq |
| `requests` | a model request in the order of the calls. The keys of `schema` and `questions` are in the order sent | seq |
| `frames` | the frames of the analysis | as resolved |
| `export` | a file of the export: `path` and `text`, unzipped when it is a `.gz` | path |

`<round 1>` and `<round 2>` stand for times of the run, `<code>` for the hash of the exporter. Compare exports as JSON
values. The canonical JSON behind every id is the one of `internal/canon`, not the original one of Python.

## Recording again

When a change is meant to alter what the thinkers write, or what a command prints, record it and read the diff before you
commit it. The files are zipped, so look at the failing tests first: they name every difference.

    CGO_ENABLED=0 go test ./internal/recordedtest -run TestTheCatalogWritesTheRecordedRounds -update   # shop/golden, bazaar/golden
    CGO_ENABLED=0 go test ./internal/cli -run TestTranscripts -update                                # cli/, after the first one

The first command writes every golden file anew. Two things then differ from the first recording without a change in
Checky: `relations` holds only what a current run states, and numbers in `export` have no `.0`. The second command
changes only the steps in which a test finds a difference. The vectors have no such command. `views.json` and
`retrieve.json` name notes of the `fake` rounds, so an id that changed there has to be changed by hand.

## Vectors

- `canonical.json`: canonical text and hashes of values, ids of notes.
- `text.json`: splitting, trimming, cutting, case, number to text, rounding, sums. `in` of a number is its shortest text.
- `glob.json`: patterns of the repo file. A pattern and a path that are not in `matches` do not match. `layouts` has module,
  group, role and language of the files of both examples.
- `claims.json`: the checks of model texts against evidence. `pack` names an entry of `packs`. `out` is the problem, or null.
  Positions in `named_pull_requests` and `quantities` count characters, not bytes.
- `schemas.json`: answer schemas as a thinker states them and as they go to the Claude API, or the error.
- `answers.json`: checks of model answers. `usage.json`: lines of the usage log, sums of logs, costs of calls.
- `views.json`: views and what is wrong with them. `validate` has specs with their problems and the notes they name, `bind`
  the same specs with a scope and a cutoff, `queries` the ids a query gives, on the boards of the `fake` rounds. The keys of
  a spec keep their order, because it decides the order of the problems. `catalogue` and `kinds` are texts of the prompt.
- `retrieve.json`: the ids a search finds on the same boards, in their order.
