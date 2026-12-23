package board

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Project-Checky/Checky/internal/note"
)

// RunStatus is the state of a run.
type RunStatus string

// The statuses of a run. Partial is a run of a model thinker that stopped early or had refused items: its output is
// current like that of a done run, but its input set does not count as processed.
const (
	Running RunStatus = "running"
	Done    RunStatus = "done"
	Partial RunStatus = "partial"
	Failed  RunStatus = "failed"
	Skipped RunStatus = "skipped"
)

// Shown reports whether the output of a run with this status can be current.
func (s RunStatus) Shown() bool {
	return s == Done || s == Partial
}

// shown is RunStatus.Shown as a condition on the table runs.
const shown = "status IN ('done', 'partial')"

// RunStart is what is known of a run before its thinker works.
type RunStart struct {
	ID         string
	Thinker    string
	Version    string
	Type       string
	Frame      note.Frame
	InputHash  string
	InputCount int
	StartedAt  string
	Models     string // model thinkers: the identity of the gateway the run worked with. "": none
}

// Run is the record of a run.
type Run struct {
	RunStart

	Seq          int // place in the order of all runs. The last one of a thinker and frame is current
	Status       RunStatus
	FinishedAt   string // "": not finished
	InputTokens  int
	OutputTokens int
	CostUSD      float64
	Model        string // the models that answered, "": none
	OutputIDs    []string
	Rejected     []note.Rejection
	Error        string // "": none
}

// Runs returns every run in its order, also failed attempts and replaced runs.
func (r *Reader) Runs(ctx context.Context) ([]Run, error) {
	return collect(ctx, r.q, "runs", scanRun, "SELECT id, thinker, version, type, frame, input_hash, input_count, started_at, models, "+
		"seq, status, finished_at, input_tokens, output_tokens, cost_usd, model, output_ids, rejected, error FROM runs ORDER BY seq")
}

func scanRun(rows *sql.Rows, run *Run) error {
	var frame, output, rejected string
	var models, finished, model, failure sql.Null[string]
	err := rows.Scan(&run.ID, &run.Thinker, &run.Version, &run.Type, &frame, &run.InputHash, &run.InputCount, &run.StartedAt, &models,
		&run.Seq, &run.Status, &finished, &run.InputTokens, &run.OutputTokens, &run.CostUSD, &model, &output, &rejected, &failure)
	if err != nil {
		return err
	}
	run.Models, run.FinishedAt, run.Model, run.Error = models.V, finished.V, model.V, failure.V
	var errs [3]error
	run.Frame, errs[0] = decode[note.Frame](frame)
	run.OutputIDs, errs[1] = decode[[]string](output)
	run.Rejected, errs[2] = decode[[]note.Rejection](rejected)
	return errors.Join(errs[:]...)
}

// FindDoneRun returns the run that processed an input set completely, or "". A partial run does not count, so the
// thinker runs again and asks for what is missing.
func (r *Reader) FindDoneRun(ctx context.Context, thinker, version, frameKey, inputHash string) (string, error) {
	var id string
	err := r.q.QueryRowContext(ctx, "SELECT id FROM runs WHERE thinker=? AND version=? AND frame_key=? AND input_hash=? AND status='done'",
		thinker, version, frameKey, inputHash).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("find run of %s: %w", thinker, err)
	}
	return id, nil
}

// LastRun is the run whose output a thinker shows for a frame.
type LastRun struct {
	ID        string
	OutputIDs []string
}

// LastRun returns the last done or partial run of a thinker for a frame, also when the last analysis no longer has
// that thinker or frame. It returns nil when there is none.
func (r *Reader) LastRun(ctx context.Context, thinker, frameKey string) (*LastRun, error) {
	var run LastRun
	var output string
	err := r.q.QueryRowContext(ctx, "SELECT id, output_ids FROM runs WHERE thinker=? AND frame_key=? AND "+shown+" ORDER BY seq DESC LIMIT 1",
		thinker, frameKey).Scan(&run.ID, &output)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err == nil {
		run.OutputIDs, err = decode[[]string](output)
	}
	if err != nil {
		return nil, fmt.Errorf("last run of %s: %w", thinker, err)
	}
	return &run, nil
}

// AnalysisCompleted reports whether the last attempt of a thinker for a frame is current and complete, also when it
// wrote no notes. Only then does the absence of a note say something.
func (r *Reader) AnalysisCompleted(ctx context.Context, thinker, frameKey string) (bool, error) {
	var id string
	err := r.q.QueryRowContext(ctx, "SELECT id FROM (SELECT id, status, error, rejected FROM runs WHERE thinker=? AND frame_key=? "+
		"ORDER BY seq DESC LIMIT 1) WHERE status='done' AND error IS NULL AND rejected='[]'", thinker, frameKey).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("last attempt of %s: %w", thinker, err)
	}
	current, err := r.CurrentRunIDs(ctx)
	return current.Has(id), err
}

// Attempt is a try of a thinker for a frame that gave no output.
type Attempt struct {
	Thinker  string
	FrameKey string
	Status   RunStatus
	Error    string
}

// Outdated returns the last attempt of each thinker and frame that failed or was skipped while an earlier run is
// still shown: what the board shows from that thinker is older than its input.
func (r *Reader) Outdated(ctx context.Context) ([]Attempt, error) {
	attempts, err := collect(ctx, r.q, "failed runs", func(rows *sql.Rows, a *Attempt) error {
		var failure sql.Null[string]
		err := rows.Scan(&a.Thinker, &a.FrameKey, &a.Status, &failure)
		a.Error = failure.V
		return err
	}, "SELECT thinker, frame_key, status, error FROM runs r WHERE status IN ('failed', 'skipped') "+
		"AND seq = (SELECT MAX(seq) FROM runs r2 WHERE r2.thinker=r.thinker AND r2.frame_key=r.frame_key) ORDER BY thinker, frame_key")
	if err != nil || len(attempts) == 0 {
		return nil, err
	}
	current, err := r.CurrentRunIDs(ctx)
	if err != nil {
		return nil, err
	}
	var outdated []Attempt
	for _, a := range attempts {
		last, err := r.LastRun(ctx, a.Thinker, a.FrameKey)
		if err != nil {
			return nil, err
		}
		if last != nil && current.Has(last.ID) {
			outdated = append(outdated, a)
		}
	}
	return outdated, nil
}

// RunHasRelations reports whether a run stated a relation.
func (r *Reader) RunHasRelations(ctx context.Context, runID string) (bool, error) {
	found, err := exists(ctx, r.q, "SELECT 1 FROM run_relations WHERE run_id=? LIMIT 1", runID)
	if err != nil {
		return false, fmt.Errorf("relations of run %s: %w", runID, err)
	}
	return found, nil
}
