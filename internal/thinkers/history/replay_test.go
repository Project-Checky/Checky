package history

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// Every note, relation and refused item of the recorded rounds on both example repositories.
func TestThinkersWriteTheRecordedRound(t *testing.T) {
	t.Parallel()
	for _, th := range []thinker.Thinker{
		&historyChurn{}, linkChange{}, metricStructure{}, reviewDepth{}, signalAIMarker{},
	} {
		t.Run(th.Manifest().ID, func(t *testing.T) {
			t.Parallel()
			thinkertest.Replay(t, th)
		})
	}
}
