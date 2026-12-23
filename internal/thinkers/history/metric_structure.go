package history

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
)

// metricStructure states the numbers that can be read from the dependency graph of one snapshot.
//
// Per module: fan_in (modules that depend on it, Ca), fan_out (modules it depends on, Ce), instability Ce / (Ca + Ce),
// loc, files and in_cycle. A module without any dependency has no instability: the note stores 0 and says so in its
// details.
//
// Per repository: modules, module_edges, cross_module_refs (the sum of the edge weights), cycle_count,
// file_cycle_count, resolution_rate, and files and loc of the production code that belongs to a module.
//
// Per file, as two tables: fan_in (production files that import it) and reach (production files that depend on it
// directly or through others). All files of one cycle have the same reach.
type metricStructure struct{}

func (metricStructure) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "metric.structure", Version: "1.0.0", Type: thinker.Deterministic, Level: 2, Stage: 2,
		Frame: note.SnapshotFrame, Detail: thinker.AllFrames,
		Consumes: thinker.Needs("code.dependency_graph"),
		Produces: []string{"metric.value"},
	}
}

func (metricStructure) Run(ctx context.Context, rc *thinker.Run) error {
	graph, err := rc.One[kind.DependencyGraph](ctx, "code.dependency_graph")
	if err != nil || graph == nil {
		return err
	}
	view, err := depgraph.Open(rc, *graph)
	if err != nil {
		return err
	}
	w := structureWriter{metricWriter: metricWriter{rc: rc, sources: thinker.From(graph.ID)}, view: view}
	moduleCycles, fileCycles := view.ModuleCycles(), view.FileCycles()
	for _, write := range []func() error{
		func() error { return w.writeModules(moduleCycles) },
		func() error { return w.writeRepo(moduleCycles, fileCycles) },
		w.writeFiles,
	} {
		if err := write(); err != nil {
			return err
		}
	}
	rc.Logf("%s: %d modules, %d module cycles, %d file cycles", rc.Frame.Label, len(graph.Payload.Modules), len(moduleCycles),
		len(fileCycles))
	return nil
}

type structureWriter struct {
	metricWriter

	view *depgraph.View
}

func (w structureWriter) emit(summary string, value kind.MetricValue, about note.Subject) error {
	_, err := w.rc.Emit(w.draft(summary, value, about), w.sources)
	return err
}

func (w structureWriter) writeModules(cycles [][]string) error {
	incoming, outgoing := w.moduleDegrees()
	cycleSize := make(map[string]int)
	for _, cycle := range cycles {
		for _, module := range cycle {
			cycleSize[module] = len(cycle)
		}
	}
	nodes := make(map[string]kind.ModuleNode)
	for _, node := range w.view.Note.Payload.Modules {
		nodes[node.Name] = node
	}
	for _, name := range slices.Sorted(maps.Keys(nodes)) {
		if err := w.writeModule(nodes[name], incoming[name], outgoing[name], cycleSize[name]); err != nil {
			return err
		}
	}
	return nil
}

// moduleDegrees returns how many modules depend on each module, and on how many it depends.
func (w structureWriter) moduleDegrees() (incoming, outgoing map[string]int) {
	known := make(map[string]bool)
	for _, node := range w.view.Note.Payload.Modules {
		known[node.Name] = true
	}
	incoming, outgoing = make(map[string]int), make(map[string]int)
	for pair := range w.view.Weights() {
		if known[pair.Src] && known[pair.Dst] {
			outgoing[pair.Src]++
			incoming[pair.Dst]++
		}
	}
	return incoming, outgoing
}

func (w structureWriter) writeModule(node kind.ModuleNode, ca, ce, cycle int) error {
	label, name := w.rc.Frame.Label, node.Name
	instability := 0.0
	instabilityText := fmt.Sprintf("At %s, the module %s has no dependency in either direction, so its instability is not defined "+
		"and stored as 0.", label, name)
	if ca+ce > 0 {
		instability = textutil.Round(float64(ce)/float64(ca+ce), 4)
		instabilityText = fmt.Sprintf("At %s, the module %s has instability %s: %d outgoing and %d incoming module dependencies.",
			label, name, textutil.Fixed(instability, 2), ce, ca)
	}
	inCycle, cycleText := 0.0, fmt.Sprintf("At %s, the module %s is in no dependency cycle between modules.", label, name)
	if cycle > 0 {
		inCycle, cycleText = 1, fmt.Sprintf("At %s, the module %s is part of a dependency cycle of %d modules.", label, name, cycle)
	}
	for _, m := range []struct {
		metric, unit string
		value        float64
		text         string
		details      kind.MetricDetails
	}{
		{metric: "module.fan_in", unit: "modules", value: float64(ca), text: fmt.Sprintf("At %s, %s on the module %s.", label,
			textutil.CountOf(ca, "module depends", "modules depend"), name)},
		{metric: "module.fan_out", unit: "modules", value: float64(ce), text: fmt.Sprintf("At %s, the module %s depends on %s.",
			label, name, textutil.Count(ce, "module"))},
		{metric: "module.instability", value: instability, text: instabilityText,
			details: kind.MetricDetails{Ca: &ca, Ce: &ce, Defined: new(ca+ce > 0)}},
		{metric: "module.loc", unit: "lines", value: float64(node.LOC), text: fmt.Sprintf(
			"At %s, the module %s has %d lines of production code.", label, name, node.LOC)},
		{metric: "module.files", unit: "files", value: float64(node.Files), text: fmt.Sprintf("At %s, the module %s has %s.",
			label, name, textutil.Count(node.Files, "production file"))},
		{metric: "module.in_cycle", value: inCycle, text: cycleText},
	} {
		value := kind.MetricValue{Metric: m.metric, Scope: "module", Value: &m.value, Unit: m.unit, Details: m.details}
		if err := w.emit(m.text, value, note.About("module", name)); err != nil {
			return err
		}
	}
	return nil
}

