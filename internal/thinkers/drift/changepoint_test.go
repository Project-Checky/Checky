package drift

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/scenetest"
)

// stepItem is a drift item as drift.diff would write it. A type "metric:<name>" is a metric_delta on that metric.
type stepItem struct {
	typ       string
	magnitude float64
	modules   string
}

type series map[string][]stepItem // label of the pair -> items

// quarters are the steps between the snapshots of the example, and the comparison of its first and last one.
var quarters = series{
	"2025-01..t0": {{"new_usage", 0.10, "orders"}},
	"t0..2025-07": {
		{"new_usage", 0.9, "billing orders"}, {"cycle_added", 0.5, "billing orders"},
		{"metric:repo.loc", 0.8, ""},           // growth is no restructuring
		{"hotspot_emerging", 0.9, "orders"},    // neither is a hotspot
		{"api_path_unresolved", 0.5, "orders"}, // unresolved paths are coverage
		{"edge_weight", 0.001, "shared"},       // below the floor
	},
	"2025-07..2025-10": {{"edge_weight", 0.10, "inventory"}},
	"2025-10..2026-01": {{"edge_weight", 0.12, "inventory"}},
	"2026-01..2026-04": {{"api_added", 0.5, "orders"}},
	"2026-04..2026-07": {{"edge_removed", 0.11, "inventory shared"}},
	"2026-07..2026-10": {{"new_usage", 0.6, "notifications billing"}, {"metric:repo.module_edges", 0.1, ""}},
	"2026-10..head":    {{"new_usage", 0.15, "shared"}},
	"t0..head":         {{"new_usage", 1, "billing orders"}}, // a comparison, not a step
}

func (s series) with(label string, items ...stepItem) series {
	changed := maps.Clone(s)
	changed[label] = items
	return changed
}

func (s series) drafts(label string) []note.Draft {
	var drafts []note.Draft
	for i, item := range s[label] {
		payload := kind.DriftItem{
			Type: item.typ, Title: fmt.Sprintf("Item %d of %s", i, label), FromCommit: "from " + label, ToCommit: "to " + label, Magnitude: item.magnitude,
			Modules: strings.Fields(item.modules), Direction: kind.Neutral,
		}
		if metric, isMetric := strings.CutPrefix(item.typ, "metric:"); isMetric {
			payload.Type, payload.Measures.Metric = kind.DriftMetricDelta, metric
		}
		about := []note.Subject{note.About("repo", "shop")}
		if len(payload.Modules) > 0 {
			about = nil
		}
		for _, module := range payload.Modules {
			about = append(about, note.About("module", module))
		}
		drafts = append(drafts, note.Draft{Kind: "drift.item", Summary: payload.Title + ".", Subjects: about, Payload: payload})
	}
	return drafts
}

var allSnapshots = []string{"2025-01", "t0", "2025-07", "2025-10", "2026-01", "2026-04", "2026-07", "2026-10", "head"}

// stepsScene is a board on which drift.diff has compared every pair. measured are the snapshots with a graph.
func stepsScene(t *testing.T, steps series, measured []string, edit func(*config.Repo)) *scenetest.Scene {
	t.Helper()
	s := scenetest.New(t)
	if edit != nil {
		edit(s.Repo)
	}
	for _, label := range measured {
		s.Give(label, note.Draft{
			Kind: "code.dependency_graph", Summary: "Empty dependency graph.", Subjects: []note.Subject{note.About("repo", "shop")},
			Payload: kind.DependencyGraph{Commit: label},
		})
	}
	s.GiveAs("drift.diff", "t0..head", steps.drafts("t0..head")...)
	for label := range steps {
		if label != "t0..head" {
			s.GiveAs("drift.diff", label, steps.drafts(label)...)
		}
	}
	return s
}

// changepoints returns the changepoints, the highest score first.
func changepoints(t *testing.T, s *scenetest.Scene) []thinker.Note[kind.DriftChangepoint] {
	t.Helper()
	notes := s.Notes[kind.DriftChangepoint](t, "", "drift.changepoint")
	slices.SortFunc(notes, func(a, b thinker.Note[kind.DriftChangepoint]) int {
		return cmp.Compare(b.Payload.Score, a.Payload.Score)
	})
	return notes
}

func starts(notes []thinker.Note[kind.DriftChangepoint]) string {
	var labels []string
	for _, n := range notes {
		labels = append(labels, n.Payload.LabelFrom)
	}
	return strings.Join(labels, " ")
}

func daysOf(t *testing.T, s *scenetest.Scene, label string) float64 {
	t.Helper()
	pair := s.Frame(t, label)
	days, err := daysBetween(pair.DateFrom, pair.Date)
	if err != nil {
		t.Fatal(err)
	}
	return days
}

