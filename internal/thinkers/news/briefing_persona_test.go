package news

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func rankedNote(rank int, detector, key string, modules ...string) rankedFinding {
	n := &note.Note{ID: fmt.Sprintf("n_%d_%s", rank, key), Kind: "finding.ranked"}
	for _, module := range modules {
		n.Subjects = append(n.Subjects, note.About("module", module))
	}
	return rankedFinding{Note: n, Payload: kind.FindingRanked{Rank: rank, Detector: detector, FindingKey: key, Title: key}}
}

// rankedRow returns count findings of a detector from a rank on.
func rankedRow(from, count int, detector string, modules ...string) []rankedFinding {
	row := make([]rankedFinding, count)
	for i := range row {
		row[i] = rankedNote(from+i, detector, fmt.Sprintf("%s:f%d", detector, from+i), modules...)
	}
	return row
}

func TestChoose(t *testing.T) {
	t.Parallel()
	ranked := slices.Concat(rankedRow(1, 7, "hotspot"), rankedRow(8, 1, "cycle.module"), rankedRow(9, 2, "hotspot"), rankedRow(11, 1, "hub"),
		rankedRow(12, 1, "hotspot"))
	for _, tt := range []struct {
		topN, limit int
		ranks       []int
		passedOver  map[string]int
	}{
		// three hotspots, then the next findings of other detectors. The six hotspots in between were passed over, the hotspot
		// behind the last finding taken was not
		{5, 3, []int{1, 2, 3, 8, 11}, map[string]int{"hotspot": 6}},
		{4, 3, []int{1, 2, 3, 8}, map[string]int{"hotspot": 4}},
		{3, 3, []int{1, 2, 3}, map[string]int{}},
		// the list does not fill: every finding left out was passed over
		{10, 3, []int{1, 2, 3, 8, 11}, map[string]int{"hotspot": 7}},
		{10, 0, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, map[string]int{}}, // no limit
	} {
		chosen, passedOver := choose(ranked, tt.topN, tt.limit)
		var ranks []int
		for _, n := range chosen {
			ranks = append(ranks, n.Payload.Rank)
		}
		if !slices.Equal(ranks, tt.ranks) || !maps.Equal(passedOver, tt.passedOver) {
			t.Errorf("%d with at most %d: got %v and %v", tt.topN, tt.limit, ranks, passedOver)
		}
	}
}

func shopRules(t *testing.T) briefingRules {
	t.Helper()
	return newBriefingRules(thinkertest.Repo(t, "shop").Ranking.Briefing)
}

func TestMood(t *testing.T) {
	t.Parallel()
	rules := shopRules(t)
	cycle, other := rankedNote(1, "cycle.module", "cycle.module:a|b"), rankedNote(1, "cycle.module", "cycle.module:c|d")
	rule, late := rankedNote(2, "rule_violation", "rule_violation:x"), rankedNote(9, "rule_violation", "rule_violation:x")
	hotspots := rankedRow(3, 6, "hotspot")
	with := func(n rankedFinding) []rankedFinding { return slices.Concat([]rankedFinding{n}, hotspots) }
	for _, tt := range []struct {
		name        string
		now, before []rankedFinding // before is nil without a previous key snapshot
		want        string
	}{
		{"no finding", nil, nil, "calm"},
		{"no alarm", hotspots, nil, "attentive"},
		{"a cycle in front", with(cycle), nil, "alarmed"},
		{"an alarm outside the first five", append(slices.Clone(hotspots), late), nil, "attentive"},
		{"fewer than before and no new cycle", with(cycle), []rankedFinding{cycle, rule}, "happy"},
		{"none any more", hotspots, []rankedFinding{cycle}, "happy"},
		{"as many as before", with(cycle), []rankedFinding{cycle}, "alarmed"},
		{"a new cycle, even with fewer findings", with(other), []rankedFinding{cycle, rule}, "alarmed"},
	} {
		var before *earlierFindings
		if tt.before != nil {
			before = &earlierFindings{label: "t0", ranked: tt.before}
		}
		if mood, reason := rules.mood(tt.now, before); mood != tt.want || reason == "" {
			t.Errorf("%s: got %s, %q, want %s", tt.name, mood, reason, tt.want)
		}
	}
}

