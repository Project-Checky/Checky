package judgment

import (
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
)

// triages returns the answers by the id of their finding.
func triages(t *testing.T, b *board.Board) map[string]thinker.Note[kind.FindingTriage] {
	t.Helper()
	notes := make(map[string]thinker.Note[kind.FindingTriage])
	for _, n := range thinkertest.Notes[kind.FindingTriage](t, b, "finding.triage") {
		notes[n.Payload.Finding] = n
	}
	return notes
}

func triageIDs(t *testing.T, b *board.Board) []string {
	t.Helper()
	return thinker.IDs(thinkertest.Notes[kind.FindingTriage](t, b, "finding.triage"))
}

func TestTriageAssessesTheTopFindingsOfTheHeadOnly(t *testing.T) {
	t.Parallel()
	repo := repository(t)
	repo.Limits.TriageTopN = 3
	bench, g := newBench(t, repo, nil)
	bench.Run(t, findings{Count: 5}.stub()) // the ranking as it stands before the model has run
	before := ranking(t, bench.Board)
	if len(before) != 5 || len(triageIDs(t, bench.Board)) != 0 {
		t.Fatalf("got %d ranked findings", len(before))
	}
	bench.Run(t, findings{Count: 5}.stub(), triageFinding{})
	notes := triages(t, bench.Board)
	if len(notes) != 3 || len(g.calls) != 3 {
		t.Fatalf("got %d notes, %d calls", len(notes), len(g.calls))
	}
	head := frameKey(t, bench.Board, "head")
	// the model counts levels from 0, the note states 1 to 5
	for i, severity := range []float64{5, 3, 3} {
		id := before[i].Payload.Finding
		n, candidate := notes[id], getNote(t, bench.Board, id)
		if n.Note == nil || n.Frame != head || n.Level != 2 || !slices.Equal(n.Subjects, candidate.Subjects) || n.Payload.Plausible != 0.9 ||
			n.Payload.Model != "fake-jev" || *n.Payload.SeverityConfidence != 0.8 || *n.Payload.SeverityScore != severity {
			t.Errorf("rank %d: got %+v", i+1, n.Payload)
		}
		// the model read the candidate, not the rank
		if got := targets(t, bench.Board, n.ID, note.DerivedFrom); !slices.Equal(got, []string{id}) {
			t.Errorf("rank %d: got the sources %v", i+1, got)
		}
	}
	wantSameRanking(t, bench.Board, before)
	if got := notes[before[0].Payload.Finding].Summary; got != `Triage of "Module cycle between billing and orders": plausible 0.90, severity 5 of 5.` {
		t.Errorf("got %q", got)
	}

	c := g.calls[0]
	state := mustDecode[map[string]any](t, c.text)
	if got := slices.Sorted(maps.Keys(state)); !slices.Equal(got, []string{"category", "detector", "files", "locations", "measures", "modules", "title"}) {
		t.Errorf("got the state %v", got)
	}
	if state["title"] != "Module cycle between billing and orders" || c.questions[0].Type != llm.Noul || c.questions[1].Type != llm.Score || len(c.questions[1].Levels) != 5 {
		t.Errorf("got %v, %+v", state, c.questions)
	}
}

func TestTriageRunsInEverySnapshotTheLimitNames(t *testing.T) {
	t.Parallel()
	repo := repository(t)
	repo.Limits.ModelSnapshots = []string{"t0", "head"}
	bench, _ := newBench(t, repo, nil)
	bench.Run(t, findings{Count: 2}.stub(), triageFinding{})
	frames := make(map[string]int)
	for _, n := range triages(t, bench.Board) {
		frames[n.Frame]++
	}
	if !maps.Equal(frames, map[string]int{frameKey(t, bench.Board, "t0"): 2, frameKey(t, bench.Board, "head"): 2}) {
		t.Errorf("got %v", frames)
	}
}

func TestTriageKeepsANoteWhenItsFindingComesBack(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, findings{Count: 3}.stub(), triageFinding{})
	third := ranking(t, bench.Board)[2].Payload.Finding
	first := triages(t, bench.Board)
	if len(g.calls) != 3 || len(first) != 3 {
		t.Fatalf("got %d calls", len(g.calls))
	}
	bench.Run(t, findings{Count: 2}.stub(), triageFinding{})
	// finding 3 is gone, and so is its note: its relation belongs to a replaced run
	if triages(t, bench.Board)[third].Note != nil || len(targets(t, bench.Board, first[third].ID, note.DerivedFrom)) != 0 {
		t.Error("the note of a finding that is gone is current")
	}
	// finding 3 comes back next to a new one: its note is found in the history and kept, with its relation
	bench.Run(t, findings{Count: 4}.stub(), triageFinding{})
	now := triages(t, bench.Board)
	if len(g.calls) != 4 || len(now) != 4 { // three at first, then only finding 4
		t.Errorf("got %d calls, %d notes", len(g.calls), len(now))
	}
	for id, n := range first {
		if now[id].Note == nil || now[id].ID != n.ID {
			t.Errorf("the answer about %s was not kept", id)
		}
	}
	if got := targets(t, bench.Board, first[third].ID, note.DerivedFrom); !slices.Equal(got, []string{third}) {
		t.Errorf("got the sources %v", got)
	}
}

