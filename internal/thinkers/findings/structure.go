package findings

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/finding"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

const (
	maxImportLines = 5   // locations of a finding about a cycle or a dependency
	maxSelectors   = 100 // edges a finding names
)

// detectorStructure finds cycles, hubs, unstable dependencies and oversized modules of one snapshot.
//
// Every detector reads the dependency graph and the metric notes, and every cut is a percentile within the repository.
//
//   - cycle.module: each group of modules that depend on each other in a circle is one finding. The dependency with the
//     fewest references is named as the candidate to cut, with its import lines.
//   - cycle.file: the same on the production file graph, see fileCycles.
//   - hub: a module, or a file, whose fan-in and fan-out are both at or above hub_percentile.
//   - unstable_dependency: a stable module (instability below unstable_max_instability) of whose dependencies at least
//     the share unstable_share point to a less stable module.
//   - oversized_component: a module at or above oversized_percentile of the module sizes and at least
//     oversized_median_factor times the median.
//
// Findings about files carry file_edges and heuristic_file_edges in their measures, the edges involved and how many of
// them the resolver found through a heuristic. rank.score reads its confidence from these.
type detectorStructure struct{}

func (detectorStructure) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "detector.structure", Version: "1.1.0", Type: thinker.Deterministic, Level: 2, Stage: 2,
		Frame:    note.SnapshotFrame,
		Consumes: thinker.Needs("code.dependency_graph", "metric.value"),
		Produces: []string{"finding.candidate"},
	}
}

func (detectorStructure) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	t := rc.Repo.Ranking.Thresholds
	return map[string]any{
		"thresholds": map[string]float64{
			"hub_percentile": t.HubPercentile, "unstable_share": t.UnstableShare,
			"unstable_max_instability": t.UnstableMaxInstability, "oversized_percentile": t.OversizedPercentile,
			"oversized_median_factor": t.OversizedMedianFactor,
		},
		"cap": rc.Repo.Limits.MaxCandidatesPerDetector,
	}, nil
}

func (detectorStructure) Run(ctx context.Context, rc *thinker.Run) error {
	graph, err := rc.One[kind.DependencyGraph](ctx, "code.dependency_graph")
	if err != nil || graph == nil {
		return err
	}
	s, err := readStructure(ctx, rc, *graph)
	if err != nil {
		return err
	}
	drafts := slices.Concat(s.moduleCycles(), s.fileCycles(), s.moduleHubs(), s.fileHubs(), s.unstable(), s.oversized())
	written, err := finding.Write(rc, drafts, graph.ID)
	if err != nil {
		return err
	}
	rc.Logf("%s: %s", rc.Frame.Label, written)
	return nil
}

// structure is what the detectors of detector.structure read of one snapshot.
type structure struct {
	view           *depgraph.View
	weights        map[depgraph.Pair]int
	between        map[depgraph.Pair][]depgraph.Edge
	metrics        *stats.Metrics
	fanIn, fileLOC map[string]float64 // per file
	thresholds     config.Thresholds
}

func readStructure(ctx context.Context, rc *thinker.Run, graph thinker.Note[kind.DependencyGraph]) (*structure, error) {
	view, err := depgraph.Open(rc, graph)
	if err != nil {
		return nil, err
	}
	s := &structure{view: view, weights: view.Weights(), between: view.Between(), thresholds: rc.Repo.Ranking.Thresholds}
	if s.metrics, err = stats.ReadMetrics(ctx, rc, rc.Frame.Key); err != nil {
		return nil, err
	}
	if s.fanIn, err = s.metrics.Rows("file.fan_in"); err != nil {
		return nil, err
	}
	s.fileLOC, err = s.metrics.Rows("file.loc")
	return s, err
}

// evidence names a place in the dependency graph.
func (s *structure) evidence(selector string) finding.Evidence {
	return finding.Evidence{Note: s.view.Note.ID, Selector: selector}
}

// moduleEvidence names the metrics of a module.
func (s *structure) moduleEvidence(module string, metrics ...string) []finding.Evidence {
	var evidence []finding.Evidence
	for _, metric := range metrics {
		if n := s.metrics.Modules[metric][module]; n.Note != nil {
			evidence = append(evidence, finding.Evidence{Note: n.ID})
		}
	}
	return evidence
}

// reference is a module with the references from or to it.
type reference struct {
	module string
	weight int
}

// mostFirst sorts by references, the most first, then by module.
func mostFirst(a, b reference) int {
	return cmp.Or(cmp.Compare(b.weight, a.weight), strings.Compare(a.module, b.module))
}

