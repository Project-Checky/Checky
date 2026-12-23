# Views, queries and answers

A view is what a reader sees: a title and a list of blocks. Each block names a component and
what it shows. A view never holds a number, a graph or code. It names notes and board queries,
and the dashboard fetches the content from the exported board. So a view cannot state a wrong
fact. It can only choose badly.

The Go side is `internal/view` (catalogue, check, query), `internal/retrieve` (finding notes for a
question), `internal/thinkers/answer` (the thinker `answer.agent`) and `internal/ask`.
The dashboard implements the same queries in TypeScript. This file is the contract between both.

## View spec

```json
{
  "title": "Coupling between the modules",
  "blocks": [
    { "component": "FindingList", "notes": ["n_a1", "n_b7", "n_c3"] },
    { "component": "Chart", "mark": "line",
      "query": { "kind": "metric.value", "where": { "metric": "module.instability" },
                 "from": "2025-03-01", "to": "2026-11-28" },
      "x": "valid_from", "y": "value", "color": "subject.ref" },
    { "component": "Table",
      "query": { "kind": "drift.item", "where": { "subject": "module:exam" } },
      "columns": ["summary", "valid_from"] },
    { "component": "MascotCallout", "note": "n_a1" }
  ]
}
```

- `title`: text, required.
- `blocks`: list of blocks, required. A block is an object with `component` and the props of that component.
- Other keys are refused, on the spec and on every block.
- Blocks nest through `Stack` and `Tabs`. The top level is depth 1. Depth 4 is refused.

## Components

Domain components know what a finding, a module or a decision is.

| Component | Props | Shows |
|---|---|---|
| `FindingList` | `notes`: ids of `finding.ranked` notes, at least one | The findings in the listed order, each with measurements, judgment and the way to its code. |
| `ModuleMap` | `snapshot`?: snapshot label. `highlight`?: module names | The modules and their dependencies at one snapshot. Default: the last snapshot. |
| `GraphFocus` | `module`: module name. `snapshot`?: snapshot label | One module, the modules it uses and the modules that use it. |
| `DiffGraph` | `pair`?: pair label | What changed in the module graph between two snapshots. Default: the last entry of `pairs` in `manifest.json`, which spans from the first to the last snapshot. |
| `AdrTimeline` | `notes`?: ids of `adr` notes | Decisions in order of time. An unbounded timeline can omit the list to show every current `adr` note. A timeline with a scope or cutoff needs matching IDs and omits violations. |
| `CodeExcerpt` | `note`: id of a `code.span` note | The lines of that note. |
| `MascotCallout` | `note`: any note id. `text`?: text | The mascot points at the note. Without `text` it says the summary of the note. |

Generic components take a query and a mapping of fields.

| Component | Props | Shows |
|---|---|---|
| `Table` | `query`. `columns`: fields, at least one. `rows`?: a list. `prepare`?. `show`?: `{ field: "bar" \| "badge" \| "delta" }`. `title`?: text | One row per note, or with `rows` one row per entry of that list. `show` draws a column as a bar beside its number, a pill, or a change with its arrow. A column that is empty in every row is left out. |
| `Chart` | `query`. `mark`: `"line"` or `"bar"`. `x`: field. `y`: field or a list of fields. `color`?: field. `rows`?: a list. `prepare`?. `title`?: text | One mark per note, or with `rows` one per entry. `color` splits them into series. A list in `y` gives one small chart per field, side by side, at most six. |
| `Cards` | `query`. `label`: field. `value`?, `compare`?, `text`?: field. `rows`?: a list. `prepare`?. `title`?: text | One tile per note or per entry, at most eight: a name, a large value and a sentence. With `compare` the tile shows the change of the value against that number. |
| `Compare` | `query`. `label`, `from`, `to`: field. `rows`?: a list. `prepare`?. `title`?: text | Before and after, one line per note or per entry, at most twenty: the two numbers as points on a track from zero, and the change as a percentage. |
| `Graph` | `query` | The notes as nodes. The edges are the relations in `relations.json` whose two ends are both among these notes. |
| `Timeline` | `query`. `at`: field that holds a time | The notes on a time axis. |
| `Text` | `text`. `notes`?: note ids | A short text. See "Text" below. |
| `Stack` | `blocks`: blocks | Blocks below each other. |
| `Columns` | `blocks`: blocks | Two or three small blocks side by side; below each other where the board is narrow. |
| `Section` | `title`: text. `blocks`: blocks | A heading above blocks that belong together. The heading is checked like a tab title. |
| `Tabs` | `tabs`: list of `{ "title": text, "blocks": blocks }`, at least one | Blocks behind tabs. |

