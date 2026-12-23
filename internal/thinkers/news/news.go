// Package news holds the thinkers that say what is new between two snapshots, for the news page and the briefings.
package news

import (
	"embed"

	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/detectors"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

//go:embed *.go
var files embed.FS

// Thinkers returns the thinkers of this package.
func Thinkers() []thinker.Thinker {
	return []thinker.Thinker{briefingPersona{}, briefingToday{}, insightsFacts{}, newsFacts{}}
}

// Sources returns the code the thinkers of this package are made of: this package and every shared library it uses.
func Sources() []thinker.Source {
	return []thinker.Source{
		{Package: "internal/thinkers/news", Files: files},
		changes.Source, detectors.Source, modelrun.Source, prompt.Source, stats.Source,
	}
}
