package runner_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

var three = []string{"cto", "engineer", "reader"}

func answersFor(ids ...string) []string {
	var out []string
	for _, id := range ids {
		out = append(out, "Answer for "+id)
	}
	return out
}

// ask plays a round of the thinker that asks once per persona.
func (b *bench) ask(t *testing.T, gateway *paid) runner.Report {
	t.Helper()
	b.gateway = gateway
	return b.play(t, personas(three...), asksPerPersona(nil))
}

func TestAModelRunWithARefusedItemIsShownButNotFinished(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	gateway := &paid{refuse: []string{"engineer"}}
	equal(t, "first", outcomes(b.ask(t, gateway)), []string{"t.feed done", "t.items partial"})
	equal(t, "one attempt per round", gateway.calls, three)
	equal(t, "answers", b.summaries(t, "metric.value"), answersFor("cto", "reader"))

	// the next round keeps what it has and asks only for the missing answer
	gateway = &paid{refuse: []string{"engineer"}}
	equal(t, "second", outcomes(b.ask(t, gateway)), []string{"t.items partial"})
	equal(t, "asked", gateway.calls, []string{"engineer"})
	gateway = &paid{}
	equal(t, "third", outcomes(b.ask(t, gateway)), []string{"t.items done"})
	equal(t, "asked", gateway.calls, []string{"engineer"})
	equal(t, "answers", b.summaries(t, "metric.value"), answersFor(three...))
	for _, id := range three {
		equal(t, "sources", b.sources(t, "Answer for "+id, note.DerivedFrom), []string{"Persona " + id})
	}
	gateway = &paid{}
	equal(t, "finished", outcomes(b.ask(t, gateway)), nil)

	// every attempt stays on record with what it cost, also a refused answer
	type attempt struct {
		status            board.RunStatus
		outputs, rejected int
		cost              float64
	}
	var attempts []attempt
	for _, run := range b.runs(t, "t.items") {
		attempts = append(attempts, attempt{run.Status, len(run.OutputIDs), len(run.Rejected), run.CostUSD})
	}
	equal(t, "attempts", attempts, []attempt{{board.Partial, 2, 1, 0.03}, {board.Partial, 2, 1, 0.01}, {board.Done, 3, 0, 0.01}})
}

func TestAServiceErrorDoesNotLoseThePaidAnswers(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	for i, calls := range [][]string{three, {"reader"}} { // the second time nothing is asked twice
		gateway := &paid{down: []string{"reader"}}
		line := lineOf(t, b.ask(t, gateway), "t.items")
		if line.Status != board.Partial || line.Notes != 2 || line.Error != "stopped early: the service is down" {
			t.Errorf("round %d: %+v", i, line)
		}
		equal(t, "asked", gateway.calls, calls)
		equal(t, "answers", b.summaries(t, "metric.value"), answersFor("cto", "engineer"))
	}
	if run := b.runs(t, "t.items")[0]; run.InputTokens != 80 || run.CostUSD != 0.02 || run.Model != "m" {
		t.Errorf("got %+v", run)
	}
	back := &paid{}
	equal(t, "back in service", outcomes(b.ask(t, back)), []string{"t.items done"})
	equal(t, "asked", back.calls, []string{"reader"})
}

func TestARetryThatStopsEarlyKeepsTheAnswersItDidNotReach(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.ask(t, &paid{refuse: []string{"engineer"}})
	b.ask(t, &paid{down: []string{"engineer"}}) // the answer for reader comes after it
	equal(t, "answers", b.summaries(t, "metric.value"), answersFor("cto", "reader"))
}

func TestAModelRunThatGotNowhereIsSkippedAndChangesNothing(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	first := b.ask(t, &paid{down: three})
	again := b.ask(t, &paid{down: three})
	if line := lineOf(t, again, "t.items"); line.Status != board.Skipped || line.Error != "the service is down" || !first.Changed || again.Changed {
		t.Errorf("got %+v, changed %v and %v", line, first.Changed, again.Changed)
	}
}

func TestASignalKeepsThePaidAnswersAndEndsTheRound(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	ctx, stop := context.WithCancelCause(t.Context())
	b.gateway = &paid{down: []string{"reader"}, onCall: func(user string) {
		if user == "reader" {
			stop(errors.New("terminated"))
		}
	}}
	later := derives("t.later", "metric.value", "", nil)
	report, err := b.runner(t, personas(three...), asksPerPersona(nil), later).Run(ctx)
	if stopped, ok := errors.AsType[*runner.StoppedError](err); !ok || stopped.Error() != "stopped by a signal (terminated)" {
		t.Errorf("got %v", err)
	}
	equal(t, "lines", outcomes(report), []string{"t.feed done", "t.items partial"})
	equal(t, "answers", b.summaries(t, "metric.value"), answersFor("cto", "engineer"))
	if run := b.runs(t, "t.items")[0]; run.Error != "stopped by a signal (terminated)" || run.FinishedAt == "" {
		t.Errorf("got %+v", run)
	}
	back := &paid{}
	b.ask(t, back)
	equal(t, "asked", back.calls, []string{"reader"})
}

