package news

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const (
	lineSpan   = 15 * day // daily snapshots this close to the newest commit are points of a line
	chartFiles = 300      // more dots than that cannot be told apart
	lineCycles = "modules_in_cycle"
)

// lineMetrics are the repo metrics that are drawn as they are.
var lineMetrics = []string{"repo.module_edges", "repo.file_cycle_count", "repo.files"}

// lineFrames returns the relative snapshots of the days before the newest commit and the newest snapshot, the oldest first.
func lineFrames(snapshots []note.Frame) ([]note.Frame, error) {
	newest := snapshots[len(snapshots)-1]
	end, err := isotime.Parse(newest.Date)
	if err != nil {
		return nil, err
	}
	since := end.Add(-lineSpan)
	var frames []note.Frame
	for _, f := range snapshots {
		if f.Key != newest.Key {
			at, err := isotime.Parse(f.Date)
			if err != nil {
				return nil, err
			}
			if !f.Relative || at.Before(since) {
				continue
			}
		}
		if !slices.ContainsFunc(frames, func(known note.Frame) bool { return known.Key == f.Key }) {
			frames = append(frames, f)
		}
	}
	return frames, nil
}

// lineSnapshot is a point of the lines: a snapshot with its repo metrics.
type lineSnapshot struct {
	frame   note.Frame
	metrics map[string]thinker.Note[kind.MetricValue]
}

// readLines reads metrics of frames that this pair does not see, so their ids are in the fingerprint.
func readLines(ctx context.Context, rc *thinker.Run) ([]lineSnapshot, error) {
	frames, err := lineFrames(rc.Snapshots())
	if err != nil {
		return nil, err
	}
	keys := make([]string, len(frames))
	line := make([]lineSnapshot, len(frames))
	for i, f := range frames {
		keys[i], line[i] = f.Key, lineSnapshot{frame: f, metrics: make(map[string]thinker.Note[kind.MetricValue])}
	}
	about := aboutRepo(rc)
	notes, err := rc.Board.Notes(ctx, board.Query{Kind: "metric.value", Frames: keys, Subject: &about})
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		metric, err := thinker.As[kind.MetricValue](n)
		if err != nil {
			return nil, err
		}
		name := metric.Payload.Metric
		if metric.Payload.Scope == "repo" && (name == "repo.cycle_count" || slices.Contains(lineMetrics, name)) {
			line[slices.Index(keys, n.Frame)].metrics[name] = metric
		}
	}
	return line, nil
}

func (f *facts) lines(ctx context.Context) (map[string][]kind.LinePoint, error) {
	snapshots, err := readLines(ctx, f.rc)
	if err != nil {
		return nil, err
	}
	lines := map[string][]kind.LinePoint{lineCycles: nil}
	for _, name := range lineMetrics {
		lines[name] = nil
	}
	for _, s := range snapshots {
		add := func(name string, value float64) {
			lines[name] = append(lines[name], kind.LinePoint{Date: textutil.Truncate(s.frame.Date, 10), Label: s.frame.Label, Value: value})
		}
		for _, name := range lineMetrics {
			if value := s.metrics[name].Payload.Value; value != nil {
				add(name, *value)
			}
		}
		if inside := modulesInCycle(s.metrics["repo.cycle_count"]); inside != nil {
			add(lineCycles, float64(*inside))
		}
	}
	return lines, nil
}

func (f *facts) coverage() kind.NewsCoverage {
	coverage := kind.NewsCoverage{
		Compared: []string{count(len(f.merged), "merged change")}, NotCovered: []string{"production", "CI results"},
	}
	if len(f.ruleChecks) > 0 {
		coverage.Compared = append(coverage.Compared, count(len(f.ruleChecks)/2, "rule"))
	}
	if rate := f.metrics[1].Repo["repo.resolution_rate"].Payload.Value; rate != nil {
		// rounded first: 0.29 * 100 is a little below 29
		percent := math.Floor(textutil.Round(*rate*100, 6))
		coverage.Compared = append(coverage.Compared, fmt.Sprintf("%.0f%% of imports resolved", percent))
	}
	if !f.reviewsFetched {
		coverage.NotCovered = append(coverage.NotCovered, "reviews")
	}
	return coverage
}

