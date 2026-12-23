package cli

import (
	"context"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/round"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// oneRound is what checky run is asked for.
type oneRound struct {
	options

	maxStage int
	only     string
}

func (a *app) runCommand() *cobra.Command {
	var o oneRound
	cmd := newCommand("run", "Feed the board from the repo and run every thinker that has new input.", []argument{repoArgument()},
		func(ctx context.Context, args []string) error {
			repo, err := a.dirs.Repo(args[0])
			if err != nil {
				return err
			}
			return a.run(ctx, repo, o)
		})
	o.boardFlag(cmd)
	addNumber(cmd, &o.maxStage, "max-stage", 5, nil, "Run only thinkers up to this build stage.")
	cmd.Flags().StringVar(&o.only, "only", "", "Comma-separated thinker ids.")
	o.modelsFlag(cmd)
	o.exportFlag(cmd, "Write results/<repo>/ after the run.")
	o.resultsFlag(cmd)
	return cmd
}

func (a *app) run(ctx context.Context, repo *config.Repo, o oneRound) error {
	setup := a.setup(o.options)
	gateway, err := setup.Gateway()
	if err != nil {
		return err
	}
	a.out.say("models: " + string(gateway.Mode()))
	return round.WithBoard(ctx, a.board(repo, o.options), round.Waiting(setup.Warn, repo.Name), func(b *board.Board) error {
		return a.runOn(ctx, setup, repo, b, gateway, o)
	})
}

func (a *app) runOn(ctx context.Context, setup round.Setup, repo *config.Repo, b *board.Board, gateway llm.Gateway, o oneRound) error {
	r, err := setup.Runner(ctx, runner.Options{
		Repo: repo, Board: b, Gateway: gateway, MaxStage: o.maxStage, Only: o.thinkers(), Source: "run", Status: setup.StatusFile(repo.Name), Say: setup.Say,
	})
	if err != nil {
		return err
	}
	if err := b.SetMeta(ctx, board.MetaRepo, repo.Name); err != nil {
		return err
	}
	report, err := r.Run(ctx)
	if err != nil {
		setup.LogBroken("run", repo.Name+": round broke", err)
		return err
	}
	a.out.say(summaryOf(report))
	if report.Changed {
		if err := setup.CheckBoard(ctx, b); err != nil {
			return err
		}
	}
	if o.export {
		exporter, err := setup.Exporter()
		if err != nil {
			return err
		}
		folder, err := exporter.Export(ctx, repo, b, r.Frames())
		if err != nil {
			return err
		}
		a.out.say("exported to " + folder)
	}
	if round.Failed(report) > 0 || !report.Settled {
		return exitError(codeFailed)
	}
	return nil
}

// thinkers returns the ids to run, nil for all. They are taken as they are typed, also with a blank in front.
func (o oneRound) thinkers() []string {
	switch {
	case o.maxStage < 1: // there is no such stage, and for the runner 0 means all
		return []string{}
	case o.only == "":
		return nil
	}
	return strings.Split(o.only, ",")
}

func summaryOf(report runner.Report) string {
	used := round.UsageOf(report.Lines)
	return fmt.Sprintf("%d runs, %d failed, tokens in %d out %d, cost %s USD",
		len(report.Lines), round.Failed(report), used.InputTokens, used.OutputTokens, textutil.Fixed(report.CostUSD(), 4))
}
