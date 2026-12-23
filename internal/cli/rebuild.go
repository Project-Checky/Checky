package cli

import (
	"context"

	"github.com/spf13/cobra"
)

func (a *app) rebuildCommand() *cobra.Command {
	var o options
	fetch := true
	cmd := newCommand("rebuild", "Set the board aside and run everything again from nothing. checky restore switches back.", []argument{repoArgument()},
		func(ctx context.Context, args []string) error {
			repo, err := a.dirs.Repo(args[0])
			if err != nil {
				return err
			}
			backup, err := a.setup(o).Rebuild(ctx, repo, fetch)
			if err != nil || backup == "" {
				return err
			}
			return a.out.linef("to switch back: checky restore %s %s", args[0], backup)
		})
	o.modelsFlag(cmd)
	o.resultsFlag(cmd)
	addPair(cmd, &fetch, "fetch", "Fetch the clone and the GitHub cache before the run.")
	return cmd
}
