package news

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// The texts, the values, the sources and the requests on both example repositories.
func TestTheRecordedRounds(t *testing.T) {
	t.Parallel()
	for _, th := range Thinkers() {
		t.Run(th.Manifest().ID, func(t *testing.T) {
			t.Parallel()
			thinkertest.Replay(t, th)
		})
	}
}
