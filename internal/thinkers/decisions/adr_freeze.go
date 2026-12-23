package decisions

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/reviews"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// freezeConfirmed writes the decisions humans confirmed. What they said comes first and costs nothing: neither a
// confirmed nor a rejected decision is written from a model answer again.
func (r *retro) freezeConfirmed(ctx context.Context) error {
	for _, id := range slices.Sorted(maps.Keys(r.reviews)) {
		if review := r.reviews[id]; reviews.Accepts(review.Payload.Verdict) {
			if err := r.freeze(ctx, review); err != nil {
				return err
			}
		}
	}
	return nil
}

// freeze writes a decision a human confirmed, from the text the reviewer saw. No model is asked.
//
// The pack is the review and the sources of the draft that are still on the board. The review names the pull requests,
// issues and commits of the draft in its subject, so the text passes the gate when a source has another id by now.
func (r *retro) freeze(ctx context.Context, review thinker.Note[kind.ADRReview]) error {
	said := review.Payload
	draft, err := kind.DecodeObject[kind.ADRDraft](said.Draft)
	if err != nil {
		r.rc.Reject(note.Rejection{What: "note", Reason: "the draft of the review: " + err.Error(), Kind: "adr", Summary: review.Summary})
		return nil
	}
	if draft.Title == "" || draft.Decision == "" {
		r.rc.Reject(note.Rejection{What: "note", Reason: "the review holds no text of the decision", Kind: "adr", Summary: review.Summary})
		return nil
	}
	found, err := r.rc.Board.GetMany(ctx, slices.Concat(draft.Sources, draft.ReasonSources))
	if err != nil {
		return err
	}
	pack, there := []string{review.ID}, make(map[string]bool)
	for _, n := range found {
		if n.Kind != "adr.review" {
			pack = append(pack, n.ID)
			there[n.ID] = true
		}
	}
	gone := func(id string) bool { return !there[id] }
	payload := kind.ADR{
		ADRID: said.ADRID, Title: draft.Title, Origin: kind.OriginConfirmed, ADRStatus: kind.ADRAccepted, Date: draft.Date,
		KindReason: draft.KindReason.Or(""), Context: draft.Context, Decision: draft.Decision, Reason: draft.Reason,
		Alternatives: draft.Alternatives, Consequences: draft.Consequences,
		Sources:       distinct(append(slices.DeleteFunc(slices.Clone(draft.Sources), gone), review.ID)),
		ReasonSources: slices.Sorted(slices.Values(slices.DeleteFunc(slices.Clone(draft.ReasonSources), gone))),
		Model:         draft.Model.Or(""), Changepoint: kind.SomeOrNull(draft.Changepoint.Pointer()), Change: kind.SomeOrNull(draft.Change.Pointer()),
		Kind: draft.Kind.Or(""), Signals: draft.Signals.Or(kind.ADRSignals{}), KindUnsure: draft.KindUnsure.Or(false),
		Review:       &kind.ADRVote{Verdict: said.Verdict, Reviewer: said.Reviewer, At: said.At, Comment: said.Comment, Note: review.ID},
		ReviewReason: said.Reason, ReviewOptions: said.Alternatives,
	}
	date := ""
	if draft.Date != nil {
		date = *draft.Date
	}
	n, err := r.rc.Emit(note.Draft{
		Kind: "adr", Summary: "Derived decision (confirmed by " + cmp.Or(said.Reviewer, "a human") + "): " + draft.Title,
		Subjects: decisionSubjects(said.ADRID, slices.Sorted(slices.Values(draft.Modules))), Payload: payload,
		ValidFrom: cmp.Or(date, review.ValidFrom), Status: note.Active, Confidence: draft.Confidence.Pointer(),
	}, thinker.From(pack...), thinker.WithPack(pack...))
	if err != nil || n == nil {
		return err
	}
	r.known = append(r.known, newKnown(thinker.Note[kind.ADR]{Note: n, Payload: payload}))
	r.frozen++
	relateEvidence(r.rc, n.ID, payload.Sources, payload.ReasonSources)
	return nil
}
