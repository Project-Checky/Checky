# 0360. Every kind says who may see it

## Status
Accepted. Refines 0228 and 0315.

## Date
2026-12-29

## Context
The export, the search for questions and the views each had their own list of kinds they must not show. Plugins needed a
fourth one. A new kind was in none of these lists, so it was exported and found by questions until somebody noticed.

## Decision
- `kind.Spec` has an `Audience`: `Public`, `Private` (exported, but not found by questions, models or plugins) or
  `BoardOnly` (never leaves the board).
- It has no default. The program does not start if a kind leaves it out.
- The export, the search, the views and the plugins use it instead of their own lists.
- The export also leaves out the summary of a refused note if its kind is `BoardOnly`.
- A kind that is not registered counts as `BoardOnly`.

## Consequences
- Nothing changes for the existing kinds.
- A test also lists the kinds that are not public, so nobody changes one by accident.

## Alternatives rejected
- `BoardOnly` as the default: safe, but a kind missing from the export would look like a bug.
- Moving the other export rules to the kind as well: they are about size, not privacy.
