package findings

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/finding"
)

const (
	smallCycle    = 5  // a file cycle up to this size is named by its files
	maxCycleFiles = 30 // files a large cycle lists in its payload
	maxThinLinks  = 5
)

// moduleCycles finds the groups of modules that depend on each other in a circle.
func (s *structure) moduleCycles() []finding.Draft {
	var drafts []finding.Draft
	for _, cycle := range s.view.ModuleCycles() {
		members := make(map[string]bool, len(cycle))
		for _, module := range cycle {
			members[module] = true
		}
		var inner []kind.WeightedEdge
		busy := make(map[string]int)
		references := 0
		for pair, weight := range s.weights {
			if members[pair.Src] && members[pair.Dst] {
				inner = append(inner, kind.WeightedEdge{Src: pair.Src, Dst: pair.Dst, Weight: weight})
				busy[pair.Src] += weight
				busy[pair.Dst] += weight
				references += weight
			}
		}
		slices.SortFunc(inner, func(a, b kind.WeightedEdge) int {
			return cmp.Or(cmp.Compare(a.Weight, b.Weight), strings.Compare(a.Src, b.Src), strings.Compare(a.Dst, b.Dst))
		})
		fileEdges, heuristic := 0, 0
		var selectors []string
		for _, edge := range inner {
			pair := depgraph.Pair{Src: edge.Src, Dst: edge.Dst}
			fileEdges += len(s.between[pair])
			heuristic += depgraph.Heuristics(s.between[pair])
			selectors = append(selectors, pair.Selector())
		}
		selectors = selectors[:min(maxSelectors, len(selectors))]

		title := moduleCycleTitle(cycle, busy)
		weakest := depgraph.Pair{Src: inner[0].Src, Dst: inner[0].Dst}
		locations, paths := s.importLines(weakest,
			fmt.Sprintf("%s uses %s here: the dependency with the fewest references in the cycle", weakest.Src, weakest.Dst))
		draft := finding.Draft{
			Key: strings.Join(cycle, "|"), Strength: []float64{float64(len(cycle)), float64(len(inner))},
			Summary: fmt.Sprintf("%s: %d dependencies between them close the circle, and the weakest is %s -> %s with %s.",
				title, len(inner), weakest.Src, weakest.Dst, textutil.Count(inner[0].Weight, "reference")),
			Finding: kind.FindingCandidate{
				Detector: kind.DetectorModuleCycle, Category: kind.CategoryArchitecture, Title: title,
				Measures: kind.ObjectOf(kind.ModuleCycleMeasures{
					Modules: len(cycle), Edges: len(inner), WeakestEdge: weakest.Selector(), WeakestEdgeWeight: inner[0].Weight,
					References: references, FileEdges: fileEdges, HeuristicFileEdges: heuristic,
				}),
				Locations: locations, GraphSelectors: selectors, Modules: cycle, Files: paths,
				Details: kind.ObjectOf(kind.ModuleCycleDetails{Edges: inner[:min(maxSelectors, len(inner))]}),
			},
		}
		for _, selector := range selectors[:min(maxImportLines, len(selectors))] {
			draft.Evidence = append(draft.Evidence, s.evidence(selector))
		}
		for _, module := range cycle {
			draft.Evidence = append(draft.Evidence, s.moduleEvidence(module, "module.in_cycle")...)
		}
		drafts = append(drafts, draft)
	}
	return drafts
}

// moduleCycleTitle names up to three modules, of a larger cycle those with the most references.
func moduleCycleTitle(cycle []string, busy map[string]int) string {
	if len(cycle) <= 3 {
		return "Module cycle between " + textutil.Listing(cycle)
	}
	first := slices.SortedFunc(slices.Values(cycle), func(a, b string) int {
		return cmp.Or(cmp.Compare(busy[b], busy[a]), strings.Compare(a, b))
	})[:3]
	slices.Sort(first)
	return fmt.Sprintf("Module cycle of %d modules, among them %s", len(cycle), textutil.Listing(first))
}

// The sorts of a link, the first ones are shown first.
const (
	betweenModules = iota
	betweenFolders
	insideFolder
)

// link is what an edge of a file cycle connects: two modules, or two folders of one module, or one folder with itself.
type link struct {
	sort     int
	from, to string
}

func (l link) compare(other link) int {
	return cmp.Or(cmp.Compare(l.sort, other.sort), strings.Compare(l.from, other.from), strings.Compare(l.to, other.to))
}

func (l link) between() string { return [...]string{"modules", "folders", "folder"}[l.sort] }

