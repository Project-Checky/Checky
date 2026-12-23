package cli

import (
	"context"
	"time"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/round"
)

func (a *app) watchCommand() *cobra.Command {
	var (
		o                               options
		interval, clone, github, review int
		once                            bool
	)
	seconds := func(n int) time.Duration { return time.Duration(n) * time.Second }
	cmd := newCommand("watch", "Keep the boards and the exports up to date until the command is stopped.",
		[]argument{{name: "repos", help: "Names of files in config/repos, or paths to YAML files.", many: true}},
		func(ctx context.Context, args []string) error {
			repos := make([]*config.Repo, len(args))
			for i, name := range args {
				repo, err := a.dirs.Repo(name)
				if err != nil {
					return err
				}
				repos[i] = repo
			}
			return a.setup(o).Watch(ctx, repos, round.Schedule{
				Interval: seconds(interval), FetchInterval: seconds(clone), GitHubInterval: seconds(github), ReviewInterval: seconds(review), Once: once,
			})
		})
	addNumber(cmd, &interval, "interval", 60, new(1), "Seconds between two rounds.")
	addNumber(cmd, &clone, "fetch-interval", 3600, new(0), "Seconds between two git fetch of a clone. A new head runs every model thinker again.")
	addNumber(cmd, &github, "github-interval", 3600, new(0),
		"Seconds between two fetches of the GitHub cache. Each one reads everything since history_since again.")
	addNumber(cmd, &review, "review-interval", 86400, new(0), "Seconds between two fetches of the reviews of pull requests. A fetch reads every "+
		"merged pull request since history_since again, about 15 minutes on Kafka.")
	o.modelsFlag(cmd)
	o.resultsFlag(cmd)
	addPair(cmd, &once, "once", "One round with a fetch of every source, then end.")
	return cmd
}
