package board

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Project-Checky/Checky/internal/note"
)

// Keys of the values a board keeps beside the notes, see Reader.Meta.
const (
	MetaRepo     = "repo"     // name of the repository
	MetaFrames   = "frames"   // []note.Frame of the last complete analysis
	MetaThinkers = "thinkers" // []string, the thinkers of the last complete analysis
	MetaRounds   = "rounds"
	metaLimits   = "limits"
)

// chunkSize keeps a list of ids in one statement far below the limit of SQLite for variables.
const chunkSize = 500

// Reader reads a board. Whoever only reads takes this or a small interface of its methods. By default it gives what
// is current: the output of the last done or partial run of each thinker and frame, for the frames and thinkers of
// the last complete analysis.
type Reader struct {
	q     querier
	files *attachments
	live  bool // the board can change between two reads

	mu      sync.Mutex
	ahead   *analysis // nil: the recorded analysis
	version int64     // the state of the board that runs and notes were computed from
	runs    IDs       // nil: not computed
	notes   IDs
}

// analysis holds the frames and thinkers whose runs count. A nil set does not restrict.
type analysis struct {
	frames, thinkers IDs
}

// IDs is a set of ids.
type IDs map[string]struct{}

// Has reports whether id is in the set.
func (s IDs) Has(id string) bool {
	_, found := s[id]
	return found
}

func newIDs(ids []string) IDs {
	set := make(IDs, len(ids))
	set.add(ids)
	return set
}

func (s IDs) add(ids []string) {
	for _, id := range ids {
		s[id] = struct{}{}
	}
}

