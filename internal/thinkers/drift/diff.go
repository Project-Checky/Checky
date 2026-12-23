package drift

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
)

const (
	maxPlaces         = 5 // locations of an item, and imports its measures list
	maxCycleSelectors = 20
	maxSubjects       = 10 // modules in the subject of an item
)

// driftDiff says what differs between the two snapshots of a pair. Measurements, no judgment.
//
// The types of the items, see kind.DriftItem:
//
//   - new_usage, edge_removed, edge_weight: module edges that appeared, disappeared or changed their weight clearly. Only
//     edges between modules that exist at both snapshots.
//   - edge_targets: a module edge that stayed, but with other imports behind it, for example a file that now imports the api
//     of a module instead of a repository. Only the largest per pair.
//   - cycle_added, cycle_removed: a cycle appeared, grew, shrank or disappeared. Cycles are matched by overlapping
//     membership. cycle_merged and cycle_split cover changes that join or separate cycles.
//   - metric_delta: every repo metric that changed, and module metrics that changed clearly, see metrics.go. Modules that
//     exist at one snapshot only are named in one item on repo.modules, not edge by edge.
//   - hotspot_emerging: files that are hotspots at the later snapshot and whose hotspot value rose clearly. A file that was
//     renamed between the snapshots has no earlier value under its new path and is left out, like a new file.
//   - api_added, api_removed, api_changed, api_path_changed, api_path_unresolved: endpoints, see api.go.
//
// The direction is read from the measurement alone: a new cycle is worse, a removed one better, a rising fan-out is worse.
// A split is better if modules leave all cycles. The cycle count is neutral when cycles merge or split.
//
// The magnitude is the share of the later system an item touches, 0 to 1: changed references divided by all references
// between modules (a new or removed edge adds one divided by all module edges, using earlier totals when the later totals
// are zero), modules of a cycle divided by all modules, the relative change of a repo metric, the change of a module's
// share (fan-in and fan-out: the changed edges divided by all module edges), the rise of a hotspot value divided by the
// number of hotspots, one endpoint divided by all endpoints.
//
// A light pair (a step between two quarterly snapshots) keeps only items at or above drift_light_min_magnitude. A key pair
// keeps all.
//
// Only the two dependency graphs are needed. Without metric notes or without an api.surface note at both snapshots, the
// items that rest on them are missing and the others are still written. When only one of the two snapshots has such a
// note, the log names it (docs/adr/0062, 0275).
type driftDiff struct{}

func (driftDiff) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "drift.diff", Version: "1.5.0", Type: thinker.Deterministic, Level: 2, Stage: 3,
		Frame: note.PairFrame, Detail: thinker.AllFrames,
		Consumes: slices.Concat(thinker.Needs("code.dependency_graph"), thinker.Optional("metric.value", "api.surface")),
		Produces: []string{"drift.item"},
	}
}

func (driftDiff) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	t := rc.Repo.Ranking.Thresholds
	return map[string]any{
		"key_frame": !rc.Frame.Light,
		"thresholds": map[string]any{
			"drift_edge_targets_max": t.DriftEdgeTargetsMax, "drift_edge_weight_factor": t.DriftEdgeWeightFactor,
			"drift_edge_weight_min_refs": t.DriftEdgeWeightMinRefs, "drift_hotspot_min_rise": t.DriftHotspotMinRise,
			"drift_light_min_magnitude": t.DriftLightMinMagnitude, "drift_module_metric_min_relative": t.DriftModuleMetricMinRelative,
			"hotspot_percentile": t.HotspotPercentile,
		},
	}, nil
}

func (driftDiff) Run(ctx context.Context, rc *thinker.Run) error {
	pair := rc.Frame
	older, err := readSide(ctx, rc, pair.CommitFrom)
	if err != nil {
		return err
	}
	newer, err := readSide(ctx, rc, pair.Commit)
	if err != nil {
		return err
	}
	if older.graph == "" || newer.graph == "" {
		var without []string
		if older.graph == "" {
			without = append(without, pair.LabelFrom)
		}
		if newer.graph == "" {
			without = append(without, pair.LabelTo)
		}
		rc.Logf("%s: %s has no dependency graph, nothing to compare", pair.Label, strings.Join(without, " and "))
		return nil
	}
	logOneSided(rc, "metric notes", older.measured, newer.measured)
	logOneSided(rc, "an api.surface note", older.api != nil, newer.api != nil)

	d := comparison{older: older, newer: newer, thresholds: rc.Repo.Ranking.Thresholds, between: between(pair)}
	items := d.all(rc.Repo.Layout)
	kept := slices.DeleteFunc(slices.Clone(items), func(i item) bool {
		return pair.Light && i.Magnitude < d.thresholds.DriftLightMinMagnitude && !i.alwaysKept()
	})
	slices.SortStableFunc(kept, func(a, b item) int {
		return cmp.Or(cmp.Compare(b.Magnitude, a.Magnitude), strings.Compare(a.Type, b.Type), strings.Compare(a.Title, b.Title))
	})
	for _, i := range kept {
		if err := emitItem(rc, i); err != nil {
			return err
		}
	}
	left := ""
	if len(kept) < len(items) {
		left = fmt.Sprintf(", %d below the floor left out", len(items)-len(kept))
	}
	rc.Logf("%s: %d drift items%s", pair.Label, len(kept), left)
	return nil
}

