package filelock

import (
	"fmt"
	"path/filepath"
)

// BoardPath returns the lock file of a board: held by every command that writes the board or its export.
func BoardPath(board string) (string, error) {
	return beside(board, ".lock")
}

// OpenPath returns the lock file that says a board is open. A question holds it shared while the board is open,
// its close included: SQLite deletes the -wal and -shm files by name when the last connection closes, and files
// moved under it would lose those of the board that took their place. A command that moves the files of a board
// holds it exclusively.
func OpenPath(board string) (string, error) {
	return beside(board, ".open.lock")
}

// ExportPath returns the lock file of the export of one repository in a results folder.
func ExportPath(results, repo string) (string, error) {
	folder, err := resolve(results)
	if err != nil {
		return "", err
	}
	return filepath.Join(folder, "."+repo+".export.lock"), nil
}

func beside(board, suffix string) (string, error) {
	path, err := resolve(board)
	if err != nil {
		return "", err
	}
	return path + suffix, nil
}

// resolve returns the absolute path without symbolic links, so two names of one board share a lock. The file and
// folders above it need not exist yet.
func resolve(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", path, err)
	}
	missing := ""
	for existing := absolute; ; existing = filepath.Dir(existing) {
		if resolved, err := filepath.EvalSymlinks(existing); err == nil {
			return filepath.Join(resolved, missing), nil
		}
		if existing == filepath.Dir(existing) {
			return absolute, nil
		}
		missing = filepath.Join(filepath.Base(existing), missing)
	}
}
