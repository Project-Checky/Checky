// Package board is the blackboard: one SQLite file per repository with notes, relations and runs.
//
// The board is append only. A correction is a new note with a supersedes relation. Large structures live as gzip
// files next to the database, named by their content hash.
//
// Several processes write one board: the watcher, a run or a review, and every question (docs/adr/0290). SQLite in
// WAL mode lets them read side by side and write one at a time, so a write never stays open across a model call:
// StartRun commits the row of a run before its thinker works, and FinishRun writes everything the run produced in
// one short transaction after the thinker is done.
//
// A board has three handles with the same read methods, see Reader. The Board itself sees the last committed
// state, the Reader of View one fixed state, and the Tx of Update its own uncommitted writes.
package board

import (
	"context"
	"database/sql"
	_ "embed" // the schema
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

//go:embed schema.sql
var schema string

// SchemaVersion changes with the layout of the tables and with the meaning of ids.
const SchemaVersion = 5

// busyTimeout is how long a write waits for the write of another process.
const busyTimeout = time.Minute

// OutdatedError says that another version of Checky wrote the board. Boards are rebuilt, not migrated.
type OutdatedError struct {
	Path string
}

func (e *OutdatedError) Error() string {
	return e.Path + " was written by an older version of Checky. Delete the file and its .att folder and run the analysis again."
}

// Board is an open board file. Its read methods may be used by several goroutines at once when these share one context:
// all reads go through one connection, and SQLite stops everything that runs on it when the context of one read ends.
//
// That connection is only for reading, whatever Update and View do meanwhile. So inside the function given
// to Update the Board does not show the writes of the transaction yet: read them from the Tx.
type Board struct {
	*Reader

	path string
	db   *sql.DB
	conn *sql.Conn // the connection of Reader. The cache of what is current belongs to it, see Reader.current
}

// Open opens the board at path for reading and writing. A file that does not exist is created with its folder.
func Open(ctx context.Context, path string) (*Board, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("open board: %w", err)
	}
	b, err := connect(ctx, path, url.Values{
		"_txlock": {"immediate"}, // a transaction that starts as a reader cannot always become a writer
		"_pragma": {busyPragma(), "synchronous(NORMAL)"},
	})
	if err != nil {
		return nil, err
	}
	if err := b.prepare(ctx); err != nil {
		return nil, errors.Join(err, b.Close())
	}
	return b, nil
}

// OpenReadOnly opens an existing board without writing to it or beside it.
func OpenReadOnly(ctx context.Context, path string) (*Board, error) {
	query := url.Values{"mode": {"ro"}, "_pragma": {busyPragma()}}
	if _, err := os.Stat(path + "-wal"); errors.Is(err, fs.ErrNotExist) {
		query.Set("immutable", "1") // no write-ahead log to read: SQLite then creates no files beside the board
	}
	b, err := connect(ctx, path, query)
	if err != nil {
		return nil, err
	}
	if _, err := b.checkSchema(ctx); err != nil {
		return nil, errors.Join(err, b.Close())
	}
	return b, nil
}

func busyPragma() string {
	return fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds())
}

func connect(ctx context.Context, path string, query url.Values) (*Board, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("open board: %w", err)
	}
	address := url.URL{Scheme: "file", Path: absolute, RawQuery: query.Encode()}
	db, err := sql.Open("sqlite", address.String())
	if err != nil {
		return nil, fmt.Errorf("open board %s: %w", path, err)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open board %s: %w", path, err), db.Close())
	}
	reader := &Reader{q: conn, live: true, files: newAttachments(AttachmentDir(path))}
	return &Board{Reader: reader, path: path, db: db, conn: conn}, nil
}

