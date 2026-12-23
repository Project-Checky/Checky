package findings

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func TestEveryThinkerWritesTheRecordedRound(t *testing.T) {
	t.Parallel()
	for _, th := range Thinkers() {
		t.Run(th.Manifest().ID, func(t *testing.T) {
			t.Parallel()
			thinkertest.Replay(t, th)
		})
	}
}
