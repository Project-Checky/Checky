package logfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"github.com/Project-Checky/Checky/internal/filelock"
)

// rotating is a log file that moves to <name>.1 when it is full, and the older ones to .2, .3 and so on. Several
// processes write to it, for example the watcher and a question, so each line is written under a lock on the file
// itself, and a process follows when another one has moved it. It is not safe for concurrent use inside a process.
type rotating struct {
	path     string
	maxBytes int64
	keep     int
	file     *os.File
}

func openRotating(path string, maxBytes int64, keep int) (*rotating, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	r := &rotating{path: path, maxBytes: maxBytes, keep: keep}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *rotating) open() error {
	file, err := os.OpenFile(r.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	r.file = file
	return nil
}

// Write appends one line. A line is never split between two files.
func (r *rotating) Write(line []byte) (n int, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("write the log: %w", errors.Join(err, r.Close())) // the next line opens the file again
		}
	}()
	for {
		size, err := r.lock()
		if err != nil {
			return 0, err
		}
		if size == 0 || size+int64(len(line)) < r.maxBytes {
			break
		}
		// another process may fill the new file before this one has its lock, so its size is checked again
		if err := r.rotate(); err != nil {
			return 0, err
		}
	}
	if n, err = r.file.Write(line); err != nil {
		return n, err
	}
	return n, filelock.OnFile(r.file, unix.LOCK_UN)
}

// lock locks the file that has the name of the log now, and returns its size.
func (r *rotating) lock() (size int64, err error) {
	for {
		if r.file == nil {
			if err := r.open(); err != nil {
				return 0, err
			}
		}
		if err := filelock.OnFile(r.file, unix.LOCK_EX); err != nil {
			return 0, err
		}
		held, err := r.file.Stat()
		if err != nil {
			return 0, err
		}
		if named, err := os.Stat(r.path); err == nil && os.SameFile(held, named) {
			return held.Size(), nil
		}
		// another process moved the file while this one waited or slept
		if err := r.Close(); err != nil {
			return 0, err
		}
	}
}

// rotate moves the files on by one and closes the full one. The caller holds its lock.
func (r *rotating) rotate() error {
	for i := r.keep - 1; i >= 0; i-- {
		if err := os.Rename(r.numbered(i), r.numbered(i+1)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return r.Close()
}

func (r *rotating) numbered(i int) string {
	if i == 0 {
		return r.path
	}
	return fmt.Sprintf("%s.%d", r.path, i)
}

// Close closes the file and gives its lock back.
func (r *rotating) Close() error {
	if r.file == nil {
		return nil
	}
	file := r.file
	r.file = nil
	return file.Close()
}
