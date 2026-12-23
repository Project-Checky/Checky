package board_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/note"
)

func TestABoardOfAnotherVersionIsRefused(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		change []string
	}{
		"no meta table": {change: []string{"DROP TABLE meta"}},
		"no version":    {change: []string{"DELETE FROM meta"}},
		"older":         {change: []string{"UPDATE meta SET value='4'"}},
		"newer":         {change: []string{"UPDATE meta SET value='6'"}},
		"no number":     {change: []string{"UPDATE meta SET value='five'"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "old.sqlite")
			check(t, must(board.Open(t.Context(), path))(t).Close())
			tamper(t, path, tt.change...)
			_, err := board.Open(t.Context(), path)
			var outdated *board.OutdatedError
			if !errors.As(err, &outdated) {
				t.Errorf("Open: %v", err)
			}
			want := path + " was written by an older version of Checky. Delete the file and its .att folder and run the analysis again."
			if outdated != nil && outdated.Error() != want {
				t.Errorf("got %q", outdated.Error())
			}
			if _, err := board.OpenReadOnly(t.Context(), path); !errors.As(err, &outdated) {
				t.Errorf("OpenReadOnly: %v", err)
			}
		})
	}
}

func TestReadOnlyWritesNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "a #1? 100%.sqlite")
	if _, err := board.OpenReadOnly(t.Context(), path); err == nil {
		t.Fatal("a missing board was opened")
	}
	b := must(board.Open(t.Context(), path))(t)
	r := rule(t, "a")
	record(t, b, "t.rules", "1", output{notes: []*note.Note{r}})
	check(t, b.Close())
	before := must(os.ReadDir(dir))(t)
	if len(before) != 1 {
		t.Fatalf("a closed board has files beside it: %v", before)
	}

	reader := must(board.OpenReadOnly(t.Context(), path))(t)
	equal(t, "notes", ids(must(reader.Notes(t.Context(), board.Query{}))(t)), []string{r.ID})
	if err := reader.SetMeta(t.Context(), board.MetaRepo, "x"); err == nil {
		t.Error("a board that is only read was written")
	}
	if after := must(os.ReadDir(dir))(t); len(after) != 1 {
		t.Errorf("reading left files: %v", after)
	}
	check(t, reader.Close())

	// a board another process has open is read with what is still in its write-ahead log
	writer := openBoard(t, path)
	check(t, writer.SetMeta(t.Context(), board.MetaRepo, "shop"))
	reader = must(board.OpenReadOnly(t.Context(), path))(t)
	var repo string
	if found := must(reader.Meta(t.Context(), board.MetaRepo, &repo))(t); !found || repo != "shop" {
		t.Errorf("got %q, %t", repo, found)
	}
	check(t, reader.Close())
}

func TestABoardSeesWhatAnotherConnectionWrote(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "board.sqlite")
	reader, writer := openBoard(t, path), openBoard(t, path)
	if current := must(reader.CurrentNoteIDs(t.Context()))(t); len(current) != 0 {
		t.Fatalf("got %v", current)
	}
	a, b := rule(t, "a"), rule(t, "b")
	run := record(t, writer, "t.rules", "1", output{notes: []*note.Note{a, b}})
	if current := must(reader.CurrentNoteIDs(t.Context()))(t); len(current) != 2 || !current.Has(a.ID) {
		t.Errorf("got %v", current)
	}
	if runs := must(reader.CurrentRunIDs(t.Context()))(t); len(runs) != 1 || !runs.Has(run) {
		t.Errorf("got %v", runs)
	}
}

func TestARollbackTakesEverythingBack(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	record(t, b, "t.rules", "1", output{notes: []*note.Note{rule(t, "a")}})
	stop := errors.New("stop")
	err := b.Update(t.Context(), func(tx *board.Tx) error {
		if current := must(tx.CurrentNoteIDs(t.Context()))(t); len(current) != 1 {
			t.Errorf("before: %v", current)
		}
		second := start("t.rules", "2")
		check(t, tx.StartRun(t.Context(), second))
		check(t, tx.FinishRun(t.Context(), board.RunResult{RunID: second.ID, Status: board.Done}))
		if current := must(tx.CurrentNoteIDs(t.Context()))(t); len(current) != 0 {
			t.Errorf("the transaction does not see its own writes: %v", current)
		}
		if current := must(b.CurrentNoteIDs(t.Context()))(t); len(current) != 1 {
			t.Errorf("the board shows what is not committed: %v", current)
		}
		return stop
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if current := must(b.CurrentNoteIDs(t.Context()))(t); len(current) != 1 {
		t.Errorf("after: %v", current)
	}
	if runs := must(b.Runs(t.Context()))(t); len(runs) != 1 {
		t.Errorf("after: %d runs", len(runs))
	}
}

func TestAViewSeesOneState(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "board.sqlite")
	b, other := openBoard(t, path), openBoard(t, path)
	record(t, b, "t.rules", "1", output{notes: []*note.Note{rule(t, "a")}})
	check(t, b.View(t.Context(), func(r *board.Reader) error {
		before := summaries(t, r, "rule")
		record(t, other, "t.rules", "2", output{notes: []*note.Note{rule(t, "b")}})
		record(t, b, "t.more", "1", output{notes: []*note.Note{rule(t, "c")}})
		equal(t, "in the view", summaries(t, r, "rule"), before)
		if runs := must(r.Runs(t.Context()))(t); len(runs) != 1 {
			t.Errorf("the view shows %d runs", len(runs))
		}
		return nil
	}))
	equal(t, "after the view", summaries(t, b, "rule"), []string{"Rule b", "Rule c"})
}

func TestOtherReadersKeepTheLastCompleteRoundUntilARoundEnds(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "board.sqlite")
	b, reader := openBoard(t, path), openBoard(t, path)
	t0 := note.Frame{Type: note.SnapshotFrame, Key: "snap:0", Label: "t0"}
	head := note.Frame{Type: note.SnapshotFrame, Key: "snap:1", Label: "head"}
	for _, frame := range []note.Frame{t0, head} {
		run := start("t.per", frame.Key)
		run.Frame = frame
		recordAs(t, b, run, board.Done, output{notes: []*note.Note{rule(t, frame.Label)}})
	}
	record(t, b, "t.gone", "1", output{notes: []*note.Note{rule(t, "of a thinker that is gone")}})
	both := []string{"Rule head", "Rule t0"}
	check(t, b.SetMeta(t.Context(), board.MetaFrames, []note.Frame{t0, head}))
	check(t, b.SetMeta(t.Context(), board.MetaThinkers, []string{"t.per"}))
	equal(t, "first round", summaries(t, reader, "rule"), both)

	b.LookAhead([]string{head.Key}, []string{"t.per"})
	equal(t, "in the round", summaries(t, b, "rule"), []string{"Rule head"})
	check(t, b.View(t.Context(), func(r *board.Reader) error {
		equal(t, "in a view of the round", summaries(t, r, "rule"), []string{"Rule head"})
		return nil
	}))
	equal(t, "everyone else", summaries(t, reader, "rule"), both)

	check(t, b.SetMeta(t.Context(), board.MetaFrames, []note.Frame{head}))
	equal(t, "everyone else after the round", summaries(t, reader, "rule"), []string{"Rule head"})
}

