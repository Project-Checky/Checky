package drift

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/evidence"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// thresholds are the ones of config/ranking.yaml.
func thresholds(t *testing.T) config.Thresholds {
	t.Helper()
	return config.Thresholds{
		HotspotPercentile: 0.98, DriftEdgeWeightFactor: 2, DriftEdgeWeightMinRefs: 5, DriftEdgeTargetsMax: 20, DriftModuleMetricMinRelative: 0.25,
		DriftHotspotMinRise: 0.3, DriftLightMinMagnitude: 0.002,
	}
}

func metricNote(value float64) thinker.Note[kind.MetricValue] {
	return thinker.Note[kind.MetricValue]{Note: &note.Note{ID: "metric"}, Payload: kind.MetricValue{Value: &value}}
}

// withMetrics adds metrics to a snapshot. A key is a metric of the repository, or a metric and a module.
func withMetrics(s *side, values map[string]float64) *side {
	for key, value := range values {
		if metric, module, ofModule := strings.Cut(key, " "); ofModule {
			s.byModule[metricOf{metric, module}] = metricNote(value)
		} else {
			s.repo[metric] = metricNote(value)
		}
	}
	return s
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestMetricDeltasRelativeToTheRepository(t *testing.T) {
	t.Parallel()
	side := func(values map[string]float64) *side {
		s := withMetrics(sideOf("abc", ones("ab ac bc cb")), values)
		s.modules = map[string]int{"a": 200, "b": 100, "c": 100}
		return s
	}
	d := compare(t,
		side(map[string]float64{
			"repo.loc": 100, "repo.cycle_count": 2, "repo.files": 7, "repo.modules": 3,
			"module.loc a": 100, "module.loc b": 100, "module.loc c": 100, "module.complexity a": 10, "module.complexity b": 10,
			"module.fan_out a": 1, "module.fan_out b": 2, "module.instability a": 0.2, "module.files a": 1, "module.churn_12m a": 1, "module.in_cycle a": 0,
		}),
		side(map[string]float64{
			"repo.loc": 150, "repo.cycle_count": 1, "repo.files": 7, "repo.modules": 4,
			"module.loc a": 200, "module.loc b": 110, "module.loc c": 100, "module.complexity a": 20, "module.complexity b": 20,
			"module.fan_out a": 2, "module.fan_out b": 1, "module.instability a": 0.5, "module.files a": 9, "module.churn_12m a": 9, "module.in_cycle a": 1,
		}))
	items := byTitle(append(d.repoMetrics(nil), d.moduleMetrics()...))
	// not reported: b grew by 10 percent only. The complexity of a and b doubled like the total of all modules.
	if got := keys(items); !slices.Equal(got, []string{
		"Fan-out of a rose from 1 to 2", "Fan-out of b fell from 2 to 1", "Instability of a rose from 0.2 to 0.5",
		"Lines of code of a rose from 100 to 200", "Lines of code rose from 100 to 150", "Module cycles fell from 2 to 1",
	}) {
		t.Fatalf("got %v", got)
	}
	for title, want := range map[string]struct {
		direction string
		magnitude float64
	}{
		"Lines of code rose from 100 to 150":      {kind.Neutral, 0.5},
		"Module cycles fell from 2 to 1":          {kind.Better, 0.5},
		"Lines of code of a rose from 100 to 200": {kind.Neutral, 200.0/410 - 1.0/3}, // a third of the code before, half of it now
		"Fan-out of a rose from 1 to 2":           {kind.Worse, 0.25},                // one of four module edges
		"Fan-out of b fell from 2 to 1":           {kind.Better, 0.25},
		"Instability of a rose from 0.2 to 0.5":   {kind.Neutral, 0.3 * 200 / 400},
	} {
		if i := items[title]; i.Direction != want.direction || !near(i.Magnitude, want.magnitude) {
			t.Errorf("%s: got %s and %v, want %s and %v", title, i.Direction, i.Magnitude, want.direction, want.magnitude)
		}
	}
	loc := items["Lines of code of a rose from 100 to 200"]
	equal(t, "measures", kind.DriftMeasures{
		Metric: "module.loc", Before: some(100), After: some(200), Delta: some(100), Relative: some(1), ShareBefore: new(0.3333), ShareAfter: new(0.4878),
	}, loc.Measures)
	if want := "Between x and y lines of code of a rose from 100 to 200 (+100%), from 33.3% to 48.8% of the total of all modules."; loc.summary != want {
		t.Errorf("got  %q\nwant %q", loc.summary, want)
	}

	d.thresholds.DriftModuleMetricMinRelative = 5
	if got := d.moduleMetrics(); len(got) != 0 {
		t.Errorf("got %+v above a strict threshold", got)
	}
	if got := d.repoMetrics(nil); len(got) != 2 || got[0].Title != "Module cycles fell from 2 to 1" || got[1].Title != "Lines of code rose from 100 to 150" {
		t.Errorf("got %+v", got)
	}
}

// The metric keeps its name. The text says functions plus decision points, and a text about the item that names the measure
// that way is bound to it (docs/adr/0322).
// The note of a plugin metric says how to compare it.
func TestAMetricOfAPluginIsComparedAsItsNoteSays(t *testing.T) {
	t.Parallel()
	coverage := kind.MetricDetails{Label: "Überdeckung", Ratio: true, Rising: kind.Better}
	side := func(values map[string]float64, hidden float64) *side {
		s := withMetrics(sideOf("abc", ones("ab ac bc cb")), values)
		s.modules = map[string]int{"a": 200, "b": 100, "c": 100}
		for of, n := range s.byModule {
			n.Payload.Details = coverage
			s.byModule[of] = n
		}
		n := metricNote(hidden)
		n.Payload.Details.NotCompared = true
		s.repo["acme.hidden"] = n
		return s
	}
	// all modules lost half, so their shares of the total would be unchanged
	d := compare(t, side(map[string]float64{"acme.cover a": 0.8, "acme.cover b": 0.8}, 1), side(map[string]float64{"acme.cover a": 0.4, "acme.cover b": 0.4}, 9))
	items := append(d.repoMetrics(nil), d.moduleMetrics()...)
	if len(items) != 2 {
		t.Fatalf("got %v", keys(byTitle(items)))
	}
	first := items[0]
	if first.Title != "Überdeckung of a fell from 0.8 to 0.4" || first.Direction != kind.Worse || !near(first.Magnitude, 0.25) { // half of the value, in half of the code
		t.Errorf("got %q, %s, %v", first.Title, first.Direction, first.Magnitude)
	}
	// averages can be any size, but the magnitude is at most 1
	d = compare(t, side(map[string]float64{"acme.cover a": 10}, 1), side(map[string]float64{"acme.cover a": 400}, 1))
	if long := d.moduleMetrics(); len(long) != 1 || !near(long[0].Magnitude, 0.5) {
		t.Errorf("got %+v", long)
	}
	if !strings.HasSuffix(first.summary, "überdeckung of a fell from 0.8 to 0.4 (-50%).") {
		t.Errorf("got %q", first.summary)
	}
}

func TestALabelInASentence(t *testing.T) {
	t.Parallel()
	for label, want := range map[string]string{"Lines of code": "lines of code", "API size": "API size", "X": "x", "": ""} {
		if got := lowerFirst(label); got != want {
			t.Errorf("%q: got %q", label, got)
		}
	}
}

func TestAChangeOfModuleComplexityIsNamedForWhatItCounts(t *testing.T) {
	t.Parallel()
	d := compare(t,
		withMetrics(sideOf("ab", nil), map[string]float64{"module.complexity a": 10, "module.complexity b": 30}),
		withMetrics(sideOf("ab", nil), map[string]float64{"module.complexity a": 30, "module.complexity b": 30}))
	items := d.moduleMetrics()
	if len(items) != 1 {
		t.Fatalf("got %+v", items)
	}
	i := items[0]
	if i.Title != "Functions plus decision points of a rose from 10 to 30" ||
		i.summary != "Between x and y functions plus decision points of a rose from 10 to 30 (+200%), from 25.0% to 50.0% of the total of all modules." {
		t.Errorf("got %q and %q", i.Title, i.summary)
	}
	payload, err := canon.Marshal(i.DriftItem)
	if err != nil {
		t.Fatal(err)
	}
	pack := []*note.Note{{Kind: "drift.item", Summary: i.summary, Subjects: []note.Subject{note.About("module", "a")}, Payload: payload}}
	if problem := evidence.CheckText("The functions plus decision points of a rose from 10 to 30.", pack, nil); problem != "" {
		t.Errorf("a true text has the problem %q", problem)
	}
	if evidence.CheckText("The lines of code of a rose from 10 to 30.", pack, nil) == "" {
		t.Error("a text about lines of code passes")
	}
}

func TestADefinitionOfInstabilityIsNoChangeOfANumber(t *testing.T) {
	t.Parallel()
	for _, after := range []float64{0, 1} {
		older := withMetrics(sideOf("a", nil), map[string]float64{"module.instability a": 0})
		newer := withMetrics(sideOf("a", nil), map[string]float64{"module.instability a": after})
		of := metricOf{"module.instability", "a"}
		undefined := older.byModule[of]
		undefined.Payload.Details.Defined = new(false)
		older.byModule[of] = undefined

		null := kind.Null[float64]()
		for _, tt := range []struct {
			d             comparison
			title         string
			before, after kind.Optional[float64]
		}{
			{compare(t, older, newer), "Instability of a became defined", null, some(after)},
			{compare(t, newer, older), "Instability of a became undefined", some(after), null},
		} {
			items := tt.d.moduleMetrics()
			if len(items) != 1 || items[0].Title != tt.title || items[0].Direction != kind.Neutral || !items[0].alwaysKept() {
				t.Fatalf("got %+v", items)
			}
			equal(t, tt.title, kind.DriftMeasures{Metric: of.metric, Before: tt.before, After: tt.after, Delta: null, Relative: null}, items[0].Measures)
		}
		if got := compare(t, older, older).moduleMetrics(); len(got) != 0 {
			t.Errorf("a snapshot differs from itself: %+v", got)
		}
	}
}

func TestEmergingHotspots(t *testing.T) {
	t.Parallel()
	layout, err := config.NewLayout(kind.ModuleMap{Patterns: []kind.ModulePattern{{Pattern: java + "/{module}/**", Name: "{module}"}}, Languages: []string{"java"}})
	if err != nil {
		t.Fatal(err)
	}
	older, newer := sideOf("a", nil), sideOf("a", nil)
	older.hotspots = &table{"before", map[string]float64{invoiceService: 0.1, notifier: 0.9, "a": 0.5, "b": 0, "c": 0}}
	newer.hotspots = &table{"after", map[string]float64{invoiceService: 0.95, notifier: 0.99, "a": 0.2, "b": 0.1, "c": 0, "new": 0.97}}
	d := compare(t, older, newer)
	d.thresholds.HotspotPercentile = 0.5
	// hot now: the invoice service, the notifier and the new file. The notifier was hot before, the new file has no earlier value.
	items := d.hotspots(layout)
	if len(items) != 1 {
		t.Fatalf("got %+v", items)
	}
	i := items[0]
	equal(t, "measures", kind.DriftMeasures{Path: invoiceService, Before: some(0.1), After: some(0.95)}, i.Measures)
	if i.Title != "Emerging hotspot: InvoiceService.java" || i.Direction != kind.Worse || !near(i.Magnitude, 0.85/3) || i.file != invoiceService ||
		!slices.Equal(i.Modules, []string{"billing"}) {
		t.Errorf("got %+v", i)
	}
	if want := "Between x and y " + invoiceService + " became a hotspot: its hotspot value rose from 0.1 to 0.95."; i.summary != want {
		t.Errorf("got %q", i.summary)
	}

	// with the churn tables the item says how many commits stand behind the value
	older.churn, newer.churn = &table{"", map[string]float64{invoiceService: 0}}, &table{"", map[string]float64{invoiceService: 1}}
	i = d.hotspots(layout)[0]
	equal(t, "measures", kind.DriftMeasures{Path: invoiceService, Before: some(0.1), After: some(0.95), CommitsBefore: new(0), CommitsAfter: new(1)}, i.Measures)
	if !strings.HasSuffix(i.summary, "rose from 0.1 to 0.95, with 1 commit in the twelve months before the later snapshot and 0 before the earlier one.") {
		t.Errorf("got %q", i.summary)
	}

	newer.hotspots = nil
	if got := d.hotspots(layout); len(got) != 0 {
		t.Errorf("got %+v without a table", got)
	}
}
