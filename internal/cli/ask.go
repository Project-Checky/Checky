package cli

import (
	"context"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/ask"
)

func (a *app) askCommand() *cobra.Command {
	var (
		o        options
		question ask.Question
		asOf     string
		cmd      *cobra.Command
	)
	cmd = newCommand("ask", "Ask a question about a repository. The answer is a view built from notes on the board.",
		[]argument{repoArgument(), {name: "text", help: "The question."}},
		func(ctx context.Context, args []string) error {
			repo, err := a.dirs.Repo(args[0])
			if err != nil {
				return err
			}
			question.Text = args[1]
			if cmd.Flags().Changed("as-of") { // an empty day is refused
				question.AsOf = &asOf
			}
			asker := ask.Asker{Setup: a.setup(o), Repo: repo, Board: a.board(repo, o), Export: o.export}
			return asker.Ask(ctx, question, func(result *ask.Result) error {
				if o.json {
					return a.out.json(result)
				}
				text, err := result.Text(ctx)
				if err != nil {
					return err
				}
				return a.out.line(strings.TrimSuffix(text, "\n"))
			})
		})
	flags := cmd.Flags()
	flags.StringVar(&question.Persona, "persona", "", "cto | engineer. Default: answer.agent decides.")
	flags.StringVar(&question.Scope, "scope", "", `Limit the answer to one subject, for example "module:exam".`)
	flags.StringVar(&asOf, "as-of", "", "Answer as of this date (ISO). Default: the newest notes.")
	addSwitch(cmd, &question.Saved, "save", "Mark the question as a saved question.")
	o.jsonFlag(cmd, "Print one JSON object and nothing else.")
	o.modelsFlag(cmd)
	o.boardFlag(cmd)
	o.exportFlag(cmd, "Write results/<repo>/ again, so a reload shows the answer. Skipped while another command works on the board: it writes the export itself.")
	flags.StringVar(&question.Owner, "owner", "", "Login id of the public dashboard that asks; stored with the question.")
	flags.StringVar(&question.Context, "context", "",
		"What the user sees on the page the question comes from, as text. Stored with the question; longer than 4000 characters is cut.")
	return cmd
}
