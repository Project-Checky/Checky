package decisions

import (
	"cmp"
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
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/decisiontext"
)

func decisionNotes(t *testing.T, b *board.Board) map[string]thinker.Note[kind.ADR] {
	t.Helper()
	notes := make(map[string]thinker.Note[kind.ADR])
	for _, n := range thinkertest.Notes[kind.ADR](t, b, "adr") {
		notes[n.Payload.ADRID] = n
	}
	return notes
}

// links returns "newer relation older" for every relation between decisions.
func links(t *testing.T, b *board.Board) []string {
	t.Helper()
	ids := make(map[string]string)
	for id, n := range decisionNotes(t, b) {
		ids[n.ID] = id
	}
	relations, err := b.Relations(t.Context(), board.RelationQuery{})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range relations {
		if isRelation(string(r.Type)) {
			out = append(out, ids[r.Src]+" "+string(r.Type)+" "+ids[r.Dst])
		}
	}
	slices.Sort(out)
	return out
}

func wantLinks(t *testing.T, b *board.Board, want ...string) {
	t.Helper()
	if got := links(t, b); !slices.Equal(got, want) {
		t.Errorf("got the relations %q, want %q", got, want)
	}
}

func related(choice string, confidence float64) func(call, any) (any, error) {
	return func(call, any) (any, error) {
		return map[string]llm.ChoiceAnswer{"relation": {Choice: choice, Confidence: confidence}}, nil
	}
}

// askedPair returns "older newer" of a request.
func askedPair(t *testing.T, c call) string {
	t.Helper()
	pair := mustDecode[map[string]decisionView](t, c.text)
	return pair["older"].ADR + " " + pair["newer"].ADR
}

func offers(c call, choice string) bool {
	return slices.ContainsFunc(c.questions[0].Options, func(option llm.Option) bool { return option.Name == choice })
}

func TestRelateWritesFromTheNewerToTheOlderDecision(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, decisionsStub(adrAPI(), adrBilling(), adrInvoices(), adrPackage()), relateADR{})
	// pairs: 0002/0003 share the module billing and the title word "billing", 0001/0004 only the word "package". The
	// pair with more in common is asked first.
	if len(g.calls) != 2 || askedPair(t, g.calls[0]) != "0002 0003" || askedPair(t, g.calls[1]) != "0001 0004" {
		t.Fatalf("got %+v", g.calls)
	}
	if len(g.calls[0].questions[0].Options) != 4 || offers(g.calls[0], sameDecision) {
		t.Errorf("got %+v", g.calls[0].questions)
	}
	// the fake answers "unrelated" for a shared word and "relates_to" for a shared module
	wantLinks(t, bench.Board, "0003 relates_to 0002")
	relations := outgoing(t, bench.Board, decisionNotes(t, bench.Board)["0003"].ID, note.RelatesTo)
	if len(relations) != 1 || *relations[0].Confidence != 0.6 {
		t.Errorf("got %+v", relations)
	}
	if run := lastRun(t, bench.Board, "relate.adr"); len(run.OutputIDs) != 0 { // relations only, no notes
		t.Errorf("got %+v", run)
	}
}

func TestRelateWritesWhatTheModelSays(t *testing.T) {
	t.Parallel()
	bench, _ := newBench(t, repository(t), func(c call, _ any) (any, error) {
		choice := "patches"
		if mustDecode[map[string]decisionView](t, c.text)["newer"].ADR == "0003" {
			choice = "supersedes"
		}
		return related(choice, 0.8)(c, nil)
	})
	bench.Run(t, decisionsStub(adrBilling(), adrInvoices(), adrDraft()), relateADR{})
	// by date: 0002 (2024-09), the draft (2024-12), 0003 (2025-01). All three share the module billing.
	wantLinks(t, bench.Board, "0003 supersedes 0002", "0003 supersedes derived-1a2b3c4d", "derived-1a2b3c4d patches 0002")
}

