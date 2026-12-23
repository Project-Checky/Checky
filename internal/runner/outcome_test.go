package runner

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/thinker"
)

func TestOutcome(t *testing.T) {
	t.Parallel()
	var (
		limit  = &TimeLimitError{Thinker: "t", Limit: time.Minute}
		stop   = &StoppedError{Cause: context.Canceled}
		down   = fmt.Errorf("ask: %w", llm.Errorf(llm.ErrUnavailable, "the service is down"))
		budget = llm.Errorf(llm.ErrBudgetExceeded, "the limit is reached")
	)
	for _, tt := range []struct {
		name    string
		end     ending
		status  board.RunStatus
		message string
	}{
		{"nothing went wrong", ending{produced: true}, board.Done, ""},
		{"nothing to say", ending{}, board.Done, ""},
		{"a feeder that refused a row", ending{produced: true, refused: true}, board.Done, ""},
		{"a model answer was refused", ending{model: true, produced: true, refused: true}, board.Partial, ""},
		{"every model answer was refused", ending{model: true, refused: true}, board.Partial, ""},

		{"the thinker failed", ending{produced: true, err: errors.New("boom")}, board.Failed, "boom"},
		{"a model thinker failed", ending{model: true, produced: true, refused: true, err: errors.New("boom")}, board.Failed, "boom"},
		{"a refusal nobody handled", ending{model: true, produced: true, err: llm.Errorf(llm.ErrRefused, "no")}, board.Failed, "no"},
		{"a panic", ending{err: &thinker.PanicError{Value: "x", Stack: []byte("here")}}, board.Failed, "panic: x\nhere"},

		{"the models are down, nothing yet", ending{model: true, err: down}, board.Skipped, "ask: the service is down"},
		{"the models are down on the way", ending{model: true, produced: true, err: down}, board.Partial, "stopped early: ask: the service is down"},
		{"no budget from the start", ending{model: true, err: budget}, board.Skipped, "stopped early: the limit is reached"},
		{"the budget ends on the way", ending{model: true, produced: true, refused: true, err: budget}, board.Partial, "stopped early: the limit is reached"},

		{"a deterministic thinker is too slow", ending{produced: true, limit: limit}, board.Failed, "stopped: timed out after 1 min, the time limit of t"},
		{"a model thinker is too slow", ending{model: true, produced: true, limit: limit, err: context.DeadlineExceeded}, board.Partial,
			"stopped: timed out after 1 min, the time limit of t"},
		{"a model thinker hangs at once", ending{model: true, limit: limit}, board.Failed, "stopped: timed out after 1 min, the time limit of t"},

		{"a signal in a deterministic thinker", ending{produced: true, stopped: stop}, board.Skipped, "stopped by a signal"},
		{"a signal in a model thinker", ending{model: true, produced: true, stopped: stop, err: errors.New("x")}, board.Partial, "stopped by a signal"},
		{"a signal before the first answer", ending{model: true, stopped: stop}, board.Skipped, "stopped by a signal"},
		{"a signal with a name", ending{stopped: &StoppedError{Cause: errors.New("terminated")}}, board.Skipped, "stopped by a signal (terminated)"},
	} {
		if status, message := tt.end.outcome(); status != tt.status || message != tt.message {
			t.Errorf("%s: got %s %q, want %s %q", tt.name, status, message, tt.status, tt.message)
		}
	}
}

func TestTheContextSaysHowARunEnded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		round, stop := context.WithCancel(t.Context())
		run, cancel := withLimit(round, "t", 90*time.Millisecond)
		defer cancel()
		if end := endingOf(round, run, nil); end.limit != nil || end.stopped != nil {
			t.Errorf("a run under way: %+v", end)
		}
		time.Sleep(time.Second)
		// the thinker took the end of its context for the end of its work, or for a failure of a command
		for _, err := range []error{nil, errors.New("signal: killed")} {
			end := endingOf(round, run, err)
			if _, message := end.outcome(); message != "stopped: timed out after 0.09 s, the time limit of t" {
				t.Errorf("%v: got %q", err, message)
			}
		}
		stop()
		if end := endingOf(round, run, nil); end.stopped == nil {
			t.Error("a stop of the round is not seen")
		}
		unlimited, cancelUnlimited := withLimit(t.Context(), "t", 0)
		defer cancelUnlimited()
		if _, limited := unlimited.Deadline(); limited {
			t.Error("a limit of 0 is none")
		}
	})
}

func TestRetries(t *testing.T) {
	t.Parallel()
	now := time.Now()
	r := NewRetries()
	r.ended("skipped", board.Skipped, "the service is down", now)
	r.ended("stopped early", board.Partial, "stopped early: x", now)
	r.ended("refused", board.Partial, "", now)
	r.ended("done", board.Failed, "x", now)
	r.ended("done", board.Done, "", now)
	for _, tt := range []struct {
		id    string
		after time.Duration
		waits bool
	}{
		{"skipped", time.Minute, true}, {"skipped", retryAfter, false}, {"stopped early", time.Minute, true},
		{"refused", 1000 * time.Hour, true}, {"done", 0, false}, {"unknown", 0, false},
	} {
		if got := r.waits(tt.id, now.Add(tt.after)); got != tt.waits {
			t.Errorf("%s after %v: waits %v", tt.id, tt.after, got)
		}
	}
	var none *Retries
	none.ended("x", board.Failed, "x", now)
	if none.waits("x", now) {
		t.Error("without a memory every run is tried")
	}
}

func TestAnswerLine(t *testing.T) {
	t.Parallel()
	for data, want := range map[string]string{
		`{"sort":{"choice":"feature","confidence":0.916}}`:                   "sort = feature (0.92)",
		`{"plausible":{"noul":0.9}}`:                                         "plausible = 0.90",
		`{"b":{"score":2,"confidence":1},"a":{"noul":1.0},"c":{"noul":0.5}}`: "b = 2 (1.00), a = 1.00",
		`{"x":{"choice":null},"y":3}`:                                        "",
		`[1]`:                                                                "",
		`{}`:                                                                 "",
	} {
		if got := answerLine([]byte(data)); got != want {
			t.Errorf("%s: got %q, want %q", data, got, want)
		}
	}
}

func TestTimeoutFromTheEnvironment(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]time.Duration{"": 30 * time.Minute, "90": 90 * time.Second, "0": 0} {
		if got, err := timeoutFrom(func(string) string { return value }); err != nil || got != want {
			t.Errorf("%q: got %v, %v", value, got, err)
		}
	}
	if _, err := timeoutFrom(func(string) string { return "soon" }); err == nil {
		t.Error("a text was accepted")
	}
}
