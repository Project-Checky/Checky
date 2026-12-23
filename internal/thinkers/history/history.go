// Package history holds the thinkers that measure how the code changed over time: churn, metrics, changes and their
// reviews.
package history

import (
	"embed"

	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/reviewrule"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

//go:embed *.go
var files embed.FS

// Thinkers returns the thinkers of this package.
func Thinkers() []thinker.Thinker {
	return []thinker.Thinker{
		&historyChurn{},
		linkChange{},
		metricChange{},
		metricStructure{},
		reviewDepth{},
		signalAIMarker{},
	}
}

// Sources returns the code the thinkers of this package are made of: this package and every shared library it uses.
func Sources() []thinker.Source {
	return []thinker.Source{
		{Package: "internal/thinkers/history", Files: files}, changes.Source, depgraph.Source, reviewrule.Source, stats.Source,
	}
}
