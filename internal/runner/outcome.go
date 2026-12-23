package runner

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// TimeLimitError is the cause of the context of a run that took longer than its thinker may take.
type TimeLimitError struct {
	Thinker string
	Limit   time.Duration
}

func (e *TimeLimitError) Error() string {
	limit := textutil.Number(e.Limit.Seconds()) + " s"
	if e.Limit >= time.Minute {
		limit = fmt.Sprintf("%d min", e.Limit/time.Minute)
	}
	return fmt.Sprintf("timed out after %s, the time limit of %s", limit, e.Thinker)
}

// withLimit bounds the context of a run. A limit of 0 is none.
func withLimit(ctx context.Context, id string, limit time.Duration) (context.Context, context.CancelFunc) {
	if limit <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeoutCause(ctx, limit, &TimeLimitError{Thinker: id, Limit: limit})
}

// ending is how the run of a thinker ended.
type ending struct {
	model    bool            // the thinker asks a model
	produced bool            // it stated or kept something
	refused  bool            // the thinker or the gate refused something. Known once the gate has seen the output
	err      error           // what the thinker returned
	stopped  *StoppedError   // set when a signal ended the round
	limit    *TimeLimitError // set when the run took too long
}

// endingOf reads the contexts of a run. They decide, not what the thinker returned: one that ends early may return no
// error, or one of a command that the end of the context broke.
func endingOf(round, run context.Context, err error) ending {
	e := ending{err: err}
	switch {
	case round.Err() != nil:
		e.stopped = &StoppedError{Cause: context.Cause(round)}
	case run.Err() != nil:
		if !errors.As(context.Cause(run), &e.limit) {
			e.err = context.Cause(run)
		}
	}
	return e
}

// outcome returns the status of the run and what its record says about the end.
//
// The output of a model thinker is complete at every model call and was paid for. So a stop, the time limit and a
// failure of the models leave a partial run: what it stated before counts, and the next run asks only for the rest.
// Dropped, a run that needs longer than its limit would start from nothing in every round and never get through
// (docs/adr/0350). A deterministic thinker gives no such promise and costs nothing to run again, so its output is
// dropped and the earlier one stays.
func (e ending) outcome() (status board.RunStatus, message string) {
	orElse := func(kept bool, otherwise board.RunStatus) board.RunStatus {
		if kept {
			return board.Partial
		}
		return otherwise
	}
	switch {
	case e.stopped != nil:
		return orElse(e.model && e.produced, board.Skipped), e.stopped.Error()
	case e.limit != nil:
		// a run that hangs must not hold every thinker after it, and the next round tries again
		return orElse(e.model && e.produced, board.Failed), "stopped: " + e.limit.Error()
	case errors.Is(e.err, llm.ErrBudgetExceeded), errors.Is(e.err, llm.ErrUnavailable) && e.produced:
		return orElse(e.produced, board.Skipped), "stopped early: " + e.err.Error()
	case errors.Is(e.err, llm.ErrUnavailable):
		return board.Skipped, e.err.Error()
	case e.err != nil:
		return board.Failed, failure(e.err)
	case e.model && e.refused:
		// A refused answer or note is missing from the output, so the input set is not processed: the next round runs
		// the thinker again, and it asks only for what is missing.
		return board.Partial, ""
	}
	return board.Done, ""
}

// StoppedError ends a round whose context has ended, as after a signal.
type StoppedError struct {
	Cause error
}

func (e *StoppedError) Error() string {
	if e.Cause.Error() == context.Canceled.Error() { // says nothing
		return "stopped by a signal"
	}
	return fmt.Sprintf("stopped by a signal (%v)", e.Cause)
}

// Unwrap returns the cause.
func (e *StoppedError) Unwrap() error { return e.Cause }

// failure is the error of a run, with the place in the code for a panic. Readers show its first line.
func failure(err error) string {
	if broken, ok := errors.AsType[*thinker.PanicError](err); ok {
		return err.Error() + "\n" + string(broken.Stack)
	}
	return err.Error()
}