A snapshot label and a pair label are the `label` values in `manifest.json` (`snapshots`, `pairs`),
for example `t0`, `head`, `t0..head`. A module name is the `ref` of a subject of type `module`.
`ModuleMap` and `GraphFocus` take only a key snapshot, `DiffGraph` only a key pair (`"key": true` in
`manifest.json`): only these have a module graph in the export.

## Queries

```
query = { "kind": kind, "where"?: { field: value }, "from"?: date, "to"?: date, "frame"?: frame, "limit"?: n }
```

A query returns notes. Apply the steps in this order:

1. `kind`: take the current notes of this kind. In the export these are the notes in
   `notes/<kind>.json` with `"current": true`. The file can also hold a replaced note
   (`"current": false`) that an exported note still points to, for example a stale answer.
   A query never returns those. A kind that is not exported cannot be queried (the check refuses
   it), because the dashboard would see only a part of its notes.
   The export leaves some notes of exported kinds out, by the rules in
   `internal/export/rules.go` and `internal/export/policy.go` (docs/adr/0137): detail of light snapshots and steps, the detail of
   findings further down at an earlier key snapshot, code spans of drift items, and drift items
   beyond the largest per type. A query on the export returns what the export holds, and an
   envelope (`"payload_omitted": true`) is never returned. `not_exported` in `manifest.json` counts
   per kind and frame what is missing, so a view can say so.
2. `frame`: keep the notes whose `frame` is this frame. The value is a frame key (`repo`,
   `snap:<sha12>`, `pair:<sha12>..<sha12>`) or a label (`repo`, `t0`, `head`, `t0..head`). A label
   is translated through `manifest.json`: the entry of `snapshots` or `pairs` with this `label`
   gives the key in its field `frame`. Without `frame` the notes of all frames stay, so a query
   over a kind that exists per snapshot returns every snapshot.
3. `where`: every entry must match. The value of an entry is text, a number, `true`, `false` or
   `null`. Take the value of the field (see "Fields"). When it is a list, the entry matches if one
   element equals the value. Otherwise it matches if the field value equals the value. Equality
   is strict: `1` equals `1.0`, `true` does not equal `1`, `"1"` does not equal `1`. A missing
   field has the value `null`.
4. `from`, `to`: bounds on `valid_from`, both inclusive. Each is `YYYY-MM-DD` or
   `YYYY-MM-DDTHH:MM:SSZ`. Compare text, on as many characters as the bound has:
   `valid_from.slice(0, from.length) >= from` and `valid_from.slice(0, to.length) <= to`.
   So a day as `to` includes the whole day.
5. Sort by `valid_from`, then by `id`, both as plain text, ascending.
6. `limit`: keep the first `n` notes. `n` is a whole number from 1.

Other keys are refused.

## Fields

`where`, `columns`, `x`, `y`, `color` and `at` name fields.

| Field | Value |
|---|---|
| `summary`, `valid_from`, `status`, `id` | The text of the note field. |
| `level` | 0 to 4. |
| `confidence` | A number or `null`. |
| `subject` | The list of the subjects as `"type:ref"`, for example `["module:exam"]`. |
| `subject.ref` | The list of the `ref` values, for example `["exam"]`. |
| any other name | A field of the payload. A dot goes into a nested object: `factors.severity`. When a step is missing or is not an object, the value is `null`. A path does not go into lists. |
| `payload.<name>` | The same, for a payload field that has the name of a base field: `payload.confidence` of a `judgment`. |

