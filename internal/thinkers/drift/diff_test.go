package drift

import (
	"maps"
	"slices"
	"strings"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/scenetest"
)

// diffScene compares the recorded snapshots of the example. Without kinds it gives all that drift.diff reads.
func diffScene(t *testing.T, edit func(*scenetest.Scene), kinds ...string) *scenetest.Scene {
	t.Helper()
	s := scenetest.New(t)
	if len(kinds) == 0 {
		kinds = []string{"code.dependency_graph", "metric.value", "api.surface"}
	}
	s.GiveRecorded(t, kinds...)
	if edit != nil {
		edit(s)
	}
	s.Run(t, driftDiff{})
	return s
}

// itemsOf returns the drift items of a pair, the largest first.
func itemsOf(t *testing.T, s *scenetest.Scene, label string) []thinker.Note[kind.DriftItem] {
	t.Helper()
	items := s.Notes[kind.DriftItem](t, label, "drift.item")
	slices.SortFunc(items, largestFirst)
	return items
}

// ofType returns the items of a type by their title.
func ofType(items []thinker.Note[kind.DriftItem], typ string) map[string]thinker.Note[kind.DriftItem] {
	found := make(map[string]thinker.Note[kind.DriftItem])
	for _, n := range items {
		if n.Payload.Type == typ {
			found[n.Payload.Title] = n
		}
	}
	return found
}

func keys[T any](m map[string]T) []string { return slices.Sorted(maps.Keys(m)) }

func typesOf(items []thinker.Note[kind.DriftItem]) []string {
	var types []string
	for _, n := range items {
		types = append(types, n.Payload.Type)
	}
	slices.Sort(types)
	return types
}

func some(value float64) kind.Optional[float64] { return kind.Some(value) }

// equal reports a difference of two values that may hold an Optional.
func equal[T any](t *testing.T, what string, want, got T) {
	t.Helper()
	if diff := gocmp.Diff(want, got, gocmp.AllowUnexported(kind.Optional[float64]{}, kind.Optional[int]{})); diff != "" {
		t.Errorf("%s (- want, + got):\n%s", what, diff)
	}
}

