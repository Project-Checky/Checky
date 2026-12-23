package board_test

import (
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
)

const startedAt = "2026-11-28T10:00:00Z"

func newBoard(t *testing.T) *board.Board {
	t.Helper()
	return openBoard(t, filepath.Join(t.TempDir(), "board.sqlite"))
}

func openBoard(t *testing.T, path string) *board.Board {
	t.Helper()
	b := must(board.Open(t.Context(), path))(t)
	t.Cleanup(func() { check(t, b.Close()) })
	return b
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// must is for calls whose error ends the test: must(f(x))(t).
func must[T any](value T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		check(t, err)
		return value
	}
}

// tamper changes the file behind the back of the board, as nothing in Checky does.
func tamper(t *testing.T, path string, statements ...string) {
	t.Helper()
	db := must(sql.Open("sqlite", path))(t)
	for _, statement := range statements {
		if _, err := db.ExecContext(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	check(t, db.Close())
}

func newNote(t *testing.T, kindName, summary string, level int, payload any, subjects ...note.Subject) *note.Note {
	t.Helper()
	spec, _ := kind.Lookup(kindName)
	if len(subjects) == 0 {
		subjects = []note.Subject{note.About("repo", "shop")}
	}
	n := &note.Note{
		Kind: kindName, Summary: summary, Level: level, Subjects: subjects, SchemaVersion: 1, TimeModel: spec.TimeModel,
		ValidFrom: note.Always, Status: note.Active, Payload: must(canon.Marshal(payload))(t), Frame: "repo",
	}
	n.ID = must(n.ComputeID())(t)
	return n
}

func rule(t *testing.T, id string) *note.Note {
	t.Helper()
	return newNote(t, "rule", "Rule "+id, 0, map[string]any{"rule_id": id}, note.About("rule", id))
}

func metric(t *testing.T, summary string) *note.Note {
	t.Helper()
	return newNote(t, "metric.value", summary, 2, map[string]any{"metric": "repo.files"})
}

func relate(src, dst *note.Note, typ note.RelationType) note.Relation {
	return note.Relation{Src: src.ID, Dst: dst.ID, Type: typ}
}

// output is what a test run leaves on the board besides its record.
type output struct {
	notes     []*note.Note
	relations []note.Relation
	kept      []string
	cap       *int
}

// record plays one run of a thinker on the whole repository. The input stands for its input set: the same thinker
// and input give the same run id.
func record(t *testing.T, b *board.Board, thinker, input string, out output) string {
	t.Helper()
	return recordAs(t, b, start(thinker, input), board.Done, out)
}

func start(thinker, input string) board.RunStart {
	return board.RunStart{
		ID: "r_" + thinker + "_" + input, Thinker: thinker, Version: "1", Type: "deterministic", Frame: note.WholeRepo(),
		InputHash: input, InputCount: 1, StartedAt: startedAt,
	}
}

func recordAs(t *testing.T, b *board.Board, run board.RunStart, status board.RunStatus, out output) string {
	t.Helper()
	check(t, b.StartRun(t.Context(), run))
	for _, n := range out.notes {
		n.RunID, n.Thinker, n.Frame, n.RecordedAt = run.ID, run.Thinker, run.Frame.Key, run.StartedAt
	}
	check(t, b.FinishRun(t.Context(), board.RunResult{
		RunID: run.ID, Status: status, FinishedAt: startedAt, Notes: out.notes, Relations: out.relations, Kept: out.kept,
		FindingCap: out.cap,
	}))
	return run.ID
}

func ids(notes []*note.Note) []string {
	out := make([]string, len(notes))
	for i, n := range notes {
		out[i] = n.ID
	}
	return out
}

func sortedIDs(notes ...*note.Note) []string {
	out := ids(notes)
	slices.Sort(out)
	return out
}

func summaries(t *testing.T, r interface {
	Notes(ctx context.Context, q board.Query) ([]*note.Note, error)
}, kindName string) []string {
	t.Helper()
	var out []string
	for _, n := range must(r.Notes(t.Context(), board.Query{Kind: kindName}))(t) {
		out = append(out, n.Summary)
	}
	slices.Sort(out)
	return out
}

func equal[T comparable](t *testing.T, what string, got, want []T) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
}

func sources(t *testing.T, b *board.Board, n *note.Note, q board.RelationQuery) []string {
	t.Helper()
	q.Type = note.DerivedFrom
	var out []string
	for _, rel := range must(b.Outgoing(t.Context(), n.ID, q))(t) {
		out = append(out, rel.Dst)
	}
	return out
}

func jsonText(format string, args ...any) jsontext.Value {
	return jsontext.Value(fmt.Sprintf(format, args...))
}
