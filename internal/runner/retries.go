package runner

import (
	"time"

	"github.com/Project-Checky/Checky/internal/board"
)

// retryAfter is how long checky watch waits before it tries a run again that a stop or an error ended: it looks for new
// input every minute, and a service that is down is not back that fast.
const retryAfter = 10 * time.Minute

// Retries remembers from round to round when an unfinished run may be tried again. Without it every round tries each
// one once, as checky run does (docs/adr/0297).
type Retries struct {
	next map[string]retry // by run id
}

type retry struct {
	at         time.Time
	onNewInput bool // only another input set, which is another run id, makes the thinker run again
}

// NewRetries returns a memory for the rounds of one process.
func NewRetries() *Retries {
	return &Retries{next: make(map[string]retry)}
}

func (r *Retries) waits(runID string, now time.Time) bool {
	if r == nil {
		return false
	}
	known, found := r.next[runID]
	return found && (known.onNewInput || now.Before(known.at))
}

func (r *Retries) ended(runID string, status board.RunStatus, message string, now time.Time) {
	switch {
	case r == nil:
	case status == board.Done:
		delete(r.next, runID)
	case status == board.Partial && message == "":
		r.next[runID] = retry{onNewInput: true} // only refused answers: the same input would be refused again
	default:
		r.next[runID] = retry{at: now.Add(retryAfter)}
	}
}
