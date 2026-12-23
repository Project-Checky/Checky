// Package drift holds the thinkers that compare two snapshots and say what moved, since when and why.
package drift

import (
	"embed"

	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/driftitem"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/hotspot"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

//go:embed *.go
var files embed.FS

// Thinkers returns the thinkers of this package.
func Thinkers() []thinker.Thinker {
	return []thinker.Thinker{
		classifyDrift{},
		driftCause{},
		driftChangepoint{},
		driftDiff{},
	}
}

// Sources returns the code the thinkers of this package are made of: this package and every shared library it uses.
func Sources() []thinker.Source {
	return []thinker.Source{
		{Package: "internal/thinkers/drift", Files: files},
		depgraph.Source, driftitem.Source, hotspot.Source, modelrun.Source, prompt.Source, stats.Source,
	}
}

// between starts the summary of a difference: "Between t0 and head".
func between(pair note.Frame) string { return "Between " + pair.LabelFrom + " and " + pair.LabelTo }
