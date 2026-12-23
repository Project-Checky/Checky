package review

import (
	"context"
	"fmt"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/reviews"
	"github.com/Project-Checky/Checky/internal/round"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// Followed says what ran for the verdicts that waited, and what still waits.
type Followed struct {
	Phase   Phase           `json:"phase"` // always Done
	Error   *string         `json:"error"`
	Runs    []Run           `json:"runs"`
	Usage   round.Usage     `json:"usage"`
	Reviews reviews.Pending `json:"reviews"`
}

// Follow runs everything behind the decisions for the verdicts that wait, and writes the export: the step a verdict
// leaves out in the mode Later. adr.retro may ask the occasions that are open, so this can call models and cost money,
// within the budget of the reviews. The error is a *round.NoAnalysisError for a board without an analysis.
func (r Reviewer) Follow(ctx context.Context) (out Followed, err error) {
	r = r.prepared()
	if err := round.RequireAnalysis(ctx, r.Repo.Name, r.Board); err != nil {
		return out, err
	}
	err = round.WithBoard(ctx, r.Board, round.Waiting(r.Setup.Warn, r.Repo.Name), func(b *board.Board) error {
		out, err = r.follow(ctx, b)
		return err
	})
	return out, err
}

func (r Reviewer) follow(ctx context.Context, b *board.Board) (Followed, error) {
	out := Followed{Phase: Done}
	w, err := r.start(ctx, b)
	if ctx.Err() != nil {
		return out, round.Stopped(ctx)
	}
	if err != nil {
		out.Error = new(err.Error())
	} else if err := w.run(ctx, r.Repo, w.behind); err != nil {
		return out, err
	} else {
		out.Runs, out.Usage = runsOf(w.lines), round.UsageOf(w.lines)
	}
	if out.Reviews, err = reviews.Waiting(ctx, b); err != nil || w == nil {
		return out, err
	}
	for _, line := range w.lines {
		if line.Status != board.Done {
			why := "see its run"
			if line.Error != "" {
				why = textutil.FirstLine(line.Error)
			}
			out.Error = new(fmt.Sprintf("%s %s: %s. The verdicts still wait, and the next run tries again.", line.Thinker, line.Status, why))
			break
		}
	}
	return out, nil
}

// Text returns the result for a terminal.
func (f Followed) Text() string {
	if f.Error != nil {
		return "Not finished: " + *f.Error
	}
	return "The analysis follows every verdict now. Ran again: " + ranAgain(f.Runs) + "."
}
