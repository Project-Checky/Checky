package findings

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinkers/scenetest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
)

func TestDetectorStructureOnTheExample(t *testing.T) {
	t.Parallel()
	s := scenetest.New(t)
	s.GiveRecorded(t, "code.dependency_graph", "metric.value")
	s.Run(t, detectorStructure{})

	t.Run("the module cycle names the weakest edge", func(t *testing.T) {
		if len(s.Findings(t, "t0", "cycle.module")) != 0 {
			t.Error("the cycle was there at t0")
		}
		found := s.Findings(t, "head", "cycle.module")
		n := found["cycle.module:billing|orders"]
		if len(found) != 1 || n.Note == nil {
			t.Fatalf("got %v", keys(found))
		}
		want := kind.ModuleCycleMeasures{
			Modules: 2, Edges: 2, WeakestEdge: "billing->orders", WeakestEdgeWeight: 2, References: 4, FileEdges: 4,
		}
		if got := scenetest.Decode[kind.ModuleCycleMeasures](t, n.Payload.Measures); got != want {
			t.Errorf("got the measures %+v", got)
		}
		if want := "Module cycle between billing and orders: 2 dependencies between them close the circle, and the weakest is billing -> " +
			"orders with 2 references."; n.Summary != want {
			t.Errorf("got  %q\nwant %q", n.Summary, want)
		}
		// the locations are the import lines of the weakest edge
		role := "billing uses orders here: the dependency with the fewest references in the cycle"
		if diff := cmp.Diff([]kind.Location{{Path: invoiceService, Start: 3, End: 3, Role: role}, {Path: invoiceService, Start: 4, End: 4, Role: role}},
			n.Payload.Locations); diff != "" {
			t.Errorf("locations (- want, + got):\n%s", diff)
		}
		if n.Subjects[0] != note.About("module", "billing") || n.Subjects[1] != note.About("module", "orders") {
			t.Errorf("got the subjects %v", n.Subjects)
		}
		evidence := s.Targets(t, n.ID, note.Evidence)
		for _, want := range []scenetest.Target{
			{Kind: "code.dependency_graph", Selector: "billing->orders"}, {Kind: "code.dependency_graph", Selector: "orders->billing"}, {Kind: "metric.value"},
		} {
			if !slices.Contains(evidence, want) {
				t.Errorf("%v is not in the evidence %v", want, evidence)
			}
		}
	})

	t.Run("the file cycle shows both imports", func(t *testing.T) {
		if len(s.Findings(t, "t0", "cycle.file")) != 0 {
			t.Error("the cycle was there at t0")
		}
		found := s.Findings(t, "head", "cycle.file")
		n := found["cycle.file:"+invoiceService+"|"+orderService]
		if len(found) != 1 || n.Note == nil {
			t.Fatalf("got %v", keys(found))
		}
		want := kind.FileCycleMeasures{Files: 2, Modules: 2, FileEdges: 2, ThinnestLinks: []kind.ThinLink{}}
		if diff := cmp.Diff(want, scenetest.Decode[kind.FileCycleMeasures](t, n.Payload.Measures)); diff != "" {
			t.Errorf("measures (- want, + got):\n%s", diff)
		}
		if n.Payload.Title != "File cycle between InvoiceService.java and OrderService.java" || n.Subjects[0] != note.About("file", invoiceService) {
			t.Errorf("got %q about %v", n.Payload.Title, n.Subjects)
		}
		if diff := cmp.Diff([]kind.Location{
			{Path: invoiceService, Start: 4, End: 4, Role: "InvoiceService.java uses OrderService.java"},
			{Path: orderService, Start: 6, End: 6, Role: "OrderService.java uses InvoiceService.java"},
		}, n.Payload.Locations); diff != "" {
			t.Errorf("locations (- want, + got):\n%s", diff)
		}
	})

	t.Run("hubs and the oversized module", func(t *testing.T) {
		hubs := s.Findings(t, "head", "hub")
		if got := keys(hubs); !slices.Equal(got, []string{"hub:billing", "hub:orders"}) {
			t.Fatalf("got %v", got)
		}
		hub := hubs["hub:orders"]
		got := scenetest.Decode[kind.HubMeasures](t, hub.Payload.Measures)
		if diff := cmp.Diff(kind.HubMeasures{FanIn: 2, FanOut: 2, FanInCut: 2, FanOutCut: 2, Percentile: 0.8}, got); diff != "" {
			t.Errorf("measures (- want, + got):\n%s", diff)
		}
		if hub.Payload.Title != "Module orders is a hub: 2 modules depend on it and it depends on 2 modules" {
			t.Errorf("got %q", hub.Payload.Title)
		}
		for _, place := range hub.Payload.Locations {
			if place.Start != place.End || !strings.Contains(place.Role, "uses") {
				t.Errorf("got the location %+v", place)
			}
		}
		metrics := 0
		for _, target := range s.Targets(t, hub.ID, note.Evidence) {
			if target.Kind == "metric.value" {
				metrics++
			}
		}
		if metrics != 2 {
			t.Errorf("the hub rests on %d metrics", metrics)
		}

		big := s.Findings(t, "head", "oversized_component")["oversized_component:orders"]
		size := scenetest.Decode[kind.OversizedMeasures](t, big.Payload.Measures)
		if size.LOC != 545 || size.Ratio == nil || *size.Ratio != 47.4 {
			t.Errorf("got the measures %+v", size)
		}
		if want := (kind.Location{Path: orderService, Start: 1, End: 30, Role: "largest file of orders: 506 lines of code"}); big.Payload.Locations[0] != want {
			t.Errorf("got the location %+v", big.Payload.Locations[0])
		}
	})

}

