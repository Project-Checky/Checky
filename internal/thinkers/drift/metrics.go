package drift

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/hotspot"
)

// A module metric counts when it changed by drift_module_metric_min_relative. A repository grows over time, so a count
// (lines, functions plus decision points) must also have moved that much against the repository: as the module's share of
// the total of all modules, and fan-in and fan-out as a share of the other modules. A module that grew as fast as the
// repository shows no drift. Instability is a ratio and is compared when defined at both snapshots.

// metricLabels are the names of the metrics in a text.
var metricLabels = map[string]string{
	"repo.modules": "Modules", "repo.module_edges": "Module edges", "repo.cross_module_refs": "References between modules",
	"repo.cycle_count": "Module cycles", "repo.file_cycle_count": "File cycles", "repo.resolution_rate": "Resolution rate",
	"repo.files": "Files", "repo.loc": "Lines of code", "module.fan_in": "Fan-in", "module.fan_out": "Fan-out",
	"module.instability": "Instability", "module.loc": "Lines of code", "module.files": "Files",
	"module.complexity": "Functions plus decision points", "module.churn_12m": "Commits in twelve months",
}

func labelOf(metric string, details kind.MetricDetails) string {
	if label, known := metricLabels[metric]; known {
		return label
	}
	return cmp.Or(details.Label, metric)
}

// compared reports whether a metric gets items of its own. repo.modules is written from the graphs with the module names.
// module.in_cycle is covered by the cycle items. module.files says what module.loc says. module.churn_12m is activity, not
// structure: where the work moved shows in the hotspot items.
func compared(metric string, details kind.MetricDetails) bool {
	return !details.NotCompared && !slices.Contains([]string{"repo.modules", "module.in_cycle", "module.files", "module.churn_12m"}, metric)
}

// isRatio reports whether the values of the modules do not add up, so none has a share of their sum.
func isRatio(metric string, details kind.MetricDetails) bool {
	return details.Ratio || metric == "module.instability"
}

// rising says what a higher value of the metric means: kind.Worse, kind.Better or kind.Neutral.
func rising(metric string, details kind.MetricDetails) string {
	if slices.Contains([]string{"repo.cycle_count", "repo.file_cycle_count", "module.fan_out"}, metric) {
		return kind.Worse
	}
	return cmp.Or(details.Rising, kind.Neutral)
}

// moduleSet names the modules that exist at one snapshot only, all in one item.
func (d comparison) moduleSet() []item {
	added, removed := missingIn(d.older.modules, d.newer.modules), missingIn(d.newer.modules, d.older.modules)
	if len(added) == 0 && len(removed) == 0 {
		return nil
	}
	before, after := len(d.older.modules), len(d.newer.modules)
	var counts, names []string
	for _, moved := range []struct {
		modules []string
		word    string
	}{{added, "added"}, {removed, "removed"}} {
		if count := len(moved.modules); count > 0 {
			counts = append(counts, fmt.Sprintf("%d %s", count, moved.word))
			names = append(names, fmt.Sprintf("%d %s (%s)", count, moved.word, listing(moved.modules)))
		}
	}
	return []item{{
		DriftItem: kind.DriftItem{
			Type: kind.DriftMetricDelta, Title: fmt.Sprintf("Modules went from %d to %d: %s", before, after, strings.Join(counts, ", ")),
			Direction: kind.Neutral, Magnitude: share(float64(len(added)+len(removed)), float64(max(before, after))),
			Measures: kind.DriftMeasures{
				Metric: "repo.modules", Before: kind.Some(float64(before)), After: kind.Some(float64(after)),
				Delta: kind.Some(float64(after - before)), Relative: rounded(relativeChange(float64(before), float64(after))),
				AddedModules: added, RemovedModules: removed,
			},
		},
		summary: fmt.Sprintf("%s the number of modules went from %d to %d: %s.", d.between, before, after, strings.Join(names, ", ")),
		sources: d.graphs(),
	}}
}