// names returns the two ends as a text shows them: a module by its name, a folder by its last part.
func (l link) names() (from, to string) {
	if l.sort == betweenModules {
		return l.from, l.to
	}
	return finding.Name(l.from), finding.Name(l.to)
}

// fileCycle is a group of production files that reach each other.
type fileCycle struct {
	paths   []string // sorted
	modules []string // sorted, each once
	edges   []depgraph.Edge
	links   map[link][]depgraph.Edge
}

// fileCycles finds the cycles of the production file graph.
//
// A cycle of up to five files is named by its files. A larger one is one finding that names its size and its five
// thinnest links. A file edge has no weight of its own, so the edges of the cycle are grouped into links: from one module
// to another, or inside a module from one folder to another. The links with the fewest references are named, links
// between modules first, each with one import line (docs/adr/0041).
func (s *structure) fileCycles() []finding.Draft {
	seen := make(map[string]int)
	var drafts []finding.Draft
	for _, cycle := range s.readFileCycles() {
		if len(cycle.paths) <= smallCycle {
			drafts = append(drafts, s.smallCycle(cycle))
			continue
		}
		draft := s.largeCycle(cycle)
		seen[draft.Key]++
		if number := seen[draft.Key]; number > 1 { // a second cycle of the same modules and size class
			draft.Key = fmt.Sprintf("%s#%d", draft.Key, number)
		}
		drafts = append(drafts, draft)
	}
	return drafts
}

// readFileCycles returns the cycles with their edges, the largest first.
func (s *structure) readFileCycles() []*fileCycle {
	groups := s.view.FileCycles()
	slices.SortStableFunc(groups, func(a, b []int) int { return cmp.Compare(len(b), len(a)) })
	cycles := make([]*fileCycle, len(groups))
	of := make(map[int]*fileCycle)
	for i, group := range groups {
		cycle := &fileCycle{links: make(map[link][]depgraph.Edge)}
		for _, file := range group {
			of[file] = cycle
			cycle.paths = append(cycle.paths, s.view.Files.Files[file])
			if module := s.view.Module(file); module != "" {
				cycle.modules = append(cycle.modules, module)
			}
		}
		slices.Sort(cycle.modules)
		cycle.modules = slices.Compact(cycle.modules)
		cycles[i] = cycle
	}
	for _, e := range s.view.Files.Edges {
		cycle := of[e.Src()]
		if cycle == nil || of[e.Dst()] != cycle {
			continue
		}
		edge := depgraph.Edge{Src: s.view.Files.Files[e.Src()], Dst: s.view.Files.Files[e.Dst()], Line: e.Line(), Heuristic: e.Heuristic()}
		cycle.edges = append(cycle.edges, edge)
		l := linkOf(edge, s.view.Module(e.Src()), s.view.Module(e.Dst()))
		cycle.links[l] = append(cycle.links[l], edge)
	}
	return cycles
}

func linkOf(edge depgraph.Edge, from, to string) link {
	if from != "" && to != "" && from != to {
		return link{betweenModules, from, to}
	}
	from, to = finding.Folder(edge.Src), finding.Folder(edge.Dst)
	if from != to {
		return link{betweenFolders, from, to}
	}
	return link{insideFolder, from, to}
}

func (s *structure) smallCycle(cycle *fileCycle) finding.Draft {
	names := make([]string, len(cycle.paths))
	for i, path := range cycle.paths {
		names[i] = finding.Name(path)
	}
	shown := slices.SortedFunc(slices.Values(cycle.edges), depgraph.Edge.Compare)
	shown = shown[:min(maxImportLines, len(shown))]
	draft := s.fileCycleDraft(cycle, "File cycle between "+textutil.Listing(names), shown, nil)
	draft.Key = strings.Join(cycle.paths, "|")
	draft.Finding.Files = cycle.paths
	for _, edge := range shown {
		draft.Finding.Locations = append(draft.Finding.Locations, kind.Location{
			Path: edge.Src, Start: edge.Line, End: edge.Line, Role: fmt.Sprintf("%s uses %s", finding.Name(edge.Src), finding.Name(edge.Dst)),
		})
	}
	return draft
}

