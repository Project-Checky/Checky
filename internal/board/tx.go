package board

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/note"
)

// Tx is a write transaction, see Board.Update. Its read methods see what it wrote. It belongs to one goroutine.
type Tx struct {
	*Reader

	tx *sql.Tx
}

// exec runs one statement and forgets what was computed from the state before it.
func (tx *Tx) exec(ctx context.Context, query string, args ...any) error {
	tx.forget()
	_, err := tx.tx.ExecContext(ctx, query, args...)
	return err
}

// SetMeta stores value as JSON under key, see Reader.Meta.
func (tx *Tx) SetMeta(ctx context.Context, key string, value any) error {
	data, err := canon.Marshal(value)
	if err == nil {
		err = tx.exec(ctx, "INSERT OR REPLACE INTO meta (key, value) VALUES (?, ?)", key, string(data))
	}
	if err != nil {
		return fmt.Errorf("write %s of the board: %w", key, err)
	}
	return nil
}

// SetMeta is Tx.SetMeta in a transaction of its own.
func (b *Board) SetMeta(ctx context.Context, key string, value any) error {
	return b.Update(ctx, func(tx *Tx) error { return tx.SetMeta(ctx, key, value) })
}

// StartRun records a run as running.
//
// A retry of a failed, skipped or partial run starts clean. The earlier attempt stays as its own row, because its
// tokens and cost were spent. A partial attempt wrote notes and relations: they move along with its row, so its
// output stays current and can be kept while the retry runs.
func (tx *Tx) StartRun(ctx context.Context, run RunStart) error {
	if err := tx.startRun(ctx, run); err != nil {
		return fmt.Errorf("start run %s of %s: %w", run.ID, run.Thinker, err)
	}
	return nil
}

func (tx *Tx) startRun(ctx context.Context, run RunStart) error {
	seq, err := tx.nextSeq(ctx)
	if err != nil {
		return err
	}
	frame, err := canon.Marshal(run.Frame)
	if err != nil {
		return err
	}
	if err := tx.setAside(ctx, run.ID); err != nil {
		return err
	}
	return tx.exec(ctx, "INSERT INTO runs (id, thinker, version, type, frame, frame_key, input_hash, input_count, "+
		"status, started_at, seq, models) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		run.ID, run.Thinker, run.Version, run.Type, string(frame), run.Frame.Key, run.InputHash, run.InputCount,
		string(Running), run.StartedAt, seq, nullable(run.Models))
}

// setAside gives an earlier attempt of the run an id of its own.
func (tx *Tx) setAside(ctx context.Context, runID string) error {
	var seq int
	err := tx.tx.QueryRowContext(ctx, "SELECT seq FROM runs WHERE id=?", runID).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	attempt := fmt.Sprintf("%s~%d", runID, seq)
	for _, update := range []string{
		"UPDATE run_relations SET run_id=? WHERE run_id=?",
		"UPDATE notes SET run_id=? WHERE run_id=?",
		"UPDATE runs SET id=? WHERE id=?",
	} {
		if err := tx.exec(ctx, update, attempt, runID); err != nil {
			return err
		}
	}
	return nil
}

// StartRun is Tx.StartRun in a transaction of its own, so no write stays open while the thinker works.
func (b *Board) StartRun(ctx context.Context, run RunStart) error {
	return b.Update(ctx, func(tx *Tx) error { return tx.StartRun(ctx, run) })
}

func (tx *Tx) nextSeq(ctx context.Context) (int, error) {
	var seq int
	err := tx.tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq), 0) + 1 FROM runs").Scan(&seq)
	return seq, err
}

// SelectRun makes an earlier completed run the current one of its thinker and frame again.
func (b *Board) SelectRun(ctx context.Context, runID string) error {
	err := b.Update(ctx, func(tx *Tx) error {
		seq, err := tx.nextSeq(ctx)
		if err != nil {
			return err
		}
		return tx.exec(ctx, "UPDATE runs SET seq=? WHERE id=?", seq, runID)
	})
	if err != nil {
		return fmt.Errorf("select run %s: %w", runID, err)
	}
	return nil
}

