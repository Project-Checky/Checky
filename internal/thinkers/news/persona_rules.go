package news

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// The lights of a module.
const (
	lightGreen = "green"
	lightAmber = "amber"
	lightRed   = "red"
)

// The verdicts of a trend besides better and worse.
const trendSteady = "steady"

// briefingRules are the fixed functions of a briefing with their numbers.
type briefingRules struct {
	config.BriefingRules
}

func newBriefingRules(numbers config.BriefingRules) briefingRules { return briefingRules{numbers} }

func (r briefingRules) alarms(n rankedFinding) bool {
	return slices.Contains(r.AlarmDetectors, n.Payload.Detector)
}

func (r briefingRules) countAlarms(ranked []rankedFinding) int {
	alarms := 0
	for _, n := range ranked {
		if r.alarms(n) {
			alarms++
		}
	}
	return alarms
}

// earlierFindings are the findings of the previous key snapshot.
type earlierFindings struct {
	label  string
	ranked []rankedFinding
}

// mood returns the mood and its reason. The first match wins:
//   - calm: no finding
//   - happy: fewer findings of the alarm detectors than at the previous key snapshot, and no module cycle that it did not have
//   - alarmed: a finding of an alarm detector is among the first alarm_top
//   - attentive: anything else
//
// before is nil without a previous key snapshot.
func (r briefingRules) mood(ranked []rankedFinding, before *earlierFindings) (mood, reason string) {
	if len(ranked) == 0 {
		return kind.MoodCalm, "No finding at this snapshot."
	}
	if before != nil {
		now, then := r.countAlarms(ranked), r.countAlarms(before.ranked)
		if now < then && !hasNewCycle(ranked, before.ranked) {
			return kind.MoodHappy, fmt.Sprintf(
				"%d findings about rules and module cycles, down from %d at %s, and no new module cycle.", now, then, before.label)
		}
	}
	if top := r.countAlarms(ranked[:min(r.AlarmTop, len(ranked))]); top > 0 {
		return kind.MoodAlarmed, fmt.Sprintf("%d of the first %d findings are rule violations or module cycles.", top, r.AlarmTop)
	}
	return kind.MoodAttentive, fmt.Sprintf("%d findings, none about rules or module cycles among the first %d.", len(ranked), r.AlarmTop)
}

func hasNewCycle(now, before []rankedFinding) bool {
	known := make(map[string]bool)
	for _, n := range before {
		if n.Payload.Detector == kind.DetectorModuleCycle {
			known[n.Payload.FindingKey] = true
		}
	}
	return slices.ContainsFunc(now, func(n rankedFinding) bool {
		return n.Payload.Detector == kind.DetectorModuleCycle && !known[n.Payload.FindingKey]
	})
}

// lights returns one light per module: the modules of the snapshot plus every module a finding names. It is red when the
// module has a finding of an alarm detector or one in the top share of the ranking, amber for any other finding, green
// without one. A finding that names more than a share of all modules counts as amber. One that names at most two modules
// always counts as local.
func (r briefingRules) lights(modules []string, ranked []rankedFinding) []kind.ModuleLight {
	top := int(math.Ceil(r.RedTopShare * float64(len(ranked))))
	named := make([][]string, len(ranked))
	for i, n := range ranked {
		named[i] = sortedSet(n.Refs("module"))
		modules = append(modules, named[i]...)
	}
	modules = sortedSet(modules)
	wide := max(2, r.RedMaxModuleShare*float64(len(modules)))
	lights := make([]kind.ModuleLight, len(modules))
	at := make(map[string]*kind.ModuleLight, len(modules))
	for i, module := range modules {
		lights[i] = kind.ModuleLight{Module: module, Light: lightGreen}
		at[module] = &lights[i]
	}
	for i, n := range ranked {
		for _, module := range named[i] {
			light := at[module]
			light.Findings++
			if light.Light == lightGreen {
				light.Light = lightAmber
			}
			if float64(len(named[i])) > wide {
				continue
			}
			if n.Payload.Rank <= top {
				light.InTop++
				light.Light = lightRed
			}
			if r.alarms(n) {
				light.AlarmFindings++
				light.Light = lightRed
			}
		}
	}
	return lights
}

// repoMetrics are values by the key of the snapshot and the metric.
type repoMetrics map[string]map[string]thinker.Note[kind.MetricValue]

