package decisions

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// Every note, relation, refused item and request on both example repositories.
func TestTheRecordedRounds(t *testing.T) {
	t.Parallel()
	for _, th := range Thinkers() {
		t.Run(th.Manifest().ID, func(t *testing.T) {
			t.Parallel()
			thinkertest.Replay(t, th)
		})
	}
}
