package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/quicktext"
)

func (a *app) explainCommand() *cobra.Command {
	var (
		o   options
		box quicktext.Box
	)
	cmd := newCommand("explain", "Say what a box of the dashboard means for the reader: one line, or a deeper answer. Needs no board.",
		[]argument{{name: "repo", help: "Name of the repository, as the dashboard knows it."}},
		func(ctx context.Context, args []string) error {
			box.Repo = args[0]
			explanation, err := a.writer(o).Explain(ctx, box)
			if err != nil {
				return err
			}
			if err := a.printExplanation(explanation, o.json); err != nil {
				return err
			}
			if explanation.Line == nil {
				return exitError(codeFailed)
			}
			return nil
		})
	flags := cmd.Flags()
	flags.StringVar(&box.Title, "title", "", "The title of the box. Required.")
	flags.StringVar(&box.Text, "text", "", fmt.Sprintf("The visible text of the box, at most %d characters.", quicktext.MaxText))
	flags.StringVar(&box.Page, "page", "", "The page or view the box is on, for example briefing.")
	flags.StringVar(&box.Persona, "persona", "", "cto | engineer. Default: no role.")
	flags.StringVar((*string)(&box.Mode), "mode", string(quicktext.Line), "line: one short line from the box text. "+
		"page: the longer answer that opens the page of a topic. drop | notice: three or four sentences from the box text and the sources.")
	flags.StringVar(&box.Context, "context", "",
		fmt.Sprintf("The sources behind the box, at most %d characters. Not read with --mode line.", quicktext.MaxContext))
	flags.StringVar(&box.Said, "said", "", "With --mode notice: the sentence he said already, so he does not repeat it.")
	addSwitch(cmd, &box.Questions, "questions", "Also write three questions the reader may ask next.")
	o.jsonFlag(cmd, "Print one JSON object and nothing else.")
	o.modelsFlag(cmd)
	required(cmd, "title")
	return cmd
}

func (a *app) printExplanation(e quicktext.Explanation, asJSON bool) error {
	switch {
	case asJSON:
		return a.out.json(e)
	case e.Line == nil:
		return a.out.line("No line: " + e.Error)
	}
	text := *e.Line + "\n"
	for _, question := range e.Questions {
		text += "  " + question + "\n"
	}
	return a.out.line(text + spentLine(e.Spent))
}
