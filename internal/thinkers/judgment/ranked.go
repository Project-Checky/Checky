package judgment

import (
	"context"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

// rankedCandidate is a finding with its place in the ranking.
type rankedCandidate struct {
	ranked    thinker.Note[kind.FindingRanked]
	candidate thinker.Note[kind.FindingCandidate]
}

// topCandidates returns the first count findings of the ranking that hold something to assess. One that only says that
// a source is missing is left out, and one whose candidate is not on the board is recorded as refused.
func topCandidates(ctx context.Context, rc *thinker.Run, count int) ([]rankedCandidate, error) {
	ranking, err := modelrun.TopRanked(ctx, rc, count)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(ranking))
	for i, ranked := range ranking {
		ids[i] = ranked.Payload.Finding
	}
	notes, err := rc.Board.GetMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*note.Note, len(notes))
	for _, n := range notes {
		byID[n.ID] = n
	}
	var top []rankedCandidate
	for _, ranked := range ranking {
		n := byID[ranked.Payload.Finding]
		if n == nil {
			rc.Reject(note.Rejection{
				What: "item", Reason: "the finding.candidate of the ranked note is not on the board", Kind: "finding.ranked", Summary: ranked.Summary,
			})
			continue
		}
		candidate, err := thinker.As[kind.FindingCandidate](n)
		if err != nil {
			return nil, err
		}
		if candidate.Payload.AnalysisStatus != kind.NotAnalysed {
			top = append(top, rankedCandidate{ranked, candidate})
		}
	}
	return top, nil
}

// keepEarlier keeps the answer an earlier run of this thinker got for the same input, and reports whether there was one.
func keepEarlier(ctx context.Context, rc *thinker.Run, anchor, key string) (bool, error) {
	old, err := modelrun.Earlier(ctx, rc, anchor, key)
	if err != nil || len(old) == 0 {
		return false, err
	}
	return true, rc.Keep(old[0])
}