func TestChangepointsOfAHandBuiltSeries(t *testing.T) {
	t.Parallel()
	s := stepsScene(t, quarters, allSnapshots, nil)
	s.Run(t, driftChangepoint{})
	if long, short := daysOf(t, s, "t0..2025-07"), daysOf(t, s, "2026-10..head"); math.Round(long) != 126 || math.Round(short) != 28 {
		t.Fatalf("the steps have %v and %v days", long, short)
	}
	found := changepoints(t, s) // 2026-10..head is third, but below twice the median
	if starts(found) != "t0 2026-07" {
		t.Fatalf("got %s", starts(found))
	}
	first, step := found[0], s.Frame(t, "t0..2025-07")
	p := first.Payload
	if p.WindowFrom != "2025-02-10T10:00:00Z" || p.WindowTo != "2025-06-16T10:00:00Z" || p.FromCommit != step.CommitFrom || p.ToCommit != step.Commit {
		t.Errorf("got the window %+v", p)
	}
	if p.Score != 1 || p.Steps != 8 || !slices.Equal(p.Modules, []string{"billing", "orders"}) { // 1.4 in 126 days, per quarter
		t.Errorf("got %+v", p)
	}
	middle := (0.10*90/daysOf(t, s, "2025-01..t0") + 0.10) / 2 // the fourth and fifth of eight scores
	if p.MedianScore == nil || math.Abs(*p.MedianScore-middle) > 1e-6 {
		t.Errorf("got the median %v, want %v", p.MedianScore, middle)
	}
	var magnitudes []float64 // the largest first
	items := make(map[string]float64)
	for _, item := range s.Notes[kind.DriftItem](t, "t0..2025-07", "drift.item") {
		items[item.ID] = item.Payload.Magnitude
	}
	for _, id := range p.Items {
		magnitudes = append(magnitudes, items[id])
	}
	if !slices.Equal(magnitudes, []float64{0.9, 0.5}) {
		t.Errorf("got the items %v", magnitudes)
	}
	if p.Title != "Large restructuring between t0 and 2025-07: 2 differences in the module graph, most in billing, orders" {
		t.Errorf("got %q", p.Title)
	}
	if want := "Between t0 (2025-02-10) and 2025-07 (2025-06-16) the module graph changed more than in other periods: score 1.000 per quarter against a " +
		"median of " + textutil.Fixed(middle, 3) + " over 8 steps, 2 differences in the module graph, most in billing, orders."; first.Summary != want {
		t.Errorf("got  %q\nwant %q", first.Summary, want)
	}
	if want := []note.Subject{note.About("repo", "shop"), note.About("module", "billing"), note.About("module", "orders")}; !slices.Equal(first.Subjects, want) {
		t.Errorf("got the subjects %v", first.Subjects)
	}
	if first.Frame != "repo" || first.Level != 2 || first.ValidFrom != step.Date {
		t.Errorf("got a note in %s at level %d from %s", first.Frame, first.Level, first.ValidFrom)
	}
	var sources []string
	for _, from := range s.Related(t, first.ID, note.DerivedFrom) {
		sources = append(sources, from.ID)
	}
	if want := slices.Sorted(slices.Values(p.Items)); !slices.Equal(slices.Sorted(slices.Values(sources)), want) {
		t.Errorf("it is derived from %v, want %v", sources, want)
	}
	if want := textutil.Round(0.7*90/daysOf(t, s, "2026-07..2026-10"), 6); found[1].Payload.Score != want {
		t.Errorf("got the score %v, want %v", found[1].Payload.Score, want)
	}
}

func TestTheLimitsOfAChangepointComeFromTheConfiguration(t *testing.T) {
	t.Parallel()
	steps := quarters.with("2026-10..head", stepItem{"new_usage", 0.3, "shared"})
	for name, tt := range map[string]struct {
		edit func(*config.Thresholds)
		want string
	}{
		"as they are":     {func(*config.Thresholds) {}, "t0 2026-07 2026-10"},
		"one at most":     {func(th *config.Thresholds) { th.ChangepointTop = 1 }, "t0"},
		"a higher factor": {func(th *config.Thresholds) { th.ChangepointMinFactor = 8 }, "t0"},
		// only three steps have a score then, the median is zero and every score above zero is far from it
		"a higher floor": {func(th *config.Thresholds) { th.DriftLightMinMagnitude = 0.2 }, "t0 2026-07 2026-10"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := stepsScene(t, steps, allSnapshots, func(r *config.Repo) { tt.edit(&r.Ranking.Thresholds) })
			s.Run(t, driftChangepoint{})
			found := changepoints(t, s)
			if starts(found) != tt.want {
				t.Fatalf("got %s, want %s", starts(found), tt.want)
			}
			// 28 days are not scaled up to a quarter
			if last := found[len(found)-1].Payload; last.LabelTo == "head" && last.Score != 0.3 {
				t.Errorf("got the score %v", last.Score)
			}
		})
	}
}