A component that shows a field whose value is a list joins the elements with `, ` in a `Table`.
`Chart` and `Timeline` take the first element.

### Prepare

`prepare` names steps that shape the rows of a `Table`, `Chart`, `Cards` or `Compare` (docs/adr/0352). The
view names the steps and the dashboard computes them (`prepareRows` in `dashboard/src/lib/viewQuery.ts`), so
a number on the board is still never one a model wrote. The steps run in this order:

```
prepare = { "filter"?: { field: value }, "derive"?: [{ "name": new, "op": op, "of": [a, b] }],
            "group"?: { "by": field, "agg": [{ "name": new, "op": agg, "field"?: field }] },
            "sort"?: { "by": field, "dir"?: "asc" | "desc" }, "limit"?: n }
```

1. `filter`: keep the rows where every entry matches. A plain value must be equal, a list must hold the
   value, and `{ "gt" | "gte" | "lt" | "lte" | "ne": number }` compares.
2. `derive`: a new field per row from two fields: `diff` a - b, `sum` a + b, `ratio` a / b, `pct_change`
   (a - b) / |b|. A division by zero gives no value. A `pct_change` reads as a signed percentage, a `ratio`
   from 0 to 1 as a percentage.
3. `group`: one row per value of `by`, with `count`, `sum`, `mean`, `median`, `min` or `max` of a field.
   After a group the rows have only `by` and the new fields.
4. `sort`: by one field, numbers by size and text by letters. A row without the value comes last.
5. `limit`: the first `n` rows.

The check refuses a step that names a field the rows do not have. A caption says "selected by Checky" when
a filter, a group or a limit left rows out.

### Rows from a list

Many notes hold their data as a list inside one payload, for example the `signals` of `team.harmony` or
`mix.rows` of `work.facts` (docs/adr/0345). `rows` names such a list by its payload path. The block then
draws one row per entry, over all notes of the query, and `columns`, `x`, `y`, `color`, `label`, `value` and
`text` name fields of an entry, dotted for nested values (`latest.value`). An entry that is a plain value is
the row `{ "value": v }`. `rows` may also name an object: one row per key, `{ "key": k, ...fields }` when
the value is an object and `{ "key": k, "value": v }` otherwise.

A column, an axis or a colour is one value. The check refuses a field that holds a list of entries or an
object and names the fields of an entry in the error. A view written before this rule still draws: such a
cell says how many entries it holds and never prints JSON.

A number reads as the reader expects it: a field whose name has `share` or `ratio` and a value from 0 to 1
is a percentage, one with `minutes` a time. The `unit` or `id` of the same entry says so too for the fields
`value`, `latest` and `baseline`.

`title` is the heading of a block, checked like a tab title. Without it the block shows the name of the list
or of the component.

## What the check refuses

`validate_view(spec, board, frames=None)` returns a list of error texts, each with the path of
the block, for example `blocks[1].query.where: nope is not a field of metric.value`. An empty
list means the spec is valid.

- an unknown component, an unknown prop, a missing required prop, a prop of the wrong shape
- a note id that is not a current note on the board, or a note of the wrong kind for the prop
- a module name that is the subject of no current note
- a kind that is not registered or not exported
- a kind that holds what readers asked: `question`, `answer`, `persona`. They are not queryable (docs/adr/0298)
- a field that is neither a base field, nor a field named in the payload schema of the kind,
  nor a path that at least one current note of the kind has (payload schemas allow extra fields)
- a `from` or `to` that is not a date, a `limit` below 1, an unknown query key
- with `frames`: a snapshot label, a pair label or a frame that the repository does not have, and a
  snapshot or pair of a graph component that is not a key frame
- a query filter `where.id` that is not a current note (the filter names that note, see "Answers")
- nesting deeper than 3
- a text, a title or a tab title that breaks the rule below

## Text