// missingIn returns the modules of all that are not in some, sorted.
func missingIn(some, all map[string]int) []string {
	missing := []string{}
	for module := range all {
		if _, known := some[module]; !known {
			missing = append(missing, module)
		}
	}
	slices.Sort(missing)
	return missing
}

// relativeChange returns the change as a part of the earlier value, nil when that is 0.
func relativeChange(before, after float64) *float64 {
	if before == 0 {
		return nil
	}
	return new((after - before) / math.Abs(before))
}

func rounded(relative *float64) kind.Optional[float64] {
	if relative == nil {
		return kind.Null[float64]()
	}
	return kind.Some(textutil.Round(*relative, 4))
}

// delta is a metric with a value at both snapshots.
type delta struct {
	metric, module string // module is "" for a metric of the repository
	before, after  float64
	details        kind.MetricDetails // of the later note
	sources        []string
}

func deltaOf(metric, module string, first, second thinker.Note[kind.MetricValue]) (delta, bool) {
	if first.Payload.Value == nil || second.Payload.Value == nil {
		return delta{}, false
	}
	return delta{metric, module, *first.Payload.Value, *second.Payload.Value, second.Payload.Details, []string{first.ID, second.ID}}, true
}

// item returns the item for the change. more ends the summary.
func (c delta) item(between string, magnitude float64, more string) item {
	label, moved := labelOf(c.metric, c.details), moreOrLess(c.before, c.after, "rose", "fell")
	of := ""
	var modules []string
	if c.module != "" {
		of, modules = " of "+c.module, []string{c.module}
	}
	direction := kind.Neutral
	switch rising(c.metric, c.details) {
	case kind.Worse:
		direction = moreOrLess(c.before, c.after, kind.Worse, kind.Better)
	case kind.Better:
		direction = moreOrLess(c.before, c.after, kind.Better, kind.Worse)
	}
	percent := ""
	relative := relativeChange(c.before, c.after)
	if relative != nil {
		percent = fmt.Sprintf(" (%+.0f%%)", *relative*100)
	}
	change := fmt.Sprintf("%s from %s to %s", moved, number(c.before), number(c.after))
	return item{
		DriftItem: kind.DriftItem{
			Type: kind.DriftMetricDelta, Title: fmt.Sprintf("%s%s %s", label, of, change), Modules: modules, Direction: direction,
			Magnitude: magnitude,
			Measures: kind.DriftMeasures{
				Metric: c.metric, Before: kind.Some(c.before), After: kind.Some(c.after),
				Delta: kind.Some(textutil.Round(c.after-c.before, 6)), Relative: rounded(relative),
			},
		},
		summary: fmt.Sprintf("%s %s%s %s%s%s.", between, lowerFirst(label), of, change, percent, more), sources: c.sources,
	}
}

