package board

import (
	"context"

	"github.com/Project-Checky/Checky/internal/filelock"
)

// Lock takes the lock of the board at path, which run, export, review and every round of watch hold against each
// other. It waits until the lock is free or ctx ends, and calls onWait once when it has to. A question does not take
// it: it writes through short transactions and exports only when TryLock gives the lock (docs/adr/0290).
func Lock(ctx context.Context, path string, onWait func()) (*filelock.Lock, error) {
	file, err := filelock.BoardPath(path)
	if err != nil {
		return nil, err
	}
	return filelock.Acquire(ctx, file, onWait)
}

// TryLock is Lock without waiting. It returns nil and no error when another command holds the lock.
func TryLock(path string) (*filelock.Lock, error) {
	file, err := filelock.BoardPath(path)
	if err != nil {
		return nil, err
	}
	return filelock.Try(file)
}

// MarkOpen says that a question has the board at path open, so nobody moves its files. Hold it from before Open until
// after Close. It never waits, and returns nil and no error while a rebuild or a restore moves the files.
func MarkOpen(path string) (*filelock.Lock, error) {
	file, err := filelock.OpenPath(path)
	if err != nil {
		return nil, err
	}
	return filelock.TryShared(file)
}

// LockFiles takes the lock to move the files of the board at path: it waits until no question has the board open.
// onWait may be nil. Take it once per process, a second LockFiles would wait for the first.
func LockFiles(ctx context.Context, path string, onWait func()) (*filelock.Lock, error) {
	file, err := filelock.OpenPath(path)
	if err != nil {
		return nil, err
	}
	return filelock.Acquire(ctx, file, onWait)
}
