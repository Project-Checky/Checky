package board

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/note"
)

const (
	problemExamples = 3
	// runningTooLong: no thinker works that long on one input set
	runningTooLong = time.Hour
)

// Check reads the board as a whole and returns one line for each broken rule, with a count and a few examples. The
// write gate checks each note when it comes in; this names every place where the tables no longer agree with each
// other, whatever the thinkers wrote (docs/adr/0311). No lines: the board is sound.
func (b *Board) Check(ctx context.Context, now time.Time) ([]string, error) {
	var problems []string
	err := b.View(ctx, func(r *Reader) error {
		var err error
		problems, err = check(ctx, r, now)
		return err
	})
	return problems, err
}

// inspection is what several rules of the check need.
type inspection struct {
	*Reader

	notes   map[string]noteFacts
	current []string // ids of the current notes, sorted
}

type noteFacts struct {
	id, run, attachment string
	level               int
}

func check(ctx context.Context, r *Reader, now time.Time) ([]string, error) {
	facts, err := collect(ctx, r.q, "notes", func(rows *sql.Rows, f *noteFacts) error {
		var attachment sql.Null[string]
		err := rows.Scan(&f.id, &f.level, &attachment, &f.run)
		f.attachment = attachment.V
		return err
	}, "SELECT id, level, attachment_hash, run_id FROM notes")
	if err != nil {
		return nil, err
	}
	current, err := r.CurrentNoteIDs(ctx)
	if err != nil {
		return nil, err
	}
	in := inspection{Reader: r, notes: make(map[string]noteFacts, len(facts)), current: current.sorted()}
	for _, f := range facts {
		in.notes[f.id] = f
	}
	var problems []string
	for _, rule := range []func(context.Context) ([]string, error){
		in.output, in.sources, in.relationTables, in.attachmentFiles, in.searchIndex, in.order,
		func(ctx context.Context) ([]string, error) { return in.unfinished(ctx, now) },
	} {
		found, err := rule(ctx)
		if err != nil {
			return nil, err
		}
		problems = append(problems, found...)
	}
	return problems, nil
}

// output: a current note is on the board, and the run of every note has a record.
func (in *inspection) output(ctx context.Context) ([]string, error) {
	gone := make(IDs)
	for _, id := range in.current {
		if _, found := in.notes[id]; !found {
			gone[id] = struct{}{}
		}
	}
	ids, err := texts(ctx, in.q, "runs", "SELECT id FROM runs")
	if err != nil {
		return nil, err
	}
	runs, lost := newIDs(ids), make(IDs)
	for id, f := range in.notes {
		if !runs.Has(f.run) {
			lost[id] = struct{}{}
		}
	}
	return append(problem("notes are the output of a current run but not on the board", gone),
		problem("notes name a run that has no record", lost)...), nil
}

// sources: both ends of every relation a current run states are notes, and every current note from E1 on has a source.
func (in *inspection) sources(ctx context.Context) ([]string, error) {
	runs, err := in.CurrentRunIDs(ctx)
	if err != nil {
		return nil, err
	}
	stated, err := collect(ctx, in.q, "relations", scanStatement, statementSQL)
	if err != nil {
		return nil, err
	}
	derived, dangling := make(IDs), make(IDs)
	for _, s := range stated {
		if !runs.Has(s.runID) {
			continue
		}
		_, fromNote := in.notes[s.Src]
		_, toNote := in.notes[s.Dst]
		switch {
		case !fromNote || !toNote:
			dangling[s.Src+" -> "+s.Dst] = struct{}{}
		case s.Type == note.DerivedFrom:
			derived[s.Src] = struct{}{}
		}
	}
	orphans := make(IDs)
	for _, id := range in.current {
		if f, found := in.notes[id]; found && f.level >= 1 && !derived.Has(id) {
			orphans[id] = struct{}{}
		}
	}
	return append(problem("relations of current runs point to a note that is not on the board", dangling),
		problem("current notes from E1 on have no derived_from relation", orphans)...), nil
}

// relationTables: a relation is stored once, and once per run that states it. Both tables hold the same relations.
func (in *inspection) relationTables(ctx context.Context) ([]string, error) {
	missing, err := in.places(ctx, "relations are stated by a run but missing in the relations table",
		"SELECT m.src || ' -> ' || m.dst FROM run_relations m LEFT JOIN relations r "+
			"ON m.src=r.src AND m.dst=r.dst AND m.type=r.type AND m.selector=r.selector WHERE r.src IS NULL")
	if err != nil {
		return nil, err
	}
	// No join here: SQLite would look the statements up by dst alone, and a note can be the target of thousands.
	unstated, err := in.places(ctx, "relations are stated by no run", "SELECT src || ' -> ' || dst FROM "+
		"(SELECT src, dst, type, selector FROM relations EXCEPT SELECT src, dst, type, selector FROM run_relations)")
	return append(missing, unstated...), err
}

func (in *inspection) attachmentFiles(context.Context) ([]string, error) {
	missing := make(IDs)
	for _, id := range in.current {
		hash := in.notes[id].attachment
		if hash == "" {
			continue
		}
		info, err := os.Stat(in.files.path(hash))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("find attachment: %w", err)
		}
		if err != nil || !info.Mode().IsRegular() {
			missing[id] = struct{}{}
		}
	}
	return problem("current notes have no attachment file", missing), nil
}

func (in *inspection) searchIndex(ctx context.Context) ([]string, error) {
	var indexed int
	if err := in.q.QueryRowContext(ctx, "SELECT COUNT(*) FROM notes_fts").Scan(&indexed); err != nil {
		return nil, fmt.Errorf("read search index: %w", err)
	}
	if indexed == len(in.notes) {
		return nil, nil
	}
	return []string{fmt.Sprintf("the search index holds %d notes, the board %d", indexed, len(in.notes))}, nil
}

func (in *inspection) order(ctx context.Context) ([]string, error) {
	return in.places(ctx, "thinkers have two runs with the same place in the order",
		"SELECT thinker || ' ' || frame_key FROM runs WHERE "+shown+" GROUP BY thinker, frame_key, seq HAVING COUNT(*) > 1")
}

func (in *inspection) unfinished(ctx context.Context, now time.Time) ([]string, error) {
	return in.places(ctx, "runs are still marked as running after more than an hour",
		"SELECT thinker || ' ' || frame_key || ' since ' || started_at FROM runs WHERE status='running' AND started_at<?",
		isotime.Format(now.Add(-runningTooLong)))
}

// places is a rule that one query checks: every row is a place where it is broken.
func (in *inspection) places(ctx context.Context, what, query string, args ...any) ([]string, error) {
	rows, err := texts(ctx, in.q, "the places where "+what, query, args...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return []string{describe(len(rows), what, newIDs(rows))}, nil
}

func problem(what string, places IDs) []string {
	if len(places) == 0 {
		return nil
	}
	return []string{describe(len(places), what, places)}
}

func describe(count int, what string, places IDs) string {
	examples := places.sorted()
	return fmt.Sprintf("%d %s, for example %s", count, what, strings.Join(examples[:min(len(examples), problemExamples)], ", "))
}