func TestRelateDoesNothingWithFewerThanTwoDecisions(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, decisionsStub(adrBilling()), relateADR{})
	if run := lastRun(t, bench.Board, "relate.adr"); run.Status != board.Done || len(g.calls) != 0 {
		t.Errorf("got %+v, %d calls", run, len(g.calls))
	}
	wantLinks(t, bench.Board)
}

func TestRelateStatesAnAnsweredRelationAgain(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), related("patches", 0.85))
	bench.Run(t, decisionsStub(adrBilling(), adrInvoices()), relateADR{})
	notes := decisionNotes(t, bench.Board)
	newer, older := notes["0003"].ID, notes["0002"].ID
	first := outgoing(t, bench.Board, newer, note.Patches)
	if len(g.calls) != 1 || len(first) != 1 || first[0].Dst != older || *first[0].Confidence != 0.85 {
		t.Fatalf("got %d calls, %+v", len(g.calls), first)
	}
	again := func(relations []note.Relation) bool {
		return slices.ContainsFunc(relations, func(r note.Relation) bool { return r.Dst == older && *r.Confidence == 0.85 })
	}

	// A third decision about billing adds two pairs and starts a new run. The two notes of the first pair belong to another
	// thinker, so their relation is current only because this run states it again.
	bench.Run(t, decisionsStub(adrBilling(), adrInvoices(), adrDraft()), relateADR{})
	if len(g.calls) != 3 || !again(outgoing(t, bench.Board, newer, note.Patches)) {
		t.Errorf("got %d calls", len(g.calls))
	}
	wantLinks(t, bench.Board, "0003 patches 0002", "0003 patches derived-1a2b3c4d", "derived-1a2b3c4d patches 0002")

	// one decision alone gives no pair: no relation is current. Its relation is still on the board
	bench.Run(t, decisionsStub(adrInvoices()), relateADR{})
	wantLinks(t, bench.Board)
	history, err := bench.Board.Outgoing(t.Context(), newer, board.RelationQuery{Type: note.Patches, History: true})
	if err != nil || len(history) == 0 {
		t.Errorf("got %+v, %v", history, err)
	}

	// The pair comes back next to a decision it was never paired with. The earlier answer is found in the history. 0004
	// shares no module and no title word with the others, so no call is made at all.
	bench.Run(t, decisionsStub(adrBilling(), adrInvoices(), adrPackage()), relateADR{})
	if len(g.calls) != 3 || !again(outgoing(t, bench.Board, newer, note.Patches)) {
		t.Errorf("got %d calls", len(g.calls))
	}
	wantLinks(t, bench.Board, "0003 patches 0002")
}

func TestRelateAsksAgainWhenTheModelsChange(t *testing.T) {
	t.Parallel()
	bench, first := newBench(t, repository(t), nil)
	two, three := decisionsStub(adrBilling(), adrInvoices()), decisionsStub(adrBilling(), adrInvoices(), adrDraft())
	bench.Run(t, two, relateADR{})
	wantLinks(t, bench.Board, "0003 relates_to 0002")
	// other models: the answer of the first models is not stated again, the pair is asked
	other := &gateway{identity: "live:claude-haiku-5-5:low:jev-latest", answer: related("patches", 0.9)}
	bench.Gateway = other
	bench.Run(t, two, relateADR{})
	wantLinks(t, bench.Board, "0003 patches 0002")
	if len(other.calls) != 1 {
		t.Errorf("got %d calls", len(other.calls))
	}
	// a third decision with the other models still in use: their answer for the first pair is stated again
	bench.Run(t, three, relateADR{})
	if len(other.calls) != 3 || len(links(t, bench.Board)) != 3 {
		t.Errorf("got %d calls, %q", len(other.calls), links(t, bench.Board))
	}
	// the first models with the third decision: their own answer for the first pair, two new questions
	bench.Gateway = first
	bench.Run(t, three, relateADR{})
	if len(first.calls) != 3 {
		t.Errorf("got %d calls", len(first.calls))
	}
	wantLinks(t, bench.Board, "0003 relates_to 0002", "0003 relates_to derived-1a2b3c4d", "derived-1a2b3c4d relates_to 0002")
}

