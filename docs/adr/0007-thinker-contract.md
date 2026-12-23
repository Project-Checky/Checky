# 0007. Thinker contract: pure function, manifest as a class, one module per thinker

## Status
Accepted. Superseded in part by 0355.

## Date
2026-11-28

## Context
Many parts must work together and be built side by side. They need a small, strict contract so that they can talk only through the board.

## Decision
- A thinker gets notes and returns notes and relations. It never writes to the board, knows no other thinker and keeps no state outside the board.
- The manifest is a Python class: `id`, `version`, `type`, `level`, `stage`, `frame`, `consumes`, `produces`, `trigger`, `budget_tokens`. There is no YAML manifest.
- Types: `feeder`, `deterministic`, `decision_model`, `llm`. Feeders have no input notes.
- One module per thinker in `checky/thinkers/`. The runner finds every `Thinker` subclass there. There is no list to edit.
- The thinker works through a run context. It reads only the declared kinds and the board read-only.

## Consequences
- Less code than a YAML manifest. The same checks for cycles and missing writers apply.
- Duplicate ids stop the run. See `docs/thinkers.md`.

## Alternatives rejected
A manifest in YAML, and a central registry list.
