# bazaar

The cases that shop does not have:

- text that is not ASCII in code, file names, commits, authors, pull requests and decisions
- Go and PHP beside Java and TypeScript, and files with syntax errors
- switched-off tests in Java and TypeScript, several per module, nested, with a rewritten marker
- `unstable_dependency` (kern rests on labor), relations between decisions, every place of an AI marker
- merge commits, a mailmap, bots, a rename, a removed decision, light, relative and daily snapshots
- cache rows that the feeders refuse, reviews, discussions, every verdict of the review log, SARIF with a revision

`repo.bundle` has two branches: `main` is the first head, `round2` the second one with three more pull requests.
The files are described in `../README.md`. `cache-round2/` is the cache at the time of the second head.

Runs besides `off` and `fake`:

- `round2`: the board of `fake` after a second round with `main` moved to `round2` and `cache-round2/`. `requests` holds only
  those of the second round.
- `refused`: like `fake`, but the model refuses request 7, 14, 21 and so on. Without attachments and export.
- `resumed`: the board of `refused` after one more round that refuses nothing. `requests` holds only those of that round.

`cycle.file` is the one detector that fires in shop only.
