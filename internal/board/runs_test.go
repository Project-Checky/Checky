package board_test

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/note"
)

func TestTheRecordOfARun(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	run := board.RunStart{
		ID: "r_1", Thinker: "judge.finding", Version: "2.0.0", Type: "llm",
		Frame:     note.Frame{Type: note.SnapshotFrame, Key: "snap:1", Label: "head", Commit: "1", Date: startedAt},
		InputHash: "h", InputCount: 7, StartedAt: startedAt, Models: "fake",
	}
	check(t, b.StartRun(t.Context(), run))
	want := board.Run{RunStart: run, Seq: 1, Status: board.Running, OutputIDs: []string{}, Rejected: []note.Rejection{}}
	if diff := cmp.Diff([]board.Run{want}, must(b.Runs(t.Context()))(t)); diff != "" {
		t.Errorf("a running run:\n%s", diff)
	}
	n := rule(t, "a")
	n.RunID, n.Thinker = run.ID, run.Thinker
	refused := []note.Rejection{{What: "answer", Reason: "quote is wrong", Kind: "judgment", Summary: "s"}}
	check(t, b.FinishRun(t.Context(), board.RunResult{
		RunID: run.ID, Status: board.Partial, FinishedAt: "2026-11-28T10:00:05Z", InputTokens: 10, OutputTokens: 20, CostUSD: 0.25,
		Model: "fake-claude", Error: "stopped early", Notes: []*note.Note{n}, Kept: []string{"n_z", n.ID}, Rejected: refused,
	}))
	want.Status, want.FinishedAt, want.InputTokens, want.OutputTokens, want.CostUSD = board.Partial, "2026-11-28T10:00:05Z", 10, 20, 0.25
	want.Model, want.Error, want.OutputIDs, want.Rejected = "fake-claude", "stopped early", []string{n.ID, "n_z"}, refused
	slices.Sort(want.OutputIDs)
	if diff := cmp.Diff([]board.Run{want}, must(b.Runs(t.Context()))(t)); diff != "" {
		t.Errorf("a finished run:\n%s", diff)
	}
	if err := b.FinishRun(t.Context(), board.RunResult{RunID: "r_2", Status: board.Done}); err == nil {
		t.Error("a run that never started was finished")
	}
	if err := b.FinishRun(t.Context(), board.RunResult{RunID: run.ID, Status: board.Failed, Kept: []string{n.ID}}); err == nil {
		t.Error("a failed run got output")
	}
}

func TestOnlyADoneRunHasProcessedItsInput(t *testing.T) {
	t.Parallel()
	for status, done := range map[board.RunStatus]bool{board.Done: true, board.Partial: false, board.Failed: false, board.Skipped: false} {
		b := newBoard(t)
		run := start("t.x", "input")
		recordAs(t, b, run, status, output{})
		want := ""
		if done {
			want = run.ID
		}
		if got := must(b.FindDoneRun(t.Context(), "t.x", "1", "repo", "input"))(t); got != want {
			t.Errorf("%s: found %q, want %q", status, got, want)
		}
		if got := must(b.AnalysisCompleted(t.Context(), "t.x", "repo"))(t); got != done {
			t.Errorf("%s: completed %t", status, got)
		}
		last := must(b.LastRun(t.Context(), "t.x", "repo"))(t)
		if (last != nil) != status.Shown() {
			t.Errorf("%s: last run %v", status, last)
		}
		if got := must(b.FindDoneRun(t.Context(), "t.x", "2", "repo", "input"))(t); got != "" {
			t.Errorf("another version found %q", got)
		}
	}
}

func TestAnAnalysisWithRefusedOutputOrOfAGoneFrameIsNotCompleted(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	run := start("t.x", "1")
	check(t, b.StartRun(t.Context(), run))
	check(t, b.FinishRun(t.Context(), board.RunResult{RunID: run.ID, Status: board.Done, Rejected: []note.Rejection{{What: "note"}}}))
	if must(b.AnalysisCompleted(t.Context(), "t.x", "repo"))(t) {
		t.Error("a run with refused notes counts as complete")
	}
	record(t, b, "t.x", "2", output{})
	if !must(b.AnalysisCompleted(t.Context(), "t.x", "repo"))(t) {
		t.Error("a run without notes does not count as complete")
	}
	b.LookAhead([]string{"snap:1"}, []string{"t.x"})
	if must(b.AnalysisCompleted(t.Context(), "t.x", "repo"))(t) {
		t.Error("a frame that is gone counts as complete")
	}
}

