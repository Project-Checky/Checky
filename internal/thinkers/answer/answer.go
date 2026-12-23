// Package answer holds the thinkers that answer a question with a view built from notes.
package answer

import (
	"embed"

	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

//go:embed *.go
var files embed.FS

// Thinkers returns the thinkers of this package.
func Thinkers() []thinker.Thinker {
	return []thinker.Thinker{agent{}}
}

// Sources returns the code the thinkers of this package are made of: this package and every shared library it uses.
func Sources() []thinker.Source {
	return []thinker.Source{{Package: "internal/thinkers/answer", Files: files}, modelrun.Source, prompt.Source}
}