func TestLights(t *testing.T) {
	t.Parallel()
	rules := shopRules(t)
	modules := []string{"m0", "m1", "m2", "m3", "m4", "m5", "m6", "m7"}
	for _, tt := range []struct {
		name    string
		modules []string
		ranked  []rankedFinding
		lights  []string
		alarms  []int // of the first modules
	}{
		// m1 holds rank 3, which is in the top tenth of 22 findings
		{"a finding that names most modules turns none red", modules, slices.Concat([]rankedFinding{
			rankedNote(1, "cycle.module", "cycle.module:all", modules[:6]...), rankedNote(2, "cycle.module", "cycle.module:m0|m7", "m0", "m7"),
		}, rankedRow(3, 20, "hotspot", "m1")), []string{"red", "red", "amber", "amber", "amber", "amber", "green", "red"}, []int{1, 0}},
		{"two modules are always local", modules[:6], []rankedFinding{
			rankedNote(1, "rule_violation", "rule_violation:r|m0|m1", "m0", "m1"), rankedNote(2, "cycle.module", "cycle.module:m0|m1", "m0", "m1"),
		}, []string{"red", "red", "green", "green", "green", "green"}, []int{2, 2}},
	} {
		lights := rules.lights(tt.modules, tt.ranked)
		var colours []string
		for i, light := range lights {
			colours = append(colours, light.Light)
			if i < len(tt.alarms) && light.AlarmFindings != tt.alarms[i] {
				t.Errorf("%s: %s has %d alarm findings, want %d", tt.name, light.Module, light.AlarmFindings, tt.alarms[i])
			}
		}
		same(t, tt.name, colours, tt.lights)
	}
}

func TestPreviousKeyIsNoLightAndNoRelativeSnapshot(t *testing.T) {
	t.Parallel()
	snapshots := []note.Frame{{Key: "t0"}, {Key: "quarter", Light: true}, {Key: "prev", Relative: true}, {Key: "head"}}
	for key, want := range map[string]string{"t0": "", "quarter": "t0", "prev": "t0", "head": "t0", "gone": ""} {
		got := ""
		if previous := previousKey(snapshots, key); previous != nil {
			got = previous.Key
		}
		if got != want {
			t.Errorf("before %s: got %q, want %q", key, got, want)
		}
	}
}

func TestTrend(t *testing.T) {
	t.Parallel()
	rules := shopRules(t)
	const refs, cycles, files = "repo.cross_module_refs", "repo.cycle_count", "repo.files"
	at := func(values map[string]float64) map[string]thinker.Note[kind.MetricValue] {
		notes := make(map[string]thinker.Note[kind.MetricValue])
		for metric, value := range values {
			notes[metric] = thinker.Note[kind.MetricValue]{Payload: kind.MetricValue{Metric: metric, Value: &value}}
		}
		return notes
	}
	// both snapshots have the same date, and one that is counted back from the head lies between them
	t0, prev := note.Frame{Key: "a", Label: "t0", Date: headDate}, note.Frame{Key: "p", Label: "prev", Date: headDate, Relative: true}
	head := note.Frame{Key: "b", Label: "head", Date: headDate}
	metrics := repoMetrics{
		"a": at(map[string]float64{refs: 10, cycles: 0, files: 13}), "p": at(map[string]float64{refs: 11}),
		"b": at(map[string]float64{refs: 13, cycles: 1, files: 15}),
	}
	snapshots := []note.Frame{t0, prev, head}
	point := func(f note.Frame, value float64) kind.TrendPoint {
		return kind.TrendPoint{Label: f.Label, Date: f.Date, Value: value, Key: true}
	}
	upToT0 := repoMetrics{"a": metrics["a"]}
	if diff := gocmp.Diff(map[string]kind.Trend{
		refs: {Series: []kind.TrendPoint{point(t0, 10)}, After: new(10.0)}, cycles: {Series: []kind.TrendPoint{point(t0, 0)}, After: new(0.0)},
	}, rules.trend(upToT0, snapshots, t0, nil), gocmp.AllowUnexported(kind.Optional[string]{})); diff != "" {
		t.Errorf("at t0:\n%s", diff)
	}
	if diff := gocmp.Diff(map[string]kind.Trend{
		refs: { // 10 references in 13 files, then 13 in 15
			Series: []kind.TrendPoint{point(t0, 10), point(head, 13)}, After: new(13.0), Against: "t0", Before: new(10.0),
			RelativeTo: kind.Some(files), Change: new(0.1267), Verdict: "worse",
		},
		cycles: { // from none to one
			Series: []kind.TrendPoint{point(t0, 0), point(head, 1)}, After: new(1.0), Against: "t0", Before: new(0.0),
			RelativeTo: kind.Null[string](), Change: new(1.0), Verdict: "worse",
		},
	}, rules.trend(metrics, snapshots, head, &t0), gocmp.AllowUnexported(kind.Optional[string]{})); diff != "" {
		t.Errorf("at head:\n%s", diff)
	}
}

// personaBench returns a bench with the persona, and a module with a metric at both snapshots.
func personaBench(t *testing.T, persona string) *thinkertest.Bench {
	t.Helper()
	bench := newBench(t)
	bench.Give("repo", personaNote(kind.Persona{PersonaID: persona, Title: strings.ToUpper(persona), ImplicitQuestion: "What needs attention?", TopN: 5}))
	for _, label := range []string{"t0", "head"} {
		giveRepoMetric(bench, label, "repo.cycle_count", 2)
		bench.Give(label, note.Draft{
			Kind: "metric.value", Summary: "billing has 2 files", Subjects: []note.Subject{note.About("module", "billing")},
			Payload: kind.MetricValue{Metric: "module.files", Scope: "module", Value: new(2.0), Unit: "files"},
		})
	}
	return bench
}

