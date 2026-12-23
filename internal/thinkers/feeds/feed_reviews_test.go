package feeds

import (
	"path/filepath"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/reviews"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func verdict(verdict, at string) reviews.Entry {
	return reviews.Entry{
		ADRID: "derived-pr-12", Verdict: verdict, Reviewer: "Ada", At: at, Draft: kind.ObjectOf(kind.ADRDraft{Title: "Split the shop"}),
		Refs: kind.ObjectOf(kind.ADRRefs{PRs: []int{12}, Issues: []int{3}}),
	}
}

func verdictsByLine(t *testing.T, bench *thinkertest.Bench) map[int]thinker.Note[kind.ADRReview] {
	t.Helper()
	notes := make(map[int]thinker.Note[kind.ADRReview])
	for _, n := range thinkertest.Notes[kind.ADRReview](t, bench.Board, reviews.Kind) {
		notes[n.Payload.Line] = n
	}
	return notes
}

func TestEveryLineBecomesANoteAndOnePerDecisionIsInForce(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	bench.Repo.ReviewLog = filepath.Join(t.TempDir(), "reviews.jsonl")
	corrected := verdict(kind.ReviewCorrected, "2026-12-02T09:00:00Z")
	corrected.Reason = new("Releases were slow.")
	add := func(entry reviews.Entry) {
		t.Helper()
		if err := reviews.Append(bench.Repo.ReviewLog, entry); err != nil {
			t.Fatal(err)
		}
	}
	add(verdict(kind.ReviewRejected, "2026-12-01T09:00:00Z"))
	add(corrected)
	runOnce(t, bench, feedReviews{})
	notes := verdictsByLine(t, bench)
	if first := notes[1]; len(notes) != 2 || first.Level != 0 || first.ValidFrom != "2026-12-01T09:00:00Z" || first.Payload.InForce {
		t.Errorf("got %+v", notes)
	}
	second := notes[2]
	if !second.Payload.InForce || second.Payload.Reason != "Releases were slow." ||
		second.Summary != "Ada confirmed with a correction the derived decision derived-pr-12 on 2026-12-02." {
		t.Errorf("got %+v", second.Note)
	}
	// the subject names what the sources of the decision stood for, so a frozen decision can still cite them
	if !hasSubjects(second.Note, note.About("adr", "derived-pr-12"), note.About("pr", "12"), note.About("issue", "3")) {
		t.Errorf("got %v", second.Subjects)
	}

	add(verdict(kind.ReviewWithdrawn, "2026-12-03T09:00:00Z")) // one more line is new input
	runOnce(t, bench, feedReviews{})
	notes = verdictsByLine(t, bench)
	if len(notes) != 3 || notes[1].Payload.InForce || notes[2].Payload.InForce || notes[3].Payload.InForce {
		t.Errorf("got %+v", notes)
	}
	if want := "Ada withdrew the verdict on the derived decision derived-pr-12 on 2026-12-03."; notes[3].Summary != want {
		t.Errorf("got %q, want %q", notes[3].Summary, want)
	}
}

func TestARepositoryWithoutALogHasNoReview(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	bench.Repo.ReviewLog = filepath.Join(t.TempDir(), "missing.jsonl")
	if line := runOnce(t, bench, feedReviews{}); line.Notes != 0 {
		t.Errorf("got %+v", line)
	}
}
