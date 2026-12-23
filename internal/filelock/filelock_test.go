package filelock_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Project-Checky/Checky/internal/filelock"
)

func mustTry(t *testing.T, path string) *filelock.Lock {
	t.Helper()
	lock, err := filelock.Try(path)
	if err != nil {
		t.Fatal(err)
	}
	return lock
}

func release(t *testing.T, lock *filelock.Lock) {
	t.Helper()
	if err := lock.Release(); err != nil {
		t.Error(err)
	}
}

func TestTryIsExclusive(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "new", "board.lock")
	first := mustTry(t, path)
	if first == nil {
		t.Fatal("a free lock was not taken")
	}
	if mustTry(t, path) != nil {
		t.Error("the lock was given twice")
	}
	if shared, err := filelock.TryShared(path); shared != nil || err != nil {
		t.Errorf("shared beside exclusive: %v, %v", shared, err)
	}
	release(t, first)
	again := mustTry(t, path)
	if again == nil {
		t.Fatal("a released lock was not taken")
	}
	release(t, again)
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the lock file must stay: %v", err)
	}
}

func TestSharedLocksGoTogether(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "open.lock")
	first, err := filelock.TryShared(path)
	if first == nil || err != nil {
		t.Fatal(first, err)
	}
	second, err := filelock.TryShared(path)
	if second == nil || err != nil {
		t.Fatal(second, err)
	}
	release(t, first)
	if mustTry(t, path) != nil {
		t.Error("exclusive beside a shared holder")
	}
	release(t, second)
}

func TestAcquireWaits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.lock")
	synctest.Test(t, func(t *testing.T) {
		held := mustTry(t, path)
		waited := 0
		time.AfterFunc(time.Second, func() { release(t, held) })
		start := time.Now()
		lock, err := filelock.Acquire(t.Context(), path, func() { waited++ })
		if err != nil {
			t.Fatal(err)
		}
		if waited != 1 || time.Since(start) < time.Second {
			t.Errorf("onWait called %d times, waited %s", waited, time.Since(start))
		}
		release(t, lock)
	})
}

func TestAcquireEndsWithTheContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "board.lock")
	synctest.Test(t, func(t *testing.T) {
		held := mustTry(t, path)
		stopped := errors.New("stopped")
		ctx, cancel := context.WithTimeoutCause(t.Context(), time.Minute, stopped)
		defer cancel()
		if lock, err := filelock.Acquire(ctx, path, nil); lock != nil || !errors.Is(err, stopped) {
			t.Errorf("got %v, %v", lock, err)
		}
		release(t, held)
	})
}

func TestPaths(t *testing.T) {
	t.Parallel()
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(folder, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(folder, "real"), filepath.Join(folder, "link")); err != nil {
		t.Fatal(err)
	}
	board := filepath.Join(folder, "link", "later", "shop.sqlite")
	for _, tt := range []struct {
		name string
		path func() (string, error)
		want string
	}{
		{"board", func() (string, error) { return filelock.BoardPath(board) }, "real/later/shop.sqlite.lock"},
		{"open", func() (string, error) { return filelock.OpenPath(board) }, "real/later/shop.sqlite.open.lock"},
		{"export", func() (string, error) { return filelock.ExportPath(filepath.Join(folder, "link"), "shop") }, "real/.shop.export.lock"},
	} {
		got, err := tt.path()
		if want := filepath.Join(folder, tt.want); err != nil || got != want {
			t.Errorf("%s: got %s, %v, want %s", tt.name, got, err, want)
		}
	}
}
