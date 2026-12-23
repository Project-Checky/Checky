package board

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Project-Checky/Checky/internal/note"
)

const noteColumns = "id, kind, schema_version, level, summary, subject, time_model, valid_from, valid_to, " +
	"recorded_at, status, confidence, payload, locator, finding_key, attachment_hash, frame, run_id, thinker"

func scanNote(rows *sql.Rows, into **note.Note) error {
	n := new(note.Note)
	*into = n
	var subjects string
	var validTo, locator, findingKey, attachment sql.Null[string]
	err := rows.Scan(&n.ID, &n.Kind, &n.SchemaVersion, &n.Level, &n.Summary, &subjects, &n.TimeModel, &n.ValidFrom, &validTo,
		&n.RecordedAt, &n.Status, &n.Confidence, (*[]byte)(&n.Payload), &locator, &findingKey, &attachment, &n.Frame, &n.RunID, &n.Thinker)
	if err != nil {
		return err
	}
	n.ValidTo, n.FindingKey, n.Attachment = validTo.V, findingKey.V, attachment.V
	if err := json.Unmarshal([]byte(subjects), &n.Subjects); err != nil {
		return fmt.Errorf("subjects of %s: %w", n.ID, err)
	}
	if locator.Valid {
		if err := json.Unmarshal([]byte(locator.V), &n.Locator); err != nil {
			return fmt.Errorf("locator of %s: %w", n.ID, err)
		}
	}
	return nil
}

// Query says which notes to read. The zero value means every current note.
type Query struct {
	Kind      string
	Frames    []string      // keys of frames. nil: every frame. Empty but not nil: none
	Subject   *note.Subject // only notes about it
	ValidFrom string        // only notes whose own valid_from is not earlier
	ValidTo   string        // only notes whose own valid_from is not later
	History   bool          // also notes that are no longer current
}