// logOneSided says that a part which only one snapshot has cannot be compared.
func logOneSided(rc *thinker.Run, what string, older, newer bool) {
	if older == newer {
		return
	}
	label := rc.Frame.LabelFrom
	if newer {
		label = rc.Frame.LabelTo
	}
	rc.Logf("%s: only %s has %s, the items that rest on it are left out", rc.Frame.Label, label, what)
}

// item is a difference before it is written. Its magnitude is not rounded yet.
type item struct {
	kind.DriftItem

	summary  string
	sources  []string // ids of notes
	evidence string   // id of the graph the selectors point into, "" for none
	file     string   // the file the item is about, "" for none
}

// alwaysKept reports whether the item says something without a size: endpoints that could not be compared, and a metric
// that became defined or undefined.
func (i item) alwaysKept() bool {
	_, measured := i.Measures.Delta.Get()
	return i.Type == kind.DriftAPIPathUnresolved || (i.Type == kind.DriftMetricDelta && !measured && !i.Measures.Delta.IsZero())
}

func emitItem(rc *thinker.Run, i item) error {
	var about []note.Subject
	if i.file != "" {
		about = append(about, note.About("file", i.file))
	}
	for _, module := range i.Modules[:min(maxSubjects, len(i.Modules))] {
		about = append(about, note.About("module", module))
	}
	if len(i.Modules) == 0 {
		about = append(about, note.About("repo", rc.Repo.Name))
	}
	payload := i.DriftItem
	payload.FromCommit, payload.ToCommit = rc.Frame.CommitFrom, rc.Frame.Commit
	payload.Magnitude = textutil.Round(i.Magnitude, 6)
	n, err := rc.Emit(rc.Draft("drift.item", i.summary, payload, about...), thinker.From(i.sources...))
	if err != nil || n == nil || i.evidence == "" {
		return err
	}
	for _, selector := range payload.GraphSelectors {
		rc.Relate(note.Relation{Src: n.ID, Dst: i.evidence, Type: note.Evidence, Selector: selector})
	}
	return nil
}

// importPair is a file that imports another one.
type importPair struct{ src, dst string }

func (p importPair) compare(other importPair) int {
	return cmp.Or(strings.Compare(p.src, other.src), strings.Compare(p.dst, other.dst))
}

// importPlace is where a file imports another one.
type importPlace struct {
	line      int
	heuristic bool
}

// metricOf names a metric of a module.
type metricOf struct{ metric, module string }

func (m metricOf) compare(other metricOf) int {
	return cmp.Or(strings.Compare(m.metric, other.metric), strings.Compare(m.module, other.module))
}

// side is what one snapshot of the pair offers.
type side struct {
	graph    string         // id of the note, "" without one
	modules  map[string]int // module -> lines of code
	weights  map[depgraph.Pair]int
	imports  map[depgraph.Pair]map[importPair]importPlace // the production file edges that cross a module border
	measured bool                                         // it has metric notes
	repo     map[string]thinker.Note[kind.MetricValue]
	byModule map[metricOf]thinker.Note[kind.MetricValue]
	hotspots *table
	churn    *table
	api      *surface
}

// table is a metric per file. A nil table is one the snapshot does not have.
type table struct {
	note string // id
	rows map[string]float64
}

func (s *side) references() int {
	total := 0
	for _, weight := range s.weights {
		total += weight
	}
	return total
}

