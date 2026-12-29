package round

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/status"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// Cycle is one round over a repository with the export behind it.
type Cycle struct {
	Repo    *config.Repo
	Board   string // the path of the board
	Gateway llm.Gateway
	Source  string // the command that started it, see runner.Options

	Interval time.Duration   // until the next round, for the status file. 0: the round stands alone
	Retries  *runner.Retries // of the watcher, which keeps it from round to round. nil: every unfinished run is tried again
}

// Run runs every thinker that has new input. exported is false when nothing changed, so the export stays as it is.
func (s Setup) Run(ctx context.Context, c Cycle) (exported bool, err error) {
	s = s.WithDefaults()
	err = WithBoard(ctx, c.Board, Waiting(s.Say, c.Repo.Name), func(b *board.Board) error {
		exported, err = s.cycle(ctx, c, b)
		return err
	})
	return exported, err
}

func (s Setup) cycle(ctx context.Context, c Cycle, b *board.Board) (exported bool, err error) {
	file := s.StatusFile(c.Repo.Name)
	r, err := s.roundOf(ctx, c, b, file)
	if err != nil {
		return false, err
	}
	if err := b.SetMeta(ctx, board.MetaRepo, c.Repo.Name); err != nil {
		return false, errors.Join(err, r.Close())
	}
	if c.Interval > 0 {
		file.Update(func(state *status.State) {
			state.State, state.Source, state.Interval = status.Running, c.Source, new(int(c.Interval/time.Second))
		})
	}
	// Without the thinkers of a feature that was switched off, their notes are gone from the views, also if nothing else ran.
	same, err := sameWriters(ctx, b.Reader, r)
	if err != nil {
		return false, errors.Join(err, r.Close())
	}
	report, err := r.Run(ctx)
	if err != nil {
		return false, err
	}
	exporter, err := s.Exporter()
	if err != nil {
		return false, err
	}
	if !report.Changed && same {
		if outdated, err := exporter.Outdated(c.Repo.Name); err != nil || !outdated {
			return false, err
		}
	} else if err := s.CheckBoard(ctx, b); err != nil {
		return false, err
	}
	file.Update(func(state *status.State) {
		state.State, state.Phase = status.Running, new("writing the export for the pages")
	})
	folder, err := exporter.Export(ctx, c.Repo, b, r.Frames())
	if err != nil {
		return false, err
	}
	s.Say(fmt.Sprintf("%d runs, %d failed, cost %s USD, exported to %s", len(report.Lines), Failed(report), textutil.Fixed(report.CostUSD(), 4), folder))
	file.Update(func(state *status.State) {
		state.State, state.Phase, state.FinishedAt = status.Idle, nil, new(s.time())
	})
	return true, nil
}

// sameWriters reports whether the thinkers of a round are those of the last one.
func sameWriters(ctx context.Context, b *board.Reader, r *runner.Runner) (bool, error) {
	var recorded []string
	_, err := b.Meta(ctx, board.MetaThinkers, &recorded)
	return slices.Equal(recorded, r.Writers()), err
}

// roundOf returns the round to run: all thinkers, or without those that wait for a new commit.
func (s Setup) roundOf(ctx context.Context, c Cycle, b *board.Board, file *status.File) (*runner.Runner, error) {
	options := runner.Options{
		Repo: c.Repo, Board: b, Gateway: c.Gateway, Source: c.Source, Status: file, Retries: c.Retries, Say: s.Say,
	}
	r, err := s.Runner(ctx, options)
	if err != nil {
		return nil, err
	}
	held, waiting, err := s.heldForReviews(ctx, c.Repo, b, r)
	if err != nil {
		return nil, errors.Join(err, r.Close())
	}
	if len(held) == 0 {
		return r, nil
	}
	// Verdicts wait and the repository has not moved: what stands behind the decisions stays as it is until someone asks
	// for it or a new commit comes (docs/adr/0270).
	options.Only = []string{}
	for _, t := range r.Order() {
		if !slices.Contains(held, t.Manifest.ID) {
			options.Only = append(options.Only, t.Manifest.ID)
		}
	}
	if err := r.Close(); err != nil {
		return nil, err
	}
	if r, err = s.Runner(ctx, options); err != nil {
		return nil, err
	}
	s.Say(fmt.Sprintf("%d reviewed decisions wait: the thinkers behind them run with the next commit, or with checky apply-reviews", waiting))
	return r, nil
}

// CheckBoard says which rules of the board are broken after a round.
func (s Setup) CheckBoard(ctx context.Context, b *board.Board) error {
	s = s.WithDefaults()
	broken, err := b.Check(ctx, s.Now())
	if err != nil {
		return err
	}
	for _, line := range broken {
		s.Say("board check: " + line)
	}
	return nil
}

// Failed counts the runs of a round that failed. A run that was skipped or stopped early is not among them.
func Failed(report runner.Report) int {
	count := 0
	for _, line := range report.Lines {
		if line.Status == board.Failed {
			count++
		}
	}
	return count
}