func TestTriageAsksOnlyAboutANewFinding(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, findings{Count: 3}.stub(), triageFinding{})
	first := triageIDs(t, bench.Board)
	bench.Run(t, findings{Count: 4}.stub(), triageFinding{})
	if now := triageIDs(t, bench.Board); len(g.calls) != 4 || len(now) != 4 || !containsAll(now, first) {
		t.Errorf("got %d calls, %v", len(g.calls), now)
	}
}

// The decision model reads the candidate only. A new rank is a new ranked note, and no new question.
func TestAFindingThatMovesToAnotherRankKeepsItsTriage(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, findings{Count: 3}.stub(), triageFinding{})
	before, ranked := triageIDs(t, bench.Board), thinker.IDs(ranking(t, bench.Board))
	bench.Run(t, findings{Count: 3, Shift: 1}.stub(), triageFinding{})
	for i, n := range ranking(t, bench.Board) {
		if n.Payload.Rank != i+2 || slices.Contains(ranked, n.ID) {
			t.Errorf("got %+v", n.Payload)
		}
	}
	if len(g.calls) != 3 || !slices.Equal(triageIDs(t, bench.Board), before) {
		t.Errorf("got %d calls", len(g.calls))
	}
}

func TestTriageAsksAgainWhenTheModelsChange(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, findings{Count: 3}.stub(), triageFinding{})
	first := triageIDs(t, bench.Board)
	// the same findings, other models: nothing of the first run is kept
	other := &gateway{identity: "live:claude-haiku-5-5:low:jev-1.14"}
	bench.Gateway = other
	bench.Run(t, findings{Count: 3}.stub(), triageFinding{})
	second := triageIDs(t, bench.Board)
	if len(other.calls) != 3 || len(second) != 3 || slices.ContainsFunc(second, func(id string) bool { return slices.Contains(first, id) }) {
		t.Errorf("got %d calls, %v", len(other.calls), second)
	}
	// a new finding with the other models still in use: their three notes are kept
	bench.Run(t, findings{Count: 4}.stub(), triageFinding{})
	if len(other.calls) != 4 || !containsAll(triageIDs(t, bench.Board), second) {
		t.Errorf("got %d calls", len(other.calls))
	}
	// back to the first models and the first findings: that run is selected again, no model is asked
	bench.Gateway = g
	bench.Run(t, findings{Count: 3}.stub(), triageFinding{})
	if len(g.calls) != 3 || !slices.Equal(triageIDs(t, bench.Board), first) {
		t.Errorf("got %d calls", len(g.calls))
	}
}

func TestAFindingThatWasNotAnalysedIsNotAskedAbout(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, findings{Count: 3, NotAnalysed: 1}.stub(), triageFinding{}, judgeFinding{})
	if len(g.of("triage.finding")) != 2 || len(triageIDs(t, bench.Board)) != 2 || len(g.of("judge.finding")) != 2 {
		t.Errorf("got %d calls", len(g.calls))
	}
}

func TestOneUnusableAnswerDoesNotCostTheOtherFindings(t *testing.T) {
	t.Parallel()
	bench, _ := newBench(t, repository(t), func(c call, fake any) (any, error) {
		switch {
		case strings.Contains(c.text, "hub with 11"):
			return nil, llm.Errorf(llm.ErrRefused, "the model returned no usable output")
		case strings.Contains(c.text, "hub with 12"):
			return map[string]any{"severity": llm.ScoreAnswer{Score: 2, Confidence: 0.5}}, nil // the probability is missing
		}
		return fake, nil
	})
	bench.Run(t, findings{Count: 4}.stub(), triageFinding{})
	run := lastRun(t, bench.Board, "triage.finding")
	want := []string{"the model returned no usable output", "the answer has a value that cannot be used: no answer for plausible"}
	if len(triageIDs(t, bench.Board)) != 2 || !slices.Equal(reasons(run), want) || run.Rejected[0].What != "answer" || run.Rejected[1].What != "answer" {
		t.Errorf("got %+v", run.Rejected)
	}
}

