package decisions

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

func TestAStepGivesADraftAndTheChangeBeforeItABatch(t *testing.T) {
	t.Parallel()
	b := newRetroBench(t, repository(t), everything, nil)
	b.play(t, exampleChanges(), driftStub(true, thinker.KeyFrames))
	b.wantCalls(t, 2) // the change before the first snapshot, then the step from t0 to head: the oldest is asked first
	batch, stepCall := b.calls()[0], b.calls()[1]
	if !strings.Contains(stepCall.system, "reasoned guess") || !strings.Contains(stepCall.system, "cross-cutting") {
		t.Error("the prompt misses a rule")
	}
	r := requestOf(t, stepCall)
	// the changepoint of this step, the differences of the module graph (not the metric), then the changes
	if got := r.kinds(); !slices.Equal(got, []string{"drift.changepoint", "drift.item", "drift.item", "drift.item", "change", "change", "change"}) {
		t.Fatalf("got the pack %v", got)
	}
	// the changes with a pull request and an intent come first. pr:5 was merged before the first snapshot
	if got := slices.Sorted(maps.Keys(r.changeIDs(t))); !slices.Equal(got, []string{"commit:0a1b2c3d4e5f", "pr:10", "pr:20"}) {
		t.Errorf("got the changes %v", got)
	}
	if last := string(r.Pack[6].Payload); !strings.Contains(last, "commit:0a1b2c3d4e5f") || strings.Contains(last, `"commits"`) {
		t.Errorf("got the last change %s", last)
	}
	var packIDs []string
	for _, entry := range r.Pack {
		packIDs = append(packIDs, entry.ID)
	}
	decisions := property(t, stepCall, "properties", "decisions")
	if decisions["minItems"] != 0.0 || decisions["maxItems"] != 3.0 { // a step may hold no architecture decision
		t.Errorf("got %v", decisions)
	}
	entry := []string{"properties", "decisions", "items", "properties"}
	if got := enumOf(t, stepCall, append(entry, "sources", "items")...); !slices.Equal(got, packIDs) {
		t.Errorf("got the sources %v", got)
	}
	if got := enumOf(t, stepCall, append(entry, "kind")...); !slices.Equal(got, []string{"structure", "technology", "convention", "cross-cutting"}) {
		t.Errorf("got the kinds %v", got)
	}
	if got := enumOf(t, stepCall, "properties", "features", "items"); !slices.Equal(got, packIDs[4:]) {
		t.Errorf("got the features %v", got)
	}
	if !slices.Equal(r.PullRequests, []string{"#10", "#20"}) || !slices.Equal(r.Issues, []string{"#100"}) ||
		!slices.Equal(slices.Sorted(maps.Keys(r.Signals)), slices.Sorted(slices.Values(packIDs[4:]))) {
		t.Errorf("got %+v", r)
	}

	draft := b.wantDrafts(t, firstDraft)[firstDraft]
	p := draft.Payload
	// the first change the draft cites gives it its id and its date, not the end of the step
	if p.Change.Or("") != "pr:10" || p.Changepoint.Or("") != packIDs[0] || p.Origin != "derived" || p.ADRStatus != "proposed" ||
		*p.Date != "2025-04-07T10:00:00Z" || p.Model != "fake-claude" || p.Kind != "structure" || p.KindReason != "The dependencies between modules changed." {
		t.Errorf("got %+v", p)
	}
	if draft.Level != 3 || draft.Status != note.Proposed || draft.Frame != "repo" {
		t.Errorf("got %+v", draft.Note)
	}
	// The fake answer cites the changepoint, no measured difference: for these changes no change of the graph is measured,
	// so the kind is unsure.
	if moved, known := p.Signals.MovedGraph.Get(); moved || !known || *p.Signals.BuildFiles || !p.KindUnsure {
		t.Errorf("got the signals %+v, unsure %v", p.Signals, p.KindUnsure)
	}
	if p.Reason != "" || len(p.ReasonSources) != 0 || *draft.Confidence != 0.6 { // three changes, no stated reason
		t.Errorf("got the confidence %v", *draft.Confidence)
	}
	if want := append([]note.Subject{note.About("adr", firstDraft)}, modulesAsSubjects([]string{"billing", "notifications", "orders"})...); !slices.Equal(draft.Subjects, want) {
		t.Errorf("got the subjects %v", draft.Subjects)
	}
	sources := targets(t, b.Board, draft.ID, note.DerivedFrom)
	if !containsAll(sources, p.Sources) || !containsAll(packIDs, sources) || !slices.Equal(targets(t, b.Board, draft.ID, note.Evidence), p.Sources) {
		t.Errorf("got the sources %v", sources)
	}

	// the batch: one change of the last quarter of 2024, with nothing but its own text
	if r := requestOf(t, batch); !slices.Equal(r.kinds(), []string{"change"}) || !strings.Contains(string(r.Pack[0].Payload), `"intent"`) {
		t.Errorf("got the batch %+v", r)
	}
	if got := property(t, batch, "properties", "decisions")["maxItems"]; got != 1.0 {
		t.Errorf("got at most %v decisions", got)
	}
	found := b.markers(t)
	if got := slices.Sorted(maps.Keys(found)); !slices.Equal(got, []string{"batch:pr:5", stepMarker}) {
		t.Fatalf("got the markers %v", got)
	}
	mark := found[stepMarker].Payload
	if mark.Decisions != 1 || !slices.Equal(mark.ADRIDs, []string{firstDraft}) || !slices.Equal(mark.Drafts, []string{draft.ID}) ||
		!maps.Equal(mark.Classified, map[string]string{"commit:0a1b2c3d4e5f": "architecture", "pr:10": "architecture", "pr:20": "architecture"}) {
		t.Errorf("got %+v", mark)
	}
	// the fake finds no decision in "Extend order pricing, step 4"
	if old := found["batch:pr:5"].Payload; old.Decisions != 0 || !maps.Equal(old.Classified, map[string]string{"pr:5": "none"}) || *old.Period != "2024-Q4" {
		t.Errorf("got %+v", old)
	}
	c := b.coverage(t)
	if c.Changes != 4 || c.Sorted != 4 || c.Read != 4 || c.Waiting != 0 || c.Decisions != 1 || c.Architecture != 3 || c.Feature != 0 || c.None != 1 || c.Occasions != 2 {
		t.Errorf("got %+v", c)
	}
	var periods []string
	for _, period := range c.Periods {
		periods = append(periods, fmt.Sprint(period.Period, " ", period.Changes))
	}
	if !slices.Equal(periods, []string{"2024-Q4 1", "2025-Q2 2", "2026-Q3 1"}) || len(c.Steps) != 1 || c.Steps[0].LabelFrom != "t0" ||
		c.Steps[0].LabelTo != "head" || !c.Steps[0].Asked || *c.Since != "2024-10-14T10:00:00Z" {
		t.Errorf("got %v, %+v", periods, c.Steps)
	}
}

