package hotspot

import (
	"maps"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/internal/vectors"
)

func TestTop(t *testing.T) {
	t.Parallel()
	for _, tt := range vectors.Read[[]struct {
		Rows       map[string]float64
		Percentile float64
		Top        []string
	}](t, "top") {
		if got := slices.Sorted(maps.Keys(Top(tt.Rows, tt.Percentile))); !slices.Equal(got, tt.Top) {
			t.Errorf("%v at %v: got %v, want %v", tt.Rows, tt.Percentile, got, tt.Top)
		}
	}
}

func TestSize(t *testing.T) {
	t.Parallel()
	for _, tt := range vectors.Read[[]struct {
		File kind.FileSymbols
		Size kind.SizeMeasures
		Text string
	}](t, "size") {
		got := Size(kind.SymbolTable{Files: map[string]kind.FileSymbols{"a": tt.File}}, "a")
		if diff := cmp.Diff(tt.Size, got); diff != "" {
			t.Errorf("%s (- want, + got):\n%s", tt.Text, diff)
		}
		if text := SizeText(got); text != tt.Text {
			t.Errorf("got %q, want %q", text, tt.Text)
		}
	}
	if got := Size(kind.SymbolTable{}, "a"); got != (kind.SizeMeasures{}) || SizeText(got) != "" {
		t.Errorf("a file without symbols has the size %+v", got)
	}
}