func TestOnlyMeasuredStepsEnterTheBaseline(t *testing.T) {
	t.Parallel()
	steps := series{"2025-01..t0": {{"cycle_merged", 0.0025, "orders"}}, "2026-01..2026-04": {{"cycle_split", 0.003, "billing"}}}
	for name, tt := range map[string]struct {
		measured []string
		want     string
	}{
		"two steps":                         {[]string{"2025-01", "t0", "2026-01", "2026-04"}, "2 steps, 0 changepoints, median score 0.0026"},
		"and one without any drift between": {[]string{"2025-01", "t0", "2025-07", "2026-01", "2026-04"}, "3 steps, 0 changepoints, median score 0.0023"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := stepsScene(t, steps, tt.measured, func(r *config.Repo) { r.Ranking.Thresholds.ChangepointMinSteps = 2 })
			s.Run(t, driftChangepoint{})
			if !s.Said("drift.changepoint: "+tt.want) || len(changepoints(t, s)) != 0 {
				t.Errorf("the log says %q", s.Lines)
			}
		})
	}
}

func TestWithFewSnapshotsTheKeyComparisonIsTheChangepoint(t *testing.T) {
	t.Parallel()
	few := func(r *config.Repo) { r.QuarterlySince = "" }
	s := stepsScene(t, series{"t0..head": quarters["t0..2025-07"]}, []string{"t0", "head"}, few)
	s.Run(t, driftChangepoint{})
	found := changepoints(t, s)
	if len(found) != 1 {
		t.Fatalf("got %s", starts(found))
	}
	if want := textutil.Round(1.4*90/daysOf(t, s, "t0..head"), 6); found[0].Payload.Score != want || found[0].Payload.MedianScore != nil {
		t.Errorf("got %+v, want the score %v", found[0].Payload, want)
	}
	if want := "Between t0 (2025-02-10) and head (2026-10-05) the module graph changed with a score of 0.209 per quarter; there are too few snapshots to " +
		"compare periods, 2 differences in the module graph, most in billing, orders."; found[0].Summary != want {
		t.Errorf("got  %q\nwant %q", found[0].Summary, want)
	}

	s = stepsScene(t, series{"t0..head": {{"hotspot_emerging", 0.9, "orders"}}}, []string{"t0", "head"}, few)
	s.Run(t, driftChangepoint{})
	if found := changepoints(t, s); len(found) != 0 {
		t.Errorf("got %s without a change of the graph", starts(found))
	}
}

func TestPickAndScore(t *testing.T) {
	t.Parallel()
	scores := map[string]float64{"a": 0.1, "b": 1, "c": 0.1, "d": 0.4, "e": 0.19}
	for _, tt := range []struct {
		scores map[string]float64
		factor float64
		top    int
		want   string
	}{
		{scores, 2, 3, "b d"}, // the median is 0.19: e is third, but not twice the median
		{scores, 1, 3, "b d e"},
		{scores, 2, 1, "b"},
		{map[string]float64{"a": 0, "b": 0, "c": 0}, 2, 3, ""},
		{map[string]float64{"a": 0.5, "b": 0.5, "c": 0.5, "d": 0.5}, 1, 2, "a b"}, // equal scores: by key
	} {
		if got := strings.Join(pick(tt.scores, tt.factor, tt.top), " "); got != tt.want {
			t.Errorf("%v with factor %v and top %d: got %q, want %q", tt.scores, tt.factor, tt.top, got, tt.want)
		}
	}
	if days, err := daysBetween("2025-01-01T00:00:00Z", "2025-01-02T12:00:00Z"); err != nil || days != 1.5 {
		t.Errorf("got %v days and the error %v", days, err)
	}
	if got := stepScore(nil, 100); got != 0 {
		t.Errorf("got the score %v without an item", got)
	}
}

