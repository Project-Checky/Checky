package cli

import (
	"cmp"
	"context"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/github"
)

func (a *app) fetchCommand() *cobra.Command {
	var what, since string
	names := strings.Join(github.Endpoints(), ", ")
	var cmd *cobra.Command
	cmd = newCommand("fetch", "Download pull requests, issues, CI runs, releases, deployments, reviews and discussions from GitHub.",
		[]argument{repoArgument()},
		func(ctx context.Context, args []string) error {
			repo, err := a.dirs.Repo(args[0])
			if err != nil {
				return err
			}
			wanted, err := github.ParseEndpoints(what)
			if err != nil {
				return invalid("", err.Error())
			}
			if !cmd.Flags().Changed("what") {
				skipped, err := a.skippedEndpoints()
				if err != nil {
					return err
				}
				if len(skipped) > 0 {
					a.out.say("not fetched, because the features that read it are switched off: " + strings.Join(skipped, ", "))
				}
				wanted = slices.DeleteFunc(wanted, func(name string) bool { return slices.Contains(skipped, name) })
			}
			if since != "" {
				if err := github.CheckSince(since); err != nil {
					return invalid("--since", err.Error())
				}
			}
			transport := github.Connect(ctx, os.Getenv("GITHUB_TOKEN"))
			complete, err := github.New(transport, a.out.say, a.log).Fetch(ctx, repo, wanted, cmp.Or(since, repo.HistorySince))
			if err != nil {
				return err
			}
			if !complete { // which part is missing was said
				return exitError(codeFailed)
			}
			return nil
		})
	cmd.Flags().StringVar(&what, "what", strings.Join(github.Endpoints(), ","), "Comma-separated: "+names+".")
	cmd.Flags().StringVar(&since, "since", "", "YYYY-MM-DD. Default: history_since of the repo.")
	return cmd
}
