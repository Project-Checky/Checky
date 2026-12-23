// Package hotspot holds what the thinkers that read the hotspot table share: its cut, and the size of a file as a
// hotspot states it.
//
// The second factor of a hotspot is file.complexity, the functions of the file plus its decision points. That number
// follows the lines of the file (correlation 0.90 to 0.95 on three repositories), so a hotspot text names it for what
// it is and shows what a developer can check in the file: its non-blank lines, its functions and the complexity of its
// most complex function, which is 1 plus the decision points of that function (docs/adr/0322).
package hotspot

import (
	"embed"
	"fmt"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

//go:embed *.go
var files embed.FS

// Source is the code of this package, for the Sources of a topic that uses it. That topic uses shared/stats too.
var Source = thinker.Source{Package: "internal/thinkers/shared/hotspot", Files: files}

// Top returns the paths whose value is at or above a percentile, 0 to 1, of the whole table.
func Top(rows map[string]float64, percentile float64) map[string]bool {
	top := make(map[string]bool)
	cut, ok := stats.Quantile(slices.Collect(maps.Values(rows)), percentile)
	if !ok {
		return top
	}
	for path, value := range rows {
		if value >= cut {
			top[path] = true
		}
	}
	return top
}

// Size returns the size of a file from its entry in the symbols of the snapshot. It is empty for a file without one.
func Size(symbols kind.SymbolTable, path string) kind.SizeMeasures {
	file, found := symbols.Files[path]
	if !found {
		return kind.SizeMeasures{}
	}
	size := kind.SizeMeasures{NonBlankLines: &file.LOC, Functions: new(len(file.Functions))}
	for _, function := range file.Functions {
		if size.HighestComplexity == nil || function.Complexity > *size.HighestComplexity {
			size.HighestComplexity = &function.Complexity
		}
	}
	return size
}

// SizeText says a size in words: "804 non-blank lines, 108 functions, the most complex has complexity 8". It is "" for
// an empty size.
func SizeText(size kind.SizeMeasures) string {
	if size.NonBlankLines == nil || size.Functions == nil {
		return ""
	}
	text := textutil.Count(*size.NonBlankLines, "non-blank line") + ", " + textutil.Count(*size.Functions, "function")
	switch {
	case size.HighestComplexity == nil:
		return text
	case *size.Functions == 1:
		return fmt.Sprintf("%s with complexity %d", text, *size.HighestComplexity)
	default:
		return fmt.Sprintf("%s, the most complex has complexity %d", text, *size.HighestComplexity)
	}
}
