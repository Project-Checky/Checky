package drift

import (
	"cmp"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
)

// The parts of drift.diff, on hand-built snapshots.

type weights map[depgraph.Pair]int

// edge is short for the pair of two modules with one letter each: "ab".
func edge(name string) depgraph.Pair { return depgraph.Pair{Src: name[:1], Dst: name[1:]} }

func sideOf(modules string, edges map[string]int) *side {
	s := &side{
		graph: "graph", modules: make(map[string]int), weights: make(weights), repo: make(map[string]thinker.Note[kind.MetricValue]),
		byModule: make(map[metricOf]thinker.Note[kind.MetricValue]),
	}
	for _, module := range strings.Split(modules, "") {
		s.modules[module] = 1
	}
	for name, weight := range edges {
		s.weights[edge(name)] = weight
	}
	return s
}

// ones returns edges with one reference each.
func ones(names string) map[string]int {
	edges := make(map[string]int)
	for _, name := range strings.Fields(names) {
		edges[name] = 1
	}
	return edges
}

func compare(t *testing.T, older, newer *side) comparison {
	t.Helper()
	return comparison{older: older, newer: newer, thresholds: thresholds(t), between: "Between x and y"}
}

func byTitle(items []item) map[string]item {
	found := make(map[string]item)
	for _, i := range items {
		found[i.Title] = i
	}
	return found
}

func TestEdgesRemovedReweightedAndToNewModules(t *testing.T) {
	t.Parallel()
	// g is gone and f is fresh: these modules exist at one snapshot only, so their edges are not reported.
	// c -> a grew by 3 references, b -> a by a factor of 4 but by 3 references: both below the thresholds.
	older := sideOf("abcg", map[string]int{"ab": 4, "ac": 10, "bc": 3, "ag": 5, "ca": 6, "ba": 1})
	newer := sideOf("abcf", map[string]int{"ab": 4, "ac": 25, "af": 7, "ca": 9, "ba": 4})
	items := byTitle(compare(t, older, newer).edges())
	if got := keys(items); !slices.Equal(got, []string{"a uses c more: 10 to 25 references", "b no longer uses c"}) {
		t.Fatalf("got %v", got)
	}
	more := items["a uses c more: 10 to 25 references"]
	equal(t, "measures", kind.DriftMeasures{Src: "a", Dst: "c", WeightBefore: new(10), WeightAfter: new(25)}, more.Measures)
	if more.Type != kind.DriftEdgeWeight || more.Direction != kind.Neutral || more.Magnitude != 15.0/49 {
		t.Errorf("got %+v", more)
	}
	gone := items["b no longer uses c"]
	equal(t, "measures", kind.DriftMeasures{Src: "b", Dst: "c", WeightBefore: new(3)}, gone.Measures)
	if gone.Type != kind.DriftEdgeRemoved || gone.Magnitude != 1.0/5+3.0/49 || gone.summary != "Between x and y b stopped using c: 3 references before, none now." {
		t.Errorf("got %+v", gone)
	}
	less := byTitle(compare(t, newer, older).edges())["a uses c less: 25 to 10 references"]
	if less.summary != "Between x and y the references from a to c fell from 25 to 10." {
		t.Errorf("got %q", less.summary)
	}
}

func TestRemovingTheLastDependencyKeepsItsMagnitude(t *testing.T) {
	t.Parallel()
	older, newer := sideOf("ab", map[string]int{"ab": 3}), sideOf("ab", nil)
	for of, value := range map[metricOf]float64{{"module.fan_out", "a"}: 1, {"module.fan_in", "b"}: 1} {
		older.byModule[of], newer.byModule[of] = metricNote(value), metricNote(0)
	}
	d := compare(t, older, newer)
	if edges := d.edges(); len(edges) != 1 || edges[0].Type != kind.DriftEdgeRemoved || edges[0].Magnitude != 1 {
		t.Errorf("got %+v", edges)
	}
	items := d.moduleMetrics()
	if len(items) != 2 || items[0].Magnitude != 1 || items[1].Magnitude != 1 {
		t.Errorf("got %+v", items)
	}
}

