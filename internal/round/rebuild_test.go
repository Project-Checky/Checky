package round

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/backup"
	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/status"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func roundsOn(t *testing.T, path string) []runner.Round {
	t.Helper()
	b, err := board.OpenReadOnly(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	var rounds []runner.Round
	if _, err := b.Meta(t.Context(), board.MetaRounds, &rounds); err != nil {
		t.Fatal(err)
	}
	return rounds
}

func TestARebuildSetsTheBoardAsideAndARestoreSwitchesBack(t *testing.T) {
	t.Parallel()
	setup, heard := smallSetup(t)
	repo := thinkertest.Repo(t, "shop")
	path := setup.Dirs.Board("shop")
	if _, err := setup.Run(t.Context(), Cycle{Repo: repo, Board: path, Gateway: llm.Fake{}, Source: "run"}); err != nil {
		t.Fatal(err)
	}
	backups := backup.In(setup.Dirs.Data, "shop")

	aside, err := setup.Rebuild(t.Context(), repo, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(heard.fetched) != 0 || !slices.Contains(heard.said, "the board of shop is set aside as "+aside) ||
		!slices.Contains(heard.said, "rebuilding shop with models fake") {
		t.Errorf("fetched %q, said %q", heard.fetched, heard.said)
	}
	if got := roundsOn(t, path); len(got) != 1 || got[0].Source != "rebuild" {
		t.Errorf("the new board has the rounds %+v", got)
	}
	if list, err := backups.List(); err != nil || len(list) != 1 || list[0].ID != aside {
		t.Errorf("the backups are %v, %v", list, err)
	}

	if err := setup.Restore(t.Context(), repo, aside); err != nil {
		t.Fatal(err)
	}
	if got := roundsOn(t, path); len(got) != 1 || got[0].Source != "run" {
		t.Errorf("the board that is back has the rounds %+v", got)
	}
	list, err := backups.List()
	if err != nil || len(list) != 1 || list[0].ID == aside {
		t.Fatalf("the backups are %v, %v", list, err)
	}
	last := heard.said[len(heard.said)-1]
	if !strings.HasPrefix(last, "restored "+aside+", exported to ") || !strings.HasSuffix(last, ". The board before is set aside as "+list[0].ID) {
		t.Errorf("said %q", last)
	}

	for _, id := range []string{"20200101T000000Z", "../../boards"} {
		err := setup.Restore(t.Context(), repo, id)
		if _, unusable := errors.AsType[*backup.UnusableError](err); !unusable || err.Error() != "no backup "+id+" of shop" {
			t.Errorf("%s: got %v", id, err)
		}
	}
}

func TestARebuildSaysWhatItDoesBeforeTheFirstThinkerRuns(t *testing.T) {
	t.Parallel()
	setup, heard := smallSetup(t)
	var phases []string
	for _, source := range []*Source{&setup.Sources.Clone, &setup.Sources.GitHub, &setup.Sources.Reviews} {
		source.Fetch = func(context.Context, *config.Repo, func(string)) error {
			got := statusOf(setup, "shop")
			phases = append(phases, string(got.State)+" "+got.Source+" "+*got.Phase)
			if source == &setup.Sources.GitHub {
				return errors.New("no room on the disk")
			}
			return nil
		}
	}
	if aside, err := setup.Rebuild(t.Context(), thinkertest.Repo(t, "shop"), true); err != nil || aside != "" {
		t.Fatalf("got %q, %v", aside, err)
	}
	want := []string{"running rebuild fetching clone", "running rebuild fetching github", "running rebuild fetching reviews"}
	if !slices.Equal(phases, want) {
		t.Errorf("got %q, want %q", phases, want)
	}
	if want := []string{"github failed, the rebuild goes on with what is there: no room on the disk"}; !slices.Equal(heard.warned, want) {
		t.Errorf("warned %q", heard.warned)
	}
	if !slices.Contains(heard.said, "shop had no board") {
		t.Errorf("said %q", heard.said)
	}
	if got := statusOf(setup, "shop"); got.State != status.Idle || got.Phase != nil || got.Source != "rebuild" {
		t.Errorf("the status is %+v", got)
	}
}

func TestAStopDuringTheFetchLeavesTheBoardAndSaysSo(t *testing.T) {
	t.Parallel()
	setup, _ := smallSetup(t)
	repo, path := thinkertest.Repo(t, "shop"), setup.Dirs.Board("shop")
	if _, err := setup.Run(t.Context(), Cycle{Repo: repo, Board: path, Gateway: llm.Fake{}, Source: "run"}); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	setup.Sources.GitHub.Fetch = func(ctx context.Context, _ *config.Repo, _ func(string)) error {
		stop()
		return ctx.Err()
	}
	_, err := setup.Rebuild(ctx, repo, true)
	if _, stopped := errors.AsType[*runner.StoppedError](err); !stopped {
		t.Errorf("got %v", err)
	}
	if got := statusOf(setup, "shop"); got.State != status.Failed || got.Error == nil || got.Source != "rebuild" {
		t.Errorf("the status is %+v", got)
	}
	if got := roundsOn(t, path); len(got) != 1 {
		t.Errorf("the board has the rounds %+v", got)
	}
}

// A question holds the open lock until its board is closed: files moved under it would lose those of the new board.
func TestARebuildWaitsForAQuestionThatHasTheBoardOpen(t *testing.T) {
	t.Parallel()
	setup, heard := smallSetup(t)
	repo, path := thinkertest.Repo(t, "shop"), setup.Dirs.Board("shop")
	if _, err := setup.Run(t.Context(), Cycle{Repo: repo, Board: path, Gateway: llm.Fake{}, Source: "run"}); err != nil {
		t.Fatal(err)
	}
	question, err := board.MarkOpen(path)
	if err != nil || question == nil {
		t.Fatalf("got %v, %v", question, err)
	}
	waits, done := make(chan struct{}), make(chan error, 1)
	setup.Warn = func(line string) {
		heard.warned = append(heard.warned, line)
		close(waits)
	}
	go func() {
		_, err := setup.Rebuild(t.Context(), repo, false)
		done <- err
	}()
	<-waits
	select {
	case err := <-done:
		t.Fatalf("the rebuild did not wait: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the board was moved: %v", err)
	}
	if err := question.Release(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if want := []string{"Waiting for questions on shop."}; !slices.Equal(heard.warned, want) {
		t.Errorf("warned %q", heard.warned)
	}
	if found, _ := filepath.Glob(filepath.Join(setup.Dirs.Data, "backup", "shop", "*", "board.sqlite")); len(found) != 1 {
		t.Errorf("the backups are %q", found)
	}
}

func TestARoundWaitsForTheLockOfTheBoardAndAStopEndsTheWait(t *testing.T) {
	t.Parallel()
	setup, heard := smallSetup(t)
	repo, path := thinkertest.Repo(t, "shop"), setup.Dirs.Board("shop")
	lock, err := board.TryLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()
	ctx, stop := context.WithCancel(t.Context())
	setup.Say = func(line string) {
		heard.said = append(heard.said, line)
		stop()
	}
	if _, err := setup.Run(ctx, Cycle{Repo: repo, Board: path, Gateway: llm.Fake{}, Source: "watch"}); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if want := []string{"Waiting for another command on shop."}; !slices.Equal(heard.said, want) {
		t.Errorf("said %q", heard.said)
	}
}
