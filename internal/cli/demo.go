package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/demo"
)

func (a *app) demoStepCommand() *cobra.Command {
	var o options
	cmd := newCommand("demo-step", "Move the demo branch one commit forward on its upstream and run one round.", []argument{repoArgument()},
		func(ctx context.Context, args []string) error {
			d, err := a.demo(ctx, args[0], o)
			if err != nil {
				return err
			}
			return d.Step(ctx, args[0])
		})
	o.modelsFlag(cmd)
	o.resultsFlag(cmd)
	return cmd
}

func (a *app) demoResetCommand() *cobra.Command {
	var (
		o      options
		behind int
	)
	cmd := newCommand("demo-reset", "Put the demo branch some commits behind its upstream and run one round.", []argument{repoArgument()},
		func(ctx context.Context, args []string) error {
			d, err := a.demo(ctx, args[0], o)
			if err != nil {
				return err
			}
			return d.Reset(ctx, behind)
		})
	addNumber(cmd, &behind, "behind", 10, new(0), "First-parent commits behind the upstream.")
	o.modelsFlag(cmd)
	o.resultsFlag(cmd)
	return cmd
}

func (a *app) demo(ctx context.Context, name string, o options) (*demo.Demo, error) {
	repo, err := a.dirs.Repo(name)
	if err != nil {
		return nil, err
	}
	return demo.Open(ctx, a.setup(o), repo)
}