func TestOnlyWhatTheFirstSortPassesOnReachesTheLargerModel(t *testing.T) {
	t.Parallel()
	b := newRetroBench(t, repository(t), func(text string) string {
		switch {
		case strings.Contains(text, "Notify customers"):
			return kind.SortFeature
		case strings.Contains(text, "billing read"):
			return kind.SortUnclear
		}
		return kind.SortNone
	}, nil)
	b.play(t, exampleChanges(), step())
	b.wantCalls(t, 1)
	if got := slices.Collect(maps.Keys(requestOf(t, b.calls()[0]).changeIDs(t))); !slices.Equal(got, []string{"pr:10"}) {
		t.Errorf("got the changes %v", got)
	}
	// the feature change is counted, not dropped without a trace
	if c := b.coverage(t); c.Changes != 4 || c.PassedOn != 1 || c.Read != 1 || c.Architecture != 1 || c.Feature != 1 || c.None != 2 {
		t.Errorf("got %+v", c)
	}
}

func TestAFeatureGetsNoDraftAndIsNotAskedAgain(t *testing.T) {
	t.Parallel()
	b := newRetroBench(t, repository(t), onlyTheMigration, func(_ call, r request, _ retroAnswer) (any, error) {
		return retroAnswer{Features: r.ids("change")}, nil
	})
	b.play(t, withDecision())
	b.wantCalls(t, 1)
	b.wantDrafts(t)
	marker := b.markers(t)["batch:pr:30"]
	if len(b.refusedNotes(t)) > 0 || !maps.Equal(marker.Payload.Classified, map[string]string{"pr:30": "feature"}) || marker.Payload.Decisions != 0 {
		t.Errorf("got %+v", marker.Payload)
	}
	if c := b.coverage(t); c.Feature != 1 || c.Waiting != 0 {
		t.Errorf("got %+v", c)
	}
	// another change arrives: the thinker runs again and the answered occasion costs nothing
	b.play(t, append(withDecision(), extraChange()))
	b.wantCalls(t, 1)
	b.wantStatus(t, board.Done)
	if got := b.markerIDs(t); !slices.Equal(got, []string{marker.ID}) {
		t.Errorf("got the markers %v", got)
	}
}