The agent selects, it does not calculate. A `Text` and the `text` of a `MascotCallout` may name:

- a number with two or more digits only when the same number occurs in the summary, the payload,
  the subject or the locator of a note the block lists (`notes`, or `note` of the callout).
  Digits inside a word, an id or a hash are not numbers. `0.75` and `0.750` are the same number.
- a pull request number (`#123`), a commit hash and a back-ticked name only when those notes have
  them, by type: "PR #123" must be a pull request of the notes, "#123" a pull request or an issue.
  This is the typed reference check of the write gate (`check_references`, docs/adr/0180).
- file paths, lines and code symbols only when supported by the listed notes. A cited line
  needs a covering range (`check_code_mentions`, docs/adr/0211).

Single digits are not checked. The same rule holds for every heading (docs/adr/0184): the `title`
against the notes the whole view names, a tab title against the notes its blocks name. The question
counts for the headings too, so a heading may repeat a number the question names
(`validate_view(..., context=[question])`). Code citations still need a listed note.

## Answers

An answer is a note of kind `answer` (E4) with the payload
`{ question, title, blocks, persona, intent, model, input_key }`. `title` and `blocks` are the view spec.
`input_key` is a hash of the thinker, its version, the models in use and the question. No view reads it.

An answer with `error` and empty `blocks` says that no view could be built for the question: a model
refused, stopped at `max_tokens`, or the view failed the check twice. Its title is "No answer could be
built for this question". A view shows it as a short notice, "No answer yet" with the reason from
`error`, and renders no block and no broken view. It has no `relates_to` relation. It goes stale like
any answer, through the candidates it was derived from (`derived_from`). Then a saved question is
asked again in the next run of the analysis (docs/adr/0182). A question that is not saved keeps the
error answer until its login asks again (docs/adr/0295). The note ID includes a hash of the
candidate IDs, so a repeated refusal with new candidates has its own sources (docs/adr/0215).

Relations of an answer:

| Type | To | Meaning |
|---|---|---|
| `answers` | the question note | which question it answers |
| `relates_to` | every note the spec names by id, also through a query filter `where.id` | what it shows |
| `derived_from` | the question and the same notes | where it comes from |

A relation belongs to the last run that stated it, and a view follows only relations of current runs.
An answer that `answer.agent` keeps carries its relations into the new run, so they stay current.

Queries are not part of the relations. A query block reads the board when it is rendered, so it
is always up to date. An answer is **fresh** while every note it shows is current and, for a question
with a cutoff, each graph label still points to its recorded frame (docs/adr/0214). When one of
the notes is replaced or a graph label moves, the answer is **stale**, and the next run of
`answer.agent` rebuilds it for a saved question. A typed question keeps its stale answer until its login
asks again (docs/adr/0295).
The old answer stays on the board but is not current any more. When the notes it shows are current
again, it is kept again and no model is asked. In the export an answer is stale
when a note it names has `"current": false`. The ask page links to replaced evidence, including
literal query IDs, and marks historical finding rows. If an export moves a graph label before
the answer is checked again, the block still uses its recorded frame. It shows a notice if that
frame is no longer a key snapshot or pair in the export.

An answer is kept or reused only when the same version of the thinker wrote it with the same models
(`input_key`). After a switch from `fake` to `live`, or to another model, every saved question is answered
again, and every typed question when its login asks again.

How `answer.agent` works, for every question without a fresh answer, newest question first:

1. One call to Jev: the intent (`briefing`, `findings`, `module`, `drift`, `decisions`, `history`,
   `other`), the persona when the question has none, and for up to 5 fresh answers to similar
   questions whether one already fits. Above a probability of 0.8 that answer is reused: a new
   answer note for the new question with the same title and blocks and `model` `"reused"`.
2. Otherwise retrieval collects up to 40 candidate notes (`retrieve.find`, plus up to 10 of the
   newest notes of the kinds the intent is about).
