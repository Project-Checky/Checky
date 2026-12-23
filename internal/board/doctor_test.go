package board_test

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/note"
)

func at(t *testing.T, text string) time.Time {
	t.Helper()
	return must(isotime.Parse(text))(t)
}

// The four columns of a relation count, so a statement about the same two notes does not stand for another one.
func TestCheckFindsARelationNobodyStates(t *testing.T) {
	t.Parallel()
	a, b := rule(t, "a"), rule(t, "b")
	path := filepath.Join(t.TempDir(), "board.sqlite")
	store := openBoard(t, path)
	record(t, store, "t.rules", "1", output{
		notes: []*note.Note{a, b}, relations: []note.Relation{{Src: a.ID, Dst: b.ID, Type: note.RelatesTo}},
	})
	tamper(t, path, fmt.Sprintf("INSERT INTO relations (src, dst, type, selector, run_id) VALUES "+
		"('%[1]s', '%[2]s', 'relates_to', 'x', 'r'), ('%[2]s', '%[1]s', 'relates_to', '', 'r')", a.ID, b.ID))
	places := []string{a.ID + " -> " + b.ID, b.ID + " -> " + a.ID}
	slices.Sort(places)
	equal(t, "problems", must(store.Check(t.Context(), at(t, startedAt)))(t), []string{
		fmt.Sprintf("2 relations are stated by no run, for example %s, %s", places[0], places[1])})
}

func TestCheckNamesEachBrokenRule(t *testing.T) {
	t.Parallel()
	a, b := rule(t, "a"), rule(t, "b")
	sum := metric(t, "2 rules")
	first, second := sortedIDs(a, b)[0], sortedIDs(a, b)[1]
	for name, tt := range map[string]struct {
		change string
		now    string // "": the time of the runs
		want   []string
	}{
		"sound": {change: "SELECT 1"},
		"a note is gone": {
			change: fmt.Sprintf("DELETE FROM notes WHERE id='%s'", first),
			want: []string{
				"1 notes are the output of a current run but not on the board, for example " + first,
				"1 relations of current runs point to a note that is not on the board, for example " + sum.ID + " -> " + first,
				"the search index holds 3 notes, the board 2",
			},
		},
		"a run has no record": {
			change: "UPDATE notes SET run_id='r_x' WHERE kind='rule'",
			want:   []string{"2 notes name a run that has no record, for example " + first + ", " + second},
		},
		"a derived note without a source": {
			change: "DELETE FROM run_relations",
			want: []string{
				"1 current notes from E1 on have no derived_from relation, for example " + sum.ID,
				fmt.Sprintf("2 relations are stated by no run, for example %s -> %s, %s -> %s", sum.ID, first, sum.ID, second),
			},
		},
		"a relation only in its run": {
			change: fmt.Sprintf("DELETE FROM relations WHERE dst='%s'", first),
			want:   []string{"1 relations are stated by a run but missing in the relations table, for example " + sum.ID + " -> " + first},
		},
		"no search index": {
			change: "DELETE FROM notes_fts",
			want:   []string{"the search index holds 0 notes, the board 3"},
		},
		"two runs in one place": {
			change: "INSERT INTO runs (id, thinker, version, type, frame, frame_key, input_hash, status, started_at, seq) " +
				"SELECT 'r_twin', thinker, version, type, frame, frame_key, input_hash, status, started_at, seq FROM runs WHERE thinker='t.feed'",
			want: []string{"1 thinkers have two runs with the same place in the order, for example t.feed repo"},
		},
		"a run may still be at work": {
			change: "INSERT INTO runs (id, thinker, version, type, frame, frame_key, input_hash, status, started_at, seq) " +
				"SELECT 'r_new', thinker, version, type, frame, frame_key, input_hash, 'running', started_at, 9 FROM runs WHERE thinker='t.count'",
			now: "2026-11-28T10:30:00Z",
		},
		"a run never ended": {
			change: "INSERT INTO runs (id, thinker, version, type, frame, frame_key, input_hash, status, started_at, seq) " +
				"SELECT 'r_new', thinker, version, type, frame, frame_key, input_hash, 'running', started_at, 9 FROM runs WHERE thinker='t.count'",
			now:  "2026-11-28T12:00:00Z",
			want: []string{"1 runs are still marked as running after more than an hour, for example t.count repo since " + startedAt},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := newBoard(t)
			record(t, store, "t.feed", "1", output{notes: []*note.Note{new(*a), new(*b)}})
			record(t, store, "t.count", "1", output{notes: []*note.Note{new(*sum)}, relations: []note.Relation{
				relate(sum, a, note.DerivedFrom), relate(sum, b, note.DerivedFrom),
			}})
			tamper(t, store.Path(), tt.change)
			now := tt.now
			if now == "" {
				now = startedAt
			}
			equal(t, "problems", must(store.Check(t.Context(), at(t, now)))(t), tt.want)
		})
	}
}

