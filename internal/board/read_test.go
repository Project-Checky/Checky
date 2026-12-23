package board_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/note"
)

func TestANoteComesBackAsItWasWritten(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	full := newNote(t, "code.span", "Zeile f\u00fcr \u201ea\u201c", 0, map[string]any{"path": "a<b>.go", "share": 0.1, "none": nil}, note.About("file", "a"), note.About("module", "m"))
	full.ValidTo, full.Status, full.Confidence, full.FindingKey, full.Attachment = "2027-01-01T00:00:00Z", note.Proposed, new(1.0), "k", "h"
	full.Locator = &note.Locator{Commit: "c", Path: "a", Start: 1, End: 2, URL: new("")}
	full.ID = must(full.ComputeID())(t)
	plain := rule(t, "a")
	record(t, b, "t.x", "1", output{notes: []*note.Note{full, plain}})
	for _, want := range []*note.Note{full, plain} {
		got := must(b.Get(t.Context(), want.ID))(t)
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("%s:\n%s", want.Summary, diff)
		}
		if id := must(got.ComputeID())(t); id != want.ID {
			t.Errorf("%s: the id changed to %s", want.Summary, id)
		}
	}
	if got := must(b.Get(t.Context(), "n_missing"))(t); got != nil {
		t.Errorf("got %v", got)
	}
	if !must(b.Has(t.Context(), full.ID))(t) || must(b.Has(t.Context(), "n_missing"))(t) {
		t.Error("Has is wrong")
	}
}

func TestNotesByQuery(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	old, early, late, other := rule(t, "old"), rule(t, "early"), rule(t, "late"), metric(t, "other")
	early.ValidFrom, late.ValidFrom = "2026-01-01T00:00:00Z", "2026-06-01T00:00:00Z"
	record(t, b, "t.x", "1", output{notes: []*note.Note{old}})
	record(t, b, "t.x", "2", output{notes: []*note.Note{early, late}})
	snapshot := start("t.x", "3")
	snapshot.Frame = note.Frame{Type: note.SnapshotFrame, Key: "snap:1", Label: "head"}
	recordAs(t, b, snapshot, board.Done, output{notes: []*note.Note{other}})
	for name, tt := range map[string]struct {
		query board.Query
		want  []string
	}{
		"all current":          {board.Query{}, sortedIDs(early, late, other)},
		"with history":         {board.Query{History: true}, sortedIDs(old, early, late, other)},
		"kind":                 {board.Query{Kind: "rule"}, sortedIDs(early, late)},
		"frame":                {board.Query{Frames: []string{"snap:1", "snap:2"}}, sortedIDs(other)},
		"no frame":             {board.Query{Frames: []string{}}, nil},
		"no frame, history":    {board.Query{Frames: []string{}, History: true}, nil},
		"subject":              {board.Query{Subject: new(note.About("rule", "late"))}, sortedIDs(late)},
		"from":                 {board.Query{ValidFrom: "2026-01-02"}, sortedIDs(late)},
		"to":                   {board.Query{ValidTo: "2026-01-01T00:00:00Z", Kind: "rule"}, sortedIDs(early)},
		"subject with history": {board.Query{Subject: new(note.About("rule", "old")), History: true}, sortedIDs(old)},
	} {
		if got := ids(must(b.Notes(t.Context(), tt.query))(t)); !cmp.Equal(got, tt.want, cmp.Transformer("nil", func(s []string) string { return fmt.Sprint(s) })) {
			t.Errorf("%s: got %v, want %v", name, got, tt.want)
		}
	}
	equal(t, "ids", must(b.NoteIDs(t.Context(), "rule", nil))(t), sortedIDs(early, late))
	equal(t, "ids of no frame", must(b.NoteIDs(t.Context(), "rule", []string{}))(t), nil)
	equal(t, "many", ids(must(b.GetMany(t.Context(), []string{late.ID, "n_missing", old.ID, late.ID}))(t)), sortedIDs(late, old))
	if diff := cmp.Diff(map[string]int{"rule": 2, "metric.value": 1}, must(b.CountsByKind(t.Context()))(t)); diff != "" {
		t.Error(diff)
	}
}

func TestMoreIDsThanOneStatementTakes(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	var notes []*note.Note
	for i := range 1201 {
		notes = append(notes, rule(t, fmt.Sprint(i)))
	}
	record(t, b, "t.x", "1", output{notes: notes})
	record(t, b, "t.x", "2", output{kept: ids(notes)})
	equal(t, "notes", ids(must(b.GetMany(t.Context(), ids(notes)))(t)), sortedIDs(notes...))
	equal(t, "current", ids(must(b.Notes(t.Context(), board.Query{Kind: "rule"}))(t)), sortedIDs(notes...))
}