func TestAChangeThatReadsLikeADecisionGetsADraftFromItsPullRequest(t *testing.T) {
	t.Parallel()
	b := newRetroBench(t, repository(t), onlyTheMigration, func(_ call, r request, a retroAnswer) (any, error) {
		change, pull := r.ids("change")[0], r.ids("github.pull_request")[0]
		e := &a.Decisions[0]
		e.Sources, e.ReasonSources = []string{change, pull}, []string{pull}
		e.Kind, e.KindReason = "structure", "The modules no longer call each other."
		e.Reason = "PR #30 says that direct calls between services made releases slow."
		e.Alternatives = "PR #30 names a shared database as the other option."
		return a, nil
	})
	const template = "<!-- Thanks for contributing! -->\n- [x] I followed the guidelines.\n\n"
	b.Run(t, changesStub(template+decisionBody, withDecision()...), triageChange{}, adrRetro{}) // no snapshots compared at all
	b.wantCalls(t, 1)
	if got := len(b.g.of("triage.change")); got != 5 {
		t.Errorf("got %d changes sorted", got)
	}
	r := requestOf(t, b.calls()[0])
	if got := r.kinds(); !slices.Equal(got, []string{"change", "github.pull_request"}) {
		t.Fatalf("got the pack %v", got)
	}
	change, pull := r.Pack[0], r.Pack[1]
	if strings.Contains(string(change.Payload), `"intent"`) { // the pull request holds the whole text
		t.Errorf("got the change %s", change.Payload)
	}
	// the comments and check boxes of a template are not sent
	if body := mustDecode[sentItem](t, string(pull.Payload)).Body; body != decisionBody {
		t.Errorf("got the text %q", body)
	}
	draft := b.wantDrafts(t, eventBusDraft)[eventBusDraft]
	p := draft.Payload
	if *p.Date != "2026-01-12T10:00:00Z" || p.Changepoint.IsZero() || p.Changepoint.Pointer() != nil || p.Origin != kind.OriginDerived ||
		!slices.Equal(draft.Refs("module"), []string{"billing", "inventory", "orders"}) || *draft.Confidence != 0.7 || !strings.Contains(p.Alternatives, "shared database") {
		t.Errorf("got %+v", p)
	}
	// a structure decision from a time without a compared graph: nothing was measured, so the kind is unsure
	if p.Signals.MovedGraph.IsZero() || p.Signals.MovedGraph.Pointer() != nil || *p.Signals.BuildFiles || !p.KindUnsure {
		t.Errorf("got the signals %+v", p.Signals)
	}
	if got := targets(t, b.Board, draft.ID, note.DerivedFrom); !slices.Equal(got, distinct([]string{change.ID, pull.ID})) {
		t.Errorf("got the sources %v", got)
	}
}

func TestADraftWithAPullRequestThatIsNotInThePackIsRefused(t *testing.T) {
	t.Parallel()
	b := newRetroBench(t, repository(t), everything, onStep(func(_ request, e *retroEntry) {
		e.Decision = "The changes suggest that the team decided this in #999."
	}))
	b.play(t, exampleChanges(), step())
	b.wantCalls(t, 3) // the step is asked once more with the reason
	if text := b.calls()[2].text; !strings.Contains(text, "Your previous answer was refused: cites #999") || !strings.Contains(text, retroAdvice) {
		t.Errorf("got the second request %s", text)
	}
	b.wantDrafts(t)
	if got := b.refusedNotes(t); !slices.Equal(got, []string{"refused after one more request: cites #999, which is no pull request or issue of the evidence pack"}) {
		t.Errorf("got %q", got)
	}
	// the refused answer is remembered too: the next run does not pay for the same answer again
	b.play(t, exampleChanges(), step())
	b.wantCalls(t, 3)
	b.wantStatus(t, board.Done)
	refused := 0
	for _, marker := range b.markers(t) {
		refused += marker.Payload.Refused
	}
	if refused != 1 || len(b.markers(t)) != 2 {
		t.Errorf("got %d refused entries in %d markers", refused, len(b.markers(t)))
	}
}

