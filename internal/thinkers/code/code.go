// Package code holds the thinkers that read the source code of a snapshot: symbols, imports, endpoints, tests and duplicates.
package code

import (
	"embed"

	"github.com/Project-Checky/Checky/internal/syntax"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/finding"
)

//go:embed *.go
var files embed.FS

// Thinkers returns the thinkers of this package.
func Thinkers() []thinker.Thinker {
	return []thinker.Thinker{
		&parseTreesitter{},
		resolveImports{},
		apiSurface{},
		testMap{},
		detectorDisabled{},
		&detectorDuplicates{},
	}
}

// Sources returns the code the thinkers of this package are made of: this package and every shared library it uses.
func Sources() []thinker.Source {
	return []thinker.Source{
		{Package: "internal/thinkers/code", Files: files},
		{Package: "internal/syntax", Files: syntax.Source},
		finding.Source,
	}
}
