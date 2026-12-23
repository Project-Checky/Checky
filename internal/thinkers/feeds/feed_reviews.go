package feeds

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strconv"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/reviews"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// feedReviews writes the verdicts humans gave on derived decisions, from the review log of the repository.
//
// One note per line of the log, so the history of a decision stays readable: who said what, and when. in_force marks
// the line whose verdict holds. The subject names the decision and the pull requests, issues and commits its sources
// stood for, so a decision frozen from this note can still cite them when the notes it was written from are gone. See
// package reviews and docs/adr/0234.
type feedReviews struct{}

func (feedReviews) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "feed.reviews", Version: "1.0.0", Type: thinker.Feeder, Level: 0, Stage: 3, Frame: note.RepoFrame,
		Sources:  []string{"review log"},
		Produces: []string{reviews.Kind},
	}
}

func (feedReviews) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	entries, err := reviews.Read(rc.Repo.ReviewLog)
	if err != nil {
		return nil, err
	}
	lines := make([]jsontext.Value, 0, len(entries))
	for _, entry := range entries {
		lines = append(lines, entry.Text)
	}
	return lines, nil
}

func (feedReviews) Run(_ context.Context, rc *thinker.Run) error {
	entries, err := reviews.Read(rc.Repo.ReviewLog)
	if err != nil {
		return err
	}
	holds := reviews.InForce(entries)
	for i, entry := range entries {
		last, held := holds[entry.ADRID]
		draft, err := verdictNote(entry, i+1, held && last == i)
		if err != nil {
			return fmt.Errorf("line %d of the review log: %w", i+1, err)
		}
		if _, err := rc.Emit(draft); err != nil {
			return err
		}
	}
	rc.Logf("%d reviews, %d in force", len(entries), len(holds))
	return nil
}

func verdictNote(entry reviews.Logged, line int, inForce bool) (note.Draft, error) {
	// the note holds all of the line, also what this version does not know, and the gate says what it lacks
	var payload map[string]any
	if err := json.Unmarshal(entry.Text, &payload); err != nil {
		return note.Draft{}, err
	}
	payload["line"], payload["in_force"] = line, inForce

	refs, err := kind.DecodeObject[kind.ADRRefs](entry.Refs)
	if err != nil {
		return note.Draft{}, err
	}
	about := []note.Subject{note.About("adr", entry.ADRID)}
	for _, number := range refs.PRs {
		about = append(about, note.About("pr", strconv.Itoa(number)))
	}
	for _, number := range refs.Issues {
		about = append(about, note.About("issue", strconv.Itoa(number)))
	}
	for _, sha := range refs.Commits {
		about = append(about, note.About("commit", sha))
	}
	return note.Draft{
		Kind: reviews.Kind, Payload: payload, Subjects: about, ValidFrom: cmp.Or(entry.At, note.Always),
		Summary: fmt.Sprintf("%s %s the derived decision %s on %s.", cmp.Or(entry.Reviewer, "someone"),
			verdictWords(entry.Verdict), entry.ADRID, textutil.Truncate(entry.At, 10)),
	}, nil
}

func verdictWords(verdict string) string {
	switch verdict {
	case kind.ReviewCorrected:
		return "confirmed with a correction"
	case kind.ReviewWithdrawn:
		return "withdrew the verdict on"
	}
	return verdict
}