func TestTheExampleHasOneChangepointWithTheNewCycle(t *testing.T) {
	t.Parallel()
	s := scenetest.New(t)
	s.Repo.QuarterlySince = ""
	s.GiveRecorded(t, "code.dependency_graph", "metric.value", "api.surface")
	s.Run(t, driftChangepoint{}, driftDiff{})
	found := changepoints(t, s)
	if len(found) != 1 || !slices.Equal(found[0].Payload.Modules[:2], []string{"billing", "orders"}) {
		t.Fatalf("got %+v", found)
	}
	titles := make(map[string]string)
	for _, item := range s.Notes[kind.DriftItem](t, "t0..head", "drift.item") {
		titles[item.ID] = item.Payload.Title
	}
	var named []string
	for _, id := range found[0].Payload.Items {
		named = append(named, titles[id])
	}
	if !slices.Contains(named, "New module cycle between billing and orders") || !slices.Contains(named, "New usage: billing uses orders") {
		t.Errorf("got the items %q", named)
	}
	for _, title := range named {
		if strings.HasPrefix(title, "Lines of code") || strings.HasPrefix(title, "New endpoint") || strings.HasPrefix(title, "Emerging hotspot") {
			t.Errorf("%q is about no graph", title)
		}
	}
}

func TestARetriedEmptyComparisonChangesTheBaselineWithoutNewItems(t *testing.T) {
	t.Parallel()
	s := stepsScene(t,
		series{"2026-10..head": {{"new_usage", 0.2, "orders"}}, "2026-01..2026-04": {{"new_usage", 0.3, "billing"}}},
		[]string{"t0", "2025-07", "2026-01", "2026-04", "2026-10", "head"},
		func(r *config.Repo) { r.Ranking.Thresholds.ChangepointMinSteps = 2 })
	s.Fail("t0..2025-07")
	s.Run(t, driftChangepoint{})
	if !s.Said("2 steps, 0 changepoints, median score 0.2500") {
		t.Errorf("the log says %q", s.Lines)
	}
	before := thinker.IDs(s.Notes[kind.DriftItem](t, "", "drift.item"))
	s.Fail()
	s.Run(t, driftChangepoint{})
	if !s.Said("3 steps, 0 changepoints, median score 0.2000") {
		t.Errorf("the log says %q", s.Lines)
	}
	if after := thinker.IDs(s.Notes[kind.DriftItem](t, "", "drift.item")); !slices.Equal(after, before) {
		t.Errorf("got the items %v after %v", after, before)
	}
}

func TestSnapshotsCountedBackFromTheHeadAreNoSteps(t *testing.T) {
	t.Parallel()
	plain := stepsScene(t, quarters, allSnapshots, nil)
	plain.Run(t, driftChangepoint{})

	// d30 lies between two quarter starts. prev is the commit of the quarter start 2026-10 in the example, so the step from
	// there to the head is the declared comparison and carries its label
	steps := quarters.with("d30..head", stepItem{"new_usage", 0.9, "shared"}).with("prev..head", quarters["2026-10..head"]...)
	delete(steps, "2026-10..head")
	s := stepsScene(t, steps, append(slices.Clone(allSnapshots), "d30", "prev"), func(r *config.Repo) {
		r.Snapshots = append(slices.Clone(r.Snapshots),
			config.Snapshot{Label: "d30", DaysBeforeHead: new(30)}, config.Snapshot{Label: "prev", DaysBeforeHead: new(0)})
		r.DailyLight = 13
		r.Compare = [][]string{{"t0", "head"}, {"d30", "head"}, {"prev", "head"}}
	})
	s.Run(t, driftChangepoint{})
	for _, label := range []string{"d30", "prev"} {
		if f := s.Frame(t, label); !f.Relative || f.Light {
			t.Errorf("got the frame %+v", f)
		}
	}
	found, want := changepoints(t, s), changepoints(t, plain)
	if starts(found) != starts(want) || len(found) == 0 {
		t.Fatalf("got %s, want %s", starts(found), starts(want))
	}
	for i := range found { // the same steps, the same median
		if got, want := found[i].Payload, want[i].Payload; got.Score != want.Score || *got.MedianScore != *want.MedianScore || got.Steps != 8 {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}

	// with too few snapshots for steps, the comparison with a relative snapshot is not the one changepoint
	s = stepsScene(t, series{"t0..head": {{"new_usage", 0.2, "orders"}}, "prev..head": {{"new_usage", 0.9, "shared"}}}, []string{"t0", "prev", "head"},
		func(r *config.Repo) {
			r.QuarterlySince = ""
			r.Snapshots = append(slices.Clone(r.Snapshots), config.Snapshot{Label: "prev", DaysBeforeHead: new(0)})
			r.Compare = [][]string{{"t0", "head"}, {"prev", "head"}}
		})
	s.Run(t, driftChangepoint{})
	if found := changepoints(t, s); starts(found) != "t0" || found[0].Payload.Steps != 1 {
		t.Errorf("got %+v", found)
	}
}