func TestMeta(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	value := []string{"kept"}
	if found := must(b.Meta(t.Context(), board.MetaRounds, &value))(t); found || value[0] != "kept" {
		t.Errorf("got %v, %t", value, found)
	}
	check(t, b.SetMeta(t.Context(), board.MetaRounds, []string{"a", "b"}))
	if found := must(b.Meta(t.Context(), board.MetaRounds, &value))(t); !found || len(value) != 2 {
		t.Errorf("got %v, %t", value, found)
	}
	var wrong int
	if _, err := b.Meta(t.Context(), board.MetaRounds, &wrong); err == nil {
		t.Error("a list was read as a number")
	}
}

func TestAWriterThatWaitsStopsWithItsContext(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "board.sqlite")
	b, other := openBoard(t, path), openBoard(t, path)
	check(t, b.Update(t.Context(), func(*board.Tx) error {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		began := time.Now()
		if err := other.SetMeta(ctx, "x", 1); err == nil {
			t.Error("two write transactions at once")
		}
		if waited := time.Since(began); waited > 10*time.Second {
			t.Errorf("waited %s", waited)
		}
		return nil
	}))
	check(t, other.SetMeta(t.Context(), "x", 1))
}

func TestReadersAndWritersInOneProcess(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	r := rule(t, "a")
	record(t, b, "t.rules", "1", output{notes: []*note.Note{r}})
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			for range 20 {
				found, err := b.Notes(t.Context(), board.Query{Kind: "rule"})
				if err != nil || len(found) != 1 {
					t.Errorf("%d notes, %v", len(found), err)
				}
				if _, err := b.Search(t.Context(), "rule", 5); err != nil {
					t.Error(err)
				}
				if err := b.SetMeta(t.Context(), "x", 1); err != nil {
					t.Error(err)
				}
			}
		})
	}
	group.Wait()
}

func TestOpeningANewBoardSeveralTimesAtOnce(t *testing.T) {
	t.Parallel()
	for range 5 {
		path := filepath.Join(t.TempDir(), "new", "board.sqlite")
		var group sync.WaitGroup
		for range 6 {
			group.Go(func() {
				b, err := board.Open(t.Context(), path)
				if err != nil {
					t.Error(err)
					return
				}
				if err := b.Close(); err != nil {
					t.Error(err)
				}
			})
		}
		group.Wait()
	}
}

func TestAttachmentDir(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"boards/shop.sqlite": "boards/shop.att", "shop": "shop.att", "a.b/shop": "a.b/shop.att", "x/.board": "x/.board.att", "a.b.db": "a.b.att",
	} {
		if got := board.AttachmentDir(filepath.FromSlash(path)); got != filepath.FromSlash(want) {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}

func TestLocks(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "board.sqlite")
	held := must(board.Lock(t.Context(), path, nil))(t)
	if second := must(board.TryLock(path))(t); second != nil {
		t.Error("the lock was given twice")
	}
	question, another := must(board.MarkOpen(path))(t), must(board.MarkOpen(path))(t)
	if question == nil || another == nil {
		t.Fatal("a question waits for the analysis or for another question")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	waited := 0
	if _, err := board.LockFiles(ctx, path, func() { waited++ }); err == nil || !strings.Contains(err.Error(), "deadline") || waited != 1 {
		t.Errorf("the files of an open board were locked: %v, waited %d times", err, waited)
	}
	check(t, question.Release())
	check(t, another.Release())
	moving := must(board.LockFiles(t.Context(), path, nil))(t)
	if question := must(board.MarkOpen(path))(t); question != nil {
		t.Error("a question opened a board whose files are moved")
	}
	check(t, moving.Release())
	check(t, held.Release())
}