func (s *structure) largeCycle(cycle *fileCycle) finding.Draft {
	thin := slices.SortedFunc(maps.Keys(cycle.links), func(a, b link) int {
		return cmp.Or(cmp.Compare(a.sort, b.sort), cmp.Compare(len(cycle.links[a]), len(cycle.links[b])), a.compare(b))
	})
	thin = thin[:min(maxThinLinks, len(thin))]
	var shown []depgraph.Edge
	var locations []kind.Location
	var listed []string
	list := func(path string) {
		if len(listed) < maxCycleFiles && !slices.Contains(listed, path) {
			listed = append(listed, path)
		}
	}
	for _, l := range thin {
		edge := slices.MinFunc(cycle.links[l], depgraph.Edge.Compare)
		from, to := l.names()
		shown = append(shown, edge)
		locations = append(locations, kind.Location{
			Path: edge.Src, Start: edge.Line, End: edge.Line,
			Role: fmt.Sprintf("%s uses %s: one of %s from %s to %s in the cycle",
				finding.Name(edge.Src), finding.Name(edge.Dst), textutil.Count(len(cycle.links[l]), "reference"), from, to),
		})
		list(edge.Src)
		list(edge.Dst)
	}
	for _, path := range cycle.paths[:min(2*maxCycleFiles, len(cycle.paths))] {
		list(path)
	}
	draft := s.fileCycleDraft(cycle, largeCycleTitle(cycle), shown, thin)
	where := cycle.modules
	if len(where) == 0 {
		where = []string{commonFolder(cycle.paths)}
	}
	draft.Key = strings.Join(where, "|") + "|" + sizeClass(len(cycle.paths))
	draft.Finding.Files, draft.Finding.Locations = listed, locations
	if len(listed) < len(cycle.paths) {
		draft.Finding.Members = slices.Sorted(slices.Values(cycle.paths))
	}
	return draft
}

func largeCycleTitle(cycle *fileCycle) string {
	title := fmt.Sprintf("File cycle of %d files", len(cycle.paths))
	switch count := len(cycle.modules); {
	case count == 0:
		return fmt.Sprintf("%s, including %s and %s", title, finding.Name(cycle.paths[0]), finding.Name(cycle.paths[1]))
	case count == 1:
		return title + " in module " + cycle.modules[0]
	case count <= 3:
		return title + " in modules " + textutil.Listing(cycle.modules)
	default:
		return fmt.Sprintf("%s in %d modules", title, count)
	}
}

// fileCycleDraft holds what a small and a large cycle have in common. shown are the edges its locations show.
func (s *structure) fileCycleDraft(cycle *fileCycle, title string, shown []depgraph.Edge, thin []link) finding.Draft {
	heuristic := depgraph.Heuristics(cycle.edges)
	var crossing []string
	var links []kind.ThinLink
	for _, l := range thin {
		links = append(links, kind.ThinLink{From: l.from, To: l.to, References: len(cycle.links[l]), Between: l.between()})
		if l.sort == betweenModules {
			crossing = append(crossing, depgraph.Pair{Src: l.from, Dst: l.to}.Selector())
		}
	}
	var evidence []finding.Evidence
	for _, edge := range shown {
		evidence = append(evidence, s.evidence(edge.Src+"->"+edge.Dst))
	}
	for _, selector := range crossing {
		evidence = append(evidence, s.evidence(selector))
	}
	return finding.Draft{
		Strength: []float64{float64(len(cycle.paths))}, Ties: []string{cycle.paths[0]}, AboutFile: true, Evidence: evidence,
		Summary: fmt.Sprintf("%s: %d references between these files close the circle, %d of them found through a heuristic.",
			title, len(cycle.edges), heuristic),
		Finding: kind.FindingCandidate{
			Detector: kind.DetectorFileCycle, Category: kind.CategoryArchitecture, Title: title,
			Measures: kind.ObjectOf(kind.FileCycleMeasures{
				Files: len(cycle.paths), Modules: len(cycle.modules), FileEdges: len(cycle.edges), HeuristicFileEdges: heuristic,
				ThinnestLinks: links,
			}),
			GraphSelectors: crossing, Modules: cycle.modules,
		},
	}
}

// sizeClass keeps the key of a large cycle the same while the cycle grows a little.
func sizeClass(size int) string {
	switch {
	case size <= 20:
		return "6-20"
	case size <= 100:
		return "21-100"
	case size <= 500:
		return "101-500"
	default:
		return "over-500"
	}
}

// commonFolder returns the deepest folder that holds all paths, "" for the root folder.
func commonFolder(paths []string) string {
	common := strings.Split(finding.Folder(paths[0]), "/")
	for _, path := range paths[1:] {
		parts := strings.Split(finding.Folder(path), "/")
		same := 0
		for same < min(len(common), len(parts)) && common[same] == parts[same] {
			same++
		}
		common = common[:same]
	}
	return strings.Join(common, "/")
}