func (s *structure) moduleHubs() []finding.Draft {
	fanIn, fanOut := s.metrics.Values("module.fan_in"), s.metrics.Values("module.fan_out")
	percentile := s.thresholds.HubPercentile
	cutIn, _ := stats.Quantile(slices.Collect(maps.Values(fanIn)), percentile)
	cutOut, _ := stats.Quantile(slices.Collect(maps.Values(fanOut)), percentile)
	var drafts []finding.Draft
	for _, module := range slices.Sorted(maps.Keys(fanIn)) {
		in, out := fanIn[module], fanOut[module]
		if in == 0 || out == 0 || in < cutIn || out < cutOut {
			continue
		}
		var users, used []reference
		for pair, weight := range s.weights {
			if pair.Dst == module {
				users = append(users, reference{pair.Src, weight})
			}
			if pair.Src == module {
				used = append(used, reference{pair.Dst, weight})
			}
		}
		slices.SortFunc(users, mostFirst)
		slices.SortFunc(used, mostFirst)
		title := fmt.Sprintf("Module %s is a hub: %s on it and it depends on %s",
			module, textutil.CountOf(int(in), "module depends", "modules depend"), textutil.Count(int(out), "module"))
		draft := finding.Draft{
			Key: module, Strength: []float64{in * out},
			Summary: fmt.Sprintf("%s; both numbers are in the top %s%% of the modules.", title, textutil.Percent(1-percentile, 0)),
			Finding: kind.FindingCandidate{
				Detector: kind.DetectorHub, Category: kind.CategoryArchitecture, Title: title, Modules: []string{module},
				Measures: kind.ObjectOf(kind.HubMeasures{
					FanIn: int(in), FanOut: int(out), FanInCut: cutIn, FanOutCut: cutOut, Percentile: percentile,
				}),
				Details: kind.ObjectOf(kind.HubDetails{Users: moduleReferences(users), Used: moduleReferences(used)}),
			},
		}
		var selectors []string
		for i, user := range users {
			pair := depgraph.Pair{Src: user.module, Dst: module}
			selectors = append(selectors, pair.Selector())
			if i < 3 {
				draft.Evidence = append(draft.Evidence, s.evidence(pair.Selector()))
				draft.Finding.Locations = append(draft.Finding.Locations, s.firstImport(pair, user.weight)...)
			}
		}
		for i, target := range used {
			pair := depgraph.Pair{Src: module, Dst: target.module}
			selectors = append(selectors, pair.Selector())
			if i < 2 {
				draft.Evidence = append(draft.Evidence, s.evidence(pair.Selector()))
				draft.Finding.Locations = append(draft.Finding.Locations, s.firstImport(pair, target.weight)...)
			}
		}
		for _, place := range draft.Finding.Locations {
			if !slices.Contains(draft.Finding.Files, place.Path) {
				draft.Finding.Files = append(draft.Finding.Files, place.Path)
			}
		}
		draft.Finding.GraphSelectors = selectors[:min(maxSelectors, len(selectors))]
		draft.Evidence = append(draft.Evidence, s.moduleEvidence(module, "module.fan_in", "module.fan_out")...)
		drafts = append(drafts, draft)
	}
	return drafts
}

func moduleReferences(references []reference) []kind.ModuleReferences {
	list := make([]kind.ModuleReferences, len(references))
	for i, r := range references {
		list[i] = kind.ModuleReferences{Module: r.module, References: r.weight}
	}
	return list
}

// firstImport returns the first import behind a dependency, or nothing when the graph names none.
func (s *structure) firstImport(pair depgraph.Pair, weight int) []kind.Location {
	edges := s.between[pair]
	if len(edges) == 0 {
		return nil
	}
	return []kind.Location{{
		Path: edges[0].Src, Start: edges[0].Line, End: edges[0].Line,
		Role: fmt.Sprintf("%s uses %s (%d references)", pair.Src, pair.Dst, weight),
	}}
}