// checkSchema refuses a board of another version. It reports false for a file without tables.
func (b *Board) checkSchema(ctx context.Context) (exists bool, err error) {
	tables, err := texts(ctx, b.conn, "tables", "SELECT name FROM sqlite_master WHERE type='table'")
	if err != nil {
		return false, err
	}
	if !slices.Contains(tables, "notes") {
		return false, nil
	}
	var version string
	if slices.Contains(tables, "meta") {
		err := b.conn.QueryRowContext(ctx, "SELECT value FROM meta WHERE key='schema'").Scan(&version)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("read schema version: %w", err)
		}
	}
	if version != strconv.Itoa(SchemaVersion) {
		return false, &OutdatedError{Path: b.path}
	}
	return true, nil
}

// prepare makes the tables of a new board. An existing one needs no write, so opening it waits for nobody.
func (b *Board) prepare(ctx context.Context) error {
	exists, err := b.checkSchema(ctx)
	if err != nil || exists {
		return err
	}
	if err := b.useWAL(ctx); err != nil {
		return fmt.Errorf("create board %s: %w", b.path, err)
	}
	// in one transaction: another process that opens the board now sees all of it or nothing
	return b.Update(ctx, func(tx *Tx) error {
		if _, err := tx.tx.ExecContext(ctx, schema); err != nil {
			return fmt.Errorf("create board %s: %w", b.path, err)
		}
		_, err := tx.tx.ExecContext(ctx, "INSERT OR IGNORE INTO meta (key, value) VALUES ('schema', ?)", strconv.Itoa(SchemaVersion))
		if err != nil {
			return fmt.Errorf("create board %s: %w", b.path, err)
		}
		return nil
	})
}

// useWAL switches a new file to WAL mode. When several processes create one board at once, SQLite refuses the switch
// at once instead of waiting as for other locks, because two of them could wait for each other.
func (b *Board) useWAL(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, busyTimeout)
	defer cancel()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		_, err := b.conn.ExecContext(ctx, "PRAGMA journal_mode=WAL")
		var refused *sqlite.Error
		if !errors.As(err, &refused) || refused.Code()&0xff != sqlite3.SQLITE_BUSY { // the low byte is the primary code
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-ticker.C:
		}
	}
}

// Path returns the path the board was opened with.
func (b *Board) Path() string {
	return b.path
}

// AttachmentDir returns the folder with the attachments of the board at path.
func AttachmentDir(path string) string {
	name := filepath.Base(path)
	if ext := filepath.Ext(name); ext != name { // ".board" is a name, not an extension
		path = strings.TrimSuffix(path, ext)
	}
	return path + ".att"
}

// Close closes the board. The last process that closes it merges the write-ahead log into the file.
func (b *Board) Close() error {
	if err := errors.Join(b.conn.Close(), b.db.Close()); err != nil {
		return fmt.Errorf("close board: %w", err)
	}
	return nil
}

// Update runs fn in one write transaction. Other writers wait for its end, so a step that reads and then writes
// what depends on it belongs into one Update. An error of fn, or the end of ctx, takes everything back.
// Updates do not nest: the inner one would wait for the outer one until the busy timeout.
func (b *Board) Update(ctx context.Context, fn func(*Tx) error) error {
	tx, err := b.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin write: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // does nothing after a commit
	if err := fn(&Tx{Reader: b.within(tx), tx: tx}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// View runs fn on one state of the board, also while another process writes, as the export needs.
func (b *Board) View(ctx context.Context, fn func(*Reader) error) error {
	tx, err := b.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin read: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // nothing was written
	return fn(b.within(tx))
}

// within returns a reader inside a transaction that looks at the board as the Board itself does.
func (b *Board) within(tx *sql.Tx) *Reader {
	b.mu.Lock()
	defer b.mu.Unlock()
	return &Reader{q: tx, files: b.files, ahead: b.ahead}
}

// LookAhead makes this Board read as if these frames and thinkers were the recorded ones. The runner works that way
// during a round and records them when the round has ended, so every other reader sees the state of the last
// complete round until then (docs/adr/0316).
func (b *Board) LookAhead(frames, thinkers []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ahead = &analysis{frames: newIDs(frames), thinkers: newIDs(thinkers)}
	b.runs, b.notes = nil, nil
}
