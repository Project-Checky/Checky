package decisions

import (
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// reviewOf is a line of the review log about a draft, as checky review writes it.
func reviewOf(n thinker.Note[kind.ADR], verdict string) kind.ADRReview {
	p := n.Payload
	return kind.ADRReview{
		ADRID: p.ADRID, Verdict: verdict, Reviewer: "Ada", At: "2026-12-01T09:00:00Z",
		Draft: kind.ObjectOf(kind.ADRDraft{
			Title: p.Title, Context: p.Context, Decision: p.Decision, Reason: p.Reason, Alternatives: p.Alternatives,
			Consequences: p.Consequences, Date: p.Date, Sources: p.Sources, ReasonSources: p.ReasonSources, Modules: n.Refs("module"),
			Model: kind.Some(p.Model), Changepoint: p.Changepoint, Change: p.Change, Confidence: kind.SomeOrNull(n.Confidence),
			Kind: kind.Some(p.Kind), KindReason: kind.Some(p.KindReason), KindUnsure: kind.Some(p.KindUnsure), Signals: kind.Some(p.Signals),
		}),
		Refs: kind.ObjectOf(kind.ADRRefs{PRs: []int{10}}),
	}
}

func TestAConfirmedDraftIsFrozen(t *testing.T) {
	t.Parallel()
	b := newRetroBench(t, repository(t), everything, nil)
	b.play(t, withDecision(), step())
	before := b.wantDrafts(t, firstDraft)[firstDraft]
	b.wantCalls(t, 2) // pr:30 is one of the changes of the step
	said := reviewOf(before, kind.ReviewCorrected)
	said.Reason, said.Comment = "Invoices were wrong after a price change.", "I was in that meeting."
	b.play(t, withDecision(), step(), reviewsStub(said))
	b.wantCalls(t, 2) // the two calls of the first run
	confirmed := b.wantDrafts(t, firstDraft)[firstDraft]
	p := confirmed.Payload
	if p.Origin != kind.OriginConfirmed || p.ADRStatus != kind.ADRAccepted || confirmed.Status != note.Active ||
		confirmed.Summary != "Derived decision (confirmed by Ada): "+before.Payload.Title {
		t.Errorf("got %+v", confirmed.Note)
	}
	// the text of the model stays, the words of the reviewer stand next to it
	if p.Decision != before.Payload.Decision || p.Reason != "" || p.Kind != "structure" || p.KindReason != before.Payload.KindReason ||
		!p.Signals.MovedGraph.Or(false) || *p.Signals.BuildFiles || p.ReviewReason != said.Reason {
		t.Errorf("got %+v", p)
	}
	reviews := thinkertest.Notes[kind.ADRReview](t, b.Board, "adr.review")
	if len(reviews) != 1 || *p.Review != (kind.ADRVote{Verdict: "corrected", Reviewer: "Ada", At: said.At, Comment: said.Comment, Note: reviews[0].ID}) {
		t.Errorf("got the review %+v", p.Review)
	}
	if !containsAll(p.Sources, append(before.Payload.Sources, reviews[0].ID)) || !slices.Equal(targets(t, b.Board, confirmed.ID, note.Evidence), p.Sources) {
		t.Errorf("got the sources %v", p.Sources)
	}
	if got := b.coverage(t).Decisions; got != 1 {
		t.Errorf("got %d decisions", got)
	}
}

func TestAReviewWithoutAUsableDraftIsRefused(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		draft  kind.Object
		reason string
	}{
		"no draft":     {kind.Object{}, "the review holds no text of the decision"},
		"no decision":  {kind.ObjectOf(map[string]any{"title": "T"}), "the review holds no text of the decision"},
		"broken draft": {kind.ObjectOf(map[string]any{"title": 5}), "the draft of the review: "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newRetroBench(t, repository(t), nothing, nil)
			b.play(t, exampleChanges(), reviewsStub(kind.ADRReview{ADRID: "derived-pr-5", Verdict: "confirmed", Reviewer: "Ada", At: "2026-12-01T09:00:00Z", Draft: tt.draft}))
			b.wantDrafts(t)
			if got := b.refusedNotes(t); len(got) != 1 || !strings.HasPrefix(got[0], tt.reason) {
				t.Errorf("got %q", got)
			}
		})
	}
}

func TestARejectedDraftIsNotWrittenAndAWithdrawnVerdictBringsItBack(t *testing.T) {
	t.Parallel()
	repo := repository(t)
	b := newRetroBench(t, repo, onlyTheMigration, nil)
	b.play(t, withDecision())
	before := b.wantDrafts(t, eventBusDraft)[eventBusDraft]
	b.wantCalls(t, 1)
	no := reviewOf(before, kind.ReviewRejected)
	no.Comment, no.Ground = "Only a clean-up.", kind.GroundNotArchitecture
	b.play(t, withDecision(), reviewsStub(no))
	b.wantDrafts(t)
	b.wantCalls(t, 1)
	if c := b.coverage(t); c.Decisions != 0 || c.NotArchitecture != 1 { // how often the sorting was wrong, in the eyes of a human
		t.Errorf("got %+v", c)
	}

	// a new board: the change that would lead the rejected decision is not even asked about
	fresh := newRetroBench(t, repo, onlyTheMigration, nil)
	fresh.play(t, withDecision(), reviewsStub(no))
	fresh.wantCalls(t, 0)
	fresh.wantDrafts(t)
	// the verdict says what the change is: it does not wait for a model for ever
	if c := fresh.coverage(t); c.Waiting != 0 || c.Feature != 1 {
		t.Errorf("got %+v", c)
	}

	back := no
	back.Verdict, back.At = kind.ReviewWithdrawn, "2026-12-02T09:00:00Z"
	b.play(t, withDecision(), reviewsStub(no, back))
	b.wantCalls(t, 1) // kept, not asked
	if now := b.wantDrafts(t, eventBusDraft)[eventBusDraft]; now.ID != before.ID {
		t.Errorf("got %s, want %s", now.ID, before.ID)
	}
}