// querier is what a connection and a transaction have in common for reading.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// collect reads all rows before it returns, so no statement stays open. what names the rows in an error.
func collect[T any](ctx context.Context, q querier, what string, scan func(*sql.Rows, *T) error, query string, args ...any) (_ []T, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("read %s: %w", what, err)
		}
	}()
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	var out []T
	for rows.Next() {
		var item T
		if err := scan(rows, &item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// texts reads the single text column of a query.
func texts(ctx context.Context, q querier, what, query string, args ...any) ([]string, error) {
	return collect(ctx, q, what, func(rows *sql.Rows, text *string) error { return rows.Scan(text) }, query, args...)
}

func exists(ctx context.Context, q querier, query string, args ...any) (bool, error) {
	var one int
	err := q.QueryRowContext(ctx, query, args...).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// in returns "column IN (?,?)" and its arguments. An empty list matches nothing.
func in[T any](column string, values []T) (condition string, args []any) {
	args = make([]any, len(values))
	for i, value := range values {
		args[i] = value
	}
	return column + " IN (" + strings.TrimSuffix(strings.Repeat("?,", len(values)), ",") + ")", args
}

// Meta reads the value stored under key into the variable that into points to. It reports false, and leaves the
// variable as it is, when there is none.
func (r *Reader) Meta(ctx context.Context, key string, into any) (bool, error) {
	var text string
	err := r.q.QueryRowContext(ctx, "SELECT value FROM meta WHERE key=?", key).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s of the board: %w", key, err)
	}
	if err := json.Unmarshal([]byte(text), into); err != nil {
		return false, fmt.Errorf("read %s of the board: %w", key, err)
	}
	return true, nil
}

// CurrentRunIDs returns the last done or partial run of each thinker and frame. Their output is what a view shows.
// The set is shared: do not change it.
func (r *Reader) CurrentRunIDs(ctx context.Context) (IDs, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.currentRuns(ctx)
}

// CurrentNoteIDs returns the output of the current runs. The set is shared: do not change it.
func (r *Reader) CurrentNoteIDs(ctx context.Context) (IDs, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	runs, err := r.currentRuns(ctx) // drops a stale cache first
	if err != nil {
		return nil, err
	}
	if r.notes == nil {
		if r.notes, err = queryOutput(ctx, r.q, runs); err != nil {
			return nil, err
		}
	}
	return r.notes, nil
}

// IsCurrent reports whether a note is the output of a current run.
func (r *Reader) IsCurrent(ctx context.Context, noteID string) (bool, error) {
	current, err := r.CurrentNoteIDs(ctx)
	return current.Has(noteID), err
}

// forget drops what was computed from an earlier state of the board.
func (r *Reader) forget() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.runs, r.notes = nil, nil
}

// currentRuns needs r.mu. What is current is computed once per state of the board, and no writer has to say that the
// board changed: data_version moves when another connection commits, and the connection of a Board never writes.
func (r *Reader) currentRuns(ctx context.Context) (IDs, error) {
	if r.live {
		var version int64
		if err := r.q.QueryRowContext(ctx, "PRAGMA data_version").Scan(&version); err != nil {
			return nil, fmt.Errorf("read state of the board: %w", err)
		}
		if version != r.version {
			r.version, r.runs, r.notes = version, nil, nil
		}
	}
	if r.runs == nil {
		runs, err := r.queryCurrentRuns(ctx)
		if err != nil {
			return nil, err
		}
		r.runs = runs
	}
	return r.runs, nil
}

// queryCurrentRuns counts only frames and thinkers of the last analysis. The run of an old head, of a snapshot that
// is no longer configured, or of a thinker that is gone stays on the board as history.
func (r *Reader) queryCurrentRuns(ctx context.Context) (IDs, error) {
	counted := r.ahead
	if counted == nil {
		var err error
		if counted, err = r.recordedAnalysis(ctx); err != nil {
			return nil, err
		}
	}
	type run struct{ id, thinker, frame string }
	last, err := collect(ctx, r.q, "current runs", func(rows *sql.Rows, x *run) error {
		return rows.Scan(&x.id, &x.thinker, &x.frame)
	}, "SELECT id, thinker, frame_key FROM runs r WHERE "+shown+" AND seq = (SELECT MAX(seq) FROM runs r2 "+
		"WHERE r2.thinker=r.thinker AND r2.frame_key=r.frame_key AND r2."+shown+")")
	if err != nil {
		return nil, err
	}
	current := make(IDs, len(last))
	for _, x := range last {
		if (counted.frames == nil || counted.frames.Has(x.frame)) && (counted.thinkers == nil || counted.thinkers.Has(x.thinker)) {
			current[x.id] = struct{}{}
		}
	}
	return current, nil
}

func (r *Reader) recordedAnalysis(ctx context.Context) (*analysis, error) {
	var frames []note.Frame
	var thinkers []string
	if _, err := r.Meta(ctx, MetaFrames, &frames); err != nil {
		return nil, err
	}
	if _, err := r.Meta(ctx, MetaThinkers, &thinkers); err != nil {
		return nil, err
	}
	var recorded analysis
	if len(frames) > 0 {
		recorded.frames = make(IDs, len(frames))
		for _, frame := range frames {
			recorded.frames[frame.Key] = struct{}{}
		}
	}
	if len(thinkers) > 0 {
		recorded.thinkers = newIDs(thinkers)
	}
	return &recorded, nil
}

// queryOutput returns the ids of the notes that the runs wrote or kept.
func queryOutput(ctx context.Context, q querier, runs IDs) (IDs, error) {
	out := make(IDs)
	for chunk := range slices.Chunk(runs.sorted(), chunkSize) {
		condition, args := in("id", chunk)
		lists, err := texts(ctx, q, "output of the current runs", "SELECT output_ids FROM runs WHERE "+condition, args...)
		if err != nil {
			return nil, err
		}
		for _, list := range lists {
			ids, err := decode[[]string](list)
			if err != nil {
				return nil, fmt.Errorf("read output of the current runs: %w", err)
			}
			out.add(ids)
		}
	}
	return out, nil
}

func (s IDs) sorted() []string {
	ids := make([]string, 0, len(s))
	for id := range s {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func decode[T any](text string) (T, error) {
	var value T
	err := json.Unmarshal([]byte(text), &value)
	return value, err
}
