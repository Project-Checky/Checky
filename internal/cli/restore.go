package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/backup"
)

func (a *app) restoreCommand() *cobra.Command {
	var o options
	cmd := newCommand("restore", "Put a board that was set aside back in place and write its export. The current board is set aside.",
		[]argument{repoArgument(), {name: "backup", help: "Id of a backup. Without it the backups are listed.", optional: true}},
		func(ctx context.Context, args []string) error {
			repo, err := a.dirs.Repo(args[0])
			if err != nil {
				return err
			}
			if len(args) == 2 {
				return a.setup(o).Restore(ctx, repo, args[1])
			}
			backups, err := backup.In(a.dirs.Data, repo.Name).List()
			if err != nil {
				return err
			}
			for _, b := range backups {
				if err := a.out.linef("%s  set aside %s", b.ID, b.SetAsideAt); err != nil {
					return err
				}
			}
			return nil
		})
	o.resultsFlag(cmd)
	return cmd
}