func TestEntriesThatAreRefused(t *testing.T) {
	t.Parallel()
	const prefix = "refused after one more request: "
	pricing := retroEntry{
		Title: "Keep pricing in orders", Kind: "structure", KindReason: "A boundary between modules.", Context: "Pricing grew.",
		Decision: "The changes suggest that the team decided to keep pricing in orders.", Consequences: "None measured.",
	}
	for _, tt := range []struct {
		name    string
		edit    func(call, request, retroAnswer) (any, error)
		reasons []string
		drafts  []string
	}{
		{
			"an issue is no pull request, and a source must be in the pack",
			func(_ call, r request, a retroAnswer) (any, error) {
				if r.isStep() { // pr:10 links issue 100
					a.Decisions[0].Decision = "The changes suggest that the team decided this in PR #100."
					return a, nil
				}
				entry := pricing
				entry.Sources = []string{"n_0000000000000000"}
				return retroAnswer{Decisions: []retroEntry{entry}, Features: []string{}}, nil
			},
			[]string{
				"cited note n_0000000000000000 is not in the evidence pack",
				"cites pull request #100, which is not a pull request of the evidence pack",
			}, nil,
		},
		{
			"no criterion", onStep(func(_ request, e *retroEntry) { e.KindReason = " " }),
			[]string{`a decision does not say which of the four criteria it meets ("kind") and why ("kind_reason"): a choice that meets none is no entry`}, nil,
		},
		{"no source", onStep(func(_ request, e *retroEntry) { e.Sources = nil }), []string{"a decision names no sources"}, nil},
		{
			"no change", onStep(func(r request, e *retroEntry) { e.Sources = r.ids("drift.item") }),
			[]string{`a decision cites no note of kind change in "sources"`}, nil,
		},
		{
			"a reason without a source", onStep(func(_ request, e *retroEntry) { e.Reason = "The team wanted faster releases." }),
			[]string{`a decision gives a reason and names no note in "reason_sources"`}, nil,
		},
		{
			"two decisions from the same change", func(_ call, r request, a retroAnswer) (any, error) {
				if r.isStep() {
					again := a.Decisions[0]
					again.Title = "The same again"
					a.Decisions = append(a.Decisions, again)
				}
				return a, nil
			}, nil, []string{firstDraft}, // the first of the two equal drafts stays
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := newRetroBench(t, repository(t), everything, tt.edit)
			b.play(t, exampleChanges(), step())
			b.wantDrafts(t, tt.drafts...)
			got := b.refusedNotes(t)
			if tt.reasons == nil {
				if len(got) != 1 || !strings.Contains(got[0], "start from the same change") {
					t.Errorf("got %q", got)
				}
				return
			}
			var want []string
			for _, reason := range tt.reasons {
				want = append(want, prefix+reason)
			}
			if !slices.Equal(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
	t.Run("a measured difference states no reason", func(t *testing.T) {
		t.Parallel()
		b := newRetroBench(t, repository(t), everything, onStep(func(r request, e *retroEntry) {
			e.Reason, e.ReasonSources = "The cycle was not wanted.", r.ids("drift.item")[:1]
		}))
		b.play(t, exampleChanges(), step())
		b.wantDrafts(t)
		if got := b.refusedNotes(t); len(got) != 1 || !strings.Contains(got[0], "is no change, pull request or issue") {
			t.Errorf("got %q", got)
		}
	})
}

func TestARefusedAnswerLeavesNoMarker(t *testing.T) {
	t.Parallel()
	b := newRetroBench(t, repository(t), everything, func(_ call, r request, a retroAnswer) (any, error) {
		if r.isStep() {
			return nil, llm.Errorf(llm.ErrRefused, "declined")
		}
		return a, nil
	})
	b.play(t, exampleChanges(), step())
	run := b.wantStatus(t, board.Partial)
	if len(run.Rejected) != 1 || run.Rejected[0] != (note.Rejection{What: "answer", Reason: "declined", Kind: "adr", Summary: "Decisions about the step from t0 to head."}) {
		t.Errorf("got %+v", run.Rejected)
	}
	if c := b.coverage(t); len(b.markerIDs(t)) != 1 || c.Waiting != 3 || c.Steps[0].Asked {
		t.Errorf("got %+v", c)
	}
}

func TestADraftIsDerivedFromEveryNoteItsTextNames(t *testing.T) {
	t.Parallel()
	for name, context := range map[string]string{
		"an issue":       "Issue #100 asked for the current order state.", // pr:10 links it
		"a pull request": "As pull request 10 says, invoices need it.",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newRetroBench(t, repository(t), everything, onStep(func(r request, e *retroEntry) {
				e.Sources, e.Context = []string{r.changeIDs(t)["commit:0a1b2c3d4e5f"]}, context // cites only the commit
			}))
			b.play(t, exampleChanges(), step())
			draft := b.wantDrafts(t, "derived-commit-0a1b2c3d4e5f")["derived-commit-0a1b2c3d4e5f"]
			notes, err := b.Board.GetMany(t.Context(), targets(t, b.Board, draft.ID, note.DerivedFrom))
			if err != nil {
				t.Fatal(err)
			}
			var named []string
			for _, n := range notes {
				if n.Kind == "change" {
					named = append(named, mustDecode[kind.Change](t, string(n.Payload)).ChangeID)
				}
			}
			slices.Sort(named)
			if !slices.Equal(named, []string{"commit:0a1b2c3d4e5f", "pr:10"}) { // a review can cite pr:10 later
				t.Errorf("got %v", named)
			}
		})
	}
}

func TestARequestNamesTheDecisionsOnRecord(t *testing.T) {
	t.Parallel()
	b := newRetroBench(t, repository(t), everything, func(_ call, r request, a retroAnswer) (any, error) {
		if r.isStep() {
			a.Decisions[0].Continues = "0002"
			return a, nil
		}
		return retroAnswer{Features: []string{}, Decisions: []retroEntry{{ // the change before the first snapshot gives a draft this time
			Title: "Keep pricing in orders", Kind: "convention", KindReason: "Later code must follow it.", Context: "Pricing grew.",
			Decision: "Pricing stays in orders.", Consequences: "The pack shows no effect.", Sources: r.ids("change"),
			Continues: "0099", // not among the known decisions of the request
		}}}, nil
	})
	b.play(t, exampleChanges(), decisionsStub(adrBilling(), adrPackage()), step())
	b.wantCalls(t, 2)
	batch, stepRequest := requestOf(t, b.calls()[0]), requestOf(t, b.calls()[1])
	// the record about billing and orders goes with a request about these modules, the unrelated record with none
	billing := adrBilling()
	if want := []knownEntry{{ADR: "0002", Title: billing.Title, Origin: "documented", Date: "2024-09-01", Decision: billing.Decision}}; !slices.Equal(batch.Known, want) {
		t.Errorf("got %+v", batch.Known)
	}
	// the step is the later occasion: it also knows the draft the batch before it gave
	if known := stepRequest.Known; len(known) != 2 || known[0].ADR != "0002" || known[1].ADR != "derived-pr-5" || known[1].Origin != "derived" {
		t.Errorf("got %+v", known)
	}
	if got := enumOf(t, b.calls()[1], "properties", "decisions", "items", "properties", "continues"); !slices.Equal(got, []string{"", "0002", "derived-pr-5"}) {
		t.Errorf("got %q", got)
	}
	found := b.wantDrafts(t, "0002", "0004", firstDraft, "derived-pr-5")
	if c := found[firstDraft].Payload.Continues; c == nil || *c != "0002" || found["derived-pr-5"].Payload.Continues != nil {
		t.Errorf("got %v and %v", c, found["derived-pr-5"].Payload.Continues)
	}
}

func TestAChangeThatOnlyCarriesOutAKnownDecisionCountsAsArchitecture(t *testing.T) {
	t.Parallel()
	b := newRetroBench(t, repository(t), everything, func(_ call, r request, a retroAnswer) (any, error) {
		if r.isStep() {
			return retroAnswer{Features: []string{}, Repeats: r.ids("change")}, nil
		}
		return a, nil
	})
	b.play(t, exampleChanges(), decisionsStub(adrBilling()), step())
	b.wantDrafts(t, "0002")
	mark := b.markers(t)[stepMarker].Payload
	for id, sort := range mark.Classified {
		if sort != kind.SortArchitecture {
			t.Errorf("%s is %s", id, sort)
		}
	}
	if c := b.coverage(t); mark.Decisions != 0 || c.Architecture != 3 || c.Waiting != 0 {
		t.Errorf("got %+v", c)
	}
}

func TestADraftMayNameWhatThePullRequestTextNames(t *testing.T) {
	t.Parallel()
	b := newRetroBench(t, repository(t), onlyTheMigration, func(c call, _ request, a retroAnswer) (any, error) {
		a.Decisions[0].Decision = "The changes suggest that the team decided to use the OrderEventBus and a GhostBroker."
		if strings.Contains(c.text, "Your previous answer was refused") {
			a.Decisions[0].Decision = "The changes suggest that the team decided to send orders through the OrderEventBus."
		}
		return a, nil
	})
	b.Run(t, changesStub(decisionBody+" The OrderEventBus replaces RestClient calls.", withDecision()...), triageChange{}, adrRetro{})
	// the name from the pull request text passes, also at the gate. The made-up one costs a second request
	b.wantCalls(t, 2)
	if text := b.calls()[1].text; !strings.Contains(text, "names GhostBroker") {
		t.Errorf("got the second request %s", text)
	}
	if p := b.wantDrafts(t, eventBusDraft)[eventBusDraft].Payload; !strings.Contains(p.Decision, "OrderEventBus") || len(b.refusedNotes(t)) > 0 {
		t.Errorf("got %q", p.Decision)
	}
}
