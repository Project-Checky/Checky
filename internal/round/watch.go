package round

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/export"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/status"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// Schedule says how often a watcher does what.
type Schedule struct {
	Interval time.Duration // between the end of a round over all repositories and the next one

	// Between two fetches of a source. Every fetch reads all since the start of the history again, and a new head runs
	// every model thinker again.
	FetchInterval  time.Duration
	GitHubInterval time.Duration
	ReviewInterval time.Duration

	Once bool // one round with a fetch of every source, then the end
}

// Watch runs one round after the other over the repositories, so their boards and exports follow their sources. It ends
// with ctx, or after one round. A round that breaks is said and does not end it: the next one tries again.
func (s Setup) Watch(ctx context.Context, repos []*config.Repo, plan Schedule) error {
	s = s.WithDefaults()
	gateway, err := s.Gateway()
	if err != nil {
		return err
	}
	seconds := func(d time.Duration) int { return int(d / time.Second) }
	s.Say(fmt.Sprintf("models: %s, a round every %ds, git fetch every %ds, GitHub cache every %ds, reviews every %ds",
		gateway.Mode(), seconds(plan.Interval), seconds(plan.FetchInterval), seconds(plan.GitHubInterval), seconds(plan.ReviewInterval)))
	return s.newWatcher(plan, gateway).run(ctx, repos)
}

// watcher is the memory of the rounds of one process. It starts empty, so a restart fetches every source and tries each
// unfinished run once.
type watcher struct {
	Setup
	Schedule

	gateway llm.Gateway
	timers  []timer
	retries *runner.Retries

	clock   func() time.Time // apart from Setup.Now, which may stand still
	sleep   func(ctx context.Context, d time.Duration)
	skipped map[string][]string // the endpoints of GitHub left out at the last fetch, by repository
}

// timer says when a source is fetched.
type timer struct {
	source Source
	every  time.Duration
	last   map[string]time.Time // by the name of the repository
}

func (s Setup) newWatcher(plan Schedule, gateway llm.Gateway) *watcher {
	timers := make([]timer, 0, 3)
	for i, every := range []time.Duration{plan.FetchInterval, plan.GitHubInterval, plan.ReviewInterval} {
		timers = append(timers, timer{source: s.Sources.all()[i], every: every, last: make(map[string]time.Time)})
	}
	return &watcher{Setup: s, Schedule: plan, gateway: gateway, timers: timers, retries: runner.NewRetries(), skipped: make(map[string][]string), clock: time.Now, sleep: sleep}
}

func sleep(ctx context.Context, d time.Duration) {
	wait := time.NewTimer(d)
	defer wait.Stop()
	select {
	case <-ctx.Done():
	case <-wait.C:
	}
}

func (w *watcher) run(ctx context.Context, repos []*config.Repo) error {
	for {
		for _, repo := range repos {
			// also a mistake in the code of a round must not end the watch
			err := thinker.Safely(func() error { return w.round(ctx, repo) })
			if ctx.Err() != nil {
				return Stopped(ctx)
			}
			if err != nil {
				w.broke(repo.Name, err)
			}
		}
		if w.Once {
			return nil
		}
		w.sleep(ctx, w.Interval)
		if ctx.Err() != nil {
			return Stopped(ctx)
		}
	}
}

func (w *watcher) command() string {
	if w.Once {
		return "once"
	}
	return "watch"
}

func (w *watcher) round(ctx context.Context, repo *config.Repo) error {
	if err := w.fetchDue(ctx, repo, w.due(repo.Name), w.command()); err != nil {
		return err
	}
	cycle := Cycle{Repo: repo, Board: w.Dirs.Board(repo.Name), Gateway: w.gateway, Source: w.command(), Retries: w.retries}
	if !w.Once {
		cycle.Interval = w.Interval
	}
	_, err := w.Run(ctx, cycle)
	return err
}

// due returns the sources to fetch now. The time counts from the start of a fetch, also of one that fails. After a
// feature was switched on, everything is due, because its data was not fetched before.
func (w *watcher) due(repo string) []Source {
	var due []Source
	if w.SkipEndpoints != nil {
		if skipped, err := w.SkipEndpoints(); err == nil { // the round reports the error
			if slices.ContainsFunc(w.skipped[repo], func(name string) bool { return !slices.Contains(skipped, name) }) {
				for _, t := range w.timers {
					delete(t.last, repo)
				}
			}
			w.skipped[repo] = skipped
		}
	}
	for _, t := range w.timers {
		now := w.clock()
		if last, fetched := t.last[repo]; !fetched || now.Sub(last) >= t.every {
			t.last[repo] = now
			due = append(due, t.source)
		}
	}
	return due
}

func (w *watcher) broke(repo string, err error) {
	w.Warn(fmt.Sprintf("%s: round failed: %v", repo, err))
	w.LogBroken("watch", repo+": round of the watcher failed", err)
	w.fail(repo, w.command(), err)
}

// fail shows in the status file that a command broke. The runner has said so when a round broke, but not when the
// command broke before a thinker ran.
func (s Setup) fail(repo, command string, err error) {
	file := status.Load(export.StatusPath(s.Dirs.Results, repo))
	if file.State().State == status.Failed {
		return
	}
	file.Update(func(state *status.State) { state.Source = command })
	file.Fail(firstLine(err))
}
