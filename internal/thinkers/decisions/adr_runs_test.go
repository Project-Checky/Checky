package decisions

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func TestRetroKeepsWhatIsAnsweredAndAsksOnlyAboutANewChange(t *testing.T) {
	t.Parallel()
	b := newRetroBench(t, repository(t), everything, nil)
	b.play(t, exampleChanges(), step())
	b.wantCalls(t, 2)
	first, marks := b.wantDrafts(t, firstDraft)[firstDraft].ID, b.markerIDs(t)
	// one more change, in a module the step does not name: one batch of one change is asked
	b.play(t, withExtra(), step())
	b.wantCalls(t, 3)
	calls := b.calls()
	if got := slices.Collect(maps.Keys(requestOf(t, calls[len(calls)-1]).changeIDs(t))); !slices.Equal(got, []string{"pr:22"}) {
		t.Errorf("got the changes %v", got)
	}
	if now := b.markerIDs(t); !containsAll(now, marks) || len(now) != 3 || b.coverage(t).Read != 5 || b.wantDrafts(t, firstDraft)[firstDraft].ID != first {
		t.Errorf("got the markers %v", now)
	}
	// a change the step read gets another note id (a release names it now): it is not sent to a model again
	released := withExtra()
	released[0].Release = new("1.2.0")
	b.play(t, released, step())
	b.wantCalls(t, 3)
	if got := b.wantDrafts(t, firstDraft)[firstDraft].ID; got != first {
		t.Errorf("got the draft %s, want %s", got, first)
	}
}

func TestRetroStopsAtTheTokenBudgetAndTheNextRunGoesOn(t *testing.T) {
	t.Parallel()
	repo := repository(t)
	repo.Limits.ADRBudgetTokens = 500
	b := newRetroBench(t, repo, everything, nil)
	b.Run(t, step(), changesStub(decisionBody, withDecision()...), triageChange{}) // sorted, free
	b.g.tokens = 1000
	b.play(t, withDecision(), step())
	b.wantCalls(t, 1)
	b.wantDrafts(t) // the oldest change, which holds no decision
	if run := b.wantStatus(t, board.Partial); !strings.Contains(run.Error, "stopped early") {
		t.Errorf("got %q", run.Error)
	}
	if c := b.coverage(t); c.Read != 1 || c.Waiting != 4 { // the page says the record is not complete
		t.Errorf("got %+v", c)
	}
	// the same input again: the run is tried once more and goes on, with nothing lost
	b.play(t, withDecision(), step())
	b.wantCalls(t, 2)
	b.wantDrafts(t, firstDraft)
	b.wantStatus(t, board.Done)
	if c := b.coverage(t); c.Waiting != 0 || len(b.markerIDs(t)) != 2 {
		t.Errorf("got %+v", c)
	}
}

func TestTheEnvironmentSetsTheBudget(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		value string
		want  int
		fails bool
	}{{"", 500, false}, {"100000", 100000, false}, {" 7 ", 7, false}, {"many", 0, true}} {
		rc := &thinker.Run{Repo: &config.Repo{Limits: config.Limits{ADRBudgetTokens: 500}}, Env: func(name string) string {
			if name == "CHECKY_ADR_BUDGET_TOKENS" {
				return tt.value
			}
			return ""
		}}
		if got, err := (adrRetro{}).TokenBudget(rc); got != tt.want || (err != nil) != tt.fails {
			t.Errorf("%q: got %d, %v", tt.value, got, err)
		}
	}
}

func TestRetroKeepsADraftWhenALaterCallStops(t *testing.T) {
	t.Parallel()
	b := newRetroBench(t, repository(t), everything, nil)
	b.play(t, exampleChanges(), step())
	draft := b.wantDrafts(t, firstDraft)[firstDraft]
	b.g.answer = answering(t, everything, func(call, request, retroAnswer) (any, error) {
		return nil, llm.Errorf(llm.ErrUnavailable, "service stopped")
	})
	b.play(t, withExtra(), step())
	b.wantStatus(t, board.Partial)
	if now := b.wantDrafts(t, firstDraft)[firstDraft]; now.ID != draft.ID || b.coverage(t).Waiting != 1 ||
		!slices.Equal(targets(t, b.Board, draft.ID, note.Evidence), draft.Payload.Sources) {
		t.Errorf("got %+v", now)
	}
}

func TestAStepWithTwoUnrelatedRestructuringsGivesTwoDrafts(t *testing.T) {
	t.Parallel()
	const pricingDraft = "derived-commit-0a1b2c3d4e5f"
	b := newRetroBench(t, repository(t), everything, func(_ call, r request, a retroAnswer) (any, error) {
		if !r.isStep() {
			return a, nil
		}
		changes, billing, pricing := r.changeIDs(t), a.Decisions[0], a.Decisions[0]
		pull := changes["pr:10"]
		billing.Title, billing.Sources = "Billing reads orders", []string{r.ids("drift.item")[0], pull}
		billing.Reason, billing.ReasonSources = "PR #10 says that invoices need the current order state.", []string{pull}
		pricing.Title, pricing.Sources = "Rework order pricing", []string{changes["commit:0a1b2c3d4e5f"]}
		return retroAnswer{Decisions: []retroEntry{billing, pricing}, Features: []string{}}, nil
	})
	b.play(t, exampleChanges(), step())
	found := b.wantDrafts(t, pricingDraft, firstDraft)
	for _, tt := range []struct {
		id, date   string
		modules    []string // the modules of the step that the cited changes touch
		confidence float64  // a stated reason and a measured difference raise it, a lone commit without a reason does not
		unsure     bool     // a cited difference of the graph is a measured change of it, the lone commit has none
	}{
		{firstDraft, "2025-04-07T10:00:00Z", []string{"billing"}, 0.8, false},
		{pricingDraft, "2025-06-16T10:00:00Z", []string{"orders"}, 0.4, true},
	} {
		n := found[tt.id]
		if *n.Payload.Date != tt.date || !slices.Equal(n.Refs("module"), tt.modules) || *n.Confidence != tt.confidence || n.Payload.KindUnsure != tt.unsure {
			t.Errorf("%s: got %+v, confidence %v", tt.id, n.Payload, *n.Confidence)
		}
	}
	if got := b.markers(t)[stepMarker].Payload.Classified; !maps.Equal(got, map[string]string{
		"commit:0a1b2c3d4e5f": "architecture", "pr:10": "architecture", "pr:20": "none",
	}) {
		t.Errorf("got %v", got)
	}
}

