package reviews_test

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/reviews"
	"github.com/Project-Checky/Checky/internal/thinker"
)

func entry(id, verdict, at string) reviews.Entry {
	return reviews.Entry{ADRID: id, Verdict: verdict, Reviewer: "Ada", At: at}
}

func TestTheLogIsOnlyAppendedAndTheLastLineAboutADecisionHolds(t *testing.T) {
	t.Parallel()
	log := filepath.Join(t.TempDir(), "reviews", "shop.jsonl")
	if entries, err := reviews.Read(log); err != nil || len(entries) != 0 {
		t.Fatalf("got %v, %v for a missing log", entries, err)
	}
	for _, e := range []reviews.Entry{
		entry("derived-pr-12", "rejected", "2026-12-01T09:00:00Z"), entry("derived-pr-13", "confirmed", "2026-12-01T10:00:00Z"),
		entry("derived-pr-12", "confirmed", "2026-12-02T09:00:00Z"), entry("derived-pr-13", "withdrawn", "2026-12-03T09:00:00Z"),
	} {
		if err := reviews.Append(log, e); err != nil {
			t.Fatal(err)
		}
	}
	text, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	broken := "not json\n{\"adr_id\": \"derived-pr-14\", \"verdict\": \"maybe\"}\n{\"verdict\": \"confirmed\"}\n[]\n"
	// a comment with a line separator of Unicode is two lines for the reader
	broken += "{\"adr_id\": \"derived-pr-15\", \"verdict\": \"confirmed\", \"comment\": \"a\u2028b\"}\n"
	if err := os.WriteFile(log, append(text, broken...), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := reviews.Read(log)
	if err != nil {
		t.Fatal(err)
	}
	var verdicts []string
	for _, e := range entries {
		verdicts = append(verdicts, e.Verdict)
	}
	if !slices.Equal(verdicts, []string{"rejected", "confirmed", "confirmed", "withdrawn"}) {
		t.Errorf("got %q", verdicts)
	}
	if got := reviews.InForce(entries); !maps.Equal(got, map[string]int{"derived-pr-12": 2}) { // the withdrawn one has no verdict
		t.Errorf("got %v", got)
	}
}

// The fields a line has, for the programs that read the log.
func TestALineOfTheLog(t *testing.T) {
	t.Parallel()
	log := filepath.Join(t.TempDir(), "shop.jsonl")
	corrected := entry("a", kind.ReviewCorrected, "2026-12-01T09:00:00Z")
	corrected.Reason, corrected.Alternatives = new("slow"), new("")
	corrected.Draft, corrected.Refs = kind.ObjectOf(map[string]string{"title": "T <1>"}), kind.ObjectOf(kind.ADRRefs{PRs: []int{12}})
	rejected := entry("b", kind.ReviewRejected, "2026-12-01T09:00:00Z")
	rejected.Ground = kind.GroundNotArchitecture
	for _, e := range []reviews.Entry{corrected, rejected} {
		if err := reviews.Append(log, e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"adr_id":"a","alternatives":"","at":"2026-12-01T09:00:00Z","comment":"","draft":{"title":"T <1>"},"reason":"slow",` +
		`"refs":{"commits":[],"issues":[],"prs":[12]},"reviewer":"Ada","verdict":"corrected"}` + "\n" +
		`{"adr_id":"b","at":"2026-12-01T09:00:00Z","comment":"","ground":"not_architecture","reviewer":"Ada","verdict":"rejected"}` + "\n"
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// fakeBoard holds verdicts and the line up to which a round has followed them.
type fakeBoard struct {
	verdicts []kind.ADRReview
	followed int
}

func (b fakeBoard) Notes(context.Context, board.Query) ([]*note.Note, error) {
	notes := make([]*note.Note, 0, len(b.verdicts))
	for _, verdict := range b.verdicts {
		spec, _ := kind.Lookup(reviews.Kind)
		payload, err := spec.Normalize(verdict)
		if err != nil {
			return nil, err
		}
		notes = append(notes, &note.Note{Kind: reviews.Kind, Payload: payload})
	}
	return notes, nil
}

func (b fakeBoard) Meta(_ context.Context, key string, into any) (bool, error) {
	line, ok := into.(*int)
	if !ok || key != reviews.MetaFollowed || b.followed == 0 {
		return false, nil
	}
	*line = b.followed
	return true, nil
}

func TestWaiting(t *testing.T) {
	t.Parallel()
	verdicts := []kind.ADRReview{
		{ADRID: "a", Verdict: "confirmed", At: "2026-12-01T09:00:00Z", Line: 1},
		{ADRID: "b", Verdict: "confirmed", At: "2026-12-03T09:00:00Z", Line: 2},
		{ADRID: "b", Verdict: "withdrawn", At: "2026-12-04T09:00:00Z", Line: 3}, // still one decision that waits
	}
	for _, tt := range []struct {
		name    string
		board   fakeBoard
		pending int
		since   string
	}{
		{"an empty board", fakeBoard{}, 0, ""},
		{"nothing followed yet", fakeBoard{verdicts: verdicts}, 2, "2026-12-01T09:00:00Z"},
		{"the first line followed", fakeBoard{verdicts: verdicts, followed: 1}, 1, "2026-12-03T09:00:00Z"},
		{"all followed", fakeBoard{verdicts: verdicts, followed: 3}, 0, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := reviews.Waiting(t.Context(), tt.board)
			if err != nil {
				t.Fatal(err)
			}
			since := ""
			if got.Since != nil {
				since = *got.Since
			}
			if got.Decisions != tt.pending || since != tt.since {
				t.Errorf("got %d since %q, want %d since %q", got.Decisions, since, tt.pending, tt.since)
			}
		})
	}
	if last, err := reviews.LastLine(t.Context(), fakeBoard{verdicts: verdicts}); err != nil || last != 3 {
		t.Errorf("got the last line %d, %v", last, err)
	}
}

func TestAffected(t *testing.T) {
	t.Parallel()
	registered := func(id string, produces string, consumes ...string) thinker.Registered {
		return thinker.Registered{Manifest: thinker.Manifest{ID: id, Produces: []string{produces}, Consumes: thinker.Optional(consumes...)}}
	}
	got := reviews.Affected([]thinker.Registered{
		registered("detector.rules", "finding.candidate", "adr"), registered("adr.retro", "adr", "change", reviews.Kind),
		registered("link.change", "change", "git.commit"), registered("feed.reviews", reviews.Kind), registered("feed.git", "git.commit"),
	})
	if want := []string{"adr.retro", "detector.rules", "feed.reviews"}; !slices.Equal(slices.Sorted(maps.Keys(got)), want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestVerdicts(t *testing.T) {
	t.Parallel()
	for verdict, accepts := range map[string]bool{"confirmed": true, "corrected": true, "rejected": false, "withdrawn": false} {
		if !slices.Contains(reviews.Verdicts(), verdict) || reviews.Accepts(verdict) != accepts {
			t.Errorf("%s: got %v", verdict, reviews.Accepts(verdict))
		}
	}
	if !slices.Equal(reviews.Grounds(), []string{"not_architecture"}) {
		t.Errorf("got %q", reviews.Grounds())
	}
}
