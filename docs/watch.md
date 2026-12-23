# Keep an analysis up to date

`checky watch` is `checky run` in a loop: one process, no server and nothing else to install
([ADR 0238](adr/0238-checky-watch-is-checky-run-in-a-loop.md)). A round runs every thinker that has new
input and writes the export when something changed. The sources are fetched at the start and then at most
once per interval: `git fetch` on the clone every `--fetch-interval` seconds, `checky fetch` every
`--github-interval` seconds, both 3600 by default, and the reviews and discussions every `--review-interval` seconds (one day)
([ADR 0239](adr/0239-the-sources-are-fetched-at-most-once-per-fetch-interval.md)). A new commit on the
default branch gives a new `head` snapshot, and every model thinker asks again for it (about 0.25 USD per
repository in the three analyses here), so set `CHECKY_BUDGET_ANTHROPIC_PER_DAY_USD` for a long run. A clone that is
missing is made from GitHub first. Without a network the rounds go on with the last state. Stop with Ctrl+C.
To feed another source, see "Add a source" in the [README](../README.md#add-a-source).

The same in containers, with the dashboard on http://127.0.0.1:3000 (`deploy/compose.local.yaml`):

```sh
CHECKY_WATCH=kafka docker compose -f deploy/compose.local.yaml up --build
```

It keeps its data in `CHECKY_DATA` (default `./.checky`), reads keys from `./.env` and runs without models
unless `CHECKY_LLM_MODE=live` is set: the image uses the Opus models of `deploy/models.yaml`. `deploy/smoke.sh`
starts this stack on the example repository `testdata/shop` and checks that a new commit reaches the dashboard.
CI runs it.
