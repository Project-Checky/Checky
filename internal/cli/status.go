package cli

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/textutil"
)

func (a *app) statusCommand() *cobra.Command {
	var o options
	cmd := newCommand("status", "Counts of the current notes per kind and the cost so far.", []argument{repoArgument()},
		func(ctx context.Context, args []string) (err error) {
			repo, err := a.dirs.Repo(args[0])
			if err != nil {
				return err
			}
			b, err := board.Open(ctx, a.board(repo, o))
			if err != nil {
				return err
			}
			defer func() { err = errors.Join(err, b.Close()) }()
			return a.printStatus(ctx, b)
		})
	o.boardFlag(cmd)
	return cmd
}

func (a *app) printStatus(ctx context.Context, b *board.Board) error {
	counts, err := b.CountsByKind(ctx)
	if err != nil {
		return err
	}
	for _, kind := range slices.Sorted(maps.Keys(counts)) {
		if err := a.out.linef("%-26s %d", kind, counts[kind]); err != nil {
			return err
		}
	}
	runs, err := b.Runs(ctx)
	if err != nil {
		return err
	}
	costs := make([]float64, len(runs))
	for i, run := range runs {
		costs[i] = run.CostUSD
	}
	if err := a.out.linef("runs %d, cost %s USD", len(runs), textutil.Fixed(textutil.Sum(costs), 4)); err != nil {
		return err
	}
	outdated, err := b.Outdated(ctx)
	if err != nil {
		return err
	}
	for _, attempt := range outdated {
		reason, _, _ := strings.Cut(attempt.Error, "\n")
		if reason != "" {
			reason = " (" + reason + ")"
		}
		if err := a.out.linef("outdated: %s in %s, its last attempt %s%s", attempt.Thinker, attempt.FrameKey, attempt.Status, reason); err != nil {
			return err
		}
	}
	return nil
}