// frugal is relate.adr with room for two answers of 1000 tokens.
type frugal struct{ relateADR }

func (f frugal) Manifest() thinker.Manifest {
	m := f.relateADR.Manifest()
	m.TokenBudget = 1500
	return m
}

func TestRelateStatesAnsweredRelationsBeforeTheBudgetRunsOut(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	g.tokens = 1000
	bench.Run(t, decisionsStub(adrBilling(), adrInvoices(), adrDraft()), relateADR{})
	before := links(t, bench.Board)
	if len(before) != 3 {
		t.Fatalf("got %q", before)
	}
	// Three older decisions about billing come before 0002 in the order of the pairs. The budget ends after two calls, and
	// the three relations from before are still in the current view.
	var records []record
	for i := range 3 {
		records = append(records, written(fmt.Sprintf("01%02d", i), fmt.Sprintf("Rule %d for billing", i), fmt.Sprintf("2023-01-%02d", i+1), "Billing stays small.", "billing"))
	}
	bench.Run(t, decisionsStub(append(records, adrBilling(), adrInvoices(), adrDraft())...), frugal{})
	if run := lastRun(t, bench.Board, "relate.adr"); !strings.Contains(run.Error, "stopped early") || run.Status != board.Partial {
		t.Errorf("got %+v", run)
	}
	now := links(t, bench.Board)
	if len(g.calls) != 3+2 || len(now) != 3+2 || slices.ContainsFunc(before, func(link string) bool { return !slices.Contains(now, link) }) {
		t.Errorf("got %d calls, %q", len(g.calls), now)
	}
}

func TestRelateKeepsTheRelationsWrittenBeforeTheBudgetRanOut(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	g.tokens = 1000
	bench.Run(t, decisionsStub(adrBilling(), adrInvoices(), adrDraft()), frugal{})
	if run := lastRun(t, bench.Board, "relate.adr"); len(g.calls) != 2 || len(links(t, bench.Board)) != 2 || !strings.Contains(run.Error, "stopped early") {
		t.Errorf("got %d calls, %+v", len(g.calls), run)
	}
}

func TestARelationIsCurrentAfterAnEarlierSetOfDecisionsComesBack(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	two := decisionsStub(adrBilling(), adrInvoices())
	bench.Run(t, two, relateADR{})
	bench.Run(t, decisionsStub(adrBilling(), adrInvoices(), adrDraft()), relateADR{})
	bench.Run(t, two, relateADR{}) // the same input as the first run: the runner selects it again
	if len(g.calls) != 3 {
		t.Errorf("got %d calls", len(g.calls))
	}
	wantLinks(t, bench.Board, "0003 relates_to 0002")
}

func TestRelateRefusesAnAnswerThatIsNoOption(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		answer func(call, any) (any, error)
		reason string
	}{
		{"another word", related("replaces", 0.5), "the answer 'replaces' is not one of the options"},
		{"nothing", func(call, any) (any, error) { return map[string]any{}, nil }, "the answer None is not one of the options"},
		{"two written decisions cannot restate each other", related(sameDecision, 0.7), "the answer 'same_decision' is not one of the options"},
		{"refused", func(call, any) (any, error) { return nil, llm.Errorf(llm.ErrRefused, "declined") }, "declined"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			bench, g := newBench(t, repository(t), tt.answer)
			bench.Run(t, decisionsStub(adrBilling(), adrInvoices()), relateADR{})
			wantLinks(t, bench.Board)
			if run := lastRun(t, bench.Board, "relate.adr"); len(run.Rejected) != 1 || run.Rejected[0].Reason != tt.reason || offers(g.calls[0], sameDecision) {
				t.Errorf("got %+v", run.Rejected)
			}
		})
	}
}

