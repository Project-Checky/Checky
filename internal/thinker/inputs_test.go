package thinker_test

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// JSON would read the notes of any kind into any struct and leave the fields empty.
func TestTheTypeOfAnInputIsThatOfItsKind(t *testing.T) {
	t.Parallel()
	manifest := thinker.Manifest{ID: "t.reader", Frame: note.RepoFrame, Consumes: thinker.Needs("question")}
	rc := thinker.NewRun(thinker.Setup{
		Thinker: declared(manifest), Manifest: manifest, Frame: note.WholeRepo(), Inputs: []thinker.InputIDs{{Kind: "question"}},
	})
	const want = "inputs of t.reader: the payload of question is a kind.Question, not a kind.RepoSnapshot"
	_, all := rc.Inputs[kind.RepoSnapshot](t.Context(), "question")
	_, inFrame := rc.InputsIn[kind.RepoSnapshot](t.Context(), "question", "repo")
	_, one := rc.One[kind.RepoSnapshot](t.Context(), "question")
	for name, err := range map[string]error{"Inputs": all, "InputsIn": inFrame, "One": one} {
		if err == nil || err.Error() != want {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