func TestAnEdgeThatPointsToOtherFiles(t *testing.T) {
	t.Parallel()
	older, newer := sideOf("et", map[string]int{"et": 2}), sideOf("et", map[string]int{"et": 2})
	older.imports = map[depgraph.Pair]map[importPair]importPlace{edge("et"): {
		{"ex/Service.java", "text/repository/Repo.java"}: {line: 44}, {"ex/Other.java", "text/api/Api.java"}: {line: 9},
	}}
	newer.imports = map[depgraph.Pair]map[importPair]importPlace{edge("et"): {
		{"ex/Service.java", "text/api/Api.java"}: {line: 45}, {"ex/Other.java", "text/api/Api.java"}: {line: 9},
	}}
	d := compare(t, older, newer)
	i := byTitle(d.edges())["e imports other files of t: 1 added, 1 removed"]
	if want := "Between x and y e changed which files of t it imports: 1 added (Service.java now imports api/Api.java), 1 removed (Service.java no " +
		"longer imports repository/Repo.java); 2 references before, 2 now."; i.summary != want {
		t.Errorf("got  %q\nwant %q", i.summary, want)
	}
	if i.Type != kind.DriftEdgeTargets || i.Magnitude != 1 { // two changed imports of two references
		t.Errorf("got %+v", i)
	}
	equal(t, "added", []kind.AddedImport{{SrcFile: "ex/Service.java", DstFile: "text/api/Api.java", Line: 45}}, i.Measures.Added)
	equal(t, "removed", []kind.ImportPair{{SrcFile: "ex/Service.java", DstFile: "text/repository/Repo.java"}}, i.Measures.Removed)
	equal(t, "locations", []kind.Location{{Path: "ex/Service.java", Start: 45, End: 45, Role: "import of Api.java"}}, i.Locations)

	if got := compare(t, older, older).edges(); len(got) != 0 {
		t.Errorf("a snapshot differs from itself: %+v", got)
	}
	d.thresholds.DriftEdgeTargetsMax = 0
	if got := d.edges(); len(got) != 0 {
		t.Errorf("got %+v beyond the limit", got)
	}
}

func TestCyclesAddedGrownShrunkAndRemoved(t *testing.T) {
	t.Parallel()
	const modules = "abcpqrxymn"
	older := sideOf(modules, ones("ab ba pq qr rp xy yx"))
	newer := sideOf(modules, ones("ab bc ca pq qp xy mn nm"))
	items := byTitle(compare(t, older, newer).cycles())
	if got := keys(items); !slices.Equal(got, []string{
		"Module cycle between x and y is gone", "Module cycle grew to 3 modules: c joined", "Module cycle of 3 modules lost r", "New module cycle between m and n",
	}) {
		t.Fatalf("got %v", got)
	}
	grown := items["Module cycle grew to 3 modules: c joined"]
	equal(t, "measures", kind.DriftMeasures{Modules: []string{"a", "b", "c"}, Joined: []string{"c"}}, grown.Measures)
	if grown.Type != kind.DriftCycleAdded || grown.Direction != kind.Worse || grown.Magnitude != 0.1 || !slices.Equal(grown.GraphSelectors, []string{"a->b", "b->c", "c->a"}) {
		t.Errorf("got %+v", grown)
	}
	if want := "Between x and y the module cycle around a and b gained c and now has 3 modules."; grown.summary != want {
		t.Errorf("got %q", grown.summary)
	}
	shrunk := items["Module cycle of 3 modules lost r"]
	equal(t, "measures", kind.DriftMeasures{Modules: []string{"p", "q", "r"}, Left: []string{"r"}}, shrunk.Measures)
	if want := "Between x and y r left the module cycle of 3 modules around p and q."; shrunk.Type != kind.DriftCycleRemoved || shrunk.Direction != kind.Better || shrunk.summary != want {
		t.Errorf("got %+v", shrunk)
	}
	if items["New module cycle between m and n"].Magnitude != 0.2 || items["Module cycle between x and y is gone"].Direction != kind.Better {
		t.Errorf("got %+v", items)
	}
	if got := compare(t, older, older).cycles(); len(got) != 0 {
		t.Errorf("a snapshot differs from itself: %+v", got)
	}
}