// RunResult is everything a finished run leaves on the board. Only a done or partial run has output.
type RunResult struct {
	RunID        string
	Status       RunStatus
	FinishedAt   string
	InputTokens  int
	OutputTokens int
	CostUSD      float64
	Model        string // the models that answered, "": none
	Error        string // "": none

	Notes       []*note.Note      // accepted by the gate
	Attachments map[string][]byte // of the notes: the hash and the canonical JSON, see note.HashAttachment
	Relations   []note.Relation
	Kept        []string // ids of earlier notes that stay in the output, with the relations stated to and from them
	Rejected    []note.Rejection

	// FindingCap is the cap of findings per detector that a run of a thinker with findings worked with, else nil. See
	// Reader.FindingCaps.
	FindingCap *int
}

// FinishRun writes the result of a run: its notes, relations and attachments, and the end of its record.
func (tx *Tx) FinishRun(ctx context.Context, result RunResult) error {
	if err := tx.finishRun(ctx, &result); err != nil {
		return fmt.Errorf("finish run %s: %w", result.RunID, err)
	}
	return nil
}

// FinishRun is Tx.FinishRun in a transaction of its own: a reader sees all of the output or nothing. The attachments
// are written before the transaction starts, so it holds the board only for a moment.
func (b *Board) FinishRun(ctx context.Context, result RunResult) error {
	if err := b.files.putAll(result.Attachments); err != nil {
		return fmt.Errorf("finish run %s: %w", result.RunID, err)
	}
	return b.Update(ctx, func(tx *Tx) error { return tx.FinishRun(ctx, result) })
}

func (tx *Tx) finishRun(ctx context.Context, result *RunResult) error {
	if !result.Status.Shown() && (len(result.Notes) > 0 || len(result.Relations) > 0 || len(result.Kept) > 0) {
		return fmt.Errorf("a run that is %s has no output", result.Status)
	}
	if err := tx.files.putAll(result.Attachments); err != nil {
		return err
	}
	var thinker, frameKey string
	if err := tx.tx.QueryRowContext(ctx, "SELECT thinker, frame_key FROM runs WHERE id=?", result.RunID).Scan(&thinker, &frameKey); err != nil {
		return fmt.Errorf("find its record: %w", err)
	}
	if err := tx.insertNotes(ctx, result.Notes); err != nil {
		return err
	}
	if err := tx.insertRelations(ctx, result.Relations, result.RunID); err != nil {
		return err
	}
	if err := tx.carryRelations(ctx, result.Kept, thinker, frameKey, result.RunID); err != nil {
		return err
	}
	output := slices.Clone(result.Kept)
	for _, n := range result.Notes {
		output = append(output, n.ID)
	}
	slices.Sort(output)
	outputIDs, err := canon.Marshal(slices.Compact(output))
	if err != nil {
		return err
	}
	rejected, err := canon.Marshal(result.Rejected)
	if err != nil {
		return err
	}
	err = tx.exec(ctx, "UPDATE runs SET status=?, finished_at=?, input_tokens=?, output_tokens=?, cost_usd=?, model=?, output_ids=?, "+
		"rejected=?, error=? WHERE id=?", string(result.Status), nullable(result.FinishedAt), result.InputTokens, result.OutputTokens,
		result.CostUSD, nullable(result.Model), string(outputIDs), string(rejected), nullable(result.Error), result.RunID)
	if err != nil || result.FindingCap == nil {
		return err
	}
	return tx.recordCap(ctx, result.RunID, *result.FindingCap)
}

// insertNotes appends notes. One whose content is on the board already stays as it is, with the run that wrote it.
func (tx *Tx) insertNotes(ctx context.Context, notes []*note.Note) error {
	if len(notes) == 0 {
		return nil
	}
	tx.forget()
	insertNote, err := tx.tx.PrepareContext(ctx, "INSERT OR IGNORE INTO notes ("+noteColumns+
		") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)")
	if err != nil {
		return err
	}
	insertSubject, err := tx.tx.PrepareContext(ctx, "INSERT OR IGNORE INTO note_subjects (note_id, type, ref) VALUES (?, ?, ?)")
	if err != nil {
		return err
	}
	insertWords, err := tx.tx.PrepareContext(ctx, "INSERT INTO notes_fts (id, kind, summary) VALUES (?, ?, ?)")
	if err != nil {
		return err
	}
	for _, n := range notes {
		row, err := noteRow(n)
		if err != nil {
			return err
		}
		inserted, err := insertNote.ExecContext(ctx, row...)
		if err != nil {
			return fmt.Errorf("note %s: %w", n.ID, err)
		}
		if count, err := inserted.RowsAffected(); err != nil || count == 0 {
			if err != nil {
				return err
			}
			continue
		}
		for _, subject := range n.Subjects {
			if _, err := insertSubject.ExecContext(ctx, n.ID, subject.Type, subject.Ref); err != nil {
				return fmt.Errorf("subject of note %s: %w", n.ID, err)
			}
		}
		if _, err := insertWords.ExecContext(ctx, n.ID, n.Kind, n.Summary); err != nil {
			return fmt.Errorf("words of note %s: %w", n.ID, err)
		}
	}
	return nil
}