func TestDriftDiffOnTheExample(t *testing.T) {
	t.Parallel()
	s := diffScene(t, nil)
	pair := s.Frame(t, "t0..head")
	items := itemsOf(t, s, "t0..head")

	t.Run("new usages with their import lines", func(t *testing.T) {
		usages := ofType(items, kind.DriftNewUsage)
		if got := keys(usages); !slices.Equal(got, []string{"New usage: billing uses orders", "New usage: notifications uses billing"}) {
			t.Fatalf("got %v", got)
		}
		n := usages["New usage: billing uses orders"]
		equal(t, "item", kind.DriftItem{
			Type: kind.DriftNewUsage, Title: "New usage: billing uses orders", FromCommit: pair.CommitFrom, ToCommit: pair.Commit, Direction: kind.Neutral,
			Magnitude: textutil.Round(1.0/11+2.0/13, 6), // one of the 11 module edges of the later graph, plus 2 of its 13 references
			Measures:  kind.DriftMeasures{Src: "billing", Dst: "orders", WeightAfter: new(2)}, Modules: []string{"billing", "orders"},
			GraphSelectors: []string{"billing->orders"}, Changes: []string{},
			Locations: []kind.Location{
				{Path: invoiceService, Start: 3, End: 3, Role: "import of Order.java"}, {Path: invoiceService, Start: 4, End: 4, Role: "import of OrderService.java"},
			},
		}, n.Payload)
		if n.Summary != "Between t0 and head billing started to use orders: 2 references now, none before." || n.Level != 2 || n.Frame != pair.Key {
			t.Errorf("got %q at level %d in %s", n.Summary, n.Level, n.Frame)
		}
		if want := []note.Subject{note.About("module", "billing"), note.About("module", "orders")}; !slices.Equal(n.Subjects, want) {
			t.Errorf("got the subjects %v", n.Subjects)
		}
		if from := s.Related(t, n.ID, note.DerivedFrom); len(from) != 2 {
			t.Errorf("it is derived from %d notes and not from both graphs", len(from))
		}
		evidence := s.Related(t, n.ID, note.Evidence)
		if len(evidence) != 1 || evidence[0].Frame != note.SnapshotKey(pair.Commit) || evidence[0].Selector != "billing->orders" {
			t.Errorf("got the evidence %+v", evidence)
		}
		equal(t, "locations", []kind.Location{{Path: notifier, Start: 3, End: 3, Role: "import of BillingApi.java"}},
			usages["New usage: notifications uses billing"].Payload.Locations)
	})

	t.Run("the new cycle", func(t *testing.T) {
		n := ofType(items, kind.DriftCycleAdded)["New module cycle between billing and orders"]
		if n.Note == nil || len(ofType(items, kind.DriftCycleRemoved)) != 0 {
			t.Fatalf("got %v", typesOf(items))
		}
		equal(t, "measures", kind.DriftMeasures{Modules: []string{"billing", "orders"}}, n.Payload.Measures)
		if n.Payload.Direction != kind.Worse || n.Payload.Magnitude != 0.25 || !slices.Equal(n.Payload.GraphSelectors, []string{"billing->orders", "orders->billing"}) {
			t.Errorf("got %+v", n.Payload) // two of eight modules
		}
		if n.Summary != "Between t0 and head a module cycle appeared between billing and orders." {
			t.Errorf("got %q", n.Summary)
		}
	})

	t.Run("the metrics", func(t *testing.T) {
		repo, module := make(map[string]thinker.Note[kind.DriftItem]), make(map[string]thinker.Note[kind.DriftItem])
		for _, n := range ofType(items, kind.DriftMetricDelta) {
			if len(n.Payload.Modules) == 0 {
				repo[n.Payload.Measures.Metric] = n
			} else {
				module[n.Payload.Measures.Metric+" "+n.Payload.Modules[0]] = n
			}
		}
		// the eight modules are the same at both snapshots: no item on repo.modules
		if got := keys(repo); !slices.Equal(got, []string{
			"repo.cross_module_refs", "repo.cycle_count", "repo.file_cycle_count", "repo.files", "repo.loc", "repo.module_edges",
		}) {
			t.Errorf("got %v", got)
		}
		refs := repo["repo.cross_module_refs"]
		equal(t, "measures", kind.DriftMeasures{Metric: "repo.cross_module_refs", Before: some(10), After: some(13), Delta: some(3), Relative: some(0.3)}, refs.Payload.Measures)
		if refs.Payload.Title != "References between modules rose from 10 to 13" || refs.Payload.Magnitude != 0.3 ||
			refs.Summary != "Between t0 and head references between modules rose from 10 to 13 (+30%)." {
			t.Errorf("got %q and %q with %v", refs.Payload.Title, refs.Summary, refs.Payload.Magnitude)
		}
		if repo["repo.cycle_count"].Payload.Direction != kind.Worse || repo["repo.loc"].Payload.Direction != kind.Neutral {
			t.Error("more cycles are worse, more lines are not")
		}
		fanOut := module["module.fan_out billing"]
		if p := fanOut.Payload; p.Title != "Fan-out of billing rose from 1 to 2" || p.Direction != kind.Worse || *p.Measures.ShareBefore != 0.1429 || p.Magnitude != 0.090909 {
			t.Errorf("got %+v", p)
		}
		// orders doubled, but the repository grew faster: no drift in its lines
		if _, billing := module["module.loc billing"]; !billing {
			t.Error("the lines of billing are missing")
		}
		if _, orders := module["module.loc orders"]; orders {
			t.Error("the lines of orders drifted")
		}
		for key := range module {
			if metric, _, _ := strings.Cut(key, " "); !compared(metric, kind.MetricDetails{}) {
				t.Errorf("got %s", key)
			}
		}
	})

	t.Run("an edge that stays and loses one import", func(t *testing.T) {
		// StockService dropped the helper, StockAudit still imports it
		if len(ofType(items, kind.DriftEdgeRemoved)) != 0 || len(ofType(items, kind.DriftEdgeWeight)) != 0 {
			t.Errorf("got %v", typesOf(items))
		}
		targets := ofType(items, kind.DriftEdgeTargets)
		lost := targets["inventory imports other files of shared: 0 added, 1 removed"]
		gained := targets["orders imports other files of billing: 1 added, 0 removed"]
		if len(targets) != 2 || lost.Note == nil || gained.Note == nil {
			t.Fatalf("got %v", keys(targets))
		}
		equal(t, "measures", kind.DriftMeasures{
			Src: "inventory", Dst: "shared", WeightBefore: new(2), WeightAfter: new(1), AddedCount: new(0), RemovedCount: new(1), Added: []kind.AddedImport{},
			Removed: []kind.ImportPair{{SrcFile: java + "/inventory/service/StockService.java", DstFile: java + "/shared/util/Strings.java"}},
		}, lost.Payload.Measures)
		if want := "Between t0 and head inventory changed which files of shared it imports: 1 removed (StockService.java no longer imports " +
			"util/Strings.java); 2 references before, 1 now."; lost.Summary != want {
			t.Errorf("got  %q\nwant %q", lost.Summary, want)
		}
		equal(t, "locations", []kind.Location{{Path: java + "/orders/service/OrderService.java", Start: 6, End: 6, Role: "import of InvoiceService.java"}}, gained.Payload.Locations)
		if gained.Payload.Magnitude != textutil.Round(1.0/13, 6) {
			t.Errorf("got the magnitude %v", gained.Payload.Magnitude)
		}
	})

	t.Run("the new endpoint", func(t *testing.T) {
		n := ofType(items, kind.DriftAPIAdded)["New endpoint: DELETE /api/orders/{id}"]
		if n.Note == nil {
			t.Fatalf("got %v", typesOf(items))
		}
		for _, item := range items {
			if strings.HasPrefix(item.Payload.Type, "api_") && item.ID != n.ID {
				t.Errorf("got %q too", item.Payload.Title)
			}
		}
		equal(t, "measures", kind.DriftMeasures{Method: "DELETE", Path: "/api/orders/{id}", Handler: new("cancelOrder"), File: orderResource, Line: kind.Some(19)}, n.Payload.Measures)
		equal(t, "locations", []kind.Location{{Path: orderResource, Start: 19, End: 19, Role: "endpoint"}}, n.Payload.Locations)
		if n.Payload.Magnitude != 0.333333 || !slices.Equal(n.Subjects, []note.Subject{note.About("module", "orders")}) {
			t.Errorf("got %v about %v", n.Payload.Magnitude, n.Subjects)
		}
		for _, from := range s.Related(t, n.ID, note.DerivedFrom) {
			if from.Kind != "api.surface" {
				t.Errorf("it is derived from %s", from.Kind)
			}
		}
	})
}