func readSide(ctx context.Context, rc *thinker.Run, commit string) (*side, error) {
	s := &side{
		repo: make(map[string]thinker.Note[kind.MetricValue]), byModule: make(map[metricOf]thinker.Note[kind.MetricValue]),
	}
	frame := note.SnapshotKey(commit)
	graphs, err := rc.InputsIn[kind.DependencyGraph](ctx, "code.dependency_graph", frame)
	if err != nil {
		return nil, err
	}
	if len(graphs) > 0 {
		if err := s.readGraph(rc, graphs[len(graphs)-1]); err != nil {
			return nil, err
		}
	}
	if err := s.readMetrics(ctx, rc, frame); err != nil {
		return nil, err
	}
	surfaces, err := rc.InputsIn[kind.APISurface](ctx, "api.surface", frame)
	if err != nil || len(surfaces) == 0 {
		return s, err
	}
	last := surfaces[len(surfaces)-1]
	endpoints, err := rc.Attachment[kind.APIEndpoints](last.Note)
	if err != nil {
		return nil, err
	}
	s.api = newSurface(last.ID, endpoints.Endpoints)
	return s, nil
}

func (s *side) readGraph(rc *thinker.Run, n thinker.Note[kind.DependencyGraph]) error {
	graph, err := rc.Attachment[kind.FileGraph](n.Note)
	if err != nil {
		return err
	}
	s.graph = n.ID
	s.modules = make(map[string]int, len(n.Payload.Modules))
	for _, module := range n.Payload.Modules {
		s.modules[module.Name] = module.LOC
	}
	s.weights = make(map[depgraph.Pair]int, len(n.Payload.ModuleEdges))
	for _, edge := range n.Payload.ModuleEdges {
		s.weights[depgraph.Pair{Src: edge.Src, Dst: edge.Dst}] = edge.Weight
	}
	s.imports = make(map[depgraph.Pair]map[importPair]importPlace)
	for _, e := range graph.Edges {
		a, b := graph.FileModule[e.Src()], graph.FileModule[e.Dst()]
		if a < 0 || b < 0 || a == b {
			continue
		}
		pair := depgraph.Pair{Src: graph.Modules[a], Dst: graph.Modules[b]}
		if s.imports[pair] == nil {
			s.imports[pair] = make(map[importPair]importPlace)
		}
		s.imports[pair][importPair{graph.Files[e.Src()], graph.Files[e.Dst()]}] = importPlace{e.Line(), e.Heuristic()}
	}
	return nil
}

func (s *side) readMetrics(ctx context.Context, rc *thinker.Run, frame string) error {
	notes, err := rc.InputsIn[kind.MetricValue](ctx, "metric.value", frame)
	if err != nil {
		return err
	}
	s.measured = len(notes) > 0
	for _, n := range notes {
		metric := n.Payload.Metric
		switch n.Payload.Scope {
		case "repo":
			s.repo[metric] = n
		case "module":
			if modules := n.Refs("module"); len(modules) > 0 {
				s.byModule[metricOf{metric, modules[0]}] = n
			}
		case "file_table":
			t := &table{note: n.ID}
			switch metric {
			case "file.hotspot":
				s.hotspots = t
			case "file.churn_12m":
				s.churn = t
			default:
				continue // not compared, so its rows are not read
			}
			rows, err := rc.Attachment[kind.MetricRows](n.Note)
			if err != nil {
				return err
			}
			t.rows = rows.Rows
		}
	}
	return nil
}

// comparison is the two snapshots and how to compare them.
type comparison struct {
	older, newer *side
	thresholds   config.Thresholds
	between      string // starts every summary: "Between t0 and head"
}

func (d comparison) all(layout *config.Layout) []item {
	cycles := d.cycles()
	return slices.Concat(d.edges(), cycles, d.moduleSet(), d.repoMetrics(cycles), d.moduleMetrics(), d.hotspots(layout), d.endpoints())
}

// graphs returns the ids of both graph notes.
func (d comparison) graphs() []string { return []string{d.older.graph, d.newer.graph} }

// share returns part by whole, at most 1. A share of nothing is 0.
func share(part, whole float64) float64 {
	if whole <= 0 {
		return 0
	}
	return min(1, part/whole)
}

// laterOr returns the later total, or the earlier one when nothing is left at the later snapshot.
func laterOr(later, before int) float64 { return float64(cmp.Or(later, before)) }

// listing is textutil.Listing for at most four names: "a, b, c and 5 more".
func listing(names []string) string {
	const limit = 4
	if len(names) <= limit {
		return textutil.Listing(names)
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:limit-1], ", "), len(names)-limit+1)
}

// number writes a value with up to three decimal places.
func number(value float64) string {
	text := textutil.Fixed(value, 3)
	return strings.TrimRight(strings.TrimRight(text, "0"), ".")
}

// moreOrLess picks the word for the direction of a change.
func moreOrLess(before, after float64, more, less string) string {
	if after > before {
		return more
	}
	return less
}
