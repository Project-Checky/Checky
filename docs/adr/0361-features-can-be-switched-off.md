# 0361. Features can be switched off

## Status
Accepted

## Date
2026-12-29

## Context
Checky always runs all 52 thinkers. Some installations do not want all of it, for example the team analysis for privacy or
the model judgments for cost. Thinkers build on each other, so a list of 52 switches would be hard to use: without
`feed.git`, 38 others stop.

## Decision
- `internal/catalog/features.go` groups 36 thinkers into 12 features. The other 16 are the core and always run.
- `features.yaml` lists what is off, plugins included. Without the file everything runs. An unknown name is an error,
  because a typing error would otherwise leave a feature on without anybody noticing.
- The thinkers are removed before the runner, the export and `checky catalog` see them. None of these had to change.
- If a feature needs another one that is off, it goes off as a whole. Without this, `team` would still read comments and call
  a model although nobody could see the result.
- Reviews and comments are not downloaded if nobody reads them. They are fetched right away when a feature comes back.
- A round with other thinkers than the last one always writes the export and holds nothing back for reviews. Otherwise the
  results of a feature could stay visible after it was switched off.
- The export lists what is off, so a page can say so instead of asking for another run.

## Consequences
- Switching something off does not delete anything. `docs/features.md` says how to do that.
- Readers of a feature get different input, so model thinkers may ask again once.
- A new thinker belongs to the core until somebody adds it to a feature.

## Alternatives rejected
- One switch per thinker: admins would need to know how the thinkers depend on each other. `checky run --only` stays for that.
- A setting per repository: can be added later. Nobody has asked for it yet.
- A switch in the dashboard: needs permissions and a way to write the configuration. The runs page shows the state for now.