func TestKeysOfNotes(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	one := newNote(t, "git.commit", "one", 0, map[string]any{"commit": "c1", "n": 3}, note.About("commit", "c1"), note.About("file", "f"))
	two := newNote(t, "git.commit", "two", 0, map[string]any{"commit": nil}, note.About("commit", "c2"), note.About("commit", "c3"))
	none := newNote(t, "git.commit", "none", 0, map[string]any{})
	record(t, b, "t.old", "1", output{notes: []*note.Note{newNote(t, "git.commit", "old", 0, map[string]any{"commit": "c0"})}})
	record(t, b, "t.old", "2", output{})
	record(t, b, "t.x", "1", output{notes: []*note.Note{one, two, none}})
	key := func(n *note.Note, key string) board.NoteKey {
		return board.NoteKey{ID: n.ID, ValidFrom: note.Always, Key: key}
	}
	pick := func(keys []board.NoteKey) map[board.NoteKey]bool {
		set := make(map[board.NoteKey]bool)
		for i, k := range keys {
			set[k] = true
			if i > 0 && keys[i-1].ID > k.ID {
				t.Error("the keys are not sorted by id")
			}
		}
		return set
	}
	want := map[board.NoteKey]bool{key(one, "c1"): true, key(two, ""): true, key(none, ""): true}
	if diff := cmp.Diff(want, pick(must(b.KeysByPayload(t.Context(), "git.commit", nil, "commit"))(t))); diff != "" {
		t.Errorf("payload:\n%s", diff)
	}
	want = map[board.NoteKey]bool{key(one, "c1"): true, key(two, "c2"): true, key(two, "c3"): true, key(none, ""): true}
	if diff := cmp.Diff(want, pick(must(b.KeysBySubject(t.Context(), "git.commit", []string{"repo"}, "commit"))(t))); diff != "" {
		t.Errorf("subject:\n%s", diff)
	}
	if keys := must(b.KeysBySubject(t.Context(), "git.commit", []string{"snap:1"}, "commit"))(t); len(keys) != 0 {
		t.Errorf("another frame has %v", keys)
	}
}

func TestSearch(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	var many []*note.Note
	for i := range 40 {
		many = append(many, newNote(t, "rule", fmt.Sprintf("Needle needle needle rule %d", i), 0, map[string]any{}))
	}
	persona := newNote(t, "persona", "Persona needle for \u00dcbung 42", 0, map[string]any{})
	record(t, b, "t.old", "1", output{notes: []*note.Note{newNote(t, "persona", "needle", 0, map[string]any{})}})
	record(t, b, "t.old", "2", output{})
	record(t, b, "t.many", "1", output{notes: append(many, persona)})
	for name, tt := range map[string]struct {
		text  string
		kinds []string
		limit int
		count int
	}{
		"filters before the limit":  {"needle", []string{"persona"}, 3, 1},
		"limit":                     {"needle", nil, 3, 3},
		"several kinds":             {"needle", []string{"rule", "persona"}, 50, 41},
		"one of the words":          {"nothing \u00fcbung", nil, 9, 1},
		"syntax of FTS is no query": {`"needle* AND (persona NEAR`, []string{"persona"}, 9, 1},
		"single characters":         {"a b - 4", nil, 9, 0},
		"no words":                  {"  ?! ", nil, 9, 0},
		"unknown":                   {"haystack", nil, 9, 0},
	} {
		found := must(b.Search(t.Context(), tt.text, tt.limit, tt.kinds...))(t)
		if len(found) != tt.count {
			t.Errorf("%s: %d notes, want %d", name, len(found), tt.count)
		}
	}
	if first := must(b.Search(t.Context(), "needle", 1))(t); first[0].Kind != "rule" {
		t.Errorf("the best match is %s", first[0].Summary)
	}
}