func TestASignalSkipsADeterministicRun(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	ctx, stop := context.WithCancel(t.Context())
	stops := thinkertest.Fake{
		Manifest: thinker.Manifest{ID: "t.stops", Type: thinker.Feeder, Frame: note.RepoFrame, Produces: []string{"persona"}},
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			_, err := rc.Emit(persona("cto"))
			stop()
			return err
		},
	}.Thinker()
	if _, err := b.runner(t, stops).Run(ctx); err == nil {
		t.Error("the round went on")
	}
	if run := b.runs(t, "t.stops")[0]; run.Status != board.Skipped || len(run.OutputIDs) != 0 {
		t.Errorf("got %+v", run)
	}
	equal(t, "personas", b.summaries(t, "persona"), nil)
}

func TestATimeLimit(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	const limit = 500 * time.Millisecond // what comes before the hanging request must fit in
	hangs := func(ctx context.Context) error { <-ctx.Done(); return nil }
	slow := derivesManifest("t.slow", "persona", "metric.value")
	slow.Timeout = limit
	deterministic := thinkertest.Fake{Manifest: slow, OnRun: func(ctx context.Context, rc *thinker.Run) error {
		if _, err := rc.Emit(metric("half", 1)); err != nil {
			return err
		}
		return hangs(ctx)
	}}.Thinker()
	// a model thinker with a request that hangs keeps what it has, and the next run asks the rest
	asks := asksPerPersona(func(m *thinker.Manifest) { m.Timeout = limit })
	b.gateway = &hanging{hangAt: "engineer"}
	report := b.play(t, personas(three...), deterministic, asks, derives("t.last", "persona", "", nil))
	equal(t, "lines", outcomes(report), []string{"t.feed done", "t.items partial", "t.last done", "t.slow failed"})
	for _, id := range []string{"t.slow", "t.items"} {
		if got, want := lineOf(t, report, id).Error, "stopped: timed out after 0.5 s, the time limit of "+id; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	equal(t, "what is kept", b.summaries(t, "metric.value"), answersFor("cto"))
	back := &paid{}
	b.gateway = back
	b.play(t, personas(three...), asksPerPersona(nil))
	equal(t, "asked", back.calls, []string{"engineer", "reader"})
}

// hanging answers until one request, which waits for the end of its context.
type hanging struct {
	paid

	hangAt string
}

func (g *hanging) Claude(ctx context.Context, r llm.ClaudeRequest) (llm.Result, error) {
	if r.User == g.hangAt {
		<-ctx.Done()
		return llm.Result{}, llm.Stopped(ctx)
	}
	return g.paid.Claude(ctx, r)
}

func TestTheTokenBudgetOfAThinkerCountsRefusedCalls(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	gateway := &paid{refuse: three}
	b.gateway = gateway
	report := b.play(t, personas(three...), asksPerPersona(func(m *thinker.Manifest) { m.TokenBudget = 80 }))
	line := lineOf(t, report, "t.items")
	if line.Status != board.Skipped || line.InputTokens != 80 || line.Error != "stopped early: token budget of t.items reached (80)" || len(gateway.calls) != 2 {
		t.Errorf("got %+v after %v", line, gateway.calls)
	}
}

func TestAFailedAttemptStaysOnRecord(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	fail := true
	m := derivesManifest("t.flaky", "persona", "metric.value")
	m.Type = thinker.LLM
	flaky := thinkertest.Fake{Manifest: m, OnRun: func(ctx context.Context, rc *thinker.Run) error {
		if _, err := rc.Models.Claude(ctx, llm.ClaudeRequest{User: "u", Schema: jsonschema.Object()}); err != nil {
			return err
		}
		if fail {
			return errors.New("boom")
		}
		_, err := rc.Emit(metric("Done", 1))
		return err
	}}.Thinker()
	b.gateway = &paid{}
	b.play(t, personas("cto"), flaky)
	if outdated, err := b.board.Outdated(t.Context()); err != nil || len(outdated) != 0 {
		t.Errorf("nothing is shown yet, so nothing is outdated: %v, %v", outdated, err)
	}
	fail = false
	b.play(t, personas("cto"), flaky)
	var attempts []string
	for _, run := range b.runs(t, "t.flaky") {
		attempts = append(attempts, string(run.Status))
		if run.InputTokens != 40 {
			t.Errorf("got %+v", run)
		}
	}
	equal(t, "attempts", attempts, []string{"failed", "done"})

	// an attempt that fails on new input leaves the earlier output, and the board names it
	fail = true
	b.play(t, personas("cto", "engineer"), flaky)
	outdated, err := b.board.Outdated(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "outdated", outdated, []board.Attempt{{Thinker: "t.flaky", FrameKey: "repo", Status: board.Failed, Error: "boom"}})
	equal(t, "still shown", b.summaries(t, "metric.value"), []string{"Done"})
}

// modelled is a live gateway whose identity a test chooses per thinker.
type modelled struct {
	paid

	models map[string]string
}

func (*modelled) Mode() llm.Mode { return llm.ModeLive }

func (g *modelled) Identity(purpose string) string { return "live:" + g.models[purpose] }

func TestAnotherModelForOneThinkerRunsOnlyThatThinkerAgain(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	asker := func(id string) thinker.Thinker {
		m := derivesManifest(id, "persona", "metric.value")
		m.Type = thinker.LLM
		return thinkertest.Fake{Manifest: m, OnRun: func(ctx context.Context, rc *thinker.Run) error {
			_, err := rc.Models.Claude(ctx, llm.ClaudeRequest{User: id, Schema: jsonschema.Object()})
			return err
		}}.Thinker()
	}
	play := func(one, other string) []string {
		t.Helper()
		b.gateway = &modelled{models: map[string]string{"t.one": one, "t.other": other}}
		return outcomes(b.play(t, personas("cto"), asker("t.one"), asker("t.other"), counts("persona")))
	}
	play("small", "small")
	equal(t, "one", play("large", "small"), []string{"t.one done"})
	equal(t, "the same", play("large", "small"), nil)
	equal(t, "other", play("large", "large"), []string{"t.other done"})
	equal(t, "back to the first", play("small", "small"), nil)
	last, err := b.board.LastRun(t.Context(), "t.one", "repo")
	if err != nil {
		t.Fatal(err)
	}
	runs := b.runs(t, "")
	if i := slices.IndexFunc(runs, func(r board.Run) bool { return r.ID == last.ID }); runs[i].Models != "live:small" {
		t.Errorf("got %+v", runs[i])
	}
	if run := b.runs(t, "t.count")[0]; run.Models != "" {
		t.Errorf("a thinker without a model names one: %+v", run)
	}
}

func TestKeptAnswersOfPaidModels(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	folder := filepath.Join(t.TempDir(), "answers")
	b.options = func(o *runner.Options) {
		o.Env = func(name string) string {
			if name == "CHECKY_LLM_CACHE" {
				return folder
			}
			return ""
		}
	}
	gateway := &modelled{models: map[string]string{"t.items": "m"}}
	round := func(on *board.Board) runner.Line {
		t.Helper()
		b.board, b.gateway, gateway.calls = on, gateway, nil
		return lineOf(t, b.play(t, personas("cto", "engineer"), asksPerPersona(nil)), "t.items")
	}
	if line := round(b.board); line.CostUSD != 0.02 || len(gateway.calls) != 2 {
		t.Errorf("the first board: %+v", line)
	}
	if line := round(thinkertest.NewBoard(t)); line.CostUSD != 0 || line.InputTokens != 0 || len(gateway.calls) != 0 || line.Status != board.Done || line.Notes != 2 {
		t.Errorf("a new board pays nothing: %+v after %v", line, gateway.calls)
	}
	// a refusal in the run drops the answers it used, so the next one asks anew instead of getting the same back
	gateway.refuse = []string{"reader"}
	third := thinkertest.NewBoard(t)
	b.board, b.gateway, gateway.calls = third, gateway, nil
	b.play(t, personas(three...), asksPerPersona(nil))
	equal(t, "with a new item", gateway.calls, []string{"reader"})
	gateway.refuse = nil
	round(thinkertest.NewBoard(t))
	equal(t, "asked anew", gateway.calls, []string{"cto", "engineer"})
}

func TestTheRetryMemoryHoldsAnUnfinishedRunBack(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	retries := runner.NewRetries()
	b.options = func(o *runner.Options) { o.Retries = retries }
	equal(t, "first", outcomes(b.ask(t, &paid{down: three})), []string{"t.feed done", "t.items skipped"})
	if report := b.ask(t, &paid{}); len(report.Lines) != 0 || report.Changed {
		t.Errorf("the next round tried it: %+v", report)
	}
	b.gateway = &paid{}
	equal(t, "new input", outcomes(b.play(t, personas("cto"), asksPerPersona(nil))), []string{"t.feed done", "t.items done"})
}

func TestTheGateRefusesWhatAThinkerEmits(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	bad := derives("t.bad", "persona", "metric.value", func(_ context.Context, rc *thinker.Run) error {
		n, err := rc.Emit(note.Draft{Kind: "metric.value", Summary: strings.Repeat("s", 300)})
		if n != nil {
			return errors.New("a refused note was returned")
		}
		return err
	})
	line := lineOf(t, b.play(t, personas("cto"), bad), "t.bad")
	if line.Status != board.Done || line.Rejected != 1 {
		t.Errorf("got %+v", line)
	}
	if rejected := b.runs(t, "t.bad")[0].Rejected[0]; rejected.Reason != "subject must be a non-empty list of {type, ref}" || len(rejected.Summary) != 200 {
		t.Errorf("got %+v", rejected)
	}
}
