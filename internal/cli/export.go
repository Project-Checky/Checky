package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/round"
)

func (a *app) exportCommand() *cobra.Command {
	var o options
	cmd := newCommand("export", "Write results/<repo>/ from an existing board.", []argument{repoArgument()},
		func(ctx context.Context, args []string) error {
			repo, err := a.dirs.Repo(args[0])
			if err != nil {
				return err
			}
			setup := a.setup(o)
			return round.WithBoard(ctx, a.board(repo, o), round.Waiting(setup.Warn, repo.Name), func(b *board.Board) error {
				exporter, err := setup.Exporter()
				if err != nil {
					return err
				}
				folder, err := exporter.Export(ctx, repo, b, nil)
				if err != nil {
					return err
				}
				return a.out.line("exported to " + folder)
			})
		})
	o.boardFlag(cmd)
	o.resultsFlag(cmd)
	return cmd
}
