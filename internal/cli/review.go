package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/review"
)

func (a *app) reviewCommand() *cobra.Command {
	var (
		o options
		v review.Verdict
	)
	cmd := newCommand("review", "Confirm, correct or reject a derived decision. The decision shows the verdict at once, the rest of the analysis "+
		"follows with checky apply-reviews or the next run.",
		[]argument{repoArgument(), {name: "adr_id", help: `Id of a derived decision, for example "derived-pr-123".`}},
		func(ctx context.Context, args []string) error {
			v.ADRID = args[1]
			reviewer, err := a.reviewer(args[0], o)
			if err != nil {
				return err
			}
			last, err := reviewer.Review(ctx, v, func(step review.Step) {
				if o.json {
					_ = a.out.json(step) // the command ends when a step cannot be written
				}
			})
			if err != nil {
				return err
			}
			if !o.json {
				a.out.say(last.Text(v.Reviewer))
			}
			if last.Error != nil {
				return exitError(codeFailed)
			}
			return nil
		})
	flags := cmd.Flags()
	flags.StringVar(&v.Verdict, "verdict", "", "confirmed | corrected | rejected | withdrawn. Required.")
	flags.StringVar(&v.Reviewer, "reviewer", "", "Who gives the verdict. Required.")
	flags.StringVar(&v.Comment, "comment", "", "Why.")
	flags.StringVar(&v.Reason, "reason", "", "With corrected: the reason of the decision, in your words.")
	flags.StringVar(&v.Alternatives, "alternatives", "", "With corrected: the options that were considered.")
	flags.StringVar(&v.Ground, "ground", "", "With rejected: not_architecture, when the choice is a feature or product decision.")
	o.jsonFlag(cmd, "Print one JSON object per step (recorded, applied, done), one per line, and nothing else.")
	o.modelsFlag(cmd)
	o.boardFlag(cmd)
	o.exportFlag(cmd, "Write results/<repo>/ again, so a reload shows the verdict.")
	required(cmd, "verdict", "reviewer")
	return cmd
}

// reviewer returns what applies verdicts to the board of a repository.
func (a *app) reviewer(name string, o options) (review.Reviewer, error) {
	repo, err := a.dirs.Repo(name)
	if err != nil {
		return review.Reviewer{}, err
	}
	return review.Reviewer{Setup: a.setup(o), Repo: repo, Board: a.board(repo, o), Export: o.export}, nil
}
