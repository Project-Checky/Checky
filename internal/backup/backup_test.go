package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
)

// bench is a data folder with a board that knows its name.
type bench struct {
	store *Store
	path  string
}

func newBench(t *testing.T) bench {
	t.Helper()
	data := t.TempDir()
	b := bench{store: In(data, "shop"), path: filepath.Join(data, "boards", "shop.sqlite")}
	b.store.now = func() time.Time { return time.Date(2026, 12, 1, 9, 8, 7, 0, time.UTC) }
	return b
}

// write creates or opens the board, names it and gives it an attachment.
func (b bench) write(t *testing.T, name string) {
	t.Helper()
	opened, err := board.Open(t.Context(), b.path)
	if err != nil {
		t.Fatal(err)
	}
	err = errors.Join(
		opened.SetMeta(t.Context(), "name", name), opened.Close(), os.MkdirAll(board.AttachmentDir(b.path), 0o755),
		os.WriteFile(filepath.Join(board.AttachmentDir(b.path), name), nil, 0o600),
	)
	if err != nil {
		t.Fatal(err)
	}
}

// check compares the board in place with the one that has this name.
func (b bench) check(t *testing.T, want string) {
	t.Helper()
	opened, err := board.OpenReadOnly(t.Context(), b.path)
	if err != nil {
		t.Fatal(err)
	}
	var name string
	if _, err := opened.Meta(t.Context(), "name", &name); err != nil || name != want {
		t.Errorf("the board in place is %q, want %q: %v", name, want, err)
	}
	if err := opened.Close(); err != nil {
		t.Error(err)
	}
	files, err := os.ReadDir(board.AttachmentDir(b.path))
	if err != nil || len(files) != 1 || files[0].Name() != want {
		t.Errorf("the attachments are %v, want those of %q: %v", files, want, err)
	}
}

func (b bench) ids(t *testing.T) []string {
	t.Helper()
	list, err := b.store.List()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, one := range list {
		ids = append(ids, one.ID)
	}
	return ids
}

func (b bench) setAside(t *testing.T) string {
	t.Helper()
	id, err := b.store.SetAside(t.Context(), b.path, nil)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestARestoreSwitchesBetweenTwoBoards(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	if id := b.setAside(t); id != "" || b.ids(t) != nil {
		t.Fatalf("without a board: %q, %v", id, b.ids(t))
	}
	b.write(t, "old")
	first := b.setAside(t)
	if _, err := os.Stat(b.path); first != "20261201T090807Z" || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("set aside as %q, the board: %v", first, err)
	}
	list, err := b.store.List()
	if want := []Backup{{ID: first, SetAsideAt: "2026-12-01T09:08:07Z"}}; err != nil || !slices.Equal(list, want) {
		t.Errorf("got %v, %v", list, err)
	}

	b.write(t, "new")
	second, err := b.store.Restore(t.Context(), b.path, first, nil)
	if err != nil || second != first+"-2" { // in the same second
		t.Fatalf("got %q, %v", second, err)
	}
	b.check(t, "old")
	if got := b.ids(t); !slices.Equal(got, []string{second}) {
		t.Errorf("got the backups %v", got)
	}
	if third, err := b.store.Restore(t.Context(), b.path, second, nil); err != nil || third != first {
		t.Fatalf("got %q, %v", third, err)
	}
	b.check(t, "new")

	// without a board in place there is nothing to set aside
	b.setAside(t)
	if aside, err := b.store.Restore(t.Context(), b.path, first, nil); err != nil || aside != "" {
		t.Errorf("got %q, %v", aside, err)
	}
	b.check(t, "old")
}

func TestARefusedBackupMovesNothing(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.write(t, "current")
	broken := filepath.Join(b.store.folder, "20200101T000000Z")
	if err := errors.Join(os.MkdirAll(broken, 0o755), os.WriteFile(filepath.Join(broken, boardFile), []byte("no database, but long enough"), 0o600),
		os.MkdirAll(filepath.Join(b.store.folder, "20210101T000000Z"), 0o755), os.MkdirAll(filepath.Join(b.store.folder, "notes"), 0o755)); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"20190101T000000Z": "no backup 20190101T000000Z of shop",
		"20210101T000000Z": "no backup 20210101T000000Z of shop", // a folder without a board
		"../../boards":     "no backup ../../boards of shop",
		"":                 "no backup  of shop",
		"20200101T000000Z": "backup 20200101T000000Z cannot be read by this version: ",
	} {
		_, err := b.store.Restore(t.Context(), b.path, id, nil)
		if refused, ok := errors.AsType[*UnusableError](err); !ok || !strings.HasPrefix(refused.Error(), want) {
			t.Errorf("%s: got %v, want %q", id, err, want)
		}
	}
	b.check(t, "current")
	if got := b.ids(t); !slices.Equal(got, []string{"20200101T000000Z"}) {
		t.Errorf("got the backups %v", got)
	}
}

func TestSetAsideWaitsForAQuestionThatHasTheBoardOpen(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.write(t, "current")
	question, err := board.MarkOpen(b.path)
	if err != nil || question == nil {
		t.Fatal(question, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	if _, err := b.store.SetAside(ctx, b.path, cancel); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	b.check(t, "current")

	id, err := b.store.SetAside(t.Context(), b.path, func() {
		if err := question.Release(); err != nil {
			t.Error(err)
		}
	})
	if err != nil || id == "" {
		t.Errorf("got %q, %v", id, err)
	}
}

func TestMoveByCopy(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	from, to := filepath.Join(folder, "from"), filepath.Join(folder, "to")
	if err := errors.Join(os.MkdirAll(filepath.Join(from, "att"), 0o755), os.WriteFile(filepath.Join(from, "att", "a"), []byte("text"), 0o600),
		os.Mkdir(to, 0o755), os.WriteFile(filepath.Join(from, "file"), []byte("text"), 0o600)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"att", "file"} {
		if err := moveByCopy(filepath.Join(from, name), filepath.Join(to, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"att/a", "file"} {
		if data, err := os.ReadFile(filepath.Join(to, name)); err != nil || string(data) != "text" {
			t.Errorf("%s: %q, %v", name, data, err)
		}
	}
	if left, err := os.ReadDir(from); err != nil || len(left) != 0 {
		t.Errorf("left behind: %v, %v", left, err)
	}
}