func TestTheCapKeepsTheStrongestAndLogsTheRest(t *testing.T) {
	t.Parallel()
	s := scenetest.New(t)
	s.Repo.Limits.MaxCandidatesPerDetector = 1
	s.GiveRecorded(t, "code.dependency_graph", "metric.value")
	s.Run(t, detectorStructure{})
	if got := keys(s.Findings(t, "head", "hub")); !slices.Equal(got, []string{"hub:billing"}) { // same strength: the first by name
		t.Errorf("got %v", got)
	}
	if !s.Said("hub: 2 found, the 1 strongest kept, 1 dropped") {
		t.Errorf("the log says %q", s.Lines)
	}
}

// fileEdge is an import of a graph that a test states itself.
type fileEdge struct {
	src, dst  string
	line      int
	heuristic bool
}

// graphNotes returns the dependency graph of some files, with their modules, and the metrics that metric.structure measures
// on it. A module has 100 lines.
func graphNotes(files map[string]string, edges []fileEdge) []note.Draft {
	graph := kind.FileGraph{Files: slices.Sorted(maps.Keys(files)), Edges: []kind.FileEdge{}}
	for _, module := range slices.Compact(slices.Sorted(maps.Values(files))) {
		if module != "" {
			graph.Modules = append(graph.Modules, module)
		}
	}
	for _, path := range graph.Files {
		graph.FileModule = append(graph.FileModule, slices.Index(graph.Modules, files[path]))
		graph.FileTest = append(graph.FileTest, 0)
	}
	weights := make(map[depgraph.Pair]int)
	users := make(map[string]map[string]bool)
	for _, e := range edges {
		flag := 0
		if e.heuristic {
			flag = 1
		}
		graph.Edges = append(graph.Edges, kind.FileEdge{slices.Index(graph.Files, e.src), slices.Index(graph.Files, e.dst), e.line, flag})
		if users[e.dst] == nil {
			users[e.dst] = make(map[string]bool)
		}
		users[e.dst][e.src] = true
		if a, b := files[e.src], files[e.dst]; a != "" && b != "" && a != b {
			weights[depgraph.Pair{Src: a, Dst: b}]++
		}
	}
	payload := kind.DependencyGraph{Commit: "of a test", Modules: []kind.ModuleNode{}, ModuleEdges: []kind.ModuleEdge{}}
	repo := note.About("repo", "shop")
	var notes []note.Draft
	measure := func(module, metric string, value float64) {
		notes = append(notes, note.Draft{
			Kind: "metric.value", Summary: fmt.Sprintf("%s of %s is %v.", metric, module, value), Subjects: []note.Subject{note.About("module", module)},
			Payload: kind.MetricValue{Metric: metric, Scope: "module", Value: &value},
		})
	}
	for pair, weight := range weights {
		payload.ModuleEdges = append(payload.ModuleEdges, kind.ModuleEdge{Src: pair.Src, Dst: pair.Dst, Weight: weight})
	}
	slices.SortFunc(payload.ModuleEdges, func(a, b kind.ModuleEdge) int { return strings.Compare(a.Src+a.Dst, b.Src+b.Dst) })
	for _, module := range graph.Modules {
		payload.Modules = append(payload.Modules, kind.ModuleNode{Name: module, LOC: 100})
		in, out := 0, 0
		for pair := range weights {
			if pair.Dst == module {
				in++
			}
			if pair.Src == module {
				out++
			}
		}
		instability := 0.0
		if in+out > 0 {
			instability = textutil.Round(float64(out)/float64(in+out), 4)
		}
		measure(module, "module.fan_in", float64(in))
		measure(module, "module.fan_out", float64(out))
		measure(module, "module.instability", instability)
		measure(module, "module.loc", 100)
	}
	rows := make(map[string]float64)
	for _, path := range graph.Files {
		rows[path] = float64(len(users[path]))
	}
	return append(notes,
		note.Draft{Kind: "code.dependency_graph", Summary: "A test graph.", Subjects: []note.Subject{repo}, Payload: payload, Attachment: graph},
		tableNote("file.fan_in", rows))
}