func personaNote(persona kind.Persona) note.Draft {
	return note.Draft{
		Kind: "persona", Summary: "Persona " + persona.PersonaID, Subjects: []note.Subject{note.About("persona", persona.PersonaID)}, Payload: persona,
	}
}

// "The detectors ran and found nothing" gets a calm briefing; "they did not run" gets none (docs/adr/0246).
func TestASnapshotWithoutFindings(t *testing.T) {
	t.Parallel()
	bench := personaBench(t, "cto")
	runAll(t, bench, briefingPersona{})
	if notes := thinkertest.Notes[kind.Briefing](t, bench.Board, "briefing"); len(notes) > 0 {
		t.Fatalf("the detectors did not run, got %d briefings", len(notes))
	}
	structure := thinkertest.Fake{Manifest: thinker.Manifest{
		ID: structureDetector, Type: thinker.Deterministic, Level: 2, Frame: note.SnapshotFrame, Consumes: thinker.Needs("module.map"),
		Produces: []string{"finding.candidate"},
	}}.Thinker()
	runAll(t, bench, structure, briefingPersona{})
	notes := thinkertest.Notes[kind.Briefing](t, bench.Board, "briefing")
	if len(notes) != 2 {
		t.Fatalf("got %d briefings, want one per snapshot", len(notes))
	}
	for _, n := range notes {
		p := n.Payload
		if p.Mood != "calm" || len(p.FixFirst) != 0 || p.Findings != 0 || !p.Detectors["detector.structure"] || p.Detectors["detector.rules"] {
			t.Errorf("got %+v", p)
		}
		if !strings.Contains(p.MoodReason, "Not checked here: ") || !strings.Contains(p.MoodReason, "detector.rules") {
			t.Errorf("got the reason %q", p.MoodReason)
		}
		// the trend stops at the snapshot of the briefing
		points := map[string]int{"t0": 1, "head": 2}[p.Snapshot]
		if series := p.Trend["repo.cycle_count"].Series; len(series) != points || series[points-1].Label != p.Snapshot {
			t.Errorf("%s: got the series %+v", p.Snapshot, series)
		}
		block, err := kind.DecodeObject[viewBlock](p.View.Blocks[len(p.View.Blocks)-1])
		if want := (viewBlock{Component: "Text", Text: "No findings at this snapshot."}); err != nil || !gocmp.Equal(block, want) {
			t.Errorf("got %+v, %v", block, err)
		}
	}
}

// The limit per detector is a number of the ranking file, and the ranking stays as it is.
func TestTheLimitPerDetectorIsASetting(t *testing.T) {
	t.Parallel()
	for limit, want := range map[int]struct {
		ranks      []int
		passedOver map[string]int
	}{
		1: {[]int{1, 3}, map[string]int{"hotspot": 2}}, 3: {[]int{1, 2, 3, 4}, map[string]int{}},
	} {
		bench := personaBench(t, "engineer")
		bench.Repo.Ranking.Briefing.MaxPerDetector = limit
		runAll(t, bench, briefingPersona{}, ranking("test.findings", map[string][]finding{"head": {
			{"hotspot", "a", "A.java", 1}, {"hotspot", "b", "B.java", 2}, {"hub", "c", "C.java", 3}, {"hotspot", "d", "D.java", 4},
		}}))
		n := only[kind.Briefing](t, bench, "briefing")
		p := n.Payload
		var ranks []int
		ids := []string{}
		for _, fix := range p.FixFirst {
			ranks, ids = append(ranks, fix.Rank), append(ids, fix.Ranked)
			if fix.Judgment != nil {
				t.Errorf("rank %d has a judgment", fix.Rank)
			}
		}
		if !slices.Equal(ranks, want.ranks) || !maps.Equal(p.PassedOver, want.passedOver) || p.MaxPerDetector != limit || p.Findings != 4 {
			t.Errorf("at most %d: got %v and %v", limit, ranks, p.PassedOver)
		}
		if want := "4 findings at head, 1 module is red; start with: hotspot in a."; p.Headline != want ||
			n.Summary != "Briefing for the persona engineer at head: "+want {
			t.Errorf("got %q", p.Headline)
		}
		blocks := make([]viewBlock, len(p.View.Blocks))
		for i, block := range p.View.Blocks {
			var err error
			if blocks[i], err = kind.DecodeObject[viewBlock](block); err != nil {
				t.Fatal(err)
			}
		}
		if diff := gocmp.Diff([]viewBlock{
			{Component: "ModuleMap", Snapshot: "head", Highlight: []string{"orders"}}, {Component: "MascotCallout", Note: ids[0]},
			{Component: "FindingList", Notes: ids},
		}, blocks); diff != "" {
			t.Error(diff)
		}
		var shown []string
		for _, source := range related(t, bench, n.ID, note.DerivedFrom) {
			if source.Kind != "persona" {
				shown = append(shown, source.ID)
			}
		}
		same(t, "sources", shown, slices.Sorted(slices.Values(ids)))
	}
}