// standing says how many modules sit in a dependency cycle: a state, no news.
func (f *facts) standing() []string {
	now, was := f.cycleSide(1), f.cycleSide(0)
	if now == nil {
		return nil
	}
	then := ""
	if was != nil {
		then = fmt.Sprintf(" (%s of %s on %s)", number(was.inside), number(was.modules), f.then)
	}
	sit := "sit"
	if now.inside == 1 || now.modules == 1 {
		sit = "sits"
	}
	return []string{fmt.Sprintf("%s of %s %s in a dependency cycle%s", number(now.inside), count(now.modules, "module"), sit, then)}
}

// landed says per module at the newer snapshot how large it is, how many merged changes of the window touched it, and
// which news names it. A candidate that got better is no news for the map: it marks trouble. Of the structure the map marks
// the grown modules only, not every member of a cycle that grew.
func (f *facts) landed(candidates []kind.NewsCandidate) []kind.LandedModule {
	touched := make(map[string]int)
	for _, n := range f.merged {
		for _, module := range slices.Compact(slices.Sorted(slices.Values(n.Payload.Modules))) {
			touched[module]++
		}
	}
	broken := make(map[string]bool)
	for _, c := range candidates {
		if c.Type == kind.NewsRuleBreak && c.Direction != kind.Better {
			for _, module := range c.Modules {
				broken[module] = true
			}
		}
	}
	loc := f.metrics[1].Values("module.loc")
	landed := make([]kind.LandedModule, 0, len(loc))
	for _, module := range slices.Sorted(maps.Keys(loc)) {
		entry := kind.LandedModule{Module: module, LOC: int(loc[module]), Changes: touched[module]}
		if broken[module] {
			entry.News = append(entry.News, kind.NewsRuleBreak)
		}
		if f.grown[module] {
			entry.News = append(entry.News, kind.NewsStructure)
		}
		landed = append(landed, entry)
	}
	return landed
}

// chartFiles returns the files with the highest hotspot value at the newer snapshot and every file of a ranked hotspot
// finding there. Without the file tables there is no chart.
func (f *facts) chartFiles(ctx context.Context) ([]kind.ChartFile, error) {
	var tables [3]map[string]float64
	for i, metric := range []string{"file.hotspot", "file.churn_12m", "file.complexity"} {
		var err error
		if tables[i], err = f.metrics[1].Rows(metric); err != nil {
			return nil, err
		}
	}
	hotspot, commits, complexity := tables[0], tables[1], tables[2]
	if len(hotspot) == 0 {
		return nil, nil
	}
	chosen := slices.SortedFunc(maps.Keys(hotspot), func(a, b string) int {
		return cmp.Or(cmp.Compare(hotspot[b], hotspot[a]), cmp.Compare(a, b))
	})
	chosen = chosen[:min(chartFiles, len(chosen))]
	for path := range f.hot {
		if _, measured := hotspot[path]; measured {
			chosen = append(chosen, path)
		}
	}
	slices.Sort(chosen)
	touched := make(map[string]bool)
	for _, n := range f.merged {
		paths, err := f.pathsOf(ctx, n.Payload)
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			touched[path] = true
		}
	}
	var chart []kind.ChartFile
	for _, path := range slices.Compact(chosen) {
		file := kind.ChartFile{Path: path, Commits: int(commits[path]), Complexity: int(complexity[path]), Touched: touched[path]}
		if module, _ := f.rc.Repo.Layout.Module(path); module != "" {
			file.Module = &module
		}
		if rank, ranked := f.hot[path]; ranked {
			file.Hotspot = &rank
		}
		chart = append(chart, file)
	}
	return chart, nil
}
