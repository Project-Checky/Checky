package board_test

import (
	"cmp"
	"compress/gzip"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/note"
)

// goldenRows reads a file of testdata/bazaar/golden/fake, the full round described in testdata/README.md.
func goldenRows[T any](t *testing.T, name string) []T {
	t.Helper()
	file := must(os.Open(filepath.Join("..", "..", "testdata", "bazaar", "golden", "fake", name+".jsonl.gz")))(t)
	defer func() { _ = file.Close() }()
	dec := jsontext.NewDecoder(must(gzip.NewReader(file))(t))
	var rows []T
	for {
		var row T
		if err := json.UnmarshalDecode(dec, &row); errors.Is(err, io.EOF) {
			return rows
		} else if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, row)
	}
}

// writer is a thinker in a frame, as the golden files name a run.
type writer struct{ thinker, frame string }

type goldenRelation struct {
	note.Relation

	StatedBy [][2]string `json:"stated_by"`
}

// TestAFullRoundIsReadAsItWasWritten writes a whole analysis run by run and reads it back.
func TestAFullRoundIsReadAsItWasWritten(t *testing.T) {
	t.Parallel()
	frames := goldenRows[note.Frame](t, "frames")
	byKey := make(map[string]note.Frame)
	for _, frame := range frames {
		byKey[frame.Key] = frame
	}
	attachments := make(map[string][]byte)
	for _, row := range goldenRows[struct {
		Hash       string         `json:"hash"`
		Attachment jsontext.Value `json:"attachment"`
	}](t, "attachments") {
		attachments[row.Hash] = must(canon.Canonicalize(row.Attachment))(t)
	}
	results := make(map[writer]*board.RunResult)
	result := func(w writer) *board.RunResult {
		if results[w] == nil {
			results[w] = &board.RunResult{Status: board.Done, Attachments: make(map[string][]byte)}
		}
		return results[w]
	}
	written := make(map[string]*note.Note)
	for _, row := range goldenRows[struct {
		note.Exported

		AttachmentHash *string `json:"attachment_hash"`
	}](t, "notes") {
		n := &note.Note{
			ID: row.ID, Kind: row.Kind, SchemaVersion: row.SchemaVersion, Level: row.Level, Summary: row.Summary, Subjects: row.Subjects,
			TimeModel: row.TimeModel, ValidFrom: row.ValidFrom, ValidTo: deref(row.ValidTo), RecordedAt: startedAt, Status: row.Status,
			Confidence: row.Confidence, Payload: must(canon.Canonicalize(row.Payload))(t), Locator: row.Locator,
			FindingKey: deref(row.FindingKey), Frame: row.Frame, Thinker: row.Thinker, Attachment: deref(row.AttachmentHash),
		}
		written[n.ID] = n
		of := result(writer{n.Thinker, n.Frame})
		of.Notes = append(of.Notes, n)
		if n.Attachment != "" {
			of.Attachments[n.Attachment] = attachments[n.Attachment]
		}
	}
	relations := goldenRows[goldenRelation](t, "relations")
	for _, rel := range relations {
		for _, by := range rel.StatedBy {
			of := result(writer{by[0], by[1]})
			of.Relations = append(of.Relations, rel.Relation)
		}
	}

	type goldenRun struct {
		Thinker string `json:"thinker"`
		Frame   string `json:"frame"`
		Seq     int    `json:"seq"`
	}
	runs := goldenRows[goldenRun](t, "runs")
	slices.SortFunc(runs, func(a, b goldenRun) int { return cmp.Compare(a.Seq, b.Seq) })
	b := newBoard(t)
	for _, run := range runs {
		started := start(run.Thinker, run.Frame)
		started.Frame = byKey[run.Frame]
		check(t, b.StartRun(t.Context(), started))
		of := result(writer{run.Thinker, run.Frame})
		of.RunID = started.ID
		for _, n := range of.Notes {
			n.RunID = started.ID
		}
		check(t, b.FinishRun(t.Context(), *of))
	}

	for _, want := range goldenRows[struct {
		Thinker string   `json:"thinker"`
		Frame   string   `json:"frame"`
		IDs     []string `json:"ids"`
	}](t, "current") {
		last := must(b.LastRun(t.Context(), want.Thinker, want.Frame))(t)
		equal(t, want.Thinker+" "+want.Frame, last.OutputIDs, want.IDs)
	}
	read := must(b.Notes(t.Context(), board.Query{}))(t)
	if len(read) != len(written) {
		t.Errorf("%d notes are current, want %d", len(read), len(written))
	}
	for _, n := range read {
		if diff := gocmp.Diff(written[n.ID], n); diff != "" {
			t.Errorf("%s:\n%s", n.ID, diff)
		}
		if id := must(n.ComputeID())(t); id != n.ID {
			t.Errorf("%s has the id %s when it is read", n.ID, id)
		}
	}
	want := make([]note.Relation, len(relations))
	for i, rel := range relations {
		want[i] = rel.Relation
	}
	if diff := gocmp.Diff(want, must(b.Relations(t.Context(), board.RelationQuery{}))(t)); diff != "" {
		t.Errorf("relations:\n%s", diff)
	}
	equal(t, "problems", must(b.Check(t.Context(), at(t, startedAt)))(t), nil)
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