func TestTheLastStepOfSeveralIsOpenAndIsNotAsked(t *testing.T) {
	t.Parallel()
	repo := thinkertest.Repo(t, "shop") // with a light snapshot per quarter
	b := newRetroBench(t, repo, nothing, nil)
	b.play(t, exampleChanges(), driftStub(false, thinker.AllFrames))
	steps := b.coverage(t).Steps
	// eight steps between nine snapshots: the one that ends at head moves with every commit and waits
	if len(steps) != 7 || steps[6].LabelTo != "2026-10" || slices.ContainsFunc(steps, func(s kind.ADRStep) bool { return !s.Asked }) {
		t.Errorf("got %+v", steps)
	}
	b.wantCalls(t, 7)
	// no change was passed on, so a step has only its differences: one decision without a change
	first := b.calls()[0]
	if got := property(t, first, "properties", "decisions")["maxItems"]; got != 1.0 {
		t.Errorf("got at most %v decisions", got)
	}
	if _, found := property(t, first, "properties")["features"]; found {
		t.Error("a pack without a change asks for features")
	}
	drafts := decisionNotes(t, b.Board)
	if len(drafts) != 7 {
		t.Errorf("got %d drafts", len(drafts))
	}
	for id, draft := range drafts {
		if draft.Payload.Change.IsZero() || draft.Payload.Change.Pointer() != nil {
			t.Errorf("%s has the change %+v", id, draft.Payload.Change)
		}
	}
}

func TestAStepThatClosesLateTakesNoChangeFromTheBatches(t *testing.T) {
	t.Parallel()
	b := newRetroBench(t, repository(t), everything, nil)
	b.play(t, exampleChanges()) // no compared step yet: batches only
	batchMarks := b.markerIDs(t)
	b.wantCalls(t, 3)
	if got := b.coverage(t).Read; got != 4 {
		t.Errorf("got %d changes read", got)
	}
	// now the step has differences. It reads its changes once more, and they stay with their batch markers
	b.play(t, exampleChanges(), step())
	b.wantCalls(t, 4)
	calls := b.calls()
	marker, found := b.markers(t)["step:"]
	if len(requestOf(t, calls[len(calls)-1]).Pack) <= 3 || !found || len(marker.Payload.Classified) != 0 || !containsAll(b.markerIDs(t), batchMarks) {
		t.Errorf("got %+v", marker.Payload)
	}
	// later runs ask about a new change only: no marker drops another one
	for range 2 {
		b.play(t, withExtra(), step())
		b.wantCalls(t, 5)
		b.wantStatus(t, board.Done)
		if len(b.markerIDs(t)) != 5 || b.coverage(t).Read != 5 {
			t.Errorf("got %d markers, %+v", len(b.markerIDs(t)), b.coverage(t))
		}
	}
}

func TestARunThatOnlyAppliesAVerdictAsksNoOpenOccasion(t *testing.T) {
	t.Parallel()
	repo := repository(t)
	repo.Limits.ADRAsk = false // as checky review sets it
	b := newRetroBench(t, repo, everything, nil)
	b.play(t, exampleChanges(), step())
	b.wantCalls(t, 0)
	b.wantStatus(t, board.Partial) // so the next checky run asks them
	if got := b.coverage(t).Waiting; got != 4 {
		t.Errorf("got %d waiting", got)
	}
	repo.Limits.ADRAsk = true
	b.play(t, exampleChanges(), step())
	b.wantCalls(t, 2)
	if got := b.coverage(t).Waiting; got != 0 {
		t.Errorf("got %d waiting", got)
	}
}

// With live models the requests of a wave are open at the same time. What is written must not depend on that.
func TestLiveRequestsGiveTheSameNotes(t *testing.T) {
	t.Parallel()
	repo := repository(t)
	changes := withExtra()
	for i := range 90 { // several batches in one quarter
		changes = append(changes, kind.Change{
			ChangeID: fmt.Sprintf("pr:%d", 200+i), Title: fmt.Sprintf("Migrate service %d", i), PRNumber: new(200 + i), Files: 1,
			MergedAt: fmt.Sprintf("2024-08-%02dT10:00:00Z", 1+i%28), Modules: []string{"orders"}, Intent: "Text.",
		})
	}
	var ids [2][]string
	var calls [2]int
	for i, live := range []bool{false, true} {
		b := newRetroBench(t, repo, everything, nil)
		b.g.live, b.g.identity = live, "the same models"
		b.play(t, changes, step())
		b.wantStatus(t, board.Done)
		notes, err := b.Board.Notes(t.Context(), board.Query{})
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range notes {
			ids[i] = append(ids[i], n.ID)
		}
		calls[i] = len(b.calls())
	}
	if !slices.Equal(ids[0], ids[1]) || calls[0] != calls[1] || calls[0] < 6 {
		t.Errorf("got %d and %d notes, %v calls", len(ids[0]), len(ids[1]), calls)
	}
}