func TestRelateAsksAtMostTheLimitOfPairs(t *testing.T) {
	t.Parallel()
	repo := repository(t)
	repo.Limits.RelateMaxPairs = 30
	var records []record // 36 pairs
	for i := range 9 {
		records = append(records, written(fmt.Sprintf("01%02d", i), fmt.Sprintf("Rule %d for billing", i), fmt.Sprintf("2025-01-%02d", i+1), "Billing stays small.", "billing"))
	}
	bench, g := newBench(t, repo, nil)
	bench.Run(t, decisionsStub(records...), relateADR{})
	if len(g.calls) != 30 || len(links(t, bench.Board)) != 30 || askedPair(t, g.calls[0]) != "0100 0101" { // older decisions first
		t.Errorf("got %d calls, the first for %s", len(g.calls), askedPair(t, g.calls[0]))
	}
}

func TestKeywordsDropShortAndFillerWords(t *testing.T) {
	t.Parallel()
	got := slices.Sorted(maps.Keys(decisiontext.Keywords("Modules talk through their api package")))
	if !slices.Equal(got, []string{"package", "talk"}) {
		t.Errorf("got %q", got)
	}
}

func TestADraftCloseInTimeToAWrittenDecisionCanRestateIt(t *testing.T) {
	t.Parallel()
	record7 := written("0007", "Events between services", "2025-01-10", "Services talk through events.")
	draft := derived("derived-pr-30", "Migrate the shop to the event bus", "2025-01-20", "The changes suggest that the team decided to use an event bus.")
	late := derived("derived-pr-40", "Move pricing rules", "2025-09-01", "The changes suggest that the team decided to move pricing.")
	bench, g := newBench(t, repository(t), related(sameDecision, 0.7))
	bench.Run(t, decisionsStub(record7, draft, late), relateADR{})
	// no shared module, no shared title word: only the ten days between them make 0007 and the draft a pair
	if len(g.calls) != 1 || !offers(g.calls[0], sameDecision) {
		t.Fatalf("got %+v", g.calls)
	}
	check := func() {
		t.Helper()
		notes := decisionNotes(t, bench.Board)
		relations := outgoing(t, bench.Board, notes["derived-pr-30"].ID, note.RelatesTo)
		if len(relations) != 1 || relations[0].Dst != notes["0007"].ID || relations[0].Selector != "same decision" || *relations[0].Confidence != 0.7 {
			t.Errorf("got %+v", relations)
		}
	}
	check()
	// the answer is stated again in the next run, with its selector, and nothing is asked
	bench.Run(t, decisionsStub(record7, draft, late, adrAPI()), relateADR{})
	if len(g.calls) != 1 {
		t.Errorf("got %d calls", len(g.calls))
	}
	check()
}

func TestThePairsOfTheSameModuleAndPeriodComeFirst(t *testing.T) {
	t.Parallel()
	const text = "The changes suggest that the team decided this."
	repo := repository(t)
	repo.Limits.RelateMaxPairs = 1
	bench, g := newBench(t, repo, related(sameDecision, 0.8))
	bench.Run(t, decisionsStub(
		derived("derived-pr-1", "Move invoices to a queue", "2023-02-01", text, "billing"),
		derived("derived-pr-2", "Send invoices through a queue", "2023-03-01", text, "billing"),
		derived("derived-pr-3", "Cache the price list", "2025-06-01", text, "billing"),
	), relateADR{})
	// Three pairs share the module. The one dated within 120 days is asked, the two across years are cut. Two drafts can
	// state the same decision: the same choice came from two occasions.
	if len(g.calls) != 1 || askedPair(t, g.calls[0]) != "derived-pr-1 derived-pr-2" || !offers(g.calls[0], sameDecision) {
		t.Fatalf("got %+v", g.calls)
	}
	notes := decisionNotes(t, bench.Board)
	relations := outgoing(t, bench.Board, notes["derived-pr-2"].ID, note.RelatesTo)
	if len(relations) != 1 || relations[0].Dst != notes["derived-pr-1"].ID || relations[0].Selector != "same decision" {
		t.Errorf("got %+v", relations)
	}
}

