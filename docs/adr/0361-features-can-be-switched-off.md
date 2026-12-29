# 0361. Features can be switched off

## Status
Accepted

## Date
2026-12-29

## Context
Checky always runs all 52 thinkers. Some teams may not want all of them, for example no team analysis for privacy reasons or
no model judgments to save money. Thinkers depend on each other, so 52 switches would be hard to use. Without `feed.git`,
38 others cannot run.

## Decision
- `internal/catalog/features.go` groups 36 thinkers into 12 features. The other 16 are the core and always run.
- `features.yaml` lists what is off, plugins included. Without the file everything runs. An unknown name is an error,
  because nobody would notice that a feature with a typo is still on.
- The thinkers are removed before the runner, the export and `checky catalog` get the list.
- If a feature needs another one that is off, it is switched off too. Otherwise `team` would still read comments and call a
  model without showing a result.
- Reviews and comments are not downloaded if no feature needs them. They are downloaded right away when one is switched on.
- If the list of thinkers changed since the last round, the export is always written and nothing waits for reviewed
  decisions. Otherwise old results could stay visible.
- The export lists what is off, so a page can say so instead of asking for another run.

## Consequences
- Switching something off does not delete anything. `docs/features.md` says how to do that.
- Other thinkers get different input, so some may call a model again once.
- A new thinker belongs to the core until somebody adds it to a feature.

## Alternatives rejected
- One switch per thinker: admins would need to know how the thinkers depend on each other. `checky run --only` stays for that.
- A setting per repository: can be added later. Nobody has asked for it yet.
- A switch in the dashboard: needs permissions and a way to write the configuration. The runs page shows the state for now.
