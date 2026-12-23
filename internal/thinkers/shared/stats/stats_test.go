package stats

import (
	"maps"
	"testing"
)

func TestPercentileRanks(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		rows map[string]int
		want map[string]float64
	}{
		{"equal values share the lower rank", map[string]int{"a": 0, "b": 0, "c": 5, "d": 9}, map[string]float64{"a": 0, "b": 0, "c": 0.6667, "d": 1}},
		{"one row", map[string]int{"only": 7}, map[string]float64{"only": 0}},
		{"no row", nil, map[string]float64{}},
	} {
		if got := PercentileRanks(tt.rows); !maps.Equal(got, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestQuantile(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		values     []float64
		percentile float64
		want       float64
		ok         bool
	}{
		{[]float64{0, 10}, 0.5, 5, true},
		{[]float64{5, 3, 1, 2, 4}, 0.75, 4, true},
		{[]float64{1, 2}, 7, 2, true},
		{nil, 0.5, 0, false},
	} {
		if got, ok := Quantile(tt.values, tt.percentile); got != tt.want || ok != tt.ok {
			t.Errorf("%v at %v: got %v, %v", tt.values, tt.percentile, got, ok)
		}
	}
}