// noteRow returns the values of a note in the order of noteColumns.
func noteRow(n *note.Note) ([]any, error) {
	subjects, err := canon.Marshal(n.Subjects)
	if err != nil {
		return nil, fmt.Errorf("subjects of note %s: %w", n.ID, err)
	}
	locator := ""
	if n.Locator != nil {
		data, err := canon.Marshal(n.Locator)
		if err != nil {
			return nil, fmt.Errorf("locator of note %s: %w", n.ID, err)
		}
		locator = string(data)
	}
	return []any{
		n.ID, n.Kind, n.SchemaVersion, n.Level, n.Summary, string(subjects), string(n.TimeModel), n.ValidFrom, nullable(n.ValidTo),
		n.RecordedAt, string(n.Status), n.Confidence, string(n.Payload), nullable(locator), nullable(n.FindingKey),
		nullable(n.Attachment), n.Frame, n.RunID, n.Thinker,
	}, nil
}

// insertRelations stores each relation once, and once more for the run that states it. So the relations of a run stay
// complete when another run states some of them too, and come back whole when the run is selected again.
func (tx *Tx) insertRelations(ctx context.Context, relations []note.Relation, runID string) error {
	if len(relations) == 0 {
		return nil
	}
	tx.forget()
	insertRelation, err := tx.tx.PrepareContext(ctx, "INSERT INTO relations (src, dst, type, selector, confidence, run_id) "+
		"VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(src, dst, type, selector) DO UPDATE SET confidence=excluded.confidence")
	if err != nil {
		return err
	}
	insertStatement, err := tx.tx.PrepareContext(ctx, "INSERT OR REPLACE INTO run_relations (src, dst, type, selector, confidence, run_id) "+
		"VALUES (?, ?, ?, ?, ?, ?)")
	if err != nil {
		return err
	}
	for _, rel := range relations {
		for _, insert := range []*sql.Stmt{insertRelation, insertStatement} {
			if _, err := insert.ExecContext(ctx, rel.Src, rel.Dst, string(rel.Type), rel.Selector, rel.Confidence, runID); err != nil {
				return fmt.Errorf("relation %s -> %s: %w", rel.Src, rel.Dst, err)
			}
		}
	}
	return nil
}

// carryRelations gives a run the relations that an earlier run of its thinker stated to or from the notes it keeps.
//
// The source is the last completed run of the thinker and frame that held the note. That is the run before this one,
// or an older one when the thinker found the note in the history.
func (tx *Tx) carryRelations(ctx context.Context, kept []string, thinker, frameKey, toRun string) error {
	if len(kept) == 0 {
		return nil
	}
	earlier, err := texts(ctx, tx.tx, "earlier runs", "SELECT id FROM runs WHERE thinker=? AND frame_key=? AND "+shown+
		" AND id<>? ORDER BY seq DESC", thinker, frameKey, toRun)
	if err != nil {
		return err
	}
	left := newIDs(kept)
	for _, run := range earlier {
		output, err := queryOutput(ctx, tx.tx, newIDs([]string{run}))
		if err != nil {
			return err
		}
		held := slices.DeleteFunc(left.sorted(), func(id string) bool { return !output.Has(id) })
		for chunk := range slices.Chunk(held, chunkSize) {
			from, ids := in("src", chunk)
			to, _ := in("dst", chunk)
			err := tx.exec(ctx, "INSERT OR IGNORE INTO run_relations (run_id, src, dst, type, selector, confidence) "+
				"SELECT ?, src, dst, type, selector, confidence FROM run_relations WHERE run_id=? AND ("+from+" OR "+to+")",
				slices.Concat([]any{toRun, run}, ids, ids)...)
			if err != nil {
				return fmt.Errorf("relations of kept notes: %w", err)
			}
		}
		for _, id := range held {
			delete(left, id)
		}
		if len(left) == 0 {
			break
		}
	}
	return nil
}

// nullable stores a text that is not set as NULL.
func nullable(text string) sql.Null[string] {
	return sql.Null[string]{V: text, Valid: text != ""}
}
