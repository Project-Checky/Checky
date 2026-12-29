package round

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/status"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// heard keeps what a command says and what its sources see.
type heard struct {
	said, warned []string
	fetched      []string
}

// smallSetup is a command with one small thinker, for tests of what goes on around a round.
func smallSetup(t *testing.T) (Setup, *heard) {
	t.Helper()
	folder, h := t.TempDir(), &heard{}
	source := func(name string) Source {
		return Source{Name: name, Phase: "fetching " + name, Fetch: func(context.Context, *config.Repo, func(string)) error {
			h.fetched = append(h.fetched, name)
			return nil
		}}
	}
	feed := thinkertest.Fake{
		Manifest: thinker.Manifest{ID: "t.feed", Type: thinker.Feeder, Frame: "repo", Produces: []string{"rule"}, Sources: []string{"a test"}},
		OnRun:    func(context.Context, *thinker.Run) error { return nil },
	}.Thinker()
	return Setup{
		Dirs:     config.Dirs{Data: folder, Boards: folder + "/boards", Results: folder + "/results"},
		Thinkers: func() ([]thinker.Registered, error) { return []thinker.Registered{thinker.Register(feed, "test")}, nil },
		Models:   func(llm.Env) (llm.Gateway, error) { return llm.Fake{}, nil },
		Env:      thinkertest.NoEnv,
		Sources:  &Sources{Clone: source("clone"), GitHub: source("github"), Reviews: source("reviews")},
		Say:      func(line string) { h.said = append(h.said, line) },
		Warn:     func(line string) { h.warned = append(h.warned, line) },
	}.WithDefaults(), h
}

func statusOf(s Setup, repo string) status.State {
	return status.Load(s.Dirs.Results + "/" + repo + ".status.json").State()
}

func TestTheWatcherRunsRoundsUntilItIsStopped(t *testing.T) {
	t.Parallel()
	setup, heard := smallSetup(t)
	repo := thinkertest.Repo(t, "shop")
	w := setup.newWatcher(Schedule{
		Interval: 5 * time.Second, FetchInterval: 10 * time.Second, GitHubInterval: 50 * time.Second, ReviewInterval: 90 * time.Second,
	}, llm.Fake{})
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	start := time.Now()
	rounds := []time.Duration{0, 10 * time.Second, 99 * time.Second} // the time of each round
	var sleeps []time.Duration
	w.clock = func() time.Time { return start.Add(rounds[len(sleeps)]) }
	w.sleep = func(_ context.Context, d time.Duration) {
		if sleeps = append(sleeps, d); len(sleeps) == len(rounds) {
			stop()
		}
	}
	err := w.run(ctx, []*config.Repo{repo})
	if _, stopped := errors.AsType[*runner.StoppedError](err); !stopped {
		t.Errorf("got %v", err)
	}
	if want := []time.Duration{5 * time.Second, 5 * time.Second, 5 * time.Second}; !slices.Equal(sleeps, want) {
		t.Errorf("slept %v", sleeps)
	}
	// at 0 s all three, at 10 s the clone only, at 99 s all three again
	if want := []string{"clone", "github", "reviews", "clone", "clone", "github", "reviews"}; !slices.Equal(heard.fetched, want) {
		t.Errorf("fetched %q", heard.fetched)
	}
	exports := 0
	for _, line := range heard.said {
		if strings.Contains(line, "exported to") {
			exports++
		}
	}
	if exports != 1 || len(heard.warned) != 0 {
		t.Errorf("%d exports, said %q, warned %q", exports, heard.said, heard.warned)
	}
	got := statusOf(setup, "shop")
	if got.State != status.Idle || got.Source != "watch" || got.Interval == nil || *got.Interval != 5 {
		t.Errorf("the status is %+v", got)
	}
}

func TestAFeatureThatComesBackIsFetchedAtOnce(t *testing.T) {
	t.Parallel()
	setup, _ := smallSetup(t)
	skipped := []string{"reviews", "discussions"}
	setup.SkipEndpoints = func() ([]string, error) { return skipped, nil }
	w := setup.newWatcher(Schedule{FetchInterval: time.Hour, GitHubInterval: time.Hour, ReviewInterval: 24 * time.Hour}, llm.Fake{})
	if first, second := len(w.due("shop")), len(w.due("shop")); first != 3 || second != 0 {
		t.Fatalf("due %d, then %d", first, second)
	}
	skipped = []string{"discussions"}
	if other, again := len(w.due("shop")), len(w.due("shop")); other != 3 || again != 0 {
		t.Errorf("after the switch due %d, then %d", other, again)
	}
}

func TestWatchOnceSaysInTheStatusFileThatItFetches(t *testing.T) {
	t.Parallel()
	setup, heard := smallSetup(t)
	var seen status.State
	setup.Sources.GitHub.Fetch = func(_ context.Context, _ *config.Repo, say func(string)) error {
		say("pulls: 12 rows, 0.1s")
		seen = statusOf(setup, "shop")
		return nil
	}
	if err := setup.Watch(t.Context(), []*config.Repo{thinkertest.Repo(t, "shop")}, Schedule{Interval: time.Minute, Once: true}); err != nil {
		t.Fatal(err)
	}
	// the line of the fetch goes out with the next write: at most half a second later, or with the heartbeat
	if seen.State != status.Running || seen.Source != "once" || seen.Phase == nil || *seen.Phase != "fetching github" || seen.Detail != nil {
		t.Errorf("during the fetch the status was %+v", seen)
	}
	if got := statusOf(setup, "shop"); got.State != status.Idle || got.Source != "once" || got.Interval != nil || got.Ran == 0 || got.Phase != nil {
		t.Errorf("the status is %+v", got)
	}
	if heard.said[0] != "models: fake, a round every 60s, git fetch every 0s, GitHub cache every 0s, reviews every 0s" ||
		!slices.Contains(heard.said, "pulls: 12 rows, 0.1s") {
		t.Errorf("said %q", heard.said)
	}
}

