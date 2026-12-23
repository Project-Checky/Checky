package decisions

import (
	"errors"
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

func triaged(t *testing.T, b *board.Board) map[string]thinker.Note[kind.ChangeTriage] {
	t.Helper()
	notes := make(map[string]thinker.Note[kind.ChangeTriage])
	for _, n := range thinkertest.Notes[kind.ChangeTriage](t, b, "change.triage") {
		notes[n.Payload.ChangeID] = n
	}
	return notes
}

func wantSorts(t *testing.T, b *board.Board, want map[string]string) {
	t.Helper()
	got := make(map[string]string)
	for id, n := range triaged(t, b) {
		got[id] = n.Payload.Sort
	}
	if !maps.Equal(got, want) {
		t.Errorf("got the sorts %v, want %v", got, want)
	}
}

func TestEveryChangeGetsOneSort(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, changesStub(decisionBody, withDecision()...), triageChange{})
	if got := len(g.calls); got != 5 { // one small request per change, also for a lone commit
		t.Fatalf("got %d calls", got)
	}
	// the fake reads the title ("Migrate ..."), and calls a pull request with a text unclear
	wantSorts(t, bench.Board, map[string]string{
		"pr:10": "unclear", "pr:20": "unclear", "pr:5": "none", "commit:0a1b2c3d4e5f": "none", "pr:30": "architecture",
	})
	n := triaged(t, bench.Board)["pr:30"]
	change, err := bench.Board.Get(t.Context(), n.Payload.Change)
	if err != nil {
		t.Fatal(err)
	}
	if n.Level != 2 || n.Frame != "repo" || !slices.Equal(n.Subjects, change.Subjects) || n.ValidFrom != change.ValidFrom || *n.Payload.Confidence != 0.8 ||
		n.Summary != `Change pr:30 is sorted as "architecture" for the search for architecture decisions.` {
		t.Errorf("got %+v", n)
	}
	if got := targets(t, bench.Board, n.ID, note.DerivedFrom); !slices.Equal(got, []string{change.ID}) {
		t.Errorf("sources %v", got)
	}

	asked := g.calls[slices.IndexFunc(g.calls, func(c call) bool { return strings.Contains(c.text, "Migrate") })]
	state := mustDecode[map[string]any](t, asked.text)
	if got := slices.Sorted(maps.Keys(state)); !slices.Equal(got, []string{"files", "labels", "modules", "text", "title"}) {
		t.Errorf("state %v", got)
	}
	// the start of the text, not the whole
	if text, _ := state["text"].(string); !strings.HasPrefix(text, "Migrate the shop to the event bus. Direct calls") {
		t.Errorf("text %q", text)
	}
	question := asked.questions[0]
	var options []string
	for _, option := range question.Options {
		options = append(options, option.Name)
	}
	if question.Name != "sort" || question.Type != llm.Choice || !slices.Equal(options, []string{"architecture", "feature", "none", "unclear"}) {
		t.Errorf("question %+v", question)
	}
	for _, word := range criteria() {
		if !strings.Contains(question.Options[0].Description, word) {
			t.Errorf("the question does not name the criterion %s", word)
		}
	}
}

func TestASortedChangeIsNotAskedAgainAndANewOneIs(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, changesStub("", exampleChanges()...), triageChange{})
	first := triaged(t, bench.Board)
	if len(g.calls) != 4 || len(first) != 4 {
		t.Fatalf("got %d calls, %d notes", len(g.calls), len(first))
	}
	bench.Run(t, changesStub("", withExtra()...), triageChange{})
	now := triaged(t, bench.Board)
	if len(g.calls) != 5 || len(now) != 5 {
		t.Errorf("got %d calls, %d notes", len(g.calls), len(now))
	}
	for id, n := range first {
		if now[id].Note == nil || now[id].ID != n.ID {
			t.Errorf("%s was not kept", id)
		}
	}
}

func TestAnAnswerOutsideTheFourSortsIsRefusedAndAskedAgain(t *testing.T) {
	t.Parallel()
	sorted := func(sort string) any { return map[string]llm.ChoiceAnswer{"sort": {Choice: sort, Confidence: 0.7}} }
	bench, g := newBench(t, repository(t), func(c call, _ any) (any, error) {
		switch {
		case strings.Contains(c.text, "Notify customers"):
			return sorted("refactoring"), nil
		case strings.Contains(c.text, "step 9"):
			return nil, llm.Errorf(llm.ErrRefused, "no usable answer")
		}
		return sorted("feature"), nil
	})
	bench.Run(t, changesStub("", exampleChanges()...), triageChange{})
	wantSorts(t, bench.Board, map[string]string{"pr:10": "feature", "pr:5": "feature"})
	run := lastRun(t, bench.Board, "triage.change")
	if run.Status != board.Partial || len(run.Rejected) != 2 || run.Rejected[0].Reason != "no usable answer" ||
		run.Rejected[1].Reason != "the answer has a value that cannot be used: sort.choice is not one of the options" ||
		run.Rejected[1].Summary != "Change pr:20" {
		t.Errorf("got %+v", run)
	}
	// the next run asks only for the two that are missing
	g.answer = nil
	bench.Run(t, changesStub("", exampleChanges()...), triageChange{})
	if len(g.calls) != 6 || len(triaged(t, bench.Board)) != 4 {
		t.Errorf("got %d calls, %d notes", len(g.calls), len(triaged(t, bench.Board)))
	}
}

func TestTheServiceIsDown(t *testing.T) {
	t.Parallel()
	down := llm.Errorf(llm.ErrUnavailable, "the service is down")
	bench, g := newBench(t, repository(t), nil)
	g.answer = func(_ call, fake any) (any, error) {
		if len(g.calls) == 3 {
			return nil, down
		}
		return fake, nil
	}
	bench.Run(t, changesStub("", exampleChanges()...), triageChange{})
	run := lastRun(t, bench.Board, "triage.change")
	if run.Status != board.Partial || run.Error != "stopped early: "+down.Error() || len(triaged(t, bench.Board)) != 2 || !errors.Is(down, llm.ErrUnavailable) {
		t.Errorf("got %+v", run)
	}
}
