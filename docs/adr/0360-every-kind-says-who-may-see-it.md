# 0360. Every kind says who may see it

## Status
Accepted. Refines 0228 and 0315.

## Date
2026-12-29

## Context
What a kind may be used for was written down in three lists: the export, the search for questions and the views. A plugin
needed a fourth one. A new kind was in none of them, so it was exported and found by questions unless somebody
remembered to add it. No test pointed that out.

## Decision
- `kind.Spec` has an `Audience`: `Public`, `Private` (exported, but not found by questions, models or plugins) or
  `BoardOnly` (never leaves the board).
- It has no default. The program does not start if a kind leaves it out.
- The export, the search, the views and the plugins read it. The lists are gone.
- The export also leaves out the summary of a refused note if its kind is `BoardOnly`.
- A kind that is not registered counts as `BoardOnly`.

## Consequences
- Nothing changes for the existing kinds.
- A test lists all kinds that are not public. Changing one means changing it in two places on purpose.

## Alternatives rejected
- `BoardOnly` as the default: safe, but a kind that is missing in the export looks like a bug.
- Moving the other export rules to the kind as well, such as what small snapshots keep: they are about size, not privacy.
