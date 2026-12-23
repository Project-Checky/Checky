// Package reviews knows how the verdicts of humans on derived decisions reach an analysis.
//
// The review log is one file per repository, one verdict per line, only appended. feed.reviews turns its lines into
// adr.review notes, and the thinkers behind them follow (docs/adr/0234, 0270).
package reviews

import (
	"context"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// Kind is the kind of a verdict on the board.
const Kind = "adr.review"

// MetaFollowed is the key of the last line of the review log that a complete round has taken into account, see
// board.Reader.Meta.
const MetaFollowed = "reviews_followed"

// Affected returns the ids of the thinkers a new verdict can change: those that write verdicts, those that read them,
// and those that read what these write.
func Affected(thinkers []thinker.Registered) map[string]bool {
	kinds, found := map[string]bool{Kind: true}, make(map[string]bool)
	add := func(m thinker.Manifest) {
		found[m.ID] = true
		for _, name := range m.Produces {
			kinds[name] = true
		}
	}
	for _, t := range thinkers {
		for _, name := range t.Manifest.Produces {
			if name == Kind {
				found[t.Manifest.ID] = true
			}
		}
	}
	for grew := true; grew; {
		grew = false
		for _, t := range thinkers {
			if !found[t.Manifest.ID] && consumesAny(t.Manifest, kinds) {
				add(t.Manifest)
				grew = true
			}
		}
	}
	return found
}

func consumesAny(m thinker.Manifest, kinds map[string]bool) bool {
	for _, in := range m.Consumes {
		if kinds[in.Kind] {
			return true
		}
	}
	return false
}

// Notes is the part of a board this package reads.
type Notes interface {
	Notes(ctx context.Context, q board.Query) ([]*note.Note, error)
}

// LastLine returns the last line of the review log that the board holds as a note, 0 for none. The log is only
// appended, so every line up to this one is on the board.
func LastLine(ctx context.Context, b Notes) (int, error) {
	verdicts, err := verdictsOf(ctx, b)
	if err != nil {
		return 0, err
	}
	last := 0
	for _, verdict := range verdicts {
		last = max(last, verdict.Line)
	}
	return last, nil
}

func verdictsOf(ctx context.Context, b Notes) ([]kind.ADRReview, error) {
	notes, err := b.Notes(ctx, board.Query{Kind: Kind})
	if err != nil {
		return nil, err
	}
	verdicts := make([]kind.ADRReview, 0, len(notes))
	for _, n := range notes {
		verdict, err := note.PayloadOf[kind.ADRReview](n)
		if err != nil {
			return nil, err
		}
		verdicts = append(verdicts, verdict)
	}
	return verdicts, nil
}

// Pending are the verdicts the analysis has not followed yet.
type Pending struct {
	Decisions int     `json:"pending"` // that such a verdict is about
	Since     *string `json:"since"`   // the time of the oldest of these verdicts, nil for none
}

// Followed is the part of a board Waiting reads.
type Followed interface {
	Notes
	Meta(ctx context.Context, key string, into any) (found bool, err error)
}

// Waiting returns the verdicts behind the last line of the review log that a run of everything behind decisions has
// covered (docs/adr/0270). The board shows such a verdict already. Rules, drift verdicts, judgments and topics still
// stand on the decisions as they were before it.
func Waiting(ctx context.Context, b Followed) (Pending, error) {
	followed := 0
	if _, err := b.Meta(ctx, MetaFollowed, &followed); err != nil {
		return Pending{}, err
	}
	verdicts, err := verdictsOf(ctx, b)
	if err != nil {
		return Pending{}, err
	}
	var pending Pending
	decisions := make(map[string]bool)
	for _, verdict := range verdicts {
		if verdict.Line <= followed {
			continue
		}
		decisions[verdict.ADRID] = true
		if pending.Since == nil || verdict.At < *pending.Since {
			pending.Since = &verdict.At
		}
	}
	pending.Decisions = len(decisions)
	return pending, nil
}