func TestTriageRefusesValuesOutsideTheirRange(t *testing.T) {
	t.Parallel()
	const prefix = "the answer has a value that cannot be used: "
	answer := func(plausible any, score, confidence float64) any {
		return map[string]any{"plausible": map[string]any{"noul": plausible}, "severity": llm.ScoreAnswer{Score: score, Confidence: confidence}}
	}
	bad := map[string]any{
		"hub with 11": answer(1.1, 2, 0.5), "hub with 12": answer(0.9, 2, 1.2), "hub with 13": answer(0.9, 5, 0.5), // levels are 0 to 4
		"hub with 14": answer("nan", 2, 0.5),
	}
	repo := repository(t)
	repo.Limits.TriageTopN = 6
	bench, _ := newBench(t, repo, func(c call, fake any) (any, error) {
		for title, value := range bad {
			if strings.Contains(c.text, title) {
				return value, nil
			}
		}
		return fake, nil
	})
	bench.Run(t, findings{Count: 6}.stub(), triageFinding{})
	notes := triages(t, bench.Board)
	if len(notes) != 2 { // the cycle and the hub with 15
		t.Errorf("got %d notes", len(notes))
	}
	run := lastRun(t, bench.Board, "triage.finding")
	want := []string{
		prefix + "plausible.noul is 1.1, outside the range 0 to 1", prefix + "severity.confidence is 1.2, outside the range 0 to 1",
		prefix + "severity.score is 5, outside the range 0 to 4", prefix + "plausible.noul is not a number",
	}
	if !slices.Equal(reasons(run), want) || run.Status != board.Partial { // the four findings are asked again
		t.Errorf("got %s, %q", run.Status, reasons(run))
	}
}

func TestTheSchemaOfATriageNoteRefusesValuesOutsideTheirRange(t *testing.T) {
	t.Parallel()
	spec, found := kind.Lookup("finding.triage")
	if !found {
		t.Fatal("no such kind")
	}
	for _, tt := range []struct {
		triage kind.FindingTriage
		valid  bool
	}{
		{kind.FindingTriage{Finding: "n_1", Plausible: 1, SeverityScore: new(5.0), SeverityConfidence: new(0.0)}, true},
		{kind.FindingTriage{Finding: "n_1", Plausible: 1.1}, false},
		{kind.FindingTriage{Finding: "n_1", Plausible: 0.5, SeverityScore: new(6.0)}, false},
		{kind.FindingTriage{Finding: "n_1", Plausible: 0.5, SeverityScore: new(0.5)}, false},
		{kind.FindingTriage{Finding: "n_1", Plausible: 0.5, SeverityConfidence: new(1.2)}, false},
	} {
		if _, err := spec.Normalize(tt.triage); (err == nil) != tt.valid {
			t.Errorf("%+v: %v", tt.triage, err)
		}
	}
}

func TestTriageStopsAtTheTokenBudgetAndKeepsItsNotes(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	g.tokens = 1000
	bench.Run(t, findings{Count: 6}.stub(), budgeted{triageFinding{}, triageFinding{}, 2500})
	run := lastRun(t, bench.Board, "triage.finding")
	if len(g.calls) != 3 || len(triageIDs(t, bench.Board)) != 3 || run.Status != board.Partial || !strings.Contains(run.Error, "stopped early") || run.InputTokens != 3000 {
		t.Errorf("got %d calls, %+v", len(g.calls), run)
	}
}

func TestARetryThatStopsEarlyKeepsTheTriageItDidNotReach(t *testing.T) {
	t.Parallel()
	failing := func(err error) func(call, any) (any, error) {
		return func(c call, fake any) (any, error) {
			if strings.Contains(c.text, "hub with 11") { // the second finding
				return nil, err
			}
			return fake, nil
		}
	}
	bench, g := newBench(t, repository(t), failing(llm.Errorf(llm.ErrRefused, "refused")))
	bench.Run(t, findings{Count: 3}.stub(), triageFinding{})
	ranked := ranking(t, bench.Board)
	check := func() {
		t.Helper()
		notes := triages(t, bench.Board)
		if len(notes) != 2 || notes[ranked[0].Payload.Finding].Note == nil || notes[ranked[2].Payload.Finding].Note == nil {
			t.Errorf("got %d notes", len(notes))
		}
	}
	check()
	// the retry asks only for the second finding, and the service is down: the third answer stays current
	g.answer = failing(llm.Errorf(llm.ErrUnavailable, "the service is down"))
	bench.Run(t, findings{Count: 3}.stub(), triageFinding{})
	check()
	if run := lastRun(t, bench.Board, "triage.finding"); len(g.calls) != 4 || run.Status != board.Partial {
		t.Errorf("got %d calls, %+v", len(g.calls), run)
	}
}