func (s *structure) fileHubs() []finding.Draft {
	if len(s.fanIn) == 0 {
		return nil
	}
	incoming, outgoing := make(map[string][]depgraph.Edge), make(map[string][]depgraph.Edge)
	for _, edge := range s.view.Edges() {
		_, from := s.fanIn[edge.Src]
		_, to := s.fanIn[edge.Dst]
		if from && to {
			outgoing[edge.Src] = append(outgoing[edge.Src], edge)
			incoming[edge.Dst] = append(incoming[edge.Dst], edge)
		}
	}
	fanOut := make([]int, 0, len(s.fanIn))
	for path := range s.fanIn {
		fanOut = append(fanOut, len(outgoing[path]))
	}
	percentile := s.thresholds.HubPercentile
	cutIn, _ := stats.Quantile(slices.Collect(maps.Values(s.fanIn)), percentile)
	cutOut, _ := stats.Quantile(fanOut, percentile)
	modules := s.view.ModuleOf()
	var drafts []finding.Draft
	for _, path := range slices.Sorted(maps.Keys(s.fanIn)) {
		users, used := incoming[path], outgoing[path]
		if len(users) == 0 || len(used) == 0 || float64(len(users)) < cutIn || float64(len(used)) < cutOut {
			continue
		}
		title := fmt.Sprintf("File %s is a hub: %d files use it and it uses %d files", finding.Name(path), len(users), len(used))
		var inModule []string
		if modules[path] != "" {
			inModule = []string{modules[path]}
		}
		drafts = append(drafts, finding.Draft{
			Key: path, Strength: []float64{float64(len(users) * len(used))}, AboutFile: true,
			Summary: fmt.Sprintf("%s; both numbers are in the top %s%% of the production files.", title, textutil.Percent(1-percentile, 0)),
			Finding: kind.FindingCandidate{
				Detector: kind.DetectorHub, Category: kind.CategoryArchitecture, Title: title,
				Measures: kind.ObjectOf(kind.HubMeasures{
					FanIn: len(users), FanOut: len(used), FanInCut: cutIn, FanOutCut: cutOut, Percentile: percentile,
					EdgeConfidence: kind.EdgeConfidence{
						FileEdges: new(len(users) + len(used)), HeuristicFileEdges: new(depgraph.Heuristics(users) + depgraph.Heuristics(used)),
					},
				}),
				Locations: hubLocations(path, users, used, modules), Modules: inModule, Files: []string{path},
			},
			Evidence: []finding.Evidence{s.evidence(path), {Note: s.metrics.Tables["file.fan_in"].ID, Selector: path}},
		})
	}
	return drafts
}

// hubLocations shows the imports of a file and three of its users, those from other modules first.
func hubLocations(path string, users, used []depgraph.Edge, modules map[string]string) []kind.Location {
	var imports, all []int
	for _, edge := range used {
		all = append(all, edge.Line)
		if !edge.Heuristic {
			imports = append(imports, edge.Line)
		}
	}
	if len(imports) == 0 {
		imports = all
	}
	locations := []kind.Location{{
		Path: path, Start: slices.Min(imports), End: slices.Max(imports),
		Role: fmt.Sprintf("%s uses %d files of the repo", finding.Name(path), len(used)),
	}}
	rank := func(edge depgraph.Edge) int {
		if modules[edge.Src] == modules[path] {
			return 1
		}
		return 0
	}
	users = slices.SortedStableFunc(slices.Values(users), func(a, b depgraph.Edge) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(a.Src, b.Src))
	})
	for _, edge := range users[:min(3, len(users))] {
		locations = append(locations, kind.Location{
			Path: edge.Src, Start: edge.Line, End: edge.Line, Role: fmt.Sprintf("%s uses %s", finding.Name(edge.Src), finding.Name(path)),
		})
	}
	return locations
}

func (s *structure) unstable() []finding.Draft {
	instability := s.metrics.Values("module.instability")
	targets := make(map[string][]string)
	for pair := range s.weights {
		if _, known := instability[pair.Dst]; known {
			targets[pair.Src] = append(targets[pair.Src], pair.Dst)
		}
	}
	var drafts []finding.Draft
	for _, module := range slices.Sorted(maps.Keys(instability)) {
		own, all := instability[module], targets[module]
		if len(all) == 0 || own >= s.thresholds.UnstableMaxInstability {
			continue
		}
		var worse []kind.LessStableModule
		for _, target := range all {
			if instability[target] > own {
				worse = append(worse, kind.LessStableModule{
					Module: target, Instability: instability[target], References: s.weights[depgraph.Pair{Src: module, Dst: target}],
				})
			}
		}
		share := textutil.Round(float64(len(worse))/float64(len(all)), 4)
		if len(worse) == 0 || share < s.thresholds.UnstableShare {
			continue
		}
		slices.SortFunc(worse, func(a, b kind.LessStableModule) int {
			return cmp.Or(cmp.Compare(b.Instability, a.Instability), cmp.Compare(b.References, a.References), strings.Compare(a.Module, b.Module))
		})
		drafts = append(drafts, s.unstableDraft(module, own, share, len(all), worse))
	}
	return drafts
}

