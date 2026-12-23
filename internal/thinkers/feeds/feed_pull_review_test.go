package feeds

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func TestEveryReviewedPullRequestBecomesANote(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	runOnce(t, bench, feedPullReview{})
	notes := make(map[int]thinker.Note[kind.PullReview])
	for _, n := range thinkertest.Notes[kind.PullReview](t, bench.Board, "github.review") {
		notes[n.Payload.Number] = n
	}
	if _, ok := notes[20]; ok || len(notes) != 20 { // #20 has no row
		t.Fatalf("got %d notes", len(notes))
	}
	ten := notes[10]
	if ten.Level != 0 || ten.Frame != "repo" || ten.Thinker != "feed.pull_review" || ten.ValidFrom != "2025-04-07T10:00:00Z" ||
		!hasSubjects(ten.Note, note.About("pr", "10"), note.About("person", "ben")) ||
		*ten.Locator.URL != "https://github.com/example/shop/pull/10" {
		t.Errorf("got %+v", ten.Note)
	}
	if p := ten.Payload; p.Approvals != 1 || p.ChangesRequested != 1 || p.ReviewComments != 6 {
		t.Errorf("got %+v", p)
	}
	if want := "Pull request #10 was merged by ada on 2025-04-07 with 1 approval, 6 review comments and 8 changed lines."; ten.Summary != want {
		t.Errorf("got %q, want %q", ten.Summary, want)
	}
	if p := notes[15].Payload; orNone(p.MergedBy) != "ada" || p.Author != "ada" {
		t.Errorf("got %+v", p)
	}
}

func TestOddRowsOfReviews(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	useCache(t, bench, map[string]string{"reviews.jsonl": `{"number": 1, "merged_at": "2025-01-01T00:00:00Z", "approvals": "two", "author_type": "Organization"}` +
		"\n" + `{"number": 2, "created_at": "2025-01-01T00:00:00Z"}` + "\n" + `{"title": "no number"}` + "\nnot json\n"})
	if line := runOnce(t, bench, feedPullReview{}); line.Rejected != 1 { // the row without merged_at
		t.Errorf("got %+v", line)
	}
	notes := thinkertest.Notes[kind.PullReview](t, bench.Board, "github.review")
	if len(notes) != 1 {
		t.Fatalf("got %d notes", len(notes))
	}
	if p := notes[0].Payload; p.Approvals != 0 || p.AuthorType != kind.AuthorUser || !p.ReviewsComplete || p.MergedBy != nil {
		t.Errorf("got %+v", p)
	}
	if !hasSubjects(notes[0].Note, note.About("pr", "1")) { // no author, no person
		t.Errorf("got %v", notes[0].Subjects)
	}
}
