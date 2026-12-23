package board

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/note"
)

// RelationQuery restricts which relations are read. The zero value means every relation a current run stated.
type RelationQuery struct {
	Type    note.RelationType // "": every type
	RunID   string            // what exactly this run stated, current or not: for the trace of a replaced note
	Models  string            // only what runs with this model identity stated
	History bool              // also what only replaced runs stated
}

// Outgoing returns the relations that start at a note, sorted.
func (r *Reader) Outgoing(ctx context.Context, noteID string, q RelationQuery) ([]note.Relation, error) {
	return r.relations(ctx, "m.src=?", noteID, q)
}

// Incoming returns the relations that lead to a note, sorted.
func (r *Reader) Incoming(ctx context.Context, noteID string, q RelationQuery) ([]note.Relation, error) {
	return r.relations(ctx, "m.dst=?", noteID, q)
}

// Relations returns the relations between all notes, sorted.
func (r *Reader) Relations(ctx context.Context, q RelationQuery) ([]note.Relation, error) {
	return r.relations(ctx, "", "", q)
}

// OutgoingOfRevision returns the relations of a replaced note: those its own run stated, and those other thinkers
// stated from it, for example the evidence a later thinker attached to a finding.
func (r *Reader) OutgoingOfRevision(ctx context.Context, n *note.Note) ([]note.Relation, error) {
	stated, err := collect(ctx, r.q, "relations of a replaced note", scanStatement,
		statementSQL+" JOIN runs ON runs.id=m.run_id WHERE m.src=? AND (m.run_id=? OR runs.thinker<>?)", n.ID, n.RunID, n.Thinker)
	return distinct(stated), err
}

// statement is a relation as one run stated it. The confidence is the one that run gave.
type statement struct {
	note.Relation

	runID string
	row   int64 // grows with every statement
}

const statementSQL = "SELECT m.src, m.dst, m.type, m.selector, m.confidence, m.run_id, m.rowid FROM run_relations m"

func scanStatement(rows *sql.Rows, s *statement) error {
	return rows.Scan(&s.Src, &s.Dst, &s.Type, &s.Selector, &s.Confidence, &s.runID, &s.row)
}

func (r *Reader) relations(ctx context.Context, end, noteID string, q RelationQuery) ([]note.Relation, error) {
	var conditions []string
	var args []any
	add := func(condition string, value any) {
		conditions = append(conditions, condition)
		args = append(args, value)
	}
	if end != "" {
		add(end, noteID)
	}
	if q.Type != "" {
		add("m.type=?", string(q.Type))
	}
	if q.RunID != "" {
		add("m.run_id=?", q.RunID)
	}
	if q.Models != "" {
		add("m.run_id IN (SELECT id FROM runs WHERE models=?)", q.Models)
	}
	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}

	if q.History && q.RunID == "" && q.Models == "" {
		// Every relation, whichever run stated it. A run that keeps a note states its relations again, so the rows per
		// run grow with every run: an answer kept by the runs of 150 later questions has 150 rows per relation. The
		// table relations holds each one once, with the confidence its last statement gave.
		return collect(ctx, r.q, "relations", func(rows *sql.Rows, rel *note.Relation) error {
			return rows.Scan(&rel.Src, &rel.Dst, &rel.Type, &rel.Selector, &rel.Confidence)
		}, "SELECT m.src, m.dst, m.type, m.selector, m.confidence FROM relations m"+where+" ORDER BY m.src, m.dst, m.type, m.selector", args...)
	}

	var current IDs // nil: whichever run stated it
	if !q.History && q.RunID == "" {
		var err error
		if current, err = r.CurrentRunIDs(ctx); err != nil {
			return nil, err
		}
	}
	stated, err := collect(ctx, r.q, "relations", scanStatement, statementSQL+where, args...)
	if err != nil {
		return nil, err
	}
	if current != nil {
		stated = slices.DeleteFunc(stated, func(s statement) bool { return !current.Has(s.runID) })
	}
	return distinct(stated), nil
}

// distinct sorts the relations and keeps the last statement of each.
func distinct(stated []statement) []note.Relation {
	slices.SortFunc(stated, func(a, b statement) int {
		return cmp.Or(compareRelations(a.Relation, b.Relation), cmp.Compare(a.row, b.row))
	})
	var out []note.Relation
	for _, s := range stated {
		if last := len(out) - 1; last >= 0 && compareRelations(out[last], s.Relation) == 0 {
			out[last] = s.Relation
			continue
		}
		out = append(out, s.Relation)
	}
	return out
}

func compareRelations(a, b note.Relation) int {
	return cmp.Or(strings.Compare(a.Src, b.Src), strings.Compare(a.Dst, b.Dst),
		cmp.Compare(a.Type, b.Type), strings.Compare(a.Selector, b.Selector))
}
