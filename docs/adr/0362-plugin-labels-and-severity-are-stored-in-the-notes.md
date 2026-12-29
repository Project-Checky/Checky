# 0362. Plugin labels and severity are stored in the notes

## Status
Accepted. Refines 0359.

## Date
2026-12-29

## Context
Plugins declare names and a severity for their detectors, and a label for their metrics (0359). The ranking and the
dashboard need them. For built-in detectors they are in the code and in `config/ranking.yaml`.

## Decision
- Every `finding.candidate` of a plugin contains the names and the suggested severity. `finding.ranked` contains the names.
  Metrics already work this way.
- `rank.score` uses the severity from `config/ranking.yaml`, then the one in the note, then the default.
- The dashboard uses the names from the note for detectors that are not in its own list.
- Plugins do not get their own page or tab. Findings are on the findings page, module metrics on the page of the module, and
  other metrics under "More metrics" on the page "Insights". "Runs and cost" has one line per plugin.
- A plugin can have at most 10 detectors and 10 metrics, to keep filters and tables short.

## Consequences
- The ranking and the dashboard do not need to know which plugins are installed.
- Changing a name or severity means a new build of the plugin, so its thinkers run again.
- Built-in detectors keep their lists for now.

## Alternatives rejected
- A page with all results per plugin: it repeats the findings page and gets longer with every plugin.
- A separate list of names in the export: one more file that can be missing or out of date.
- Custom views from plugins: no plugin needs them yet. If one does, it could use the blocks from `docs/views.md`, so no
  plugin code has to run in the browser.