func (m repoMetrics) value(f *note.Frame, metric string) *float64 {
	if f == nil {
		return nil
	}
	return m[f.Key][metric].Payload.Value
}

// readTrendMetrics reads the repo metrics of every snapshot up to this one. A snapshot counted back from the head is no point
// of the series of another snapshot: the briefing of the day draws those.
func readTrendMetrics(ctx context.Context, rc *thinker.Run) (repoMetrics, error) {
	var frames []string
	for _, f := range rc.Snapshots() {
		if f.Key == rc.Frame.Key {
			frames = append(frames, f.Key)
			break
		}
		if !f.Relative {
			frames = append(frames, f.Key)
		}
	}
	wanted := make(map[string]bool)
	for _, metric := range trendMetrics {
		wanted[metric] = true
	}
	for _, size := range rc.Repo.Ranking.Briefing.TrendRelativeTo {
		wanted[size] = true
	}
	about := aboutRepo(rc)
	notes, err := rc.Board.Notes(ctx, board.Query{Kind: "metric.value", Frames: frames, Subject: &about})
	if err != nil {
		return nil, err
	}
	metrics := make(repoMetrics)
	for _, n := range notes {
		metric, err := thinker.As[kind.MetricValue](n)
		if err != nil {
			return nil, err
		}
		if metric.Payload.Scope != "repo" || !wanted[metric.Payload.Metric] {
			continue
		}
		if metrics[n.Frame] == nil {
			metrics[n.Frame] = make(map[string]thinker.Note[kind.MetricValue])
		}
		metrics[n.Frame][metric.Payload.Metric] = metric
	}
	return metrics, nil
}

// trend returns the course of the metrics over all snapshots up to this one, with a verdict against the previous key
// snapshot. Some are divided by the size of the repository first, so plain growth is not read as decline (docs/adr/0045).
func (r briefingRules) trend(metrics repoMetrics, snapshots []note.Frame, here note.Frame, previous *note.Frame) map[string]kind.Trend {
	// one point per commit: this snapshot, and before it the ones that are not counted back from the head ("prev" may name the
	// commit of a quarter start, and that one is in the series already)
	points := slices.DeleteFunc(slices.Clone(snapshots), func(f note.Frame) bool {
		isHere := f.Key == here.Key && f.Label == here.Label
		return metrics[f.Key] == nil || (!isHere && (f.Relative || f.Key == here.Key))
	})
	trends := make(map[string]kind.Trend)
	for _, metric := range trendMetrics {
		trend := kind.Trend{After: metrics.value(&here, metric)}
		for _, f := range points {
			if value := metrics.value(&f, metric); value != nil {
				trend.Series = append(trend.Series, kind.TrendPoint{Label: f.Label, Date: f.Date, Value: *value, Key: !f.Light})
			}
		}
		if len(trend.Series) == 0 {
			continue
		}
		r.compare(&trend, metrics, metric, &here, previous)
		trends[metric] = trend
	}
	return trends
}

// compare adds the verdict to a trend. It stays without one when a value or a size is missing.
func (r briefingRules) compare(trend *kind.Trend, metrics repoMetrics, metric string, here, previous *note.Frame) {
	before := metrics.value(previous, metric)
	if trend.After == nil || before == nil {
		return
	}
	relativeTo, sizeNow, sizeThen := kind.Null[string](), new(1.0), new(1.0)
	if size := r.TrendRelativeTo[metric]; size != "" {
		relativeTo, sizeNow, sizeThen = kind.Some(size), metrics.value(here, size), metrics.value(previous, size)
	}
	if sizeNow == nil || sizeThen == nil || *sizeNow == 0 || *sizeThen == 0 {
		return
	}
	then, now := *before / *sizeThen, *trend.After / *sizeNow
	change := 0.0
	switch {
	case then != 0:
		change = (now - then) / then
	case now != 0:
		change = 1
	}
	trend.Against, trend.Before, trend.RelativeTo, trend.Change = previous.Label, before, relativeTo, new(textutil.Round(change, 4))
	switch {
	case math.Abs(change) <= r.TrendSteadyBand:
		trend.Verdict = trendSteady
	case change > 0:
		trend.Verdict = kind.Worse
	default:
		trend.Verdict = kind.Better
	}
}
