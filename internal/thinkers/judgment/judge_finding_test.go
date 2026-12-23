package judgment

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/evidence"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

const refusedTwice = "refused after one more request: "

// judgeRequest is the user text of judge.finding.
type judgeRequest struct {
	Finding string                 `json:"finding"`
	Pack    []prompt.QuotableEntry `json:"pack"`
}

func requestOf(t *testing.T, c call) judgeRequest {
	t.Helper()
	text, _, _ := strings.Cut(c.text, "\n\nYour previous answer was refused")
	return mustDecode[judgeRequest](t, text)
}

func isRetry(c call) bool { return strings.Contains(c.text, "Your previous answer was refused") }

func (r judgeRequest) of(kindName string) []prompt.QuotableEntry {
	return slices.DeleteFunc(slices.Clone(r.Pack), func(entry prompt.QuotableEntry) bool { return entry.Kind != kindName })
}

// numberOf returns which finding of the stub a request is about, from 1. The pack holds no rank (docs/adr/0246).
func numberOf(t *testing.T, c call) int {
	t.Helper()
	candidate := mustDecode[struct {
		Measures struct {
			FanIn int `json:"fan_in"`
		} `json:"measures"`
	}](t, string(requestOf(t, c).Pack[0].Payload))
	if candidate.Measures.FanIn == 0 {
		return 1 // the module cycle
	}
	return candidate.Measures.FanIn - 9
}

// changing lets change edit the answer about a finding of the stub.
func changing(t *testing.T, change func(c call, number int, a *judgeAnswer) error) func(call, any) (any, error) {
	return func(c call, fake any) (any, error) {
		t.Helper()
		answer, ok := fake.(judgeAnswer)
		if !ok {
			return fake, nil
		}
		answer.Evidence = slices.Clone(answer.Evidence)
		err := change(c, numberOf(t, c), &answer)
		return answer, err
	}
}

// judgments returns the judgments of the head by the rank of their finding.
func judgments(t *testing.T, b *board.Board) map[int]thinker.Note[kind.Judgment] {
	t.Helper()
	ranks := make(map[string]int)
	for _, n := range ranking(t, b) {
		ranks[n.Payload.Finding] = n.Payload.Rank
	}
	notes := make(map[int]thinker.Note[kind.Judgment])
	for _, n := range thinkertest.Notes[kind.Judgment](t, b, "judgment") {
		notes[ranks[n.Payload.Finding]] = n
	}
	return notes
}

func wantJudged(t *testing.T, b *board.Board, ranks ...int) map[int]thinker.Note[kind.Judgment] {
	t.Helper()
	notes := judgments(t, b)
	var got []int
	for rank := range notes {
		got = append(got, rank)
	}
	slices.Sort(got)
	if !slices.Equal(got, ranks) {
		t.Fatalf("got judgments for the ranks %v, want %v", got, ranks)
	}
	return notes
}

func wantCalls(t *testing.T, g *gateway, purpose string, want int) {
	t.Helper()
	if got := len(g.of(purpose)); got != want {
		t.Errorf("got %d requests of %s, want %d", got, purpose, want)
	}
}