func TestABrokenRoundIsSaidAndTheNextRepositoryFollows(t *testing.T) {
	t.Parallel()
	setup, heard := smallSetup(t)
	broken, repo := *thinkertest.Repo(t, "shop"), thinkertest.Repo(t, "bazaar")
	broken.Path = t.TempDir()
	if err := setup.Watch(t.Context(), []*config.Repo{&broken, repo}, Schedule{Once: true}); err != nil {
		t.Fatal(err)
	}
	if len(heard.warned) != 1 || !strings.HasPrefix(heard.warned[0], "shop: round failed: not a Git repository") {
		t.Errorf("warned %q", heard.warned)
	}
	got := statusOf(setup, "shop")
	if got.State != status.Failed || got.Source != "once" || got.Error == nil || !strings.HasPrefix(*got.Error, "not a Git repository") {
		t.Errorf("the status is %+v", got)
	}
	if got := statusOf(setup, "bazaar"); got.State != status.Idle {
		t.Errorf("the status of the second repository is %+v", got)
	}
}

// breakOnce makes the first round of a setup break as run does.
func breakOnce(setup *Setup, run func() error) {
	whole, broke := setup.Thinkers, false
	setup.Thinkers = func() ([]thinker.Registered, error) {
		if !broke {
			broke = true
			if err := run(); err != nil {
				return nil, err
			}
		}
		return whole()
	}
}

func TestAPanicInARoundDoesNotEndTheWatch(t *testing.T) {
	t.Parallel()
	setup, heard := smallSetup(t)
	var log strings.Builder
	setup.Log = slog.New(slog.NewTextHandler(&log, nil))
	breakOnce(&setup, func() error { panic("index out of range") })
	repos := []*config.Repo{thinkertest.Repo(t, "shop"), thinkertest.Repo(t, "bazaar")}
	if err := setup.Watch(t.Context(), repos, Schedule{Once: true}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"shop: round failed: panic: index out of range"}; !slices.Equal(heard.warned, want) {
		t.Errorf("warned %q", heard.warned)
	}
	if got := statusOf(setup, "shop"); got.State != status.Failed || got.Error == nil || *got.Error != "panic: index out of range" {
		t.Errorf("the status is %+v", got)
	}
	if got := statusOf(setup, "bazaar"); got.State != status.Idle {
		t.Errorf("the status of the second repository is %+v", got)
	}
	if !strings.Contains(log.String(), "watch_test.go") {
		t.Errorf("the log does not say where it broke:\n%s", log.String())
	}
}

func TestABrokenRoundIsOneErrorInTheLog(t *testing.T) {
	t.Parallel()
	for name, fingerprint := range map[string]func() any{
		"an error": func() any { return func() {} }, // has no JSON form, so the input has no hash
		"a panic":  func() any { panic("no idea") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			setup, heard := smallSetup(t)
			var log strings.Builder
			setup.Log = slog.New(slog.NewTextHandler(&log, nil))
			odd := thinkertest.Fake{
				Manifest:      thinker.Manifest{ID: "t.odd", Type: thinker.Feeder, Frame: "repo", Produces: []string{"rule"}, Sources: []string{"a test"}},
				OnFingerprint: fingerprint,
			}.Thinker()
			setup.Thinkers = func() ([]thinker.Registered, error) { return []thinker.Registered{thinker.Register(odd, "test")}, nil }
			if err := setup.Watch(t.Context(), []*config.Repo{thinkertest.Repo(t, "shop")}, Schedule{Once: true}); err != nil {
				t.Fatal(err)
			}
			if strings.Count(log.String(), "level=ERROR") != 1 || len(heard.warned) != 1 || statusOf(setup, "shop").State != status.Failed {
				t.Errorf("warned %q, the log is\n%s", heard.warned, log.String())
			}
		})
	}
}

func TestWithoutModelsNothingStarts(t *testing.T) {
	t.Parallel()
	setup, heard := smallSetup(t)
	setup.Models = func(llm.Env) (llm.Gateway, error) { return nil, llm.Errorf(llm.ErrUnavailable, "no key") }
	repo := thinkertest.Repo(t, "shop")
	_, rebuildErr := setup.Rebuild(t.Context(), repo, true)
	for _, err := range []error{rebuildErr, setup.Watch(t.Context(), []*config.Repo{repo}, Schedule{Once: true})} {
		if _, none := errors.AsType[*NoModelsError](err); !none || err.Error() != "no key. Run with --llm off or --llm fake." {
			t.Errorf("got %v", err)
		}
	}
	if len(heard.fetched) != 0 || statusOf(setup, "shop").State != "" {
		t.Error("something was done before the models were there")
	}
}