func TestCyclesMergeAndSplitWithoutAContradictoryCount(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		more      string // edges of the one cycle
		left      []string
		direction string // of the split
	}{
		"the same modules":           {"", []string{}, kind.Neutral},
		"one module joins or leaves": {" de ea", []string{"e"}, kind.Better},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			two, one := sideOf("abcde", ones("ab ba cd dc")), sideOf("abcde", ones("ab ba cd dc bc da"+tt.more))
			two.repo["repo.cycle_count"], one.repo["repo.cycle_count"] = metricNote(2), metricNote(1)
			pairs, whole := [][]string{{"a", "b"}, {"c", "d"}}, slices.Concat([]string{"a", "b", "c", "d"}, tt.left)

			d := compare(t, two, one)
			merged := d.cycles()
			if len(merged) != 1 || merged[0].Type != kind.DriftCycleMerged || merged[0].Direction != kind.Worse {
				t.Fatalf("got %+v", merged)
			}
			equal(t, "merged", kind.DriftMeasures{Modules: whole, ModulesBefore: pairs, ModulesAfter: [][]string{whole}, Joined: tt.left}, merged[0].Measures)
			if lower := d.repoMetrics(merged); len(lower) != 1 || lower[0].Direction != kind.Neutral || !strings.HasSuffix(lower[0].summary, " because module cycles merged.") {
				t.Errorf("got %+v", lower)
			}

			d = compare(t, one, two)
			split := d.cycles()
			if len(split) != 1 || split[0].Type != kind.DriftCycleSplit || split[0].Direction != tt.direction {
				t.Fatalf("got %+v", split)
			}
			equal(t, "split", kind.DriftMeasures{Modules: whole, ModulesBefore: [][]string{whole}, ModulesAfter: pairs, Left: tt.left}, split[0].Measures)
			if higher := d.repoMetrics(split); len(higher) != 1 || higher[0].Direction != kind.Neutral || !strings.HasSuffix(higher[0].summary, ", with module cycles splitting.") {
				t.Errorf("got %+v", higher)
			}
		})
	}
}

func TestModulesOfOneSnapshotOnlyAreOneItem(t *testing.T) {
	t.Parallel()
	older, newer := sideOf("abg", nil), sideOf("abfh", nil)
	items := compare(t, older, newer).moduleSet()
	if len(items) != 1 {
		t.Fatalf("got %+v", items)
	}
	i := items[0]
	equal(t, "measures", kind.DriftMeasures{
		Metric: "repo.modules", Before: some(3), After: some(4), Delta: some(1), Relative: some(0.3333), AddedModules: []string{"f", "h"}, RemovedModules: []string{"g"},
	}, i.Measures)
	if i.Title != "Modules went from 3 to 4: 2 added, 1 removed" || i.Magnitude != 0.75 ||
		i.summary != "Between x and y the number of modules went from 3 to 4: 2 added (f and h), 1 removed (g)." {
		t.Errorf("got %+v", i)
	}
	if got := compare(t, older, older).moduleSet(); len(got) != 0 {
		t.Errorf("a snapshot differs from itself: %+v", got)
	}
}

func TestLargestFirst(t *testing.T) {
	t.Parallel()
	a := thinker.Note[kind.DriftItem]{Note: &note.Note{ID: "a"}, Payload: kind.DriftItem{Magnitude: 0.5}}
	b := thinker.Note[kind.DriftItem]{Note: &note.Note{ID: "b"}, Payload: kind.DriftItem{Magnitude: 0.5}}
	c := thinker.Note[kind.DriftItem]{Note: &note.Note{ID: "c"}, Payload: kind.DriftItem{Magnitude: 0.9}}
	list := []thinker.Note[kind.DriftItem]{b, a, c}
	slices.SortFunc(list, largestFirst)
	if got := strings.Join(thinker.IDs(list), cmp.Or("", " ")); got != "c a b" {
		t.Errorf("got %s", got)
	}
}