func (s *structure) unstableDraft(module string, own, share float64, dependencies int, worse []kind.LessStableModule) finding.Draft {
	worst := worse[0]
	pair := depgraph.Pair{Src: module, Dst: worst.Module}
	ownText, worstText := textutil.Fixed(own, 2), textutil.Fixed(worst.Instability, 2)
	title := fmt.Sprintf("Module %s (instability %s) depends on %s, the least stable is %s (%s)",
		module, ownText, textutil.Count(len(worse), "less stable module"), worst.Module, worstText)
	var selectors []string
	for _, target := range worse {
		selectors = append(selectors, depgraph.Pair{Src: module, Dst: target.Module}.Selector())
	}
	locations, paths := s.importLines(pair, fmt.Sprintf("%s (instability %s) uses %s (instability %s) here", module, ownText, worst.Module, worstText))
	return finding.Draft{
		Key: module, Strength: []float64{share, worst.Instability - own},
		Summary: fmt.Sprintf("%s: %d of its %d dependencies point to a module that changes more easily than %s itself.",
			title, len(worse), dependencies, module),
		Finding: kind.FindingCandidate{
			Detector: kind.DetectorUnstableDependency, Category: kind.CategoryArchitecture, Title: title,
			Measures: kind.ObjectOf(kind.UnstableDependencyMeasures{
				Instability: own, Dependencies: dependencies, LessStable: len(worse), Share: share, Worst: worst.Module,
				WorstInstability: worst.Instability, WorstReferences: worst.References,
			}),
			Locations: locations, GraphSelectors: selectors, Modules: []string{module, worst.Module}, Files: paths,
			Details: kind.ObjectOf(kind.UnstableDependencyDetails{LessStable: worse}),
		},
		Evidence: slices.Concat([]finding.Evidence{s.evidence(pair.Selector())},
			s.moduleEvidence(module, "module.instability"), s.moduleEvidence(worst.Module, "module.instability")),
	}
}

// importLines returns the first imports behind a dependency with the same role, and the files that hold them.
func (s *structure) importLines(pair depgraph.Pair, role string) (locations []kind.Location, paths []string) {
	edges := s.between[pair]
	for _, edge := range edges[:min(maxImportLines, len(edges))] {
		locations = append(locations, kind.Location{Path: edge.Src, Start: edge.Line, End: edge.Line, Role: role})
		paths = append(paths, edge.Src)
	}
	slices.Sort(paths)
	return locations, slices.Compact(paths)
}

func (s *structure) oversized() []finding.Draft {
	sizes := s.metrics.Values("module.loc")
	values := slices.Collect(maps.Values(sizes))
	cut, _ := stats.Quantile(values, s.thresholds.OversizedPercentile)
	middle, known := stats.Median(values)
	if !known {
		return nil
	}
	total := textutil.Sum(values)
	modules := s.view.ModuleOf()
	var drafts []finding.Draft
	for _, name := range slices.Sorted(maps.Keys(sizes)) {
		size := sizes[name]
		if size == 0 || size < cut || size < s.thresholds.OversizedMedianFactor*middle {
			continue
		}
		title := fmt.Sprintf("Module %s is oversized: %s lines of code", name, textutil.Number(size))
		var ratio *float64
		if middle != 0 {
			ratio = new(textutil.Round(size/middle, 1))
			if *ratio != 0 {
				title += fmt.Sprintf(", %s times the median module", textutil.Short6(*ratio))
			}
		}
		draft := finding.Draft{
			Key: name, Strength: []float64{size},
			Summary: fmt.Sprintf("%s; it holds %s%% of the production code.", title, textutil.Percent(size/total, 0)),
			Finding: kind.FindingCandidate{
				Detector: kind.DetectorOversizedComponent, Category: kind.CategoryArchitecture, Title: title, Modules: []string{name},
				Measures: kind.ObjectOf(kind.OversizedMeasures{
					LOC: int(size), MedianLOC: middle, Ratio: ratio, LOCCut: cut, ShareOfRepo: textutil.Round(size/total, 4),
					Percentile: s.thresholds.OversizedPercentile,
				}),
				Files: s.largestFiles(name, modules),
			},
			Evidence: s.moduleEvidence(name, "module.loc"),
		}
		for _, path := range draft.Finding.Files {
			if lines := int(s.fileLOC[path]); lines != 0 {
				draft.Finding.Locations = append(draft.Finding.Locations, kind.Location{
					Path: path, Start: 1, End: min(finding.HeadLines, lines), Role: fmt.Sprintf("largest file of %s: %d lines of code", name, lines),
				})
			}
		}
		if len(draft.Finding.Files) > 0 {
			draft.Evidence = append(draft.Evidence, finding.Evidence{Note: s.metrics.Tables["file.loc"].ID, Selector: draft.Finding.Files[0]})
		}
		drafts = append(drafts, draft)
	}
	return drafts
}

func (s *structure) largestFiles(module string, modules map[string]string) []string {
	var paths []string
	for path := range s.fileLOC {
		if modules[path] == module {
			paths = append(paths, path)
		}
	}
	slices.SortFunc(paths, func(a, b string) int {
		return cmp.Or(cmp.Compare(s.fileLOC[b], s.fileLOC[a]), strings.Compare(a, b))
	})
	return paths[:min(3, len(paths))]
}
