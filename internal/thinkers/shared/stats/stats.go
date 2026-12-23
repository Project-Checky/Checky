// Package stats holds the two readings of "percentile" within one table of values (docs/adr/0043):
//
//   - The rank of a value is the share of the other rows with a smaller value. The lowest value has rank 0, a single
//     highest one has rank 1, and equal values share the lower rank. A table with many zeros gives rank 0 to each.
//   - The cut of a table is the value at a percentile, interpolated between the two neighbours. "At or above the
//     percentile" means at or above this value.
package stats

import (
	"embed"
	"maps"
	"math"
	"slices"

	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

//go:embed *.go
var files embed.FS

// Source is the code of this package, for the Sources of a topic that uses it.
var Source = thinker.Source{Package: "internal/thinkers/shared/stats", Files: files}

// PercentileRanks returns the rank of every row within the table, 0 to 1, rounded to four places.
func PercentileRanks[V int | float64](rows map[string]V) map[string]float64 {
	ranks := make(map[string]float64, len(rows))
	values := slices.Sorted(maps.Values(rows))
	for key, value := range rows {
		if len(values) < 2 {
			ranks[key] = 0
			continue
		}
		smaller, _ := slices.BinarySearch(values, value)
		ranks[key] = textutil.Round(float64(smaller)/float64(len(values)-1), 4)
	}
	return ranks
}

// Quantile returns the value at a percentile from 0 to 1. ok is false for an empty table.
func Quantile[V int | float64](values []V, percentile float64) (cut float64, ok bool) {
	if len(values) == 0 {
		return 0, false
	}
	ordered := slices.Sorted(slices.Values(values))
	// The conversions keep the compiler from fusing a product with the next sum, which gives another last digit on arm64
	// than on amd64. The cut is part of the content hash of a finding.
	position := float64(min(1, max(0, percentile)) * float64(len(ordered)-1))
	lower := int(math.Floor(position))
	cut = float64(ordered[lower])
	if rest := position - float64(lower); rest > 0 {
		cut += float64(rest * (float64(ordered[lower+1]) - cut))
	}
	return cut, true
}
