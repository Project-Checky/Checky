// Package docscan holds the thinkers that read documents and reports: decision records, API descriptions and the results
// of scanners.
package docscan

import (
	"embed"

	"github.com/Project-Checky/Checky/internal/thinker"
)

//go:embed *.go
var files embed.FS

// Thinkers returns the thinkers of this package.
func Thinkers() []thinker.Thinker {
	return []thinker.Thinker{
		feedDocs{},
		feedScan{},
		importScan{},
	}
}

// Sources returns the code the thinkers of this package are made of: this package and every shared library it uses.
func Sources() []thinker.Source {
	return []thinker.Source{{Package: "internal/thinkers/docscan", Files: files}}
}
