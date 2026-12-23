package note_test

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
)

func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// testdata/ids.json holds notes with the id the first version of Checky computed over the same canonical JSON.
func TestIDsMatchTheReference(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/ids.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		ID             string         `json:"id"`
		Note           note.Exported  `json:"note"`
		Attachment     jsontext.Value `json:"attachment"`
		AttachmentHash *string        `json:"attachment_hash"`
	}
	if err := json.Unmarshal(data, &rows); err != nil || len(rows) == 0 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	for _, row := range rows {
		e := row.Note
		n := note.Note{
			Kind: e.Kind, SchemaVersion: e.SchemaVersion, Level: e.Level, Summary: e.Summary, Subjects: e.Subjects,
			TimeModel: e.TimeModel, ValidFrom: e.ValidFrom, ValidTo: text(e.ValidTo), Status: e.Status, Confidence: e.Confidence,
			Payload: e.Payload, Locator: e.Locator, Frame: e.Frame, FindingKey: text(e.FindingKey),
		}
		if row.AttachmentHash != nil {
			hash, _, err := note.HashAttachment(row.Attachment)
			if err != nil || hash != *row.AttachmentHash {
				t.Errorf("%s: attachment hash %s, %v, want %s", e.Summary, hash, err, *row.AttachmentHash)
			}
			n.Attachment = hash
		}
		if n.ID, err = n.ComputeID(); err != nil || n.ID != row.ID {
			t.Errorf("%s: id %s, %v, want %s", e.Summary, n.ID, err, row.ID)
		}
		want, wantErr := canon.Marshal(e)
		got, err := canon.Marshal(n.Export())
		if err != nil || wantErr != nil || !bytes.Equal(got, want) {
			t.Errorf("exported form: %v, %v\n%s", err, wantErr, cmp.Diff(string(want), string(got)))
		}
	}
}

func TestEveryVisibleChangeIsANewID(t *testing.T) {
	t.Parallel()
	base := note.Note{Kind: "persona", Summary: "s", Status: note.Active, Payload: jsontext.Value(`{}`), Frame: "repo", ValidFrom: note.Always}
	seen := make(map[string]string)
	for name, change := range map[string]func(*note.Note){
		"nothing":     func(*note.Note) {},
		"kind":        func(n *note.Note) { n.Kind = "rule" },
		"summary":     func(n *note.Note) { n.Summary = "t" },
		"status":      func(n *note.Note) { n.Status = note.Stale },
		"confidence":  func(n *note.Note) { n.Confidence = new(0.5) },
		"subject":     func(n *note.Note) { n.Subjects = []note.Subject{note.About("repo", "r")} },
		"valid from":  func(n *note.Note) { n.ValidFrom = "2026-01-01T00:00:00Z" },
		"valid to":    func(n *note.Note) { n.ValidTo = "2026-01-01T00:00:00Z" },
		"payload":     func(n *note.Note) { n.Payload = jsontext.Value(`{"a":1}`) },
		"locator":     func(n *note.Note) { n.Locator = &note.Locator{Commit: "c"} },
		"finding key": func(n *note.Note) { n.FindingKey = "k" },
		"attachment":  func(n *note.Note) { n.Attachment = "h" },
		"frame":       func(n *note.Note) { n.Frame = "snap:a" },
	} {
		n := base
		change(&n)
		id, err := n.ComputeID()
		if err != nil {
			t.Fatal(err)
		}
		if other, found := seen[id]; found {
			t.Errorf("%s and %s give the same id", name, other)
		}
		seen[id] = name
	}
	n := base
	n.ID, n.RunID, n.Thinker, n.RecordedAt, n.Level = "x", "r", "t", "now", 3
	if id, err := n.ComputeID(); err != nil || seen[id] != "nothing" {
		t.Errorf("run data changed the id: %s, %v", id, err)
	}
}

func TestPayloadAndRefs(t *testing.T) {
	t.Parallel()
	n := note.Note{ID: "n_1", Kind: "persona", Payload: jsontext.Value(`{"persona_id":"cto","top_n":3}`),
		Subjects: []note.Subject{note.About("module", "b"), note.About("file", "f"), note.About("module", "a")}}
	persona, err := note.PayloadOf[kind.Persona](&n)
	if err != nil || persona.PersonaID != "cto" || persona.TopN != 3 {
		t.Errorf("got %+v, %v", persona, err)
	}
	n.Payload = jsontext.Value(`{"top_n":"x"}`)
	if _, err := note.PayloadOf[kind.Persona](&n); err == nil || err.Error() != "payload of the persona note n_1: top_n: Input should be a valid integer" {
		t.Errorf("got %v", err)
	}
	if got := n.Refs("module"); !slices.Equal(got, []string{"b", "a"}) {
		t.Errorf("got %v", got)
	}
}

func TestFrameJSON(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		frame note.Frame
		want  string
	}{
		"repo": {note.WholeRepo(), `{"commit":null,"commit_from":null,"date":null,"date_from":null,"key":"repo","key_frame":true,"label":"repo","label_from":null,"label_to":null,"relative":false,"type":"repo"}`},
		"pair": {
			note.Frame{Type: note.PairFrame, Key: note.PairKey("a", "b"), Label: "t0..head", Commit: "b", Date: "2026", CommitFrom: "a", DateFrom: "2025", LabelFrom: "t0", LabelTo: "head", Light: true},
			`{"commit":"b","commit_from":"a","date":"2026","date_from":"2025","key":"pair:a..b","key_frame":false,"label":"t0..head","label_from":"t0","label_to":"head","relative":false,"type":"pair"}`,
		},
	} {
		got, err := canon.Marshal(tt.frame)
		if err != nil || string(got) != tt.want {
			t.Errorf("%s: %v\n%s", name, err, cmp.Diff(tt.want, string(got)))
		}
		var back note.Frame
		if err := json.Unmarshal(got, &back); err != nil || back != tt.frame {
			t.Errorf("%s came back as %+v, %v", name, back, err)
		}
	}
	var old note.Frame
	if err := json.Unmarshal([]byte(`{"type":"snapshot","key":"snap:0123456789ab","label":null}`), &old); err != nil {
		t.Fatal(err)
	}
	if want := (note.Frame{Type: note.SnapshotFrame, Key: note.SnapshotKey("0123456789abcdef"), Label: "snap:0123456789ab"}); old != want {
		t.Errorf("got %+v, want %+v", old, want)
	}
	if err := json.Unmarshal([]byte(`{"label":"x"}`), &old); err == nil {
		t.Error("a frame without a key was read")
	}
}

func TestNames(t *testing.T) {
	t.Parallel()
	if !note.Active.Valid() || note.Status("done").Valid() || !note.Answers.Valid() || note.RelationType("likes").Valid() {
		t.Error("a name is judged wrongly")
	}
	got, err := canon.Marshal([]any{note.Relation{Src: "a", Dst: "b", Type: note.Evidence}, note.Rejection{What: "note", Reason: "r"}})
	const want = `[{"confidence":null,"from":"a","selector":"","to":"b","type":"evidence"},{"kind":"","reason":"r","summary":"","what":"note"}]`
	if err != nil || string(got) != want {
		t.Errorf("got %s, %v", got, err)
	}
}
