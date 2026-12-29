package round

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/reviews"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// ApplyMode says when the analysis behind the decisions follows a verdict (docs/adr/0270).
type ApplyMode string

// The modes. With Later a verdict is recorded and shown, nothing more: the rest follows with checky apply-reviews or
// with the next regular run, and the decisions page says how many verdicts wait. With Now every verdict runs the rest at
// once, which can take minutes and calls models.
const (
	Later ApplyMode = "later"
	Now   ApplyMode = "now"
)

// ApplyModeOf returns CHECKY_REVIEW_APPLY, else the limit review_apply of the repository, else Later. Another value is
// an *InputError.
func ApplyModeOf(repo *config.Repo, env llm.Env) (ApplyMode, error) {
	const variable = "CHECKY_REVIEW_APPLY"
	text := cmp.Or(env(variable), repo.Limits.ReviewApply, string(Later))
	mode := ApplyMode(strings.ToLower(textutil.TrimSpace(text)))
	if mode != Later && mode != Now {
		return "", &InputError{fmt.Sprintf("%s and the limit review_apply are one of: %s, %s, not %s", variable, Later, Now, textutil.Quote(string(mode)))}
	}
	return mode, nil
}

// ShowVerdict returns the thinkers that make a verdict visible, without a model.
func ShowVerdict() []string { return []string{"feed.reviews", "adr.retro"} }

// heldForReviews returns the thinkers a round leaves out: those behind the decisions, while verdicts wait, the mode is
// Later and the snapshots and thinkers are the ones of the last run. A new commit moves the head, and then everything runs.
func (s Setup) heldForReviews(ctx context.Context, repo *config.Repo, b *board.Board, r *runner.Runner) (held []string, waiting int, err error) {
	mode, err := ApplyModeOf(repo, s.Env)
	if err != nil || mode != Later {
		return nil, 0, err
	}
	pending, err := reviews.Waiting(ctx, b)
	if err != nil || pending.Decisions == 0 {
		return nil, 0, err
	}
	recorded, err := recordedFrames(ctx, b.Reader)
	if err != nil || !slices.Equal(recorded, r.Frames()) {
		return nil, 0, err
	}
	// a feature was switched on or off: what is behind the decisions must follow, or it shows what is gone
	if same, err := sameWriters(ctx, b.Reader, r); err != nil || !same {
		return nil, 0, err
	}
	behind := reviews.Affected(r.Order())
	for _, id := range ShowVerdict() {
		delete(behind, id)
	}
	return slices.Sorted(maps.Keys(behind)), pending.Decisions, nil
}

func recordedFrames(ctx context.Context, b *board.Reader) (frames []note.Frame, err error) {
	_, err = b.Meta(ctx, board.MetaFrames, &frames)
	return frames, err
}