func TestCheckShowsAFewExamples(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	var notes []*note.Note
	for i := range 5 {
		notes = append(notes, metric(t, fmt.Sprint("metric ", i)))
	}
	record(t, b, "t.x", "1", output{notes: notes})
	order := sortedIDs(notes...)
	equal(t, "problems", must(b.Check(t.Context(), at(t, startedAt)))(t), []string{fmt.Sprintf(
		"5 current notes from E1 on have no derived_from relation, for example %s, %s, %s", order[0], order[1], order[2])})
}

func TestRelevance(t *testing.T) {
	t.Parallel()
	event := func(from string) *note.Note {
		n := newNote(t, "ci.run", "run of "+from, 0, map[string]any{})
		n.ValidFrom = from
		return n
	}
	with := func(n *note.Note, change func(*note.Note)) *note.Note {
		change(n)
		return n
	}
	for name, tt := range map[string]struct {
		note *note.Note
		at   string
		want float64
	}{
		"new event":           {event("2026-10-01T00:00:00Z"), "2026-10-01T00:00:00Z", 1},
		"after one half-life": {event("2026-10-01T00:00:00Z"), "2026-10-31T00:00:00Z", 0.5},
		"after two":           {event("2026-10-01"), "2026-11-30", 0.25},
		"not yet valid":       {event("2026-10-01T00:00:00Z"), "2026-09-01T00:00:00Z", 0},
		"invalid time":        {event("yesterday"), "2026-09-01T00:00:00Z", 0},
		"an event ends not":   {with(event("2026-10-01"), func(n *note.Note) { n.ValidTo = "2026-10-02" }), "2026-10-31", 0.5},
		"decision":            {rule(t, "a"), "2026-11-28T00:00:00Z", 1},
		"superseded":          {with(rule(t, "a"), func(n *note.Note) { n.Status = note.Superseded }), "2026-11-28", 0},
		"rejected":            {with(rule(t, "a"), func(n *note.Note) { n.Status = note.Rejected }), "2026-11-28", 0},
		"stale":               {with(rule(t, "a"), func(n *note.Note) { n.Status = note.Stale }), "2026-11-28", 1},
		"expired":             {with(rule(t, "a"), func(n *note.Note) { n.ValidTo = "2026-01-01" }), "2026-11-28", 0},
		"at its end":          {with(rule(t, "a"), func(n *note.Note) { n.ValidTo = "2026-01-01" }), "2026-01-01", 1},
		"unknown kind":        {with(event("2020-01-01"), func(n *note.Note) { n.Kind = "x" }), "2026-01-01", 1},
	} {
		if got := board.Relevance(tt.note, at(t, tt.at)); got != tt.want {
			t.Errorf("%s: got %v, want %v", name, got, tt.want)
		}
	}
	if got := board.Relevance(rule(t, "a"), time.Time{}); got != 0 {
		t.Errorf("at the zero time: %v", got)
	}
}
