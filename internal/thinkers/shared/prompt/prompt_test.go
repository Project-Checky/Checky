package prompt

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/internal/vectors"
)

func compare(t *testing.T, what, want string, value any, err error) {
	t.Helper()
	if err != nil {
		t.Errorf("%s: %v", what, err)
		return
	}
	got, err := JSON(value)
	if err != nil {
		t.Errorf("%s: %v", what, err)
		return
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("%s (- want, + got):\n%s", what, diff)
	}
}

func TestCompact(t *testing.T) {
	t.Parallel()
	for i, tt := range vectors.Read[[]struct {
		In          jsontext.Value
		JSON, State string
	}](t, "compact") {
		cut, err := Compact(tt.In)
		compare(t, fmt.Sprintf("value %d", i), tt.JSON, cut, err)
		got, err := State(tt.In)
		if err != nil {
			t.Fatal(err)
		}
		if got != tt.State {
			t.Errorf("value %d: (- want, + got):\n%s", i, cmp.Diff(tt.State, got))
		}
	}
}

func TestJSONKeepsTheOrderOfFields(t *testing.T) {
	t.Parallel()
	type inner struct {
		Z int      `json:"z"`
		A []string `json:"a"`
	}
	compare(t, "a struct", `{"z": 1, "a": []}`, inner{Z: 1}, nil)
	compare(t, "a map", `{"a": null, "b": [1, 2]}`, map[string]any{"b": []int{1, 2}, "a": nil}, nil)
	compare(t, "a text", `"<a href='x'>&\n\u0001ü"`, "<a href='x'>&\n\x01ü", nil)
	cut, err := Compact(inner{Z: 1, A: []string{"x"}})
	compare(t, "a cut struct", `{"z": 1, "a": ["x"]}`, cut, err)
}

// given is a note of the reference data.
type given struct {
	ID, Kind, Summary string
	Payload           jsontext.Value
	Subject           []note.Subject
}

func (g given) note() *note.Note {
	return &note.Note{ID: g.ID, Kind: g.Kind, Summary: g.Summary, Payload: g.Payload, Subjects: g.Subject}
}

func TestEntries(t *testing.T) {
	t.Parallel()
	want := vectors.Read[struct {
		Notes []struct {
			Note            given
			Entry, Quotable string
		}
		Part struct {
			Note  given
			Entry string
		}
		Pointers []struct {
			Note      given
			Selectors []string
			Entry     string
		}
		Spans []struct {
			Note  given
			Entry string
		}
		Enum  string
		Pulls []struct {
			Pack []given
			Want []string
		}
	}](t, "entries")
	for _, tt := range want.Notes {
		whole := tt.Note.note()
		entry, err := EntryWith(whole, whole.Payload)
		compare(t, tt.Note.Kind, tt.Entry, entry, err)
		quotable, err := QuotableEntryOf(tt.Note.note())
		compare(t, "quotable "+tt.Note.Kind, tt.Quotable, quotable, err)
	}
	part, err := EntryWith(want.Part.Note.note(), struct {
		Title string `json:"title"`
		Files *int   `json:"files"`
	}{Title: "T"})
	compare(t, "a part of a payload", want.Part.Entry, part, err)
	for _, tt := range want.Pointers {
		compare(t, "pointers", tt.Entry, PointerEntry(tt.Note.note(), tt.Selectors), nil)
	}
	for _, tt := range want.Spans {
		span, err := thinker.As[kind.CodeSpan](tt.Note.note())
		if err != nil {
			t.Fatal(err)
		}
		entry, err := SpanEntry(span)
		compare(t, "a code span", tt.Entry, entry, err)
	}
	compare(t, "ids", want.Enum, IDEnum([]*note.Note{want.Notes[0].Note.note(), want.Notes[2].Note.note()}), nil)
	for _, tt := range want.Pulls {
		var pack []*note.Note
		for _, g := range tt.Pack {
			pack = append(pack, g.note())
		}
		got, err := PullRequests(pack)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(tt.Want, got); diff != "" {
			t.Errorf("pull requests (- want, + got):\n%s", diff)
		}
	}
}

func TestAnEmptyEnumAllowsNothing(t *testing.T) {
	t.Parallel()
	text, err := json.Marshal(IDEnum(nil))
	if err != nil || string(text) != `{"type":"string","enum":[]}` {
		t.Errorf("got %s, %v", text, err)
	}
}
