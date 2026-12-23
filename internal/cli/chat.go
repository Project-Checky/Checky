package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/quicktext"
)

func (a *app) chatCommand() *cobra.Command {
	var (
		o        options
		question quicktext.Question
	)
	cmd := newCommand("chat", "Answer a question in Checky's chat from the page and the export alone. Needs no board.",
		[]argument{
			{name: "repo", help: "Name of the repository, as the dashboard knows it."},
			{name: "question", help: fmt.Sprintf("The question, at most %d characters.", quicktext.MaxQuestion)},
		},
		func(ctx context.Context, args []string) error {
			question.Repo, question.Text = args[0], args[1]
			reply, err := a.writer(o).Chat(ctx, question)
			if err != nil {
				return err
			}
			if err := a.printReply(reply, o.json); err != nil {
				return err
			}
			if reply.Reply == nil {
				return exitError(codeFailed)
			}
			return nil
		})
	flags := cmd.Flags()
	flags.StringVar(&question.Page, "context", "", fmt.Sprintf("What the user sees on the page, as text. Cut at %d.", quicktext.MaxPageText))
	flags.StringVar(&question.History, "history", "",
		fmt.Sprintf("The last turns of the chat. The last %d characters are kept.", quicktext.MaxChatHistory))
	flags.StringVar(&question.Persona, "persona", "", "cto | engineer. Default: no role.")
	o.jsonFlag(cmd, "Print one JSON object and nothing else.")
	o.modelsFlag(cmd)
	return cmd
}

func (a *app) printReply(reply quicktext.Reply, asJSON bool) error {
	switch {
	case asJSON:
		return a.out.json(reply)
	case reply.Reply == nil:
		return a.out.line("No reply: " + reply.Error)
	}
	return a.out.line(*reply.Reply + "\n" + spentLine(reply.Spent))
}