3. One call to Claude returns the view spec. It may only name candidate ids.
4. The spec is bound to the question and checked (docs/adr/0183). The scope goes into every query
   as `where.subject`. For `to`, the earlier of the query bound and `as_of` wins. A date counts
   through the last instant of that UTC day. A named note outside the scope or after
   `as_of` is an error, and so is a graph component without a snapshot that ends at `as_of` or
   before. With a module scope `GraphFocus` shows that module, `ModuleMap` highlights only it, and
   `DiffGraph` is refused. With a scope or cutoff, `AdrTimeline` needs explicit IDs and the
   dashboard omits violations. If a named decision exists and the timeline is empty, the dashboard
   says no decision matches the view. A reused spec is bound and checked the same way; when it fails, a new
   view is built. On errors the model gets the list once. A second failure, or a refusal of a model,
   is recorded as a rejection in the run and as an answer with `error` (see above). The other
   questions are still answered.

Retrieval (`retrieve.Find`) uses no model and no embeddings. The order is fixed: notes whose
subject is a module, file, persona, decision or rule named in the question, then full-text hits
on the summaries, then notes one or two relations away. Inside each group: relevance at `as_of`,
then the newer note, then the id. Exact matches put ranked findings first, newest snapshot and best rank first.

## `checky ask`

```
bin/checky ask <repo> "<text>" [--persona cto|engineer] [--scope module:exam]
                  [--as-of 2025-03-01] [--save] [--json] [--llm off|fake|live] [--board FILE] [--no-export]
```

The command writes the question as a note of kind `question` (thinker `ask.cli`, `valid_from` is
the time of asking), runs `answer.agent`, writes the export again unless `--no-export`, and prints.
The command requires an existing board with a completed analysis of this repository. It reads that
analysis's recorded frames and waits for any other writer of the board to finish. If the analysis
did not list the answer thinker, ask adds it to the recorded list. Exit code 3 means
the analysis is missing. An invalid date exits with code 2 before writing. Exit code 0 also covers
a question that was recorded but could not be answered. The output's `error` says why.

Current notes are the output of the last run per thinker. So every run of `ask.cli` keeps the
questions typed before: its output is the earlier typed questions plus the new one.

With `--json` the output on stdout is exactly one JSON object:

```json
{
  "question": { "id": "n_...", "kind": "question", "payload": { "text": "...", "persona": "", "scope": "",
                "as_of": null, "intent": "question", "saved": false }, "...": "the other note fields" },
  "answer": { "id": "n_...", "kind": "answer", "payload": { "question": "n_...", "title": "...",
              "blocks": [], "persona": "cto", "intent": "findings", "model": "..." } },
  "notes": [ { "id": "n_...", "kind": "finding.ranked", "...": "every note the answer names, in export form" } ],
  "relations": [ { "from": "n_...", "to": "n_...", "type": "answers", "selector": "", "confidence": null } ],
  "error": null,
  "usage": { "input_tokens": 0, "output_tokens": 0, "cost_usd": 0.0 }
}
```

`answer` is `null` when there is no answer. `notes` are the targets of the `relates_to` relations.
`relations` are all relations that start at the answer. `usage` is the sum over the runs of
`answer.agent` in this call. Notes have the form of `notes/<kind>.json` in the export, without
the field `current`: every note in this output is current.

## Saved questions

A saved question is a `question` note with `saved: true`. It comes from the list `questions` in
the repo configuration (written by `feed.config`), or from `checky ask --save`.

A run of the analysis answers a saved question again whenever its answer is stale, whichever of the
two sources wrote it. A question that is not saved keeps its current answer, also a stale one, until
its login asks again. The analysis answers it only when it has no answer at all, and then once
(docs/adr/0295).

- A question from the configuration is current while it is in the list. `feed.config` writes the
  whole list in every run of it. A question that is taken out of the list drops out, with its answer.
- A typed question is current because every run of `ask.cli` keeps the questions typed before.
  No command removes a typed question.

A stale answer to a saved question is rebuilt in the next run of the analysis. A fresh answer is kept and
costs no model call.
