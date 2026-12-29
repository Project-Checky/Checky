# 0362. What a plugin declares travels in its notes

## Status
Accepted. Refines 0359.

## Date
2026-12-29

## Context
A plugin declares names and a severity for its detectors, and a label for its metrics (0359). The ranking and the dashboard
need them. For Checky's own detectors they come from lists in the code and in `config/ranking.yaml`.

## Decision
- Names and suggested severity are stored in every `finding.candidate` of the plugin, and the names in `finding.ranked` too.
  Metrics already work this way.
- `rank.score` takes the severity from `config/ranking.yaml` first, then from the note, then the default.
- The dashboard uses the names from the note if its own list does not know the detector.
- Plugins get no page or tab of their own. Findings are on the findings page, metrics of a module on its page, and other metrics
  folded under "More metrics" on the page Insights. The page "Runs and cost" has one line per plugin.
- A plugin can have at most 10 detectors and 10 metrics, so one plugin cannot fill the filters and tables.

## Consequences
- No reader needs to know which plugins are installed. Old notes keep their names after a plugin is gone.
- A changed name or severity is a new build of the plugin, so its thinkers run again.
- Built-in detectors keep their lists. They can move to their thinkers when somebody works on them anyway.

## Alternatives rejected
- A page with everything each plugin reported: it repeats the findings page and grows with every plugin. Readers look for a
  module or a problem, not for the plugin that found it.
- A list of declarations in the export that readers join: one more thing that can be missing or out of date.
- Views or components that plugins bring themselves: no plugin needs them yet. If one does, the blocks of `docs/views.md` can
  describe them without running code from the plugin in the browser.