func decisionNote(id, date, title, continued string, modules ...string) thinker.Note[kind.ADR] {
	payload := derived(id, title, date, "").ADR
	if continued != "" {
		payload.Continues = &continued
	}
	return thinker.Note[kind.ADR]{
		Note:    &note.Note{ID: "n_" + id, Kind: "adr", Subjects: modulesAsSubjects(modules), ValidFrom: date + "T00:00:00Z"},
		Payload: payload,
	}
}

func TestADraftThatContinuesADecisionFormsTheFirstPairWithIt(t *testing.T) {
	t.Parallel()
	// The twin shares a module and title words with the old decision, the new draft only the module and years lie between
	// them: without what the draft says, the limit would cut its pair.
	pairs := decisionPairs([]thinker.Note[kind.ADR]{
		decisionNote("derived-pr-1", "2020-01-01", "Billing owns invoices", "", "billing"),
		decisionNote("derived-pr-2", "2024-01-01", "Billing owns invoices and receipts", "", "billing"),
		decisionNote("derived-pr-3", "2024-02-01", "Split tax rules", "derived-pr-1", "billing"),
	}, 1)
	if len(pairs) != 1 || pairs[0].older.Payload.ADRID != "derived-pr-1" || pairs[0].newer.Payload.ADRID != "derived-pr-3" {
		t.Errorf("got %+v", pairs)
	}
}

// The pairs are picked without sorting all of them. This is the order they must have.
func TestDecisionPairsAreSorted(t *testing.T) {
	t.Parallel()
	var decisions []thinker.Note[kind.ADR]
	for i := range 40 {
		n := decisionNote(fmt.Sprintf("d-%02d", i), fmt.Sprintf("20%02d-%02d-11", 20+i%5, 1+i%12), []string{"Split billing", "Cache prices", "x"}[i%3], "",
			[]string{"billing", "orders", "stock", "core"}[i%4])
		if i%2 == 0 {
			n.Payload.Origin = kind.OriginDocumented
		}
		if i%7 == 0 {
			n.Payload.Continues = new(fmt.Sprintf("d-%02d", i/2))
		}
		if i == 20 {
			n.Payload.Date = new("no date")
		}
		decisions = append(decisions, n)
	}
	numbers := make(numbering)
	all := decisionPairs(decisions, len(decisions)*len(decisions))
	rank := func(p decisionPair) (shared, period int) {
		older, newer := dated(p.older, numbers), dated(p.newer, numbers)
		if days, known := older.daysTo(&newer); !known || days > periodDays {
			period = 1
		}
		return older.shares(&newer), period
	}
	if !slices.IsSortedFunc(all, func(a, b decisionPair) int {
		sharedA, periodA := rank(a)
		sharedB, periodB := rank(b)
		return cmp.Or(cmp.Compare(sharedB, sharedA), cmp.Compare(periodA, periodB), cmp.Compare(decisionDate(a.older), decisionDate(b.older)))
	}) {
		t.Error("the pairs are not in their order")
	}
	for _, limit := range []int{0, 1, 17, 100} {
		got := decisionPairs(decisions, limit)
		if len(got) != limit {
			t.Fatalf("got %d pairs of %d, want %d", len(got), len(all), limit)
		}
		for i, pair := range got {
			if pair.older.ID != all[i].older.ID || pair.newer.ID != all[i].newer.ID {
				t.Errorf("limit %d: pair %d differs", limit, i)
			}
		}
	}
}
