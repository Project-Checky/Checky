# 0324. Checky explains a box from the notes behind it

## Status

Accepted. Changes 0305 for a drop and a notice: the answer may use the sources of the box, not the box text
alone. The short line of a tour stop and of "Walk me through this page" stays as 0305 says. Extends 0302 (he
stands at the card that carries the mark). Keeps 0290 (the command reads no board).
Refined by 0358 (a finding page has boxes now).

## Date

2026-11-29

## Context

A drop on a box and the notice "Heads up" only read out what the box shows. The product owner: "that is not
useful yet, it just reads out what is there. When I drop Checky on something, the AI must look at more
information and at the sources, to explain what this is about." The notice also walked to the row of key
figures and stood over another card than the one it named, and the chat was about the whole row.

## Decision

- A box names the notes behind it with `data-checky-sources`: note ids, alone or with one part
  (`<facts>#bug-reports` is one measured fact, `<facts>#pr:14808` every fact about one pull request,
  `<briefing>#structure` one tile). The key figures, the topic rows, "Look first", the hero and "Within the
  usual range" set it. For every other box the browser collects the sources of the boxes inside it, the note of
  the page, and the notes its links lead to.
- The explain route reads these notes from the export on the server (`lib/explainSources.ts`) and writes a
  bounded context: per note its kind, its summary and a fixed list of content fields; for a measured fact its
  sentence, its usual value and its items; plus one level of what a source was built from (the issue behind an
  item, the judgment of a finding). Names of people are taken out.
- The browser cannot make the server read other data: at most 12 sources per request, each must be a note id of
  that repository that this login may see, at most 16 notes are described, and the context has at most 6,000
  characters.
- `checky explain` takes `--mode drop|notice`, `--context` and `--said`. These modes have their own prompt:
  three or four short sentences on what this is about, why it matters here, what stands out with concrete items
  (issue and pull request numbers, modules, counts) and where to look first. Every claim must follow from the
  box text or the sources. The command still reads no board.
- Under the answer the chat shows up to three sources as plain links: the page on GitHub when the item has one,
  else the note page. The ones he named come first.
- The notice walks to the card or row that carries the mark, and the chat is about that card. Its sentence
  shows at once; the answer from the sources follows. It is asked when he picks the box, so it is usually there
  at the click.
- Without a model line (models off, a failure, a limit, more than 13 s) the server builds the answer from the
  same sources: the measured sentence, its usual value and its two newest items, with the same links.
- The cache key holds the mode, the context and what he said already. The limits per login and for all logins
  and the slots stay.

## Consequences

- Measured on Artemis, 30-day comparison, model of `box.explain` (Claude Opus 5.5, effort low): 3.3 to 3.9 s
  from the drop to the answer in the chat, about 0.015 USD per new answer (about 2,900 tokens in, 150 out).
  Later visitors get it from the cache. Without a model the answer comes in about 0.2 s.
- A box whose sources are not in the export gets the short line of 0305.
- The answer of a model can still stretch a source. The prompt forbids it; nothing checks it.
- A finding page has no boxes, so there is nothing to drop him on there.
