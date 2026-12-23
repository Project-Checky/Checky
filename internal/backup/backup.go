// Package backup sets the board of a repository aside and puts it back.
//
// A rebuild starts from an empty board, and what it sets aside is the board file with its attachments: all notes,
// relations and run records. The clone, the GitHub cache, the review log and the usage log stay where they are. A
// restore puts such a board back in place and sets the current one aside, so it is a switch between two boards and loses
// nothing (docs/adr/0293).
package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/note"
)

// boardFile is the name of the database in a backup.
const boardFile = "board.sqlite"

// idPattern is the UTC time a board was set aside, with a number for a second one in the same second. An id becomes a
// folder name, so nothing else may pass.
var idPattern = regexp.MustCompile(`^\d{8}T\d{6}Z(-\d+)?$`)

// Backup is a board that was set aside.
type Backup struct {
	ID         string `json:"id"`
	SetAsideAt string `json:"set_aside_at"`
}

// UnusableError refuses a backup that is not there or that this version cannot read. Nothing was moved.
type UnusableError struct {
	reason string
	err    error
}

func (e *UnusableError) Error() string {
	if e.err == nil {
		return e.reason
	}
	return e.reason + ": " + e.err.Error()
}

// Unwrap returns why the board could not be read, nil when there is none.
func (e *UnusableError) Unwrap() error { return e.err }

// Store holds the backups of one repository.
type Store struct {
	repo   string
	folder string
	now    func() time.Time
}

// In returns the backups of a repository in the data folder.
func In(dataDir, repo string) *Store {
	return &Store{repo: repo, folder: filepath.Join(dataDir, "backup", repo), now: time.Now}
}

// List returns the backups, the oldest first.
func (s *Store) List() ([]Backup, error) {
	entries, err := os.ReadDir(s.folder) // sorted by name, which starts with the time
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("list the backups of %s: %w", s.repo, err)
	}
	var found []Backup
	for _, entry := range entries {
		if id := entry.Name(); s.holds(id) {
			found = append(found, Backup{ID: id, SetAsideAt: setAsideAt(id)})
		}
	}
	return found, nil
}

func (s *Store) holds(id string) bool {
	if !idPattern.MatchString(id) {
		return false
	}
	info, err := os.Stat(filepath.Join(s.folder, id, boardFile))
	return err == nil && info.Mode().IsRegular()
}

func setAsideAt(id string) string {
	return fmt.Sprintf("%s-%s-%sT%s:%s:%sZ", id[:4], id[4:6], id[6:8], id[9:11], id[11:13], id[13:15])
}

// SetAside moves the board at path into a new backup and returns its id, "" when there is no board. The caller holds the
// lock of the board. SetAside waits for the questions that have it open, and calls onWait once when it has to.
func (s *Store) SetAside(ctx context.Context, path string, onWait func()) (id string, err error) {
	lock, err := board.LockFiles(ctx, path, onWait)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, lock.Release()) }()
	return s.setAside(path)
}

func (s *Store) setAside(path string) (string, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	id, err := s.newFolder()
	if err != nil {
		return "", fmt.Errorf("set the board of %s aside: %w", s.repo, err)
	}
	for _, p := range parts(path) {
		if err := move(p.path, filepath.Join(s.folder, id, p.name)); err != nil {
			return "", fmt.Errorf("set the board of %s aside: %w", s.repo, err)
		}
	}
	return id, nil
}

// newFolder creates the folder of a backup that starts now.
func (s *Store) newFolder() (id string, err error) {
	if err := os.MkdirAll(s.folder, 0o755); err != nil {
		return "", err
	}
	second := s.now().UTC().Format("20060102T150405Z")
	id = second
	for n := 2; ; n++ {
		err := os.Mkdir(filepath.Join(s.folder, id), 0o755)
		if !errors.Is(err, fs.ErrExist) {
			return id, err
		}
		id = fmt.Sprintf("%s-%d", second, n)
	}
}

// Restore puts a backup in the place of the board at path and sets the current board aside. It returns the id of that
// new backup, "" when there was no board. The error is an *UnusableError when the backup is refused. The caller holds
// the lock of the board. Restore waits for the questions that have it open, and calls onWait once when it has to.
func (s *Store) Restore(ctx context.Context, path, id string, onWait func()) (aside string, err error) {
	if !s.holds(id) {
		return "", &UnusableError{reason: fmt.Sprintf("no backup %s of %s", id, s.repo)}
	}
	source := filepath.Join(s.folder, id)
	if err := readable(ctx, filepath.Join(source, boardFile)); err != nil { // before anything moves
		return "", &UnusableError{reason: fmt.Sprintf("backup %s cannot be read by this version", id), err: err}
	}
	lock, err := board.LockFiles(ctx, path, onWait)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, lock.Release()) }()

	if aside, err = s.setAside(path); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return aside, fmt.Errorf("restore backup %s: %w", id, err)
	}
	for _, p := range parts(path) {
		if err := move(filepath.Join(source, p.name), p.path); err != nil {
			return aside, fmt.Errorf("restore backup %s: %w", id, err)
		}
	}
	_ = os.RemoveAll(source) // an empty folder that stays is no backup
	return aside, nil
}

func readable(ctx context.Context, path string) (err error) {
	b, err := board.OpenReadOnly(ctx, path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, b.Close()) }()
	var frames []note.Frame
	_, err = b.Meta(ctx, board.MetaFrames, &frames)
	return err
}

// part is a file or folder of a board and the name it has in a backup.
type part struct {
	path, name string
}

// parts returns the database, its write-ahead files and the attachments of the board at path.
func parts(path string) []part {
	return []part{
		{path, boardFile}, {path + "-wal", boardFile + "-wal"}, {path + "-shm", boardFile + "-shm"},
		{board.AttachmentDir(path), "board.att"},
	}
}
