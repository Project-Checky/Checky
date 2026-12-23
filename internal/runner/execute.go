package runner

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/gate"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/status"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// execute runs a thinker and records what it left. The error is one of the board, or the stop of the round after its
// run is recorded.
func (r *Runner) execute(ctx context.Context, t *task) error {
	started, startedAt := time.Now(), isotime.Format(r.Now()) // a test may let the clock of the board stand still
	err := r.Board.StartRun(ctx, board.RunStart{
		ID: t.runID, Thinker: t.Manifest.ID, Version: t.Manifest.Version, Type: string(t.Manifest.Type), Frame: t.frame,
		InputHash: t.inputHash, InputCount: t.inputs, StartedAt: startedAt, Models: t.models,
	})
	if err != nil {
		return err
	}
	r.runIDs = append(r.runIDs, t.runID)
	t.live.begin(r.place, startedAt)
	r.Log.Info(fmt.Sprintf("%s %s: run %s started, version %s, %d input notes, models %s", r.Repo.Name, t.Manifest.ID, t.frame.Label,
		t.Manifest.Version, t.inputs, cmp.Or(t.models, "none")))

	end := r.runThinker(ctx, t)
	// a stop must not lose what was paid for
	result, err := r.finish(context.WithoutCancel(ctx), t, end, startedAt)
	if err != nil {
		return err
	}
	r.Retries.ended(t.runID, result.Status, result.Error, time.Now())
	r.reportRun(t, result, time.Since(started))
	return ctx.Err()
}

func (r *Runner) runThinker(ctx context.Context, t *task) ending {
	runCtx, cancel := withLimit(ctx, t.Manifest.ID, cmp.Or(t.Manifest.Timeout, r.timeout))
	defer cancel()
	err := thinker.Safely(func() error { return t.Thinker.Run(runCtx, t.run) })
	end := endingOf(ctx, runCtx, err)
	end.model, end.produced = t.Manifest.Type.UsesModel(), !t.run.Output().Empty()
	return end
}

// finish passes the output of a run through the gate and writes it to the board together with the end of the run.
func (r *Runner) finish(ctx context.Context, t *task, end ending, recordedAt string) (board.RunResult, error) {
	out, used := t.run.Output(), t.run.Models.Usage()
	result := board.RunResult{
		RunID: t.runID, Rejected: out.Rejected, InputTokens: used.InputTokens, OutputTokens: used.OutputTokens,
		CostUSD: textutil.Round(used.CostUSD, 6), Model: strings.Join(used.Models, ","),
	}
	if so, _ := end.outcome(); so.Shown() {
		accepted, err := gate.Submit(ctx, r.Board, gate.Submission{
			RunID: t.runID, Thinker: t.Manifest.ID, Model: t.Manifest.Type.UsesModel(), RecordedAt: recordedAt,
			Notes: out.Notes, Attachments: out.Attachments, Relations: out.Relations, Packs: out.Packs,
		})
		if err != nil {
			return result, fmt.Errorf("output of %s in %s: %w", t.Manifest.ID, t.frame.Label, err)
		}
		result.Notes, result.Attachments, result.Relations, result.Kept = accepted.Accepted, accepted.Attachments, accepted.Relations, out.Kept
		result.Rejected = append(result.Rejected, accepted.Rejected...)
		if writesFindings(t.Manifest) {
			result.FindingCap = new(r.Repo.Limits.MaxCandidatesPerDetector)
		}
		r.report.Changed = true // a skipped or failed run changes nothing a view shows
	}
	end.refused = len(result.Rejected) > 0
	result.Status, result.Error = end.outcome()
	if result.Status == board.Failed || end.refused {
		// a kept answer must not bring the same failure or refusal back
		if err := t.run.Models.Forget(); err != nil {
			r.Log.Warn("a kept answer cannot be dropped", "error", err)
		}
	}
	result.FinishedAt = isotime.Format(r.Now())
	return result, r.Board.FinishRun(ctx, result)
}

// reportRun tells the terminal, the status file and the log how a run ended.
func (r *Runner) reportRun(t *task, result board.RunResult, took time.Duration) {
	line := Line{
		Thinker: t.Manifest.ID, Frame: t.frame.Label, Status: result.Status, Notes: len(result.Notes) + len(result.Kept),
		Rejected: len(result.Rejected), Seconds: textutil.Round(took.Seconds(), 2), InputTokens: result.InputTokens,
		OutputTokens: result.OutputTokens, CostUSD: result.CostUSD, Error: result.Error,
	}
	r.report.Lines = append(r.report.Lines, line)
	r.showEnd(t.frame, line)

	tail := ""
	if line.Error != "" {
		tail = " (" + textutil.FirstLine(line.Error) + ")"
	}
	r.logRun(line, result.Rejected, tail)
	r.Say(fmt.Sprintf("%-22s %-14s %-8s %6d notes %3d rejected %8.2fs%s", line.Thinker, line.Frame, line.Status, len(result.Notes),
		line.Rejected, line.Seconds, tail))
}

const rejectionsLogged = 20

func (r *Runner) logRun(line Line, rejected []note.Rejection, tail string) {
	level := slog.LevelInfo
	switch line.Status {
	case board.Done:
	case board.Failed:
		r.Log.Error(fmt.Sprintf("%s %s: run %s failed", r.Repo.Name, line.Thinker, line.Frame), "error", line.Error)
		level = slog.LevelWarn
	default:
		level = slog.LevelWarn
	}
	r.Log.Log(context.Background(), level, fmt.Sprintf("%s %s: run %s %s in %.2fs, %d notes, %d rejected, %d+%d tokens, %.4f USD%s",
		r.Repo.Name, line.Thinker, line.Frame, line.Status, line.Seconds, line.Notes, line.Rejected, line.InputTokens, line.OutputTokens,
		line.CostUSD, tail))
	for _, item := range rejected[:min(rejectionsLogged, len(rejected))] {
		r.Log.Info(fmt.Sprintf("%s %s: the gate refused %s %s: %s", r.Repo.Name, line.Thinker, cmp.Or(item.Kind, item.What),
			textutil.Truncate(item.Summary, 80), item.Reason))
	}
}

func (r *Runner) showEnd(frame note.Frame, line Line) {
	if r.Status == nil {
		return
	}
	var reason *string
	if line.Error != "" {
		reason = new(textutil.Truncate(textutil.FirstLine(line.Error), 300))
	}
	budget := r.budget()
	r.Status.Update(func(s *status.State) {
		s.AddEvent(status.Event{
			Thinker: line.Thinker, Frame: frame.Label, FrameKey: frame.Key, Status: string(line.Status), Seconds: line.Seconds,
			CostUSD: line.CostUSD, Notes: line.Notes, Rejected: line.Rejected, Error: reason, EndedAt: isotime.Format(r.Now()),
		})
		s.Current, s.Ran, s.Failed, s.Budget = nil, len(r.report.Lines), r.report.NotDone(), budget
		s.CostUSD = textutil.Round(r.report.CostUSD(), 6)
		s.Last = &status.Last{Thinker: line.Thinker, Frame: frame.Label, FrameKey: frame.Key, Status: string(line.Status)}
	})
}