func tableNote(metric string, rows map[string]float64) note.Draft {
	return note.Draft{
		Kind: "metric.value", Summary: "Table " + metric + ".", Subjects: []note.Subject{note.About("repo", "shop")},
		Payload:    kind.MetricValue{Metric: metric, Scope: "file_table", Value: new(float64(len(rows)))},
		Attachment: kind.MetricRows{Rows: rows},
	}
}

func structureOf(t *testing.T, files map[string]string, edges []fileEdge) *scenetest.Scene {
	t.Helper()
	s := scenetest.New(t)
	s.Repo.QuarterlySince = ""
	s.Give("head", graphNotes(files, edges)...)
	s.Run(t, detectorStructure{})
	return s
}

func TestUnstableDependency(t *testing.T) {
	t.Parallel()
	files := make(map[string]string)
	for _, module := range strings.Split("abcdef", "") {
		files[module+"/"+strings.ToUpper(module)+".java"] = module
	}
	// a is used by b, c and d and uses e. e is used by a only and uses f.
	s := structureOf(t, files, []fileEdge{
		{"b/B.java", "a/A.java", 3, false}, {"c/C.java", "a/A.java", 3, false}, {"d/D.java", "a/A.java", 3, false},
		{"a/A.java", "e/E.java", 7, false}, {"e/E.java", "f/F.java", 3, false},
	})
	found := s.Findings(t, "head", "unstable_dependency")
	n := found["unstable_dependency:a"]
	if len(found) != 1 || n.Note == nil {
		t.Fatalf("got %v", keys(found))
	}
	want := kind.UnstableDependencyMeasures{
		Instability: 0.25, Dependencies: 1, LessStable: 1, Share: 1, Worst: "e", WorstInstability: 0.5, WorstReferences: 1,
	}
	if got := scenetest.Decode[kind.UnstableDependencyMeasures](t, n.Payload.Measures); got != want {
		t.Errorf("got the measures %+v", got)
	}
	if diff := cmp.Diff([]kind.Location{{Path: "a/A.java", Start: 7, End: 7, Role: "a (instability 0.25) uses e (instability 0.50) here"}},
		n.Payload.Locations); diff != "" {
		t.Errorf("locations (- want, + got):\n%s", diff)
	}
	if !slices.Equal(n.Payload.GraphSelectors, []string{"a->e"}) || !slices.Equal(n.Payload.Modules, []string{"a", "e"}) ||
		!strings.Contains(n.Payload.Title, "depends on 1 less stable module,") {
		t.Errorf("got %+v", n.Payload)
	}
}

func TestALargeFileCycleIsOneFindingWithAStableKey(t *testing.T) {
	t.Parallel()
	// a ring of eight files: six in module a, spread over two folders, and two in module b
	ring := []string{"a/x/F0.java", "a/x/F1.java", "a/x/F2.java", "a/y/G0.java", "a/y/G1.java", "a/y/G2.java", "b/H0.java", "b/H1.java"}
	files := make(map[string]string)
	var edges []fileEdge
	for i, path := range ring {
		files[path] = path[:1]
		edges = append(edges, fileEdge{path, ring[(i+1)%len(ring)], 10 + i, i == 0})
	}
	s := structureOf(t, files, edges)
	found := s.Findings(t, "head", "cycle.file")
	n := found["cycle.file:a|b|6-20"]
	if len(found) != 1 || n.Note == nil {
		t.Fatalf("got %v", keys(found))
	}
	if n.Payload.Title != "File cycle of 8 files in modules a and b" {
		t.Errorf("got %q", n.Payload.Title)
	}
	// links between modules come first, then links between folders, then links inside a folder
	want := kind.FileCycleMeasures{Files: 8, Modules: 2, FileEdges: 8, HeuristicFileEdges: 1, ThinnestLinks: []kind.ThinLink{
		{From: "a", To: "b", References: 1, Between: "modules"}, {From: "b", To: "a", References: 1, Between: "modules"},
		{From: "a/x", To: "a/y", References: 1, Between: "folders"}, {From: "b", To: "b", References: 1, Between: "folder"},
		{From: "a/x", To: "a/x", References: 2, Between: "folder"},
	}}
	if diff := cmp.Diff(want, scenetest.Decode[kind.FileCycleMeasures](t, n.Payload.Measures)); diff != "" {
		t.Errorf("measures (- want, + got):\n%s", diff)
	}
	if want := (kind.Location{Path: "a/y/G2.java", Start: 15, End: 15,
		Role: "G2.java uses H0.java: one of 1 reference from a to b in the cycle"}); n.Payload.Locations[0] != want {
		t.Errorf("got the location %+v", n.Payload.Locations[0])
	}
	if !slices.Equal(n.Payload.GraphSelectors, []string{"a->b", "b->a"}) || len(n.Payload.Files) != 8 || n.Payload.Members != nil {
		t.Errorf("got %+v", n.Payload)
	}
	if got := keys(s.Findings(t, "head", "cycle.module")); !slices.Equal(got, []string{"cycle.module:a|b"}) {
		t.Errorf("got the module cycles %v", got)
	}
}

