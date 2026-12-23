package detectors

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/thinkers/shared/internal/vectors"
)

func TestWriters(t *testing.T) {
	t.Parallel()
	got := make(map[string][]string)
	var ids []string
	for _, w := range Writers() {
		got[w.Thinker] = w.Detectors
		ids = append(ids, w.Thinker)
	}
	if diff := cmp.Diff(vectors.Read[map[string][]string](t, "writers"), got); diff != "" {
		t.Errorf("(- want, + got):\n%s", diff)
	}
	if !slices.IsSorted(ids) {
		t.Errorf("not sorted by id: %v", ids)
	}
}