func TestKeptNotesTakeTheirRelationsAlong(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	first, second := rule(t, "a"), rule(t, "b")
	record(t, b, "t.rules", "1", output{notes: []*note.Note{first, second}})
	ofFirst, ofSecond, span := metric(t, "of a"), metric(t, "of b"), rule(t, "span")
	record(t, b, "t.tally", "ab", output{notes: []*note.Note{ofFirst, ofSecond, span}, relations: []note.Relation{
		relate(ofFirst, first, note.DerivedFrom), relate(ofSecond, second, note.DerivedFrom), relate(first, span, note.Evidence),
	}})
	record(t, b, "t.tally", "a", output{kept: []string{ofFirst.ID, span.ID}})
	equal(t, "current", ids(must(b.Notes(t.Context(), board.Query{Kind: "metric.value"}))(t)), []string{ofFirst.ID})
	equal(t, "sources of the kept note", sources(t, b, ofFirst, board.RelationQuery{}), []string{first.ID})
	equal(t, "sources of the replaced note", sources(t, b, ofSecond, board.RelationQuery{}), nil)
	equal(t, "its sources in the history", sources(t, b, ofSecond, board.RelationQuery{History: true}), []string{second.ID})
	if to := must(b.Outgoing(t.Context(), first.ID, board.RelationQuery{Type: note.Evidence}))(t); len(to) != 1 {
		t.Errorf("the relation to a kept note is gone: %v", to)
	}

	// b is back: its metric is kept from the first run, which the run before did not hold
	record(t, b, "t.tally", "abc", output{kept: []string{ofFirst.ID, ofSecond.ID}})
	equal(t, "sources of the recalled note", sources(t, b, ofSecond, board.RelationQuery{}), []string{second.ID})
	equal(t, "problems", must(b.Check(t.Context(), at(t, startedAt)))(t), nil)
}

func TestASelectedRunBringsItsOutputBack(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	first, second, third := rule(t, "a"), rule(t, "b"), rule(t, "c")
	record(t, b, "t.rules", "1", output{notes: []*note.Note{first, second, third}})
	count := metric(t, "2 rules")
	ab := record(t, b, "t.count", "ab", output{notes: []*note.Note{count}, relations: []note.Relation{
		relate(count, first, note.DerivedFrom), relate(count, second, note.DerivedFrom),
	}})
	again := metric(t, "2 rules")
	record(t, b, "t.count", "ac", output{notes: []*note.Note{again}, relations: []note.Relation{
		relate(count, first, note.DerivedFrom), relate(count, third, note.DerivedFrom),
	}})
	equal(t, "sources", sources(t, b, count, board.RelationQuery{}), sortedIDs(first, third))
	check(t, b.SelectRun(t.Context(), ab))
	// the run in between shared the edge to a and did not take it away
	equal(t, "sources after the selection", sources(t, b, count, board.RelationQuery{}), sortedIDs(first, second))
	if last := must(b.LastRun(t.Context(), "t.count", "repo"))(t); last.ID != ab {
		t.Errorf("the last run is %s", last.ID)
	}
}

func TestAFailedAttemptStaysOnRecordWhenTheRunIsTriedAgain(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	run := start("t.flaky", "1")
	for _, status := range []board.RunStatus{board.Failed, board.Done} {
		check(t, b.StartRun(t.Context(), run))
		check(t, b.FinishRun(t.Context(), board.RunResult{RunID: run.ID, Status: status, InputTokens: 100}))
	}
	var attempts []string
	for _, r := range must(b.Runs(t.Context()))(t) {
		attempts = append(attempts, r.ID+" "+string(r.Status))
		if r.InputTokens != 100 {
			t.Errorf("%s: %d tokens", r.ID, r.InputTokens)
		}
	}
	equal(t, "attempts", attempts, []string{run.ID + "~1 failed", run.ID + " done"})
}