func TestJudgeWritesAJudgmentForTheTopFindingsOfTheHead(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, findings{Count: 7}.stub()) // the ranking as it stands before the model has run
	before := ranking(t, bench.Board)
	if len(before) != 7 {
		t.Fatalf("got %d ranked findings", len(before))
	}
	bench.Run(t, findings{Count: 7}.stub(), judgeFinding{})
	wantCalls(t, g, "judge.finding", 5) // the example sets judge_top_n to 5
	head := frameKey(t, bench.Board, "head")
	notes := wantJudged(t, bench.Board, 1, 2, 3, 4, 5)
	for rank, n := range notes {
		if n.Frame != head {
			t.Errorf("rank %d is judged in %s", rank, n.Frame)
		}
	}
	first := notes[1]
	candidate := getNote(t, bench.Board, first.Payload.Finding)
	span := ""
	for _, r := range outgoing(t, bench.Board, candidate.ID, note.Evidence) {
		if r.Selector == "" {
			span = r.Dst
		}
	}
	p := first.Payload
	if first.Level != 3 || !slices.Equal(first.Subjects, candidate.Subjects) || p.Verdict != "confirmed" || p.Confidence != "medium" || p.Model != "fake-claude" ||
		p.Claim != "Module cycle between billing and orders." || first.Summary != "Confirmed: "+p.Claim || p.Finding != before[0].Payload.Finding {
		t.Errorf("got %+v", p)
	}
	if len(p.Evidence) != 1 || p.Evidence[0].Note != span || *p.Evidence[0].Quote != "import com.example.shop.orders.service.OrderService;" {
		t.Errorf("got the evidence %+v", p.Evidence)
	}
	// the rank chooses the finding, the model reads none
	if got := targets(t, bench.Board, first.ID, note.DerivedFrom); len(got) != 2 || !containsAll(got, []string{candidate.ID, span}) {
		t.Errorf("got the sources %v", got)
	}
	if got := targets(t, bench.Board, first.ID, note.Evidence); !slices.Equal(got, []string{span}) {
		t.Errorf("got the evidence relations %v", got)
	}
	wantSameRanking(t, bench.Board, before)
	if run := lastRun(t, bench.Board, "judge.finding"); len(run.Rejected) != 0 || run.Status != board.Done {
		t.Errorf("got %+v", run)
	}
}

// driftStub writes drift items with a verdict each: three are about billing or orders, one is about inventory.
func driftStub() thinker.Thinker {
	return stub("t.drift", note.PairFrame, 1, []string{"drift.item", "drift.verdict"}, func(rc *thinker.Run, root string) error {
		for i, modules := range [][]string{{"billing", "orders"}, {"orders", "billing"}, {"notifications", "billing"}, {"inventory"}} {
			about := modulesAsSubjects(modules)
			title := "Difference " + strings.Join(modules, " and ")
			item, err := rc.Emit(rc.Draft("drift.item", title, kind.DriftItem{
				Type: kind.DriftNewUsage, Title: title, FromCommit: rc.Frame.CommitFrom, ToCommit: rc.Frame.Commit, Direction: kind.Neutral,
				Magnitude: 0.9 - float64(i)/10, Modules: modules,
			}, about...), thinker.From(root))
			if err != nil {
				return err
			}
			if _, err := rc.Emit(rc.Draft("drift.verdict", "Nobody said why: "+title, kind.DriftVerdict{
				DriftItem: item.ID, Verdict: kind.DriftGoalUnknown,
			}, about...), thinker.From(item.ID)); err != nil {
				return err
			}
		}
		return nil
	}).Thinker()
}

