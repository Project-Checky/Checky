// Package filelock takes advisory locks on files, shared by all Checky processes of a machine.
//
// The locks are flock locks: they end with the process that holds them, also after a crash. The lock file stays,
// because all processes must lock the same inode.
//
// Two locks belong to a board. run, export, review and every round of watch hold the board lock against each
// other. A question does not take it: it holds the open lock shared instead, so a rebuild or a restore never moves
// the files of a board it has open (docs/adr/0290).
package filelock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// pollInterval is the time between two tries for a lock another process holds. flock itself cannot be stopped by a
// context, so the wait asks again and again.
const pollInterval = 50 * time.Millisecond

// Lock is a held lock. Release it once.
type Lock struct {
	file *os.File
}

// Release gives the lock back.
func (l *Lock) Release() error {
	// Closing alone is not enough: a process that is started at this moment holds a copy of the descriptor until its
	// program is loaded, and the lock with it.
	if err := errors.Join(OnFile(l.file, unix.LOCK_UN), l.file.Close()); err != nil {
		return fmt.Errorf("release lock: %w", err)
	}
	return nil
}

// Acquire takes the exclusive lock on path and waits until it is free or ctx ends. onWait may be nil; it is called
// once when another process holds the lock. A second Acquire of the same path in one process waits for the first.
func Acquire(ctx context.Context, path string, onWait func()) (*Lock, error) {
	lock, err := Try(path)
	if lock != nil || err != nil {
		return lock, err
	}
	if onWait != nil {
		onWait()
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for lock %s: %w", path, context.Cause(ctx))
		case <-ticker.C:
			if lock, err := Try(path); lock != nil || err != nil {
				return lock, err
			}
		}
	}
}

// Try takes the exclusive lock on path without waiting. It returns nil and no error when another holds it.
func Try(path string) (*Lock, error) {
	return try(path, unix.LOCK_EX)
}

// TryShared takes the lock on path together with other shared holders, without waiting. It returns nil and no error
// when another holds it exclusively.
func TryShared(path string) (*Lock, error) {
	return try(path, unix.LOCK_SH)
}

func try(path string, how int) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, fmt.Errorf("lock: %w", err)
	}
	if err := OnFile(file, how|unix.LOCK_NB); err != nil {
		_ = file.Close() // nothing was written
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, nil
		}
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return &Lock{file: file}, nil
}

// OnFile applies flock to an open file, and again when a signal interrupts it. It is for the few files that are
// their own lock, such as the usage log.
func OnFile(file *os.File, how int) error {
	for {
		err := unix.Flock(int(file.Fd()), how)
		if !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}