func (q *Query) where() (condition string, args []any) {
	var conditions []string
	add := func(condition string, values ...any) {
		conditions = append(conditions, condition)
		args = append(args, values...)
	}
	if q.Kind != "" {
		add("n.kind=?", q.Kind)
	}
	if q.Frames != nil {
		condition, values := in("n.frame", q.Frames)
		add(condition, values...)
	}
	if q.Subject != nil {
		add("n.id IN (SELECT note_id FROM note_subjects WHERE type=? AND ref=?)", q.Subject.Type, q.Subject.Ref)
	}
	if q.ValidFrom != "" {
		add("n.valid_from>=?", q.ValidFrom)
	}
	if q.ValidTo != "" {
		add("n.valid_from<=?", q.ValidTo)
	}
	if len(conditions) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

// Notes returns the notes that match q, sorted by id.
func (r *Reader) Notes(ctx context.Context, q Query) ([]*note.Note, error) {
	where, args := q.where()
	if q.History {
		return collect(ctx, r.q, "notes", scanNote, "SELECT "+noteColumns+" FROM notes n"+where+" ORDER BY id", args...)
	}
	ids, err := r.matching(ctx, where, args)
	if err != nil {
		return nil, err
	}
	return r.GetMany(ctx, ids)
}

// NoteIDs returns the ids of the current notes that Notes gives for a kind and frames, without reading the notes.
func (r *Reader) NoteIDs(ctx context.Context, kind string, frames []string) ([]string, error) {
	q := Query{Kind: kind, Frames: frames}
	where, args := q.where()
	return r.matching(ctx, where, args)
}

func (r *Reader) matching(ctx context.Context, where string, args []any) ([]string, error) {
	current, err := r.CurrentNoteIDs(ctx)
	if err != nil {
		return nil, err
	}
	ids, err := texts(ctx, r.q, "ids of notes", "SELECT n.id FROM notes n"+where+" ORDER BY n.id", args...)
	return slices.DeleteFunc(ids, func(id string) bool { return !current.Has(id) }), err
}

// NoteKey is a note as the runner sees it when it decides what a run reads.
type NoteKey struct {
	ID        string
	ValidFrom string
	Key       string // "": the note has none
}

// KeysByPayload returns the current notes of a kind and frames, sorted by id, with the text in one field of the
// payload as key. It does not decode the notes.
func (r *Reader) KeysByPayload(ctx context.Context, kind string, frames []string, field string) ([]NoteKey, error) {
	return r.keys(ctx, kind, frames, "SELECT n.id, n.valid_from, json_extract(n.payload, ?) FROM notes n", "$."+field)
}

// KeysBySubject is KeysByPayload with the ref of a subject as key. A note has one row for each subject of that type,
// and one row without a key when it has none.
func (r *Reader) KeysBySubject(ctx context.Context, kind string, frames []string, subjectType string) ([]NoteKey, error) {
	return r.keys(ctx, kind, frames, "SELECT n.id, n.valid_from, s.ref FROM notes n LEFT JOIN note_subjects s "+
		"ON s.note_id = n.id AND s.type = ?", subjectType)
}

func (r *Reader) keys(ctx context.Context, kind string, frames []string, query, arg string) ([]NoteKey, error) {
	current, err := r.CurrentNoteIDs(ctx)
	if err != nil {
		return nil, err
	}
	q := Query{Kind: kind, Frames: frames}
	where, args := q.where()
	keys, err := collect(ctx, r.q, "keys of notes", func(rows *sql.Rows, k *NoteKey) error {
		var key sql.Null[string]
		err := rows.Scan(&k.ID, &k.ValidFrom, &key)
		k.Key = key.V
		return err
	}, query+where+" ORDER BY n.id, 3", append([]any{arg}, args...)...)
	return slices.DeleteFunc(keys, func(k NoteKey) bool { return !current.Has(k.ID) }), err
}

// Has reports whether a note is on the board, current or not.
func (r *Reader) Has(ctx context.Context, id string) (bool, error) {
	found, err := exists(ctx, r.q, "SELECT 1 FROM notes WHERE id=?", id)
	if err != nil {
		return false, fmt.Errorf("find note %s: %w", id, err)
	}
	return found, nil
}

// Get returns a note, current or not, or nil when it is not on the board.
func (r *Reader) Get(ctx context.Context, id string) (*note.Note, error) {
	found, err := r.GetMany(ctx, []string{id})
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

// GetMany returns the notes with these ids that are on the board, current or not, sorted by id.
func (r *Reader) GetMany(ctx context.Context, ids []string) ([]*note.Note, error) {
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	out := make([]*note.Note, 0, len(ids))
	for chunk := range slices.Chunk(ids, chunkSize) {
		condition, args := in("id", chunk)
		found, err := collect(ctx, r.q, "notes", scanNote, "SELECT "+noteColumns+" FROM notes WHERE "+condition+" ORDER BY id", args...)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return out, nil
}

// Search looks for the words of text in the summaries of the current notes and returns up to limit notes, the best
// match first. Without kinds it searches all of them.
func (r *Reader) Search(ctx context.Context, text string, limit int, kinds ...string) ([]*note.Note, error) {
	words := searchWords(text)
	if len(words) == 0 || limit <= 0 {
		return nil, nil
	}
	current, err := r.CurrentNoteIDs(ctx)
	if err != nil {
		return nil, err
	}
	// The index holds the kind of each note, so SQLite ranks only the wanted ones. That does not change a rank: bm25
	// counts over the whole index. The limit applies after the filter for current notes, so it is not in the query.
	query, args := "SELECT id FROM notes_fts WHERE notes_fts MATCH ?", []any{`"` + strings.Join(words, `" OR "`) + `"`}
	if len(kinds) > 0 {
		condition, values := in("kind", kinds)
		query += " AND " + condition
		args = append(args, values...)
	}
	ids, err := texts(ctx, r.q, "search index", query+" ORDER BY bm25(notes_fts), id", args...)
	if err != nil {
		return nil, err
	}
	ids = slices.DeleteFunc(ids, func(id string) bool { return !current.Has(id) })
	ids = ids[:min(len(ids), limit)]
	place := make(map[string]int, len(ids))
	for i, id := range ids {
		place[id] = i
	}
	found, err := r.GetMany(ctx, ids)
	slices.SortFunc(found, func(a, b *note.Note) int { return cmp.Compare(place[a.ID], place[b.ID]) })
	return found, err
}

// searchWords splits text into runs of letters and digits and drops single characters.
func searchWords(text string) []string {
	words := strings.FieldsFunc(text, func(c rune) bool { return !unicode.IsLetter(c) && !unicode.IsNumber(c) })
	return slices.DeleteFunc(words, func(word string) bool { return utf8.RuneCountInString(word) < 2 })
}

// CountsByKind returns how many current notes each kind has. A kind without one is not in the map.
func (r *Reader) CountsByKind(ctx context.Context) (map[string]int, error) {
	current, err := r.CurrentNoteIDs(ctx)
	if err != nil {
		return nil, err
	}
	type row struct{ id, kind string }
	rows, err := collect(ctx, r.q, "kinds of notes", func(rows *sql.Rows, x *row) error { return rows.Scan(&x.id, &x.kind) }, "SELECT id, kind FROM notes")
	counts := make(map[string]int)
	for _, x := range rows {
		if current.Has(x.id) {
			counts[x.kind]++
		}
	}
	return counts, err
}