func TestJudgeSendsAnEvidencePackAndNeverAWholeFile(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, findings{Count: 3}.stub(), driftStub(), triageFinding{}, judgeFinding{})
	calls := g.of("judge.finding")
	if len(calls) != 3 || !strings.Contains(calls[0].system, `"quotable"`) || !strings.Contains(calls[0].system, `"pointers"`) {
		t.Fatalf("got %d calls", len(calls))
	}
	cycle, hub := requestOf(t, calls[0]), requestOf(t, calls[1])
	var kinds, ids []string
	for _, entry := range cycle.Pack {
		kinds, ids = append(kinds, entry.Kind), append(ids, entry.ID)
		if slices.ContainsFunc(entry.Quotable, func(text string) bool { return strings.Contains(text, "Rank ") }) {
			t.Errorf("%s names a rank", entry.Kind)
		}
	}
	// three drift items are about billing or orders, so their verdicts are in the pack of the cycle, the largest first
	if want := []string{
		"finding.candidate", "code.span", "code.dependency_graph", "finding.triage", "drift.verdict", "drift.verdict", "drift.verdict",
	}; !slices.Equal(kinds, want) {
		t.Fatalf("got the pack %v", kinds)
	}
	if first := cycle.of("drift.verdict")[0].Quotable[0]; first != "Nobody said why: Difference billing and orders" {
		t.Errorf("got the first verdict %q", first)
	}
	// the answer can name only the finding of the call and the notes of its pack
	schema, err := prompt.JSON(calls[0].schema)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"finding": {"type": "string", "enum": ["` + cycle.Finding + `"]}`, `"note": {"type": "string", "enum": ["` + strings.Join(ids, `", "`) + `"]}`, `"minItems": 1`,
	} {
		if cycle.Finding != ids[0] || !strings.Contains(schema, want) {
			t.Errorf("%s is not in the schema %s", want, schema)
		}
	}
	// the graph note: its summary can be quoted, its selectors are pointers and no text of the note
	graph := cycle.of("code.dependency_graph")[0]
	graphNote := getNote(t, bench.Board, graph.ID)
	if string(graph.Payload) != "{}" || !slices.Equal(graph.Quotable, []string{graphNote.Summary}) ||
		!slices.Equal(graph.Pointers.Selectors, []string{"billing->orders", "orders->billing"}) || strings.Contains(evidence.Text(graphNote), "billing->orders") {
		t.Errorf("got %+v", graph)
	}
	if strings.Contains(calls[0].text, "SECRET_ATTACHMENT") {
		t.Error("the attachment was sent")
	}
	// the hub in orders has a span of 100 lines: 60 are sent, once, as the text to quote from
	span := hub.of("code.span")[0]
	code := span.Quotable[len(span.Quotable)-1]
	if len(textutil.Lines(code)) != 60 || !strings.Contains(string(span.Payload), `"cut_after_lines": 60`) || strings.Contains(string(span.Payload), `"text"`) ||
		strings.Count(calls[1].text, "int value7 = 7;") != 1 {
		t.Errorf("got the span %s", span.Payload)
	}
	if text := mustDecode[kind.CodeSpan](t, string(getNote(t, bench.Board, span.ID).Payload)).Text; len(textutil.Lines(text)) != 100 {
		t.Errorf("the span has %d lines", len(textutil.Lines(text)))
	}
}

func TestEveryLineTheModelMayQuoteStandsInTheTextTheGateSearches(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, findings{Count: 3}.stub(), driftStub(), triageFinding{}, judgeFinding{})
	lines := 0
	for _, c := range g.of("judge.finding") {
		for _, entry := range requestOf(t, c).Pack {
			searched := evidence.Text(getNote(t, bench.Board, entry.ID))
			for _, text := range entry.Quotable {
				for _, line := range textutil.Lines(text) {
					lines++
					if !strings.Contains(searched, line) {
						t.Errorf("%s: %q", entry.Kind, line)
					}
				}
			}
			// a pointer is shown apart, because it is no text of the note
			if entry.Pointers != nil && slices.ContainsFunc(entry.Pointers.Selectors, func(s string) bool { return strings.Contains(searched, s) }) {
				t.Errorf("a pointer of %s is a text of it", entry.Kind)
			}
		}
	}
	if lines <= 80 {
		t.Errorf("got %d lines", lines)
	}
	// names and ids are not offered as quotes: they are named, not quoted
	entry, err := prompt.QuotableEntryOf(&note.Note{Summary: "A graph.", Payload: []byte(`{"modules":["billing"],"note":"two words"}`)})
	if err != nil || !slices.Equal(entry.Quotable, []string{"A graph.", "two words"}) {
		t.Errorf("got %q, %v", entry.Quotable, err)
	}
}

func TestAQuoteFromTheQuotableTextPassesAndAQuotedPointerIsRefused(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), changing(t, func(c call, number int, a *judgeAnswer) error {
		r := requestOf(t, c)
		if number != 1 {
			a.Evidence = []kind.EvidenceRef{{Note: r.Pack[0].ID, Quote: &r.Pack[0].Quotable[0]}} // the candidate
			return nil
		}
		graph := r.of("code.dependency_graph")[0] // first with a selector as the quote, then with its summary
		quote := &graph.Pointers.Selectors[0]
		if isRetry(c) {
			quote = &graph.Quotable[0]
		}
		a.Evidence = []kind.EvidenceRef{{Note: graph.ID, Quote: quote}}
		return nil
	}))
	bench.Run(t, findings{Count: 3}.stub(), judgeFinding{})
	calls := g.of("judge.finding")
	if len(calls) != 4 { // one more request for rank 1, with the exact reason
		t.Fatalf("got %d calls", len(calls))
	}
	graph := requestOf(t, calls[0]).of("code.dependency_graph")[0]
	want := fmt.Sprintf("Your previous answer was refused: the quote 'billing->orders' is not in note %s word for word.\n%s\n", graph.ID, judgeAdvice)
	if !strings.Contains(calls[1].text, want) {
		t.Errorf("got the second request %s", calls[1].text)
	}
	first := wantJudged(t, bench.Board, 1, 2, 3)[1].Payload.Evidence
	if len(first) != 1 || first[0].Note != graph.ID || *first[0].Quote != graph.Quotable[0] {
		t.Errorf("got the evidence %+v", first)
	}
	if run := lastRun(t, bench.Board, "judge.finding"); run.Status != board.Done || len(run.Rejected) != 0 {
		t.Errorf("got %+v", run)
	}
}

// spoil gives finding 2 a quote that is not in the code, and finding 3 a class that is not in the pack.
func spoil(_ call, number int, a *judgeAnswer) error {
	switch number {
	case 2:
		a.Evidence[0].Quote = new("this line is not in the code")
	case 3:
		a.Claim = "The class `InvoiceMailer` causes the problem."
	}
	return nil
}

func TestJudgeAsksOnceMoreAndThenRefuses(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), changing(t, spoil))
	bench.Run(t, findings{Count: 5}.stub(), judgeFinding{})
	wantCalls(t, g, "judge.finding", 7) // five findings, and one more request for each of the two bad answers
	wantJudged(t, bench.Board, 1, 4, 5)
	run := lastRun(t, bench.Board, "judge.finding")
	got := reasons(run)
	if len(got) != 2 || run.Rejected[0].What != "answer" || run.Rejected[1].What != "answer" || !strings.HasPrefix(got[0], refusedTwice) ||
		!strings.HasPrefix(got[1], refusedTwice) || !strings.Contains(got[0], "word for word") || !strings.Contains(got[1], "`InvoiceMailer`") {
		t.Errorf("got %q", got)
	}
	if len(ranking(t, bench.Board)) != 5 { // the findings stay, with their facts
		t.Error("a finding is gone")
	}
	// two answers are missing, so the run is not finished: the next one asks again, only for these two
	if run.Status != board.Partial {
		t.Errorf("the run is %s", run.Status)
	}
	bench.Run(t, findings{Count: 5}.stub(), judgeFinding{})
	wantCalls(t, g, "judge.finding", 11)
	wantJudged(t, bench.Board, 1, 4, 5)
}

func TestASecondAnswerThatPassesTheChecksBecomesTheJudgment(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), changing(t, func(c call, number int, a *judgeAnswer) error {
		if isRetry(c) {
			return nil
		}
		return spoil(c, number, a)
	}))
	bench.Run(t, findings{Count: 5}.stub(), judgeFinding{})
	wantCalls(t, g, "judge.finding", 7)
	wantJudged(t, bench.Board, 1, 2, 3, 4, 5)
	second := slices.DeleteFunc(g.of("judge.finding"), func(c call) bool { return !isRetry(c) })
	if len(second) != 2 || !strings.Contains(second[0].text, "this line is not in the code") || !strings.Contains(second[1].text, "names `InvoiceMailer`") {
		t.Errorf("got %d second requests", len(second))
	}
	if run := lastRun(t, bench.Board, "judge.finding"); run.Status != board.Done || len(run.Rejected) != 0 {
		t.Errorf("got %+v", run)
	}
}

func TestJudgeSurvivesUnusableAnswers(t *testing.T) {
	t.Parallel()
	bench, _ := newBench(t, repository(t), changing(t, func(_ call, number int, a *judgeAnswer) error {
		switch number {
		case 1:
			a.Verdict = "maybe"
		case 2:
			return llm.Errorf(llm.ErrRefused, "the model declined")
		case 3:
			a.Evidence = nil
		}
		return nil
	}))
	bench.Run(t, findings{Count: 4}.stub(), judgeFinding{})
	wantJudged(t, bench.Board, 4)
	want := []string{
		refusedTwice + "the answer has an unknown verdict or confidence", "the model declined", refusedTwice + "the answer cites no evidence",
	}
	if got := reasons(lastRun(t, bench.Board, "judge.finding")); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestAnAnswerAboutAnotherFindingIsRefused(t *testing.T) {
	t.Parallel()
	first := ""
	bench, g := newBench(t, repository(t), changing(t, func(_ call, number int, a *judgeAnswer) error {
		if number == 1 {
			first = a.Finding
		}
		if number == 2 {
			a.Finding = first
		}
		return nil
	}))
	bench.Run(t, findings{Count: 3}.stub(), judgeFinding{})
	wantJudged(t, bench.Board, 1, 3) // no judgment under the finding of rank 2
	ranked := ranking(t, bench.Board)
	want := fmt.Sprintf(refusedTwice+"the answer is about finding '%s', the request was about finding '%s'", ranked[0].Payload.Finding, ranked[1].Payload.Finding)
	if got := reasons(lastRun(t, bench.Board, "judge.finding")); !slices.Equal(got, []string{want}) {
		t.Errorf("got %q", got)
	}
	wantCalls(t, g, "judge.finding", 4)
}

func TestJudgeKeepsAJudgmentWhileItsPackIsTheSame(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, findings{Count: 3}.stub(), judgeFinding{})
	wantCalls(t, g, "judge.finding", 3)
	first := wantJudged(t, bench.Board, 1, 2, 3)

	// a new finding below the others: three judgments are kept, one is new
	bench.Run(t, findings{Count: 4}.stub(), judgeFinding{})
	wantCalls(t, g, "judge.finding", 4)
	second := wantJudged(t, bench.Board, 1, 2, 3, 4)
	for rank, n := range first {
		if second[rank].ID != n.ID {
			t.Errorf("the judgment of rank %d was not kept", rank)
		}
	}
	// the code behind finding 1 changes: only this finding is judged again
	bench.Run(t, findings{Count: 4, Revision: 1}.stub(), judgeFinding{})
	wantCalls(t, g, "judge.finding", 5)
	for rank, n := range wantJudged(t, bench.Board, 1, 2, 3, 4) {
		if (n.ID == second[rank].ID) != (rank != 1) {
			t.Errorf("rank %d: got %s, it was %s", rank, n.ID, second[rank].ID)
		}
	}
}

func TestAChangedEvidenceRelationIsANewInputForItsFindingOnly(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	otherNotes := func() []string {
		notes, err := bench.Board.Notes(t.Context(), board.Query{})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, n := range notes {
			if n.Kind != "judgment" {
				ids = append(ids, n.ID)
			}
		}
		return ids
	}
	bench.Run(t, findings{Count: 3}.stub(), judgeFinding{})
	before, first := otherNotes(), judgments(t, bench.Board)
	runs := len(runsOf(t, bench.Board, "judge.finding"))

	// the candidate now points to another edge of the graph: a relation changed, and no note
	bench.Run(t, findings{Count: 3, Selector: "orders->shared"}.stub(), judgeFinding{})
	if !slices.Equal(otherNotes(), before) {
		t.Error("a note has changed")
	}
	// the relations are part of the input set: the thinker ran again, and what is sent for finding 1 changed
	if got := len(runsOf(t, bench.Board, "judge.finding")); got != runs+1 {
		t.Errorf("got %d runs, want %d", got, runs+1)
	}
	wantCalls(t, g, "judge.finding", 4)
	if got := requestOf(t, g.calls[len(g.calls)-1]).of("code.dependency_graph")[0].Pointers.Selectors; !slices.Equal(got, []string{"billing->orders", "orders->billing", "orders->shared"}) {
		t.Errorf("got the selectors %v", got)
	}
	second := wantJudged(t, bench.Board, 1, 2, 3)
	if second[1].Payload.InputKey == first[1].Payload.InputKey || second[2].ID != first[2].ID || second[3].ID != first[3].ID {
		t.Error("the wrong finding was judged again")
	}
}

func TestJudgeStopsAtTheTokenBudgetAndKeepsItsJudgments(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	g.tokens = 1000
	small := budgeted{judgeFinding{}, judgeFinding{}, 2500}
	bench.Run(t, findings{Count: 5}.stub(), small)
	wantCalls(t, g, "judge.finding", 3)
	wantJudged(t, bench.Board, 1, 2, 3)
	if run := lastRun(t, bench.Board, "judge.finding"); run.Status != board.Partial || !strings.Contains(run.Error, "stopped early") {
		t.Errorf("got %+v", run)
	}
	// the next run goes on where the budget stopped this one
	bench.Run(t, findings{Count: 5}.stub(), small)
	wantCalls(t, g, "judge.finding", 5)
	wantJudged(t, bench.Board, 1, 2, 3, 4, 5)
	if run := lastRun(t, bench.Board, "judge.finding"); run.Status != board.Done {
		t.Errorf("got %+v", run)
	}
}

func TestARetryThatStopsEarlyKeepsTheJudgmentsItDidNotReach(t *testing.T) {
	t.Parallel()
	failing := func(err error) func(call, any) (any, error) {
		return changing(t, func(_ call, number int, _ *judgeAnswer) error {
			if number == 2 {
				return err
			}
			return nil
		})
	}
	bench, g := newBench(t, repository(t), failing(llm.Errorf(llm.ErrRefused, "refused")))
	bench.Run(t, findings{Count: 3}.stub(), judgeFinding{})
	wantJudged(t, bench.Board, 1, 3)
	// the retry asks only for the second finding, and the service is down: the third judgment stays current
	g.answer = failing(llm.Errorf(llm.ErrUnavailable, "the service is down"))
	bench.Run(t, findings{Count: 3}.stub(), judgeFinding{})
	wantCalls(t, g, "judge.finding", 4)
	wantJudged(t, bench.Board, 1, 3)
	if run := lastRun(t, bench.Board, "judge.finding"); run.Status != board.Partial {
		t.Errorf("got %+v", run)
	}
}

// The model reads no rank, so a new rank is no new input for the judgment (docs/adr/0246).
func TestAFindingThatMovesToAnotherRankKeepsItsJudgment(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, findings{Count: 3}.stub(), judgeFinding{})
	before, ranked := wantJudged(t, bench.Board, 1, 2, 3), thinker.IDs(ranking(t, bench.Board))
	bench.Run(t, findings{Count: 3, Shift: 1}.stub(), judgeFinding{})
	for _, id := range thinker.IDs(ranking(t, bench.Board)) {
		if slices.Contains(ranked, id) {
			t.Errorf("the ranked note %s has not changed", id)
		}
	}
	wantCalls(t, g, "judge.finding", 3) // nothing asked again
	for rank, n := range wantJudged(t, bench.Board, 2, 3, 4) {
		if n.ID != before[rank-1].ID {
			t.Errorf("rank %d has another judgment", rank)
		}
		for _, id := range targets(t, bench.Board, n.ID, note.DerivedFrom) {
			if getNote(t, bench.Board, id).Kind == "finding.ranked" {
				t.Error("a judgment is derived from a rank")
			}
		}
	}
}

// With live models the findings are asked at the same time. What is written must not depend on that.
func TestLiveRequestsGiveTheSameJudgments(t *testing.T) {
	t.Parallel()
	repo := repository(t)
	var ids [2][]string
	for i, live := range []bool{false, true} {
		bench, g := newBench(t, repo, changing(t, spoil))
		g.live, g.identity = live, "the same models"
		bench.Run(t, findings{Count: 5}.stub(), triageFinding{}, judgeFinding{})
		wantCalls(t, g, "judge.finding", 7)
		wantJudged(t, bench.Board, 1, 4, 5)
		for _, n := range judgments(t, bench.Board) {
			ids[i] = append(ids[i], n.ID)
		}
		ids[i] = append(ids[i], triageIDs(t, bench.Board)...)
		slices.Sort(ids[i])
	}
	if !slices.Equal(ids[0], ids[1]) {
		t.Errorf("got %v and %v", ids[0], ids[1])
	}
}