func TestLightPairsKeepTheItemsAboveTheFloor(t *testing.T) {
	t.Parallel()
	const floor, step = 0.2, "t0..2025-07"
	s := diffScene(t, func(s *scenetest.Scene) { s.Repo.Ranking.Thresholds.DriftLightMinMagnitude = floor })
	small := func(n thinker.Note[kind.DriftItem]) bool { return n.Payload.Magnitude < floor }
	if !slices.ContainsFunc(itemsOf(t, s, "t0..head"), small) {
		t.Error("the key pair lost its small items")
	}
	light := 0
	for _, label := range []string{"2025-01..t0", step, "2025-07..2025-10", "2025-10..2026-01", "2026-01..2026-04", "2026-04..2026-07", "2026-07..2026-10", "2026-10..head"} {
		items := itemsOf(t, s, label)
		light += len(items)
		if slices.ContainsFunc(items, small) {
			t.Errorf("%s has an item below the floor", label)
		}
	}
	before := itemsOf(t, s, step)
	if light == 0 || len(before) == 0 {
		t.Fatal("no light step has an item")
	}
	// the step in which billing started to use orders
	if _, found := ofType(before, kind.DriftNewUsage)["New usage: billing uses orders"]; !found || !strings.HasPrefix(before[0].Summary, "Between t0 and 2025-07 ") {
		t.Errorf("got %q first", before[0].Summary)
	}

	// a light pair that becomes a key pair is compared again on the same board
	s.Repo.Compare = [][]string{{"t0", "head"}, {"t0", "2025-07"}}
	s.Run(t, driftDiff{})
	after := itemsOf(t, s, step)
	if s.Frame(t, step).Light || !slices.ContainsFunc(after, small) {
		t.Error("the pair still has no small items")
	}
	for _, id := range thinker.IDs(before) {
		if !slices.Contains(thinker.IDs(after), id) {
			t.Errorf("%s is gone", id)
		}
	}
}

// graphItems are the types of the items of the example that need nothing but the two graphs.
var graphItems = []string{"cycle_added", "edge_targets", "edge_targets", "new_usage", "new_usage"}

func TestTheGraphItemsNeedNoMetricsAndEndpoints(t *testing.T) {
	t.Parallel()
	s := diffScene(t, nil, "code.dependency_graph")
	if got := typesOf(itemsOf(t, s, "t0..head")); !slices.Equal(got, graphItems) {
		t.Errorf("got %v", got)
	}
}

func TestAPartThatOnlyOneSnapshotHasIsLeftOutAndNamedInTheLog(t *testing.T) {
	t.Parallel()
	s := diffScene(t, func(s *scenetest.Scene) {
		s.Give("head", scenetest.Recorded(t, "head", "metric.value")...)
		s.Give("t0", scenetest.Recorded(t, "t0", "api.surface")...)
	}, "code.dependency_graph")
	if got := typesOf(itemsOf(t, s, "t0..head")); !slices.Equal(got, graphItems) {
		t.Errorf("got %v", got)
	}
	for _, text := range []string{"t0..head: only head has metric notes", "t0..head: only t0 has an api.surface note"} {
		if !s.Said(text) {
			t.Errorf("%q is not in the log %q", text, s.Lines)
		}
	}
	if s.LastRun(t, "drift.diff", "t0..head").Status != board.Done {
		t.Error("the run is not done")
	}
}

func TestASnapshotWithoutAGraphIsNotCompared(t *testing.T) {
	t.Parallel()
	s := scenetest.New(t)
	s.Repo.QuarterlySince = ""
	s.Give("head", scenetest.Recorded(t, "head", "code.dependency_graph")...)
	s.Run(t, driftDiff{})
	if !s.Said("t0..head: t0 has no dependency graph, nothing to compare") || len(itemsOf(t, s, "t0..head")) != 0 {
		t.Errorf("the log says %q", s.Lines)
	}
}

func TestNumbersAndLists(t *testing.T) {
	t.Parallel()
	for value, want := range map[float64]string{10: "10", 0: "0", 0.95: "0.95", 0.1234: "0.123", 1200: "1200", -2.5: "-2.5"} {
		if got := number(value); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	for want, names := range map[string]string{"a": "a", "a and b": "a b", "a, b, c and d": "a b c d", "a, b, c and 3 more": "a b c d e f"} {
		if got := listing(strings.Fields(names)); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
