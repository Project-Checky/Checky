package drift

import (
	"cmp"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
)

// addedImport is an import of the later snapshot. Those the resolver is sure of come first.
type addedImport struct {
	importPair
	importPlace
}

func (i addedImport) compare(other addedImport) int {
	if i.heuristic != other.heuristic {
		if other.heuristic {
			return -1
		}
		return 1
	}
	return cmp.Or(i.importPair.compare(other.importPair), cmp.Compare(i.line, other.line))
}

func (i addedImport) location() kind.Location {
	role := "import of "
	if i.heuristic {
		role = "heuristic reference to "
	}
	return kind.Location{Path: i.src, Start: i.line, End: i.line, Role: role + path.Base(i.dst)}
}

// edges compares the dependencies between the modules that exist at both snapshots.
func (d comparison) edges() []item {
	pairs := make(map[depgraph.Pair]bool)
	for _, s := range []*side{d.older, d.newer} {
		for pair := range s.weights {
			if d.stayed(pair.Src) && d.stayed(pair.Dst) {
				pairs[pair] = true
			}
		}
	}
	references := laterOr(d.newer.references(), d.older.references())
	var out, retargeted []item
	for _, pair := range slices.SortedFunc(maps.Keys(pairs), depgraph.Pair.Compare) {
		i := d.edge(pair, references)
		switch {
		case i == nil:
		case i.Type == kind.DriftEdgeTargets:
			retargeted = append(retargeted, *i)
		default:
			out = append(out, *i)
		}
	}
	slices.SortStableFunc(retargeted, func(a, b item) int {
		return cmp.Or(cmp.Compare(b.Magnitude, a.Magnitude), strings.Compare(a.Title, b.Title))
	})
	return append(out, retargeted[:min(d.thresholds.DriftEdgeTargetsMax, len(retargeted))]...)
}

func (d comparison) stayed(module string) bool {
	_, before := d.older.modules[module]
	_, after := d.newer.modules[module]
	return before && after
}

// edge returns the difference of one dependency, nil when there is none worth an item. references are all references
// between modules.
func (d comparison) edge(pair depgraph.Pair, references float64) *item {
	before, after := d.older.weights[pair], d.newer.weights[pair]
	moved := max(before, after) - min(before, after)
	i := &item{
		DriftItem: kind.DriftItem{
			Modules: []string{pair.Src, pair.Dst}, GraphSelectors: []string{pair.Selector()}, Direction: kind.Neutral,
			Magnitude: share(float64(moved), references), Measures: kind.DriftMeasures{Src: pair.Src, Dst: pair.Dst},
		},
		sources: d.graphs(), evidence: d.newer.graph,
	}
	if before == 0 || after == 0 { // the module graph itself changed: one edge of all edges, plus its references
		i.Magnitude = min(1, share(1, laterOr(len(d.newer.weights), len(d.older.weights)))+i.Magnitude)
	}
	switch t := d.thresholds; {
	case before == 0:
		i.Type, i.Title = kind.DriftNewUsage, fmt.Sprintf("New usage: %s uses %s", pair.Src, pair.Dst)
		i.summary = fmt.Sprintf("%s %s started to use %s: %s now, none before.", d.between, pair.Src, pair.Dst, textutil.Count(after, "reference"))
		i.Measures.WeightAfter = &after
		i.Locations = locationsOf(newImports(nil, d.newer.imports[pair]))
	case after == 0:
		i.Type, i.Title = kind.DriftEdgeRemoved, fmt.Sprintf("%s no longer uses %s", pair.Src, pair.Dst)
		i.summary = fmt.Sprintf("%s %s stopped using %s: %s before, none now.", d.between, pair.Src, pair.Dst, textutil.Count(before, "reference"))
		i.Measures.WeightBefore = &before
		i.evidence = d.older.graph
	case moved >= t.DriftEdgeWeightMinRefs && float64(max(before, after)) >= t.DriftEdgeWeightFactor*float64(min(before, after)):
		was, is := float64(before), float64(after)
		i.Type = kind.DriftEdgeWeight
		i.Title = fmt.Sprintf("%s uses %s %s: %d to %d references", pair.Src, pair.Dst, moreOrLess(was, is, "more", "less"), before, after)
		i.summary = fmt.Sprintf("%s the references from %s to %s %s from %d to %d.",
			d.between, pair.Src, pair.Dst, moreOrLess(was, is, "rose", "fell"), before, after)
		i.Measures.WeightBefore, i.Measures.WeightAfter = &before, &after
	default:
		return d.retarget(i, pair, references)
	}
	return i
}