// lowerFirst fits a label into a sentence. A label that starts with an abbreviation, such as API, stays as it is.
func lowerFirst(label string) string {
	runes := []rune(label)
	if len(runes) == 0 || len(runes) > 1 && unicode.IsUpper(runes[1]) {
		return label
	}
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

// repoMetrics compares the metrics of the repository. cycles are the items about cycles: a cycle count that fell because
// cycles merged is no improvement.
func (d comparison) repoMetrics(cycles []item) []item {
	var out []item
	for _, metric := range slices.Sorted(maps.Keys(d.older.repo)) {
		later, both := d.newer.repo[metric]
		if !both || !compared(metric, later.Payload.Details) {
			continue
		}
		change, measured := deltaOf(metric, "", d.older.repo[metric], later)
		if !measured || change.before == change.after {
			continue
		}
		magnitude := 1.0
		if relative := relativeChange(change.before, change.after); relative != nil {
			magnitude = min(1, math.Abs(*relative))
		}
		more, neutral := "", false
		if metric == "repo.cycle_count" {
			more, neutral = topology(cycles, change.after < change.before)
		}
		i := change.item(d.between, magnitude, more)
		if neutral {
			i.Direction = kind.Neutral
		}
		out = append(out, i)
	}
	return out
}

// topology says that cycles merged or split, which moves their count without a better or worse graph.
func topology(cycles []item, fell bool) (text string, moved bool) {
	types := make(map[string]bool)
	for _, c := range cycles {
		types[c.Type] = true
	}
	var actions []string
	if types[kind.DriftCycleMerged] {
		actions = append(actions, "merging")
	}
	if types[kind.DriftCycleSplit] {
		actions = append(actions, "splitting")
	}
	switch {
	case len(actions) == 0:
		return "", false
	case types[kind.DriftCycleMerged] && len(types) == 1 && fell:
		return " because module cycles merged", true
	default:
		return ", with module cycles " + strings.Join(actions, " and "), true
	}
}

// moduleMetrics compares the metrics of the modules that have them at both snapshots.
func (d comparison) moduleMetrics() []item {
	before, after := d.older.totals(), d.newer.totals()
	var out []item
	for _, of := range slices.SortedFunc(maps.Keys(d.older.byModule), metricOf.compare) {
		second, both := d.newer.byModule[of]
		if !both || !compared(of.metric, second.Payload.Details) {
			continue
		}
		first := d.older.byModule[of]
		change, measured := deltaOf(of.metric, of.module, first, second)
		if !measured {
			continue
		}
		defined, stillDefined := isDefined(first), isDefined(second)
		switch {
		case defined != stillDefined:
			out = append(out, d.definition(change, stillDefined))
		case !defined || change.before == change.after || !d.movedClearly(relativeChange(change.before, change.after)):
		case change.details.Ratio: // of a plugin, on any scale, so only the relative change says how much it moved
			moved := 1.0
			if relative := relativeChange(change.before, change.after); relative != nil {
				moved = min(1, math.Abs(*relative))
			}
			out = append(out, change.item(d.between, moved*d.shareOfCode(of.module), ""))
		case of.metric == "module.instability": // already relative to the module: weighted with its share of the code
			out = append(out, change.item(d.between, math.Abs(change.after-change.before)*d.shareOfCode(of.module), ""))
		default:
			if i := d.againstRepo(change, before[of.metric], after[of.metric]); i != nil {
				out = append(out, *i)
			}
		}
	}
	return out
}

func isDefined(n thinker.Note[kind.MetricValue]) bool {
	return n.Payload.Details.Defined == nil || *n.Payload.Details.Defined
}

// movedClearly reports whether a relative change is large enough. A value that was 0 has none, and always counts.
func (d comparison) movedClearly(relative *float64) bool {
	return relative == nil || math.Abs(*relative) >= d.thresholds.DriftModuleMetricMinRelative
}

// totals returns the sum of every metric over all modules.
func (s *side) totals() map[string]float64 {
	totals := make(map[string]float64)
	for of, n := range s.byModule {
		// a sum of ratios says nothing, and with fractions it would depend on the order of the map
		if n.Payload.Value != nil && !isRatio(of.metric, n.Payload.Details) {
			totals[of.metric] += *n.Payload.Value
		}
	}
	return totals
}

// definition says that a ratio became defined or undefined, which is no change of a number.
func (d comparison) definition(change delta, defined bool) item {
	before, after, state := kind.Some(change.before), kind.Null[float64](), "undefined"
	if defined {
		before, after, state = kind.Null[float64](), kind.Some(change.after), "defined"
	}
	label := labelOf(change.metric, change.details)
	return item{
		DriftItem: kind.DriftItem{
			Type: kind.DriftMetricDelta, Title: fmt.Sprintf("%s of %s became %s", label, change.module, state),
			Modules: []string{change.module}, Direction: kind.Neutral,
			Measures: kind.DriftMeasures{
				Metric: change.metric, Before: before, After: after, Delta: kind.Null[float64](), Relative: kind.Null[float64](),
			},
		},
		summary: fmt.Sprintf("%s %s of %s became %s.", d.between, lowerFirst(label), change.module, state), sources: change.sources,
	}
}

// shareOfCode returns the part of a module in the code of the later snapshot. Without any code all modules weigh the same.
func (d comparison) shareOfCode(module string) float64 {
	code := 0
	for _, loc := range d.newer.modules {
		code += loc
	}
	if code == 0 {
		return share(1, float64(len(d.newer.modules)))
	}
	return share(float64(d.newer.modules[module]), float64(code))
}

// againstRepo returns the item for a count that also moved against the repository, else nil. The totals are those of all
// modules.
func (d comparison) againstRepo(change delta, totalBefore, totalAfter float64) *item {
	of := "of the total of all modules"
	edges := change.metric == "module.fan_in" || change.metric == "module.fan_out"
	if edges {
		totalBefore, totalAfter, of = float64(len(d.older.modules)-1), float64(len(d.newer.modules)-1), "of the other modules"
	}
	if totalBefore <= 0 || totalAfter <= 0 {
		return nil
	}
	before, after := change.before/totalBefore, change.after/totalAfter
	if (after-before)*(change.after-change.before) <= 0 {
		return nil // the module moved with the repository, or less
	}
	if before != 0 && math.Abs(after/before-1) < d.thresholds.DriftModuleMetricMinRelative {
		return nil
	}
	magnitude := math.Abs(after - before)
	if edges { // these count module edges, so they weigh like the edges they stand for
		magnitude = share(math.Abs(change.after-change.before), laterOr(len(d.newer.weights), len(d.older.weights)))
	}
	i := change.item(d.between, min(1, magnitude),
		fmt.Sprintf(", from %s%% to %s%% %s", textutil.Percent(before, 1), textutil.Percent(after, 1), of))
	i.Measures.ShareBefore, i.Measures.ShareAfter = new(textutil.Round(before, 4)), new(textutil.Round(after, 4))
	return &i
}

// hotspots finds the files that became hotspots.
func (d comparison) hotspots(layout *config.Layout) []item {
	first, second := d.older.hotspots, d.newer.hotspots
	if first == nil || second == nil {
		return nil
	}
	hot := hotspot.Top(second.rows, d.thresholds.HotspotPercentile)
	var out []item
	for _, file := range slices.Sorted(maps.Keys(hot)) {
		before, known := first.rows[file]
		after := second.rows[file]
		if !known || after-before < d.thresholds.DriftHotspotMinRise {
			continue
		}
		var modules []string
		if module, _ := layout.Module(file); module != "" {
			modules = []string{module}
		}
		i := item{
			DriftItem: kind.DriftItem{
				Type: kind.DriftHotspotEmerging, Title: "Emerging hotspot: " + path.Base(file), Modules: modules, Direction: kind.Worse,
				Magnitude: share(after-before, float64(len(hot))),
				Measures:  kind.DriftMeasures{Path: file, Before: kind.Some(before), After: kind.Some(after)},
			},
			sources: []string{first.note, second.note}, file: file,
		}
		commits := ""
		// the commits behind the value, when the tables are there: in a quiet repository one commit can make a hotspot
		if was, is, known := d.commits(file); known {
			i.Measures.CommitsBefore, i.Measures.CommitsAfter = &was, &is
			commits = fmt.Sprintf(", with %s in the twelve months before the later snapshot and %d before the earlier one",
				textutil.Count(is, "commit"), was)
		}
		i.summary = fmt.Sprintf("%s %s became a hotspot: its hotspot value rose from %s to %s%s.",
			d.between, file, number(before), number(after), commits)
		out = append(out, i)
	}
	return out
}

// commits returns the commits to a file in the twelve months before each snapshot.
func (d comparison) commits(file string) (before, after int, known bool) {
	if d.older.churn == nil || d.newer.churn == nil {
		return 0, 0, false
	}
	was, knownBefore := d.older.churn.rows[file]
	is, knownAfter := d.newer.churn.rows[file]
	return int(was), int(is), knownBefore && knownAfter
}