// cyclesListed is how many sizes of file cycles a note states.
const cyclesListed = 20

func (w structureWriter) writeRepo(moduleCycles [][]string, fileCycles [][]int) error {
	label, repo, graph := w.rc.Frame.Label, w.rc.Repo.Name, w.view.Note.Payload
	files, loc := 0, 0
	for _, node := range graph.Modules {
		files += node.Files
		loc += node.LOC
	}
	weights, refs := w.view.Weights(), 0
	for _, weight := range weights {
		refs += weight
	}
	moduleSizes, fileSizes := sizes(moduleCycles), sizes(fileCycles)
	for _, m := range []struct {
		metric, unit string
		value        float64
		text         string
		details      kind.MetricDetails
	}{
		{metric: "repo.modules", unit: "modules", value: float64(len(graph.Modules)), text: fmt.Sprintf(
			"%s has %d modules at %s.", repo, len(graph.Modules), label)},
		{metric: "repo.module_edges", unit: "edges", value: float64(len(weights)), text: fmt.Sprintf(
			"At %s, %d dependencies exist between the modules of %s.", label, len(weights), repo)},
		{metric: "repo.cross_module_refs", unit: "references", value: float64(refs), text: fmt.Sprintf(
			"At %s, files of %s refer %d times to a file of another module.", label, repo, refs)},
		{metric: "repo.cycle_count", unit: "cycles", value: float64(len(moduleSizes)), text: fmt.Sprintf(
			"At %s, the modules of %s form %d dependency cycles%s.", label, repo, len(moduleSizes), largest(moduleSizes, "modules")),
			details: kind.MetricDetails{Sizes: moduleSizes}},
		{metric: "repo.file_cycle_count", unit: "cycles", value: float64(len(fileSizes)), text: fmt.Sprintf(
			"At %s, the production files of %s form %d dependency cycles%s.", label, repo, len(fileSizes), largest(fileSizes, "files")),
			details: kind.MetricDetails{Sizes: fileSizes[:min(cyclesListed, len(fileSizes))]}},
		{metric: "repo.resolution_rate", unit: "share", value: graph.Resolution.Rate, text: fmt.Sprintf(
			"At %s, %s%% of the imports that point into %s were resolved to a file.", label, textutil.Percent(graph.Resolution.Rate, 1), repo)},
		{metric: "repo.files", unit: "files", value: float64(files), text: fmt.Sprintf(
			"At %s, the modules of %s hold %d production files.", label, repo, files),
			details: kind.MetricDetails{UnmappedProductionFiles: new(graph.UnmappedProductionFiles)}},
		{metric: "repo.loc", unit: "lines", value: float64(loc), text: fmt.Sprintf(
			"At %s, the modules of %s hold %d lines of production code.", label, repo, loc)},
	} {
		value := kind.MetricValue{Metric: m.metric, Scope: "repo", Value: &m.value, Unit: m.unit, Details: m.details}
		if err := w.emit(m.text, value, note.About("repo", repo)); err != nil {
			return err
		}
	}
	return nil
}

// sizes returns the sizes of the cycles, the largest first. It is never nil: a note without a cycle states [].
func sizes[T any](cycles [][]T) []int {
	found := make([]int, 0, len(cycles))
	for _, cycle := range cycles {
		found = append(found, len(cycle))
	}
	slices.Sort(found)
	slices.Reverse(found)
	return found
}

func largest(sizes []int, what string) string {
	if len(sizes) == 0 {
		return ""
	}
	return fmt.Sprintf(", the largest with %d %s", sizes[0], what)
}

func (w structureWriter) writeFiles() error {
	fanIn := make(map[string]float64, len(w.view.Production))
	for _, file := range w.view.Production {
		fanIn[w.view.Files.Files[file]] = 0
	}
	for _, edge := range w.view.Files.Edges {
		fanIn[w.view.Files.Files[edge.Dst()]]++
	}
	reach := make(map[string]float64, len(fanIn))
	for path, users := range w.view.Reach() {
		reach[path] = float64(users)
	}
	for _, table := range []struct {
		metric, what string
		rows         map[string]float64
	}{
		{"file.fan_in", "import it directly", fanIn},
		{"file.reach", "depend on it directly or indirectly", reach},
	} {
		best := ""
		if top := highest(table.rows); top != "" {
			best = fmt.Sprintf("; the highest is %s for %s", textutil.Number(table.rows[top]), top)
		}
		count := len(table.rows)
		draft := w.draft(
			fmt.Sprintf("For each of the %d production files at %s: the number of production files that %s%s.", count,
				w.rc.Frame.Label, table.what, best),
			kind.MetricValue{Metric: table.metric, Scope: "file_table", Value: new(float64(count)), Unit: "files"},
			note.About("repo", w.rc.Repo.Name))
		draft.Attachment = kind.MetricRows{Rows: table.rows}
		if _, err := w.rc.Emit(draft, w.sources); err != nil {
			return err
		}
	}
	return nil
}
