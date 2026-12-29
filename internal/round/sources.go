package round

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/config/logfile"
	"github.com/Project-Checky/Checky/internal/github"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/status"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// Source is something from outside that the feeders read a copy of.
type Source struct {
	Name  string // for a message
	Phase string // what the status file says while it is fetched: a fetch takes minutes (docs/adr/0342)
	// Fetch updates the copy. A source that is away is said and is no error: the copy stays as it is.
	Fetch func(ctx context.Context, repo *config.Repo, say func(string)) error
}

// Sources are what a repository is analysed from.
type Sources struct {
	Clone  Source
	GitHub Source
	// Reviews has an interval of its own. The reviews cost few points of the GraphQL budget, but a walk takes about a
	// quarter of an hour on Kafka, so the hourly round stays as short as before (docs/adr/0280).
	Reviews Source
}

func (s Sources) all() []Source { return []Source{s.Clone, s.GitHub, s.Reviews} }

// origin is where the copies come from.
type origin struct {
	connect  func(ctx context.Context) github.Transport
	cloneURL func(name string) string
	log      *slog.Logger
	skip     func() ([]string, error) // endpoints that are not needed
}

func newSources(env llm.Env, log *slog.Logger, skip func() ([]string, error)) *Sources {
	return origin{
		connect:  func(ctx context.Context) github.Transport { return github.Connect(ctx, env("GITHUB_TOKEN")) },
		cloneURL: func(name string) string { return "https://github.com/" + name + ".git" },
		log:      log,
		skip:     skip,
	}.sources()
}

func (o origin) sources() *Sources {
	return &Sources{
		Clone:   Source{Name: "fetch_clone", Phase: "fetching the repository", Fetch: o.fetchClone},
		GitHub:  Source{Name: "fetch_github", Phase: "fetching pull requests, issues and CI runs from GitHub", Fetch: o.fetchGitHub(endpointsOf(false))},
		Reviews: Source{Name: "fetch_reviews", Phase: "fetching reviews and discussions from GitHub", Fetch: o.fetchGitHub(endpointsOf(true))},
	}
}

// endpointsOf returns the slow endpoints of GitHub or all others.
func endpointsOf(slow bool) []string {
	// the discussions read the pull requests of the reviews, so they come right after them (docs/adr/0315)
	names := []string{"reviews", "discussions"}
	if slow {
		return names
	}
	return slices.DeleteFunc(github.Endpoints(), func(name string) bool { return slices.Contains(names, name) })
}

// fetchClone updates the clone. A clone that is missing is made from GitHub first, so a new machine or server needs no
// step by hand (docs/adr/0243).
func (o origin) fetchClone(ctx context.Context, repo *config.Repo, say func(string)) error {
	err := o.updateClone(ctx, repo, say)
	if ctx.Err() != nil {
		return Stopped(ctx)
	}
	if err != nil {
		say(fmt.Sprintf("git fetch failed, the clone of %s stays as it is: %s", repo.Name, firstLine(err))) // the log has the rest
		logfile.Part(o.log, "watch").Warn(repo.Name+": git fetch failed, the clone stays as it is", "error", err)
	}
	return nil
}

func (o origin) updateClone(ctx context.Context, repo *config.Repo, say func(string)) error {
	if _, err := os.Stat(repo.Path); err != nil && repo.GitHub != "" {
		say(fmt.Sprintf("no clone of %s in %s, cloning %s", repo.Name, repo.Path, repo.GitHub))
		if err := os.MkdirAll(filepath.Dir(repo.Path), 0o755); err != nil {
			return err
		}
		if err := gitrepo.Clone(ctx, o.cloneURL(repo.GitHub), repo.Path); err != nil {
			return err
		}
	}
	git, err := gitrepo.Open(repo.Path)
	if err != nil {
		return err
	}
	return git.Fetch(ctx) // no process to close: nothing was read
}

func (o origin) fetchGitHub(endpoints []string) func(context.Context, *config.Repo, func(string)) error {
	return func(ctx context.Context, repo *config.Repo, say func(string)) error {
		if repo.GitHub == "" {
			return nil
		}
		endpoints, err := o.wanted(endpoints)
		if err != nil || len(endpoints) == 0 {
			return err
		}
		// whether every file is complete was said, and a round works with what is there
		_, err = github.New(o.connect(ctx), say, o.log).Fetch(ctx, repo, endpoints, repo.HistorySince)
		return err
	}
}

// startStatus puts the start of a command that fetches into the status file. The round behind it writes its own state
// over it.
func (s Setup) startStatus(repo, source, phase string) *status.File {
	budget, err := s.budget()
	if err != nil { // the reader misses the budget, and the round will say what is wrong
		s.Log.Warn("the usage log cannot be read", "error", err)
	}
	file := s.StatusFile(repo)
	file.Update(func(state *status.State) {
		*state = status.State{State: status.Running, Source: source, RoundStartedAt: s.time(), Round: 1, Budget: budget, Phase: &phase}
	})
	return file
}

// fetch updates one source and shows in the status file what is fetched and the last line of the fetch.
func (s Setup) fetch(ctx context.Context, repo *config.Repo, source Source, file *status.File) error {
	file.Update(func(state *status.State) { state.Phase, state.Detail = &source.Phase, nil })
	return source.Fetch(ctx, repo, func(text string) {
		s.Say(text)
		file.UpdateSoon(func(state *status.State) { state.Detail = new(textutil.Truncate(text, 200)) })
	})
}

// fetchDue updates the sources whose time has come. An error ends it.
func (s Setup) fetchDue(ctx context.Context, repo *config.Repo, due []Source, command string) error {
	if len(due) == 0 {
		return nil
	}
	file := s.startStatus(repo.Name, command, due[0].Phase)
	defer file.KeepAlive(status.BeatEvery)()
	for _, source := range due {
		if err := s.fetch(ctx, repo, source, file); err != nil {
			return err
		}
	}
	return nil
}

func (o origin) wanted(endpoints []string) ([]string, error) {
	if o.skip == nil {
		return endpoints, nil
	}
	skipped, err := o.skip()
	return slices.DeleteFunc(slices.Clone(endpoints), func(name string) bool { return slices.Contains(skipped, name) }), err
}