// retarget turns i into the item of a dependency that stayed with other imports behind it, nil when they are the same.
func (d comparison) retarget(i *item, pair depgraph.Pair, references float64) *item {
	was, is := d.older.imports[pair], d.newer.imports[pair]
	added := newImports(was, is)
	var removed []importPair
	for imported := range was {
		if _, stayed := is[imported]; !stayed {
			removed = append(removed, imported)
		}
	}
	if len(added) == 0 && len(removed) == 0 {
		return nil
	}
	slices.SortFunc(removed, importPair.compare)
	var parts []string
	if len(added) > 0 {
		parts = append(parts, fmt.Sprintf("%d added (%s now imports %s)", len(added), path.Base(added[0].src), tail(added[0].dst)))
	}
	if len(removed) > 0 {
		parts = append(parts, fmt.Sprintf("%d removed (%s no longer imports %s)", len(removed), path.Base(removed[0].src), tail(removed[0].dst)))
	}
	before, after := d.older.weights[pair], d.newer.weights[pair]
	i.Type, i.Magnitude = kind.DriftEdgeTargets, share(float64(len(added)+len(removed)), references)
	i.Title = fmt.Sprintf("%s imports other files of %s: %d added, %d removed", pair.Src, pair.Dst, len(added), len(removed))
	i.summary = fmt.Sprintf("%s %s changed which files of %s it imports: %s; %s before, %d now.",
		d.between, pair.Src, pair.Dst, strings.Join(parts, ", "), textutil.Count(before, "reference"), after)
	i.Locations = locationsOf(added)
	m := &i.Measures
	m.WeightBefore, m.WeightAfter, m.AddedCount, m.RemovedCount = &before, &after, new(len(added)), new(len(removed))
	m.Added, m.Removed = []kind.AddedImport{}, []kind.ImportPair{} // both are stated, also without an entry
	for _, a := range added[:min(maxPlaces, len(added))] {
		m.Added = append(m.Added, kind.AddedImport{SrcFile: a.src, DstFile: a.dst, Line: a.line})
	}
	for _, r := range removed[:min(maxPlaces, len(removed))] {
		m.Removed = append(m.Removed, kind.ImportPair{SrcFile: r.src, DstFile: r.dst})
	}
	return i
}

// newImports returns the imports in is that are not in was, in the order they are shown.
func newImports(was, is map[importPair]importPlace) []addedImport {
	var added []addedImport
	for imported, place := range is {
		if _, known := was[imported]; !known {
			added = append(added, addedImport{imported, place})
		}
	}
	slices.SortFunc(added, addedImport.compare)
	return added
}

func locationsOf(imports []addedImport) []kind.Location {
	var locations []kind.Location
	for _, i := range imports[:min(maxPlaces, len(imports))] {
		locations = append(locations, i.location())
	}
	return locations
}

// tail returns the last two parts of a path.
func tail(file string) string {
	parts := strings.Split(file, "/")
	return strings.Join(parts[max(0, len(parts)-2):], "/")
}

// cycle is a group of modules that reach each other, with the cycles of the other snapshot that share a module with it.
type cycle struct {
	modules []string // sorted
	others  []*cycle
}

// without returns the modules of the cycle that are in none of the others.
func (c *cycle) without(others ...*cycle) []string {
	rest := []string{}
	for _, module := range c.modules {
		if !slices.ContainsFunc(others, func(o *cycle) bool { return slices.Contains(o.modules, module) }) {
			rest = append(rest, module)
		}
	}
	return rest
}

func (c *cycle) shared(other *cycle) []string {
	return slices.DeleteFunc(slices.Clone(c.modules), func(module string) bool { return !slices.Contains(other.modules, module) })
}

func cyclesOf(s *side) []*cycle {
	var list []*cycle
	for _, modules := range depgraph.Cycles(func(yield func(src, dst string) bool) {
		for pair := range s.weights {
			if !yield(pair.Src, pair.Dst) {
				return
			}
		}
	}) {
		list = append(list, &cycle{modules: modules})
	}
	return list
}

func lists(cycles []*cycle) [][]string {
	modules := make([][]string, len(cycles))
	for i, c := range cycles {
		modules[i] = c.modules
	}
	return modules
}

// cycles compares the module cycles. A cycle of one snapshot is matched with those of the other that share a module.
func (d comparison) cycles() []item {
	before, after := cyclesOf(d.older), cyclesOf(d.newer)
	for _, was := range before {
		for _, is := range after {
			if len(is.shared(was)) > 0 {
				was.others = append(was.others, is)
				is.others = append(is.others, was)
			}
		}
	}
	var out []item
	for _, c := range after {
		if i := d.laterCycle(c); i != nil {
			out = append(out, *i)
		}
	}
	for _, c := range before {
		if i := d.earlierCycle(c); i != nil {
			out = append(out, *i)
		}
	}
	return out
}

