// Package driftitem sorts the differences between two snapshots.
package driftitem

import (
	"embed"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/thinker"
)

//go:embed *.go
var files embed.FS

// Source is the code of this package, for the Sources of a topic that uses it.
var Source = thinker.Source{Package: "internal/thinkers/shared/driftitem", Files: files}

// AboutTheGraph reports whether a difference is one of the module graph: of its edges, its cycles, or a metric of the
// repository that counts them.
func AboutTheGraph(item kind.DriftItem) bool {
	switch item.Type {
	case kind.DriftNewUsage, kind.DriftEdgeRemoved, kind.DriftEdgeWeight, kind.DriftEdgeTargets,
		kind.DriftCycleAdded, kind.DriftCycleRemoved, kind.DriftCycleMerged, kind.DriftCycleSplit:
		return true
	case kind.DriftMetricDelta:
		switch item.Measures.Metric {
		case "repo.modules", "repo.module_edges", "repo.cross_module_refs", "repo.cycle_count":
			return true
		}
	}
	return false
}
