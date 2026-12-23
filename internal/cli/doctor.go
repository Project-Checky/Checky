package cli

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/board"
)

func (a *app) doctorCommand() *cobra.Command {
	var o options
	cmd := newCommand("doctor", "Check that the tables of a board agree with each other. It only reads, and ends with code 1 when a rule is broken.",
		[]argument{repoArgument()},
		func(ctx context.Context, args []string) error {
			repo, err := a.dirs.Repo(args[0])
			if err != nil {
				return err
			}
			path := a.board(repo, o)
			if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
				a.out.say("no board in " + path)
				return exitError(codeUsage)
			}
			broken, err := checkBoard(ctx, path)
			if err != nil {
				return err
			}
			if len(broken) == 0 {
				return a.out.line("the board is sound")
			}
			for _, line := range broken {
				a.out.say(line)
			}
			if err := a.out.linef("%d broken rules", len(broken)); err != nil {
				return err
			}
			return exitError(codeFailed)
		})
	o.boardFlag(cmd)
	return cmd
}

func checkBoard(ctx context.Context, path string) (broken []string, err error) {
	b, err := board.OpenReadOnly(ctx, path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, b.Close()) }()
	return b.Check(ctx, time.Now())
}
