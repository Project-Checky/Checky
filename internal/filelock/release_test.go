package filelock

import (
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// A child process that is just being started has a copy of every descriptor.
func TestReleaseFreesTheLockAlsoFromACopyOfTheDescriptor(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "board.lock")
	lock, err := Try(path)
	if err != nil {
		t.Fatal(err)
	}
	dup, err := unix.Dup(int(lock.file.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unix.Close(dup) }()
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	again, err := Try(path)
	if err != nil || again == nil {
		t.Fatalf("the lock is still held: %v", err)
	}
	if err := again.Release(); err != nil {
		t.Error(err)
	}
}
