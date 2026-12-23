package view_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/scope"
	"github.com/Project-Checky/Checky/internal/view"
	"github.com/Project-Checky/Checky/internal/view/viewtest"
)

// vectors is testdata/vectors/views.json: what the first version of Checky said about views of both example boards,
// hand-made ones, and random mutations of them.
type vectors struct {
	Catalogue string        `json:"catalogue"`
	Kinds     string        `json:"kinds"`
	Shop      exampleVector `json:"shop"`
	Bazaar    exampleVector `json:"bazaar"`
}

type exampleVector struct {
	Validate []struct {
		Spec    jsontext.Value `json:"spec"`
		Frames  bool           `json:"frames"` // the labels are checked too
		Context []string       `json:"context"`
		Errors  []string       `json:"errors"`
		Named   []string       `json:"named"`
	} `json:"validate"`
	Bind []struct {
		Spec      jsontext.Value     `json:"spec"`
		Scope     string             `json:"scope"`
		AsOf      string             `json:"as_of"`
		Conflicts []string           `json:"conflicts"`
		Bound     jsontext.Value     `json:"bound"`
		Outside   []string           `json:"outside"`
		Graphs    map[string]*string `json:"graphs"`
	} `json:"bind"`
	Queries []struct {
		Query view.Query `json:"query"`
		IDs   []string   `json:"ids"`
	} `json:"queries"`
	GraphFrames map[string]string `json:"graph_frames"`
}

func readVectors(t *testing.T) vectors {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "..", "testdata", "vectors", "views.json"))
	if err != nil {
		t.Fatal(err)
	}
	var all vectors
	if err := json.Unmarshal(text, &all); err != nil {
		t.Fatal(err)
	}
	return all
}

func parse(t *testing.T, text jsontext.Value) view.Spec {
	t.Helper()
	spec, err := view.Parse(text)
	if err != nil {
		t.Fatalf("%v: %s", err, text)
	}
	return spec
}

func TestThePromptTextsAreTheRecordedOnes(t *testing.T) {
	t.Parallel()
	want := readVectors(t)
	if diff := cmp.Diff(want.Catalogue, view.CatalogueText()); diff != "" {
		t.Error(diff)
	}
	if diff := cmp.Diff(want.Kinds, view.QueryableKindsText()); diff != "" {
		t.Error(diff)
	}
}

func TestTheRecordedViews(t *testing.T) {
	t.Parallel()
	all := readVectors(t)
	for example, want := range map[string]exampleVector{"shop": all.Shop, "bazaar": all.Bazaar} {
		t.Run(example, func(t *testing.T) {
			t.Parallel()
			b := viewtest.Recorded(t, example)
			frames := viewtest.Frames(t, b)
			if diff := cmp.Diff(want.GraphFrames, view.GraphFrameKeys(frames)); diff != "" {
				t.Errorf("graph frames: %s", diff)
			}
			checkValidate(t, b, frames, want)
			checkBind(t, b, frames, want)
			for _, c := range want.Queries {
				notes, err := view.RunQuery(t.Context(), b, c.Query, frames)
				if err != nil {
					t.Fatal(err)
				}
				if diff := cmp.Diff(c.IDs, noteIDs(notes), cmpopts.EquateEmpty()); diff != "" {
					t.Errorf("query %+v: %s", c.Query, diff)
				}
			}
		})
	}
}

func checkValidate(t *testing.T, b *board.Board, frames []note.Frame, want exampleVector) {
	t.Helper()
	for _, c := range want.Validate {
		spec := parse(t, c.Spec)
		question, err := b.GetMany(t.Context(), c.Context)
		if err != nil {
			t.Fatal(err)
		}
		known := frames
		if !c.Frames {
			known = nil
		}
		problems, err := spec.Validate(t.Context(), b, known, question...)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(c.Errors, problems, cmpopts.EquateEmpty()); diff != "" {
			t.Errorf("problems of %s: %s", c.Spec, diff)
		}
		if diff := cmp.Diff(c.Named, spec.NamedNotes()); diff != "" {
			t.Errorf("notes of %s: %s", c.Spec, diff)
		}
	}
}

func checkBind(t *testing.T, b *board.Board, frames []note.Frame, want exampleVector) {
	t.Helper()
	for _, c := range want.Bind {
		spec, limit := parse(t, c.Spec), scope.Parse(c.Scope)
		if diff := cmp.Diff(c.Conflicts, spec.Bind(limit, c.AsOf), cmpopts.EquateEmpty()); diff != "" {
			t.Errorf("conflicts of %s with %s at %s: %s", c.Spec, c.Scope, c.AsOf, diff)
		}
		if bound := parse(t, c.Bound); !cmp.Equal(bound, spec, cmp.AllowUnexported(view.Spec{}, view.Object{})) {
			t.Errorf("%s with %s at %s is bound to %s", c.Spec, c.Scope, c.AsOf, cmp.Diff(bound, spec, cmp.AllowUnexported(view.Spec{}, view.Object{})))
		}
		outside, err := spec.OutOfBounds(t.Context(), b, frames, limit, c.AsOf)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(c.Outside, outside, cmpopts.EquateEmpty()); diff != "" {
			t.Errorf("bounds of %s with %s at %s: %s", c.Spec, c.Scope, c.AsOf, diff)
		}
		if diff := cmp.Diff(c.Graphs, spec.NamedGraphFrames(want.GraphFrames)); diff != "" {
			t.Errorf("graphs of %s: %s", c.Spec, diff)
		}
	}
}

func noteIDs(notes []*note.Note) []string {
	ids := make([]string, len(notes))
	for i, n := range notes {
		ids[i] = n.ID
	}
	return ids
}
