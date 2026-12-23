package live

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/llm"
)

var errSignal = errors.New("signal: terminated")

// stopDuring returns a handler that stops the caller while its request is open, and answers when release is closed.
func stopDuring(stop context.CancelCauseFunc, release <-chan struct{}, then http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		stop(errSignal)
		select {
		case <-release:
			then(w, r)
		case <-r.Context().Done():
		}
	}
}

func wantStopped(t *testing.T, err error) {
	t.Helper()
	wantError(t, err, llm.ErrStopped, "the model request was stopped: signal: terminated")
	if !errors.Is(err, errSignal) {
		t.Errorf("%v does not name its cause", err)
	}
}

func soon() <-chan struct{} {
	release := make(chan struct{})
	time.AfterFunc(20*time.Millisecond, func() { close(release) })
	return release
}

func TestSettleTimeIsShorterThanTheStopOfAContainer(t *testing.T) {
	t.Parallel()
	if grace := New(Settings{}).grace; grace <= 0 || grace >= time.Minute {
		t.Errorf("an open request gets %s", grace)
	}
}

func TestStopSendsNoNewRequest(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancelCause(t.Context())
	stop(errSignal)
	b := newBench(t, nil, nil)
	_, err := b.Claude(ctx, judge())
	wantStopped(t, err)
	_, err = b.Jev(ctx, triage())
	wantStopped(t, err)
	if len(b.claude.all())+len(b.jev.all())+len(b.entries(t)) != 0 {
		t.Error("a request was sent or reserved")
	}
}

func TestAnswerThatArrivesAfterTheStopIsKept(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancelCause(t.Context())
	b := newBench(t, handlers(stopDuring(stop, soon(), message{text: confirmed}.reply())), nil)
	result, err := b.Claude(ctx, judge())
	if err != nil || string(result.Data) != confirmed {
		t.Errorf("got %+v, %v", result, err)
	}
	if got := statuses(b.entries(t)); got != "end_turn paid" {
		t.Errorf("logged %s", got)
	}

	ctx, stop = context.WithCancelCause(t.Context())
	b = newBench(t, nil, handlers(stopDuring(stop, soon(), jevReply(goodJev, "150"))))
	if _, err := b.Jev(ctx, triage()); err != nil {
		t.Error(err)
	}
	b.settled(t)
}

func TestNothingFollowsTheOpenRequestAfterAStop(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		then     http.HandlerFunc
		statuses string
	}{
		{"no second attempt", message{text: "not json"}.reply(), "end_turn paid"},
		{"no retry of an error answer", claudeError(503, "down"), "http_503"},
		{"no second form of the request", claudeError(400, "output_config: not permitted"), "http_400"},
		{"no retry of a lost request", hangUp, "unknown paid"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx, stop := context.WithCancelCause(t.Context())
			b := newBench(t, handlers(stopDuring(stop, soon(), tt.then)), nil)
			_, err := b.Claude(ctx, judge())
			wantStopped(t, err)
			if got := statuses(b.entries(t)); got != tt.statuses || len(b.claude.all()) != 1 {
				t.Errorf("logged %s after %d requests", got, len(b.claude.all()))
			}
			if strings.HasSuffix(tt.statuses, "paid") {
				wantNear(t, "paid", paid(t, err).CostUSD, b.spent(t, llm.Anthropic))
			}
			b.settled(t)
		})
	}
	ctx, stop := context.WithCancelCause(t.Context())
	b := newBench(t, nil, handlers(stopDuring(stop, soon(), reply(503, ""))))
	_, err := b.Jev(ctx, triage())
	wantStopped(t, err)
	if got := statuses(b.entries(t)); got != "http_503" || len(b.jev.all()) != 1 {
		t.Errorf("logged %s after %d requests", got, len(b.jev.all()))
	}
}

// A request that does not finish in the time to settle counts with its worst case, in the log and in the run.
func TestOpenRequestIsCutAfterTheTimeToSettle(t *testing.T) {
	t.Parallel()
	never := make(chan struct{})
	ctx, stop := context.WithCancelCause(t.Context())
	b := newBench(t, handlers(stopDuring(stop, never, nil)), nil)
	b.grace = 20 * time.Millisecond
	started := time.Now()
	_, err := b.Claude(ctx, judge())
	wantStopped(t, err)
	if waited := time.Since(started); waited > 10*time.Second {
		t.Errorf("waited %s", waited)
	}
	if got := statuses(b.entries(t)); got != "unknown paid" {
		t.Errorf("logged %s", got)
	}
	wantNear(t, "paid", paid(t, err).CostUSD, b.spent(t, llm.Anthropic))

	ctx, stop = context.WithCancelCause(t.Context())
	b = newBench(t, nil, handlers(stopDuring(stop, never, nil)))
	b.grace = 20 * time.Millisecond
	_, err = b.Jev(ctx, triage())
	wantStopped(t, err)
	wantNear(t, "paid", paid(t, err).CostUSD, b.spent(t, llm.TypeSafe))
	b.settled(t)
}

func TestRequestWithoutAnAnswerTimesOut(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil, nil)
	err := b.exchange(t.Context(), 20*time.Millisecond, func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	})
	var lost *lostError
	if !errors.As(err, &lost) || lost.sent || lost.stopped || lost.reason != "no answer within 0 s" {
		t.Errorf("got %#v", err)
	}
}

func TestSleepEndsWithTheContext(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := sleep(ctx, time.Hour); err == nil {
		t.Error("slept on")
	}
	if err := sleep(t.Context(), time.Millisecond); err != nil {
		t.Error(err)
	}
}

func TestParallelRequestsSettle(t *testing.T) {
	t.Parallel()
	const requests = 12
	b := newBench(t, nil, times(requests, jevReply(goodJev, "150")))
	var wg sync.WaitGroup
	for range requests {
		wg.Go(func() {
			if _, err := b.Jev(t.Context(), triage()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if entries := b.entries(t); len(entries) != requests {
		t.Errorf("%d lines", len(entries))
	}
	b.settled(t)
}
