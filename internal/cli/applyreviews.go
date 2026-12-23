package cli

import (
	"context"

	"github.com/spf13/cobra"
)

func (a *app) applyReviewsCommand() *cobra.Command {
	var o options
	cmd := newCommand("apply-reviews", "Let the analysis follow the verdicts that wait: rules, drift verdicts, judgments and topics run again "+
		"where a reviewed decision changed their input. A regular checky run does the same.", []argument{repoArgument()},
		func(ctx context.Context, args []string) error {
			reviewer, err := a.reviewer(args[0], o)
			if err != nil {
				return err
			}
			followed, err := reviewer.Follow(ctx)
			if err != nil {
				return err
			}
			if o.json {
				err = a.out.json(followed)
			} else {
				err = a.out.line(followed.Text())
			}
			if err == nil && followed.Error != nil {
				return exitError(codeFailed)
			}
			return err
		})
	o.jsonFlag(cmd, "Print one JSON object and nothing else.")
	o.modelsFlag(cmd)
	o.boardFlag(cmd)
	o.exportFlag(cmd, "Write results/<repo>/ again.")
	return cmd
}