// laterCycle says how a cycle of the later snapshot came to be, nil when it was there before.
func (d comparison) laterCycle(c *cycle) *item {
	size, names := len(c.modules), listing(c.modules)
	i := d.cycleItem(kind.DriftCycleAdded, d.newer, c)
	i.Direction = kind.Worse
	joined := c.without(c.others...)
	switch {
	case len(c.others) == 0:
		i.Title = "New module cycle between " + names
		i.summary = fmt.Sprintf("%s a module cycle appeared between %s.", d.between, names)
	case len(c.others) > 1:
		extra := ""
		if len(joined) > 0 {
			extra = fmt.Sprintf(", with %s joining", listing(joined))
		}
		i.Type = kind.DriftCycleMerged
		i.Title = fmt.Sprintf("%d module cycles merged into one of %d modules", len(c.others), size)
		i.summary = fmt.Sprintf("%s %s (%s)%s.", d.between, i.Title, names, extra)
		i.Measures.ModulesBefore, i.Measures.ModulesAfter, i.Measures.Joined = lists(c.others), [][]string{c.modules}, joined
	case len(c.others[0].others) == 1 && len(joined) > 0:
		was := c.others[0]
		i.Title = listing(joined) + " joined a module cycle"
		if size > len(was.modules) {
			i.Title = fmt.Sprintf("Module cycle grew to %d modules: %s joined", size, listing(joined))
		}
		i.summary = fmt.Sprintf("%s the module cycle around %s gained %s and now has %d modules.",
			d.between, listing(c.shared(was)), listing(joined), size)
		i.Measures.Joined, i.Magnitude = joined, d.shareOfModules(len(joined))
	default:
		return nil
	}
	return &i
}

// earlierCycle says what became of a cycle of the earlier snapshot, nil when no module left it.
func (d comparison) earlierCycle(c *cycle) *item {
	size, names := len(c.modules), listing(c.modules)
	i := d.cycleItem(kind.DriftCycleRemoved, d.older, c)
	i.Direction = kind.Better
	left := c.without(c.others...)
	switch {
	case len(c.others) == 0:
		i.Title = fmt.Sprintf("Module cycle between %s is gone", names)
		i.summary = fmt.Sprintf("%s the module cycle between %s disappeared.", d.between, names)
	case len(c.others) > 1:
		extra := ""
		if len(left) > 0 {
			extra = fmt.Sprintf(", with %s leaving all cycles", listing(left))
		} else {
			i.Direction = kind.Neutral
		}
		i.Type = kind.DriftCycleSplit
		i.Title = fmt.Sprintf("Module cycle of %d modules split into %d cycles", size, len(c.others))
		i.summary = fmt.Sprintf("%s the module cycle of %d modules (%s) split into %d cycles%s.", d.between, size, names, len(c.others), extra)
		i.Measures.ModulesBefore, i.Measures.ModulesAfter, i.Measures.Left = [][]string{c.modules}, lists(c.others), left
	case len(c.others[0].others) == 1 && len(left) > 0:
		i.Title = fmt.Sprintf("Module cycle of %d modules lost %s", size, listing(left))
		i.summary = fmt.Sprintf("%s %s left the module cycle of %d modules around %s.",
			d.between, listing(left), size, listing(c.shared(c.others[0])))
		i.Measures.Left, i.Magnitude = left, d.shareOfModules(len(left))
	default:
		return nil
	}
	return &i
}

func (d comparison) shareOfModules(count int) float64 {
	return share(float64(count), laterOr(len(d.newer.modules), len(d.older.modules)))
}

// cycleItem holds what all items about a cycle of the snapshot s have in common.
func (d comparison) cycleItem(typ string, s *side, c *cycle) item {
	members := make(map[string]bool, len(c.modules))
	for _, module := range c.modules {
		members[module] = true
	}
	var pairs []depgraph.Pair
	for pair := range s.weights {
		if members[pair.Src] && members[pair.Dst] {
			pairs = append(pairs, pair)
		}
	}
	slices.SortFunc(pairs, depgraph.Pair.Compare)
	var selectors []string
	for _, pair := range pairs[:min(maxCycleSelectors, len(pairs))] {
		selectors = append(selectors, pair.Selector())
	}
	return item{
		DriftItem: kind.DriftItem{
			Type: typ, Modules: c.modules, Measures: kind.DriftMeasures{Modules: c.modules}, GraphSelectors: selectors,
			Magnitude: d.shareOfModules(len(c.modules)),
		},
		sources: d.graphs(), evidence: s.graph,
	}
}
