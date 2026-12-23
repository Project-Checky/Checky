package team

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// Every note, relation, refused item and model request of the recorded rounds on both example repositories.
func TestThinkersWriteTheRecordedRound(t *testing.T) {
	t.Parallel()
	for _, th := range []thinker.Thinker{teamHarmony{}, toneComment{}} {
		t.Run(th.Manifest().ID, func(t *testing.T) {
			t.Parallel()
			thinkertest.Replay(t, th)
		})
	}
}