func TestFileHub(t *testing.T) {
	t.Parallel()
	// the hub is used by five files and uses five files, the others have one edge each
	files := map[string]string{"m/hub.java": "m"}
	var edges []fileEdge
	for i := range 5 {
		user, used := fmt.Sprintf("u/U%d.java", i), fmt.Sprintf("d/D%d.java", i)
		files[user], files[used] = "u", "d"
		edges = append(edges, fileEdge{user, "m/hub.java", 3, false}, fileEdge{"m/hub.java", used, 4 + i, false})
	}
	n := structureOf(t, files, edges).Findings(t, "head", "hub")["hub:m/hub.java"]
	if n.Note == nil {
		t.Fatal("the hub is not found")
	}
	got := scenetest.Decode[kind.HubMeasures](t, n.Payload.Measures)
	if got.FanIn != 5 || got.FanOut != 5 || got.FileEdges == nil || *got.FileEdges != 10 || got.HeuristicFileEdges == nil || *got.HeuristicFileEdges != 0 {
		t.Errorf("got the measures %+v", got)
	}
	if want := (kind.Location{Path: "m/hub.java", Start: 4, End: 8, Role: "hub.java uses 5 files of the repo"}); n.Payload.Locations[0] != want {
		t.Errorf("got the location %+v", n.Payload.Locations[0])
	}
	if want := []note.Subject{note.About("file", "m/hub.java"), note.About("module", "m")}; !slices.Equal(n.Subjects, want) {
		t.Errorf("got the subjects %v", n.Subjects)
	}
}

func TestFileCyclesWithoutAModuleKeepTheirLocationsAndTheOtherFindings(t *testing.T) {
	t.Parallel()
	files := map[string]string{"a/A.java": "a", "b/B.java": "b"}
	edges := []fileEdge{{"loose/F1.java", "loose/F0.java", 4, false}, {"a/A.java", "b/B.java", 3, false}, {"b/B.java", "a/A.java", 4, false}}
	for i := range 8 {
		path := fmt.Sprintf("loose/F%d.java", i)
		files[path] = ""
		edges = append(edges, fileEdge{path, fmt.Sprintf("loose/F%d.java", (i+1)%8), 2, false})
	}
	s := structureOf(t, files, edges)
	n := s.Findings(t, "head", "cycle.file")["cycle.file:loose|6-20"]
	if n.Note == nil {
		t.Fatalf("got %v", keys(s.Findings(t, "head", "")))
	}
	if len(n.Payload.Modules) != 0 || !strings.Contains(n.Payload.Title, "F0.java and F1.java") || n.Payload.Locations[0].Path != "loose/F0.java" {
		t.Errorf("got %+v", n.Payload)
	}
	if _, found := s.Findings(t, "head", "cycle.module")["cycle.module:a|b"]; !found {
		t.Error("the module cycle is not found")
	}
}

func TestSizeClassAndCommonFolder(t *testing.T) {
	t.Parallel()
	for size, want := range map[int]string{6: "6-20", 20: "6-20", 21: "21-100", 500: "101-500", 501: "over-500"} {
		if got := sizeClass(size); got != want {
			t.Errorf("%d files: got %s, want %s", size, got, want)
		}
	}
	for want, paths := range map[string][]string{
		"":      {"a/X.java", "b/Y.java"},
		"a":     {"a/X.java", "a/b/Y.java", "a/bc/Z.java"},
		"a/b/c": {"a/b/c/X.java", "a/b/c/Y.java"},
	} {
		if got := commonFolder(paths); got != want {
			t.Errorf("%v: got %q, want %q", paths, got, want)
		}
	}
}
