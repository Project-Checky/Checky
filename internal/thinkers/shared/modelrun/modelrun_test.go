package modelrun

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/internal/vectors"
)

// named is a fake gateway with another identity.
type named struct {
	llm.Fake

	identity string
}

func (g named) Identity(string) string { return g.identity }

func newRun(identity string) *thinker.Run {
	return thinker.NewRun(thinker.Setup{
		Manifest: thinker.Manifest{ID: "t.model", Version: "1.2.0"},
		Repo:     &config.Repo{Limits: config.Limits{ModelSnapshots: []string{"head", "t0"}}},
		Frame:    note.Frame{Type: note.SnapshotFrame, Key: "snap:c0", Label: "head"},
		Access:   thinker.ModelAccess{Gateway: named{identity: identity}},
	})
}

func TestInputKeys(t *testing.T) {
	t.Parallel()
	for _, tt := range vectors.Read[[]struct {
		Identity string
		IDs      []string
		Sent     jsontext.Value
		Model    bool
		Key      string
	}](t, "keys") {
		rc := newRun(tt.Identity)
		var key string
		var err error
		switch sent := tt.Sent.Kind() != jsontext.KindNull; {
		case sent && tt.Model:
			key, err = InputKeyOf(rc, tt.Sent, tt.IDs...)
		case sent:
			continue // no thinker needs a request without a model
		case tt.Model:
			key, err = InputKey(rc, tt.IDs...)
		default:
			key, err = InputKeyWithoutModel(rc, tt.IDs...)
		}
		if err != nil || key != tt.Key {
			t.Errorf("%s %v %s, model %v: got %s, %v, want %s", tt.Identity, tt.IDs, tt.Sent, tt.Model, key, err, tt.Key)
		}
	}
}

func TestInModelSnapshots(t *testing.T) {
	t.Parallel()
	rc := newRun("fake")
	if !InModelSnapshots(rc) {
		t.Error("head is a snapshot for models")
	}
	rc.Frame.Label = "t1"
	if InModelSnapshots(rc) {
		t.Error("t1 is no snapshot for models")
	}
}

func TestModules(t *testing.T) {
	t.Parallel()
	n := &note.Note{Subjects: []note.Subject{note.About("module", "b"), note.About("file", "x"), note.About("module", "a"), note.About("module", "b")}}
	if got := Modules(n); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("got %v", got)
	}
}

func TestGateProblem(t *testing.T) {
	t.Parallel()
	want := vectors.Read[struct {
		Pack []struct {
			ID, Kind, Summary string
			Payload           jsontext.Value
			Subject           []note.Subject
		}
		Cases []struct {
			Texts   []string
			Cited   []kind.EvidenceRef
			Problem string
		}
	}](t, "gate")
	var pack []*note.Note
	for _, n := range want.Pack {
		pack = append(pack, &note.Note{ID: n.ID, Kind: n.Kind, Summary: n.Summary, Payload: n.Payload, Subjects: n.Subject})
	}
	for _, tt := range want.Cases {
		if got := GateProblem(pack, tt.Texts, tt.Cited); got != tt.Problem {
			t.Errorf("%q: got %q, want %q", tt.Texts, got, tt.Problem)
		}
	}
}

type answer struct {
	N int `json:"n"`
}

func TestAskChecked(t *testing.T) {
	t.Parallel()
	want := vectors.Read[struct{ Extra []string }](t, "retry").Extra
	for _, tt := range []struct {
		name    string
		check   func(answer) string
		asked   []string
		problem string
		n       int
	}{
		{"a good answer", func(answer) string { return "" }, want[:1], "", 1},
		{"a good second answer", func(a answer) string {
			if a.N == 1 {
				return "the answer is `bad`"
			}
			return ""
		}, want, "", 2},
		{"two bad answers", func(answer) string { return "the answer is `bad`" }, want, "the answer is `bad`", 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var asked []string
			got, err := AskChecked(t.Context(), func(_ context.Context, extra string) (llm.Result, error) {
				asked = append(asked, extra)
				n := string(rune('0' + len(asked)))
				return llm.Result{Data: jsontext.Value(`{"z":"é \"q\"","a":[1,2.5,null],"n":` + n + `}`)}, nil
			}, tt.check, "Do better.")
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.asked, asked); diff != "" {
				t.Errorf("requests (- want, + got):\n%s", diff)
			}
			if got.Problem != tt.problem || got.Answer.N != tt.n {
				t.Errorf("got answer %d with the problem %q", got.Answer.N, got.Problem)
			}
		})
	}
}

func TestAskCheckedReturnsTheErrorOfTheModel(t *testing.T) {
	t.Parallel()
	refused := llm.Errorf(llm.ErrRefused, "no")
	_, err := AskChecked(t.Context(), func(context.Context, string) (llm.Result, error) { return llm.Result{}, refused },
		func(answer) string { return "" }, "")
	if !errors.Is(err, llm.ErrRefused) {
		t.Errorf("got %v", err)
	}
}

func TestAnswerOf(t *testing.T) {
	t.Parallel()
	result := llm.Result{Data: jsontext.Value(`{"a":{"noul":0.5,"choice":"x"},"b":{"noul":true,"score":2,"confidence":"high"},"c":3}`)}
	for question, want := range map[string]Answer{
		"a": {Noul: new(0.5), Choice: new("x")},
		"b": {Score: new(2.0)},
		"c": {},
		"d": {},
	} {
		if diff := cmp.Diff(want, AnswerOf(result, question)); diff != "" {
			t.Errorf("%s (- want, + got):\n%s", question, diff)
		}
	}
	if got := AnswerOf(llm.Result{Data: jsontext.Value(`[]`)}, "a"); got != (Answer{}) {
		t.Errorf("a list answers no question, got %+v", got)
	}
}
