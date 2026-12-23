// Package depgraph answers what the metric, detector and ranking thinkers ask of a code.dependency_graph note: which
// files are production code, which references lie between two modules, and which files or modules form a cycle.
package depgraph

import (
	"cmp"
	"embed"
	"iter"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/thinker"
)

//go:embed *.go
var files embed.FS

// Source is the code of this package, for the Sources of a topic that uses it.
var Source = thinker.Source{Package: "internal/thinkers/shared/depgraph", Files: files}

// View is a dependency graph with names in place of indexes. It is not safe for concurrent use.
type View struct {
	Note       thinker.Note[kind.DependencyGraph]
	Files      kind.FileGraph // its edges are those of production code only
	Production []int          // indexes of the production files, ascending

	between map[Pair][]Edge
}

// Edge is a reference from a file to a file.
type Edge struct {
	Src, Dst  string
	Line      int
	Heuristic bool // the target was found through a heuristic
}

// Compare orders edges by source, target and line, a resolved one before a heuristic one.
func (e Edge) Compare(other Edge) int {
	return cmp.Or(
		strings.Compare(e.Src, other.Src),
		strings.Compare(e.Dst, other.Dst),
		cmp.Compare(e.Line, other.Line),
		cmp.Compare(flag(e.Heuristic), flag(other.Heuristic)),
	)
}

func flag(set bool) int {
	if set {
		return 1
	}
	return 0
}

// Heuristics counts the edges that were found through a heuristic.
func Heuristics(edges []Edge) int {
	count := 0
	for _, e := range edges {
		count += flag(e.Heuristic)
	}
	return count
}

// Pair is a dependency of the module Src on the module Dst.
type Pair struct {
	Src, Dst string
}

// Compare orders pairs by source and target.
func (p Pair) Compare(other Pair) int {
	return cmp.Or(strings.Compare(p.Src, other.Src), strings.Compare(p.Dst, other.Dst))
}

// Selector names the pair in a relation to the graph note: "orders->billing".
func (p Pair) Selector() string { return p.Src + "->" + p.Dst }

// Open reads the files behind a graph note.
func Open(rc *thinker.Run, n thinker.Note[kind.DependencyGraph]) (*View, error) {
	graph, err := rc.Attachment[kind.FileGraph](n.Note)
	if err != nil {
		return nil, err
	}
	return New(n, graph), nil
}

// New returns the view of a graph note and its attachment.
func New(n thinker.Note[kind.DependencyGraph], graph kind.FileGraph) *View {
	v := &View{Note: n, Files: graph}
	for i := range graph.Files {
		if i >= len(graph.FileTest) || graph.FileTest[i] == 0 {
			v.Production = append(v.Production, i)
		}
	}
	return v
}

// Module returns the module of the file with this index, "" without one.
func (v *View) Module(file int) string {
	if i := v.Files.FileModule[file]; i >= 0 {
		return v.Files.Modules[i]
	}
	return ""
}

// ModuleOf returns the module of every production file by path, "" for a file without one.
func (v *View) ModuleOf() map[string]string {
	modules := make(map[string]string, len(v.Production))
	for _, i := range v.Production {
		modules[v.Files.Files[i]] = v.Module(i)
	}
	return modules
}

// Edges returns every reference between production files, in the order of the note.
func (v *View) Edges() []Edge {
	edges := make([]Edge, len(v.Files.Edges))
	for i, e := range v.Files.Edges {
		edges[i] = v.named(e)
	}
	return edges
}

func (v *View) named(e kind.FileEdge) Edge {
	return Edge{Src: v.Files.Files[e.Src()], Dst: v.Files.Files[e.Dst()], Line: e.Line(), Heuristic: e.Heuristic()}
}

// Between returns the references between the files of two different modules, sorted per pair. The map is shared: do not
// change it.
func (v *View) Between() map[Pair][]Edge {
	if v.between != nil {
		return v.between
	}
	v.between = make(map[Pair][]Edge)
	for _, e := range v.Files.Edges {
		pair := Pair{v.Module(e.Src()), v.Module(e.Dst())}
		if pair.Src != "" && pair.Dst != "" && pair.Src != pair.Dst {
			v.between[pair] = append(v.between[pair], v.named(e))
		}
	}
	for _, edges := range v.between {
		slices.SortFunc(edges, Edge.Compare)
	}
	return v.between
}

// Weights returns the number of references of every dependency between modules, as the payload of the note states it.
func (v *View) Weights() map[Pair]int {
	weights := make(map[Pair]int, len(v.Note.Payload.ModuleEdges))
	for _, e := range v.Note.Payload.ModuleEdges {
		weights[Pair{e.Src, e.Dst}] = e.Weight
	}
	return weights
}

// ModuleCycles returns the modules that reach each other, see Cycles.
func (v *View) ModuleCycles() [][]string {
	return Cycles(func(yield func(src, dst string) bool) {
		for _, e := range v.Note.Payload.ModuleEdges {
			if !yield(e.Src, e.Dst) {
				return
			}
		}
	})
}

// FileCycles returns the production files that reach each other, as indexes, see Cycles.
func (v *View) FileCycles() [][]int {
	return Cycles(v.links())
}

// Reach returns for every production file how many other files depend on it, directly or through others.
func (v *View) Reach() map[string]int {
	counts := Reach(len(v.Files.Files), v.links())
	reach := make(map[string]int, len(v.Production))
	for _, i := range v.Production {
		reach[v.Files.Files[i]] = counts[i]
	}
	return reach
}

func (v *View) links() iter.Seq2[int, int] {
	return func(yield func(src, dst int) bool) {
		for _, e := range v.Files.Edges {
			if !yield(e.Src(), e.Dst()) {
				return
			}
		}
	}
}