func TestRelations(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	one, two := rule(t, "a"), rule(t, "b")
	record(t, b, "t.rules", "1", output{notes: []*note.Note{one, two}})
	state := func(thinker, input, models string, confidence float64) string {
		run := start(thinker, input)
		run.Models = models
		rel := relate(two, one, note.RelatesTo)
		rel.Confidence = &confidence
		return recordAs(t, b, run, board.Done, output{relations: []note.Relation{rel}})
	}
	confidence := func(q board.RelationQuery) float64 {
		t.Helper()
		found := must(b.Relations(t.Context(), q))(t)
		if len(found) != 1 {
			t.Fatalf("%+v: %d relations", q, len(found))
		}
		return *found[0].Confidence
	}
	first := state("t.link", "1", "fake", 0.8)
	if !must(b.RunHasRelations(t.Context(), first))(t) || must(b.RunHasRelations(t.Context(), "r_t.rules_1"))(t) {
		t.Error("RunHasRelations is wrong")
	}
	if got := confidence(board.RelationQuery{}); got != 0.8 {
		t.Errorf("got %v", got)
	}
	state("t.link", "2", "live", 0.2)
	// each run keeps the confidence it stated
	for want, q := range map[float64]board.RelationQuery{0.2: {}, 0.8: {RunID: first}} {
		if got := confidence(q); got != want {
			t.Errorf("%+v: got %v, want %v", q, got, want)
		}
	}
	if got := confidence(board.RelationQuery{Models: "fake", History: true}); got != 0.8 {
		t.Errorf("of the models: got %v", got)
	}
	if got := must(b.Incoming(t.Context(), one.ID, board.RelationQuery{Models: "fake"}))(t); len(got) != 0 {
		t.Errorf("a replaced run of the models still counts: %v", got)
	}
	check(t, b.SelectRun(t.Context(), first))
	if got := confidence(board.RelationQuery{}); got != 0.8 {
		t.Errorf("the first run again: got %v", got)
	}
	if got := confidence(board.RelationQuery{History: true}); got != 0.2 {
		t.Errorf("the last statement: got %v", got)
	}
	// a thinker that writes only relations is retired like any other
	record(t, b, "t.link", "3", output{})
	if got := must(b.Relations(t.Context(), board.RelationQuery{}))(t); len(got) != 0 {
		t.Errorf("got %v", got)
	}
	if got := must(b.Outgoing(t.Context(), two.ID, board.RelationQuery{Type: note.Evidence, History: true}))(t); len(got) != 0 {
		t.Errorf("another type: %v", got)
	}
}

func TestAReplacedNoteKeepsTheEvidenceOfOtherThinkers(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	source, span := rule(t, "a"), rule(t, "span")
	record(t, b, "t.rules", "1", output{notes: []*note.Note{source, span}})
	old := newNote(t, "finding.candidate", "first wording", 2, map[string]any{"detector": "hub"})
	record(t, b, "t.finder", "1", output{notes: []*note.Note{old}, relations: []note.Relation{relate(old, source, note.DerivedFrom)}})
	record(t, b, "t.evidence", "1", output{relations: []note.Relation{relate(old, span, note.Evidence)}})
	record(t, b, "t.finder", "2", output{relations: []note.Relation{relate(old, span, note.RelatesTo)}}) // not the run of the note
	record(t, b, "t.evidence", "2", output{})
	var types []note.RelationType
	for _, rel := range must(b.OutgoingOfRevision(t.Context(), must(b.Get(t.Context(), old.ID))(t)))(t) {
		types = append(types, rel.Type)
	}
	want := []note.RelationType{note.DerivedFrom, note.Evidence}
	if source.ID > span.ID {
		want[0], want[1] = want[1], want[0]
	}
	equal(t, "relations", types, want)
}

func TestAttachments(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "board.sqlite")
	b := openBoard(t, path)
	type table struct {
		Rows map[string]int `json:"rows"`
	}
	hash, data, err := note.HashAttachment(table{Rows: map[string]int{"b": 2, "a": 1}})
	check(t, err)
	n := rule(t, "a")
	n.Attachment = hash
	n.ID = must(n.ComputeID())(t)
	run := start("t.x", "1")
	check(t, b.StartRun(t.Context(), run))
	n.RunID, n.Thinker = run.ID, run.Thinker
	check(t, b.FinishRun(t.Context(), board.RunResult{RunID: run.ID, Status: board.Done, Notes: []*note.Note{n}, Attachments: map[string][]byte{hash: data}}))

	stored := must(b.Get(t.Context(), n.ID))(t)
	if text := must(b.Attachment(stored).JSON())(t); string(text) != `{"rows":{"a":1,"b":2}}` {
		t.Errorf("got %s", text)
	}
	decoded := must(board.DecodeAttachment[table](b.Attachment(stored)))(t)
	if decoded.Rows["b"] != 2 {
		t.Errorf("got %v", decoded)
	}
	if generic := must(board.DecodeAttachment[map[string]any](b.Attachment(stored)))(t); len(generic) != 1 {
		t.Errorf("got %v", generic)
	}
	if none := must(board.DecodeAttachment[table](b.Attachment(rule(t, "b"))))(t); none.Rows != nil {
		t.Errorf("got %v", none)
	}
	equal(t, "problems", must(b.Check(t.Context(), at(t, startedAt)))(t), nil)

	file := filepath.Join(board.AttachmentDir(path), hash+".json.gz")
	check(t, os.Remove(file))
	if again := must(board.DecodeAttachment[table](b.Attachment(stored)))(t); again.Rows["b"] != 2 {
		t.Errorf("a decoded attachment was read again: %v", again)
	}
	if _, err := b.Attachment(stored).JSON(); err == nil {
		t.Error("a missing file was read")
	}
	equal(t, "problems", must(b.Check(t.Context(), at(t, startedAt)))(t), []string{"1 current notes have no attachment file, for example " + n.ID})
}
