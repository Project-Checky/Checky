package driftitem

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/internal/vectors"
)

func TestAboutTheGraph(t *testing.T) {
	t.Parallel()
	for _, tt := range vectors.Read[[]struct {
		Item  kind.DriftItem
		About bool
	}](t, "graph") {
		if got := AboutTheGraph(tt.Item); got != tt.About {
			t.Errorf("%s of %q: got %v", tt.Item.Type, tt.Item.Measures.Metric, got)
		}
	}
}