func TestTheOutputOfAPartialAttemptStaysWhileTheRetryRuns(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	source, answer := rule(t, "a"), metric(t, "an answer")
	record(t, b, "t.rules", "1", output{notes: []*note.Note{source}})
	run := start("t.ask", "1")
	recordAs(t, b, run, board.Partial, output{notes: []*note.Note{answer}, relations: []note.Relation{relate(answer, source, note.DerivedFrom)}})
	check(t, b.StartRun(t.Context(), run))
	if !must(b.IsCurrent(t.Context(), answer.ID))(t) {
		t.Error("the paid answer is gone while the retry runs")
	}
	equal(t, "sources", sources(t, b, answer, board.RelationQuery{}), []string{source.ID})
	if got := must(b.Get(t.Context(), answer.ID))(t); got.RunID != run.ID+"~2" {
		t.Errorf("the note belongs to run %s", got.RunID)
	}
	check(t, b.FinishRun(t.Context(), board.RunResult{RunID: run.ID, Status: board.Done, Kept: []string{answer.ID}}))
	equal(t, "sources of the kept answer", sources(t, b, answer, board.RelationQuery{RunID: run.ID}), []string{source.ID})
	equal(t, "problems", must(b.Check(t.Context(), at(t, startedAt)))(t), nil)
}

func TestOutdatedNamesAThinkerWhoseLastAttemptFailed(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	record(t, b, "t.count", "1", output{notes: []*note.Note{metric(t, "2 rules")}})
	if outdated := must(b.Outdated(t.Context()))(t); len(outdated) != 0 {
		t.Errorf("got %v", outdated)
	}
	for _, thinker := range []string{"t.count", "t.never"} { // the second one has no output to be outdated
		run := start(thinker, "2")
		check(t, b.StartRun(t.Context(), run))
		check(t, b.FinishRun(t.Context(), board.RunResult{RunID: run.ID, Status: board.Failed, Error: "boom"}))
	}
	equal(t, "still shown", summaries(t, b, "metric.value"), []string{"2 rules"})
	equal(t, "outdated", must(b.Outdated(t.Context()))(t), []board.Attempt{{Thinker: "t.count", FrameKey: "repo", Status: board.Failed, Error: "boom"}})
}

func TestFindingCaps(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	finding := func(detector, title string) *note.Note {
		return newNote(t, "finding.candidate", title, 2, map[string]any{"detector": detector, "title": title})
	}
	caps := func() map[string]map[string]*int { return must(b.FindingCaps(t.Context(), nil))(t) }
	expect := func(what string, want map[string]*int) {
		t.Helper()
		if diff := cmp.Diff(map[string]map[string]*int{"repo": want}, caps()); diff != "" {
			t.Errorf("%s:\n%s", what, diff)
		}
	}
	if got := caps(); len(got) != 0 {
		t.Errorf("a board without findings has caps: %v", got)
	}
	small := record(t, b, "t.finder", "2", output{notes: []*note.Note{finding("t", "one"), finding("t", "two")}, cap: new(2)})
	expect("first run", map[string]*int{"t": new(2)})
	record(t, b, "t.finder", "100", output{notes: []*note.Note{finding("t", "three")}, cap: new(100)})
	expect("larger cap", map[string]*int{"t": new(100)})
	record(t, b, "t.finder2", "2", output{notes: []*note.Note{finding("u", "four"), finding("t", "five")}, cap: new(7)})
	expect("two writers", map[string]*int{"t": new(7), "u": new(7)})
	check(t, b.SelectRun(t.Context(), small))
	expect("the first run again", map[string]*int{"t": new(2), "u": new(7)})

	check(t, b.SetMeta(t.Context(), "limits", map[string]int{"max_candidates_per_detector": 40}))
	expect("no cap per run", map[string]*int{"t": nil, "u": nil})
	check(t, b.RecordCap(t.Context(), small, 2))
	expect("one of two known", map[string]*int{"t": nil, "u": nil})
	if got := must(b.FindingCaps(t.Context(), []string{"snap:1"}))(t); len(got) != 0 {
		t.Errorf("another frame has caps: %v", got)
	}
}
