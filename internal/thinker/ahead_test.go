package thinker_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// crashingGateway panics at every request to the decision model.
type crashingGateway struct{ slowGateway }

func (*crashingGateway) Jev(context.Context, llm.JevRequest) (llm.Result, error) { panic("no idea") }

func TestAPanicOfARequestSentAheadReachesItsReader(t *testing.T) {
	t.Parallel()
	rc, _ := newRun(thinker.ModelAccess{Gateway: &crashingGateway{}, JevParallel: 2}, 0)
	requests := jevRequests("a", "b", "c")
	if err := rc.Models.JevAhead(t.Context(), requests); err != nil {
		t.Fatal(err)
	}
	for _, request := range requests {
		_, err := rc.Models.Jev(t.Context(), request)
		if _, ok := errors.AsType[*thinker.PanicError](err); !ok {
			t.Errorf("got %v", err)
		}
	}
}
