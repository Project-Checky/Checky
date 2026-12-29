package export

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/note"
)

func TestARefusedCommentDoesNotShowItsSummary(t *testing.T) {
	t.Parallel()
	all := []note.Rejection{{Kind: "github.comment", Summary: "secret", Reason: "r"}, {Kind: "adr", Summary: "open"}, {What: "relation", Summary: "a to b"}}
	got := shownRejections(all)
	if got[0].Summary != "" || got[0].Reason != "r" || got[1].Summary != "open" || got[2].Summary != "a to b" {
		t.Errorf("got %+v", got)
	}
	if all[0].Summary != "secret" {
		t.Error("the run itself was changed")
	}
}
