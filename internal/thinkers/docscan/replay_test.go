package docscan

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// The notes, their texts and the refused rows of both example repositories.
func TestTheRecordedRound(t *testing.T) {
	t.Parallel()
	for _, th := range Thinkers() {
		t.Run(th.Manifest().ID, func(t *testing.T) {
			t.Parallel()
			thinkertest.Replay(t, th)
		})
	}
}
