package code

import (
	"cmp"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// maxExamples is how many unresolved imports the payload shows.
const maxExamples = 25

// The flags of an edge, the lower the surer.
const (
	resolvedEdge  = 0
	heuristicEdge = 1
)

// outcome is what became of an import, see resolveImports.
type outcome int

const (
	resolved outcome = iota
	heuristic
	external
	excluded
	unresolved
	commentOnly
)

// fileGraph collects the edges between files and counts what became of the imports.
type fileGraph struct {
	edges     map[filePair]reference
	counts    map[string]*kind.ResolutionCounts // by language
	examples  []kind.UnresolvedImport
	ambiguous int
}

type filePair struct{ src, dst string }

type reference struct{ flag, line int }

// fileEdge is an edge with its two files.
type fileEdge struct {
	filePair
	reference
}

func newFileGraph() *fileGraph {
	return &fileGraph{edges: make(map[filePair]reference), counts: make(map[string]*kind.ResolutionCounts)}
}

// link adds an edge. A pair of files has one edge: the surest one, then the one on the first line.
func (g *fileGraph) link(src, dst string, line, flag int) {
	if src == dst {
		return
	}
	pair, next := filePair{src, dst}, reference{flag, line}
	known, ok := g.edges[pair]
	if !ok || cmp.Or(cmp.Compare(next.flag, known.flag), cmp.Compare(next.line, known.line)) < 0 {
		g.edges[pair] = next
	}
}

// count counts an import. An unresolved one may become an example, so it says where it stands.
func (g *fileGraph) count(language string, what outcome, at kind.UnresolvedImport) {
	counts := g.counts[language]
	if counts == nil {
		counts = &kind.ResolutionCounts{}
		g.counts[language] = counts
	}
	switch what {
	case resolved:
		counts.Resolved++
	case heuristic:
		counts.Heuristic++
	case external:
		counts.External++
	case excluded:
		counts.Excluded++
	case commentOnly:
		counts.CommentOnly++
	case unresolved:
		counts.Unresolved++
		if len(g.examples) < maxExamples {
			g.examples = append(g.examples, at)
		}
	}
}

// sorted returns the edges by source and target.
func (g *fileGraph) sorted() []fileEdge {
	edges := make([]fileEdge, 0, len(g.edges))
	for pair, ref := range g.edges {
		edges = append(edges, fileEdge{pair, ref})
	}
	slices.SortFunc(edges, func(a, b fileEdge) int {
		return cmp.Or(cmp.Compare(a.src, b.src), cmp.Compare(a.dst, b.dst))
	})
	return edges
}

func (g *fileGraph) resolution() kind.Resolution {
	result := kind.Resolution{
		Ambiguous: g.ambiguous, ByLanguage: make(map[string]kind.ResolutionCounts, len(g.counts)), UnresolvedExamples: g.examples,
	}
	for _, language := range slices.Sorted(maps.Keys(g.counts)) {
		counts := *g.counts[language]
		counts.Rate = resolutionRate(counts)
		result.ByLanguage[language] = counts
		result.Resolved += counts.Resolved
		result.Heuristic += counts.Heuristic
		result.External += counts.External
		result.Excluded += counts.Excluded
		result.Unresolved += counts.Unresolved
		result.CommentOnly += counts.CommentOnly
	}
	result.Rate = resolutionRate(result.ResolutionCounts)
	return result
}

// resolutionRate is the share of the imports into the repository whose file was found, 1 without such an import.
func resolutionRate(counts kind.ResolutionCounts) float64 {
	found := counts.Resolved + counts.Heuristic
	if found+counts.Unresolved == 0 {
		return 1
	}
	return textutil.Round(float64(found)/float64(found+counts.Unresolved), 4)
}
