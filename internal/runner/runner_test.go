package runner_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func TestAThinkerRunsOncePerInputSet(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	broken := derives("t.broken", "persona", "metric.value", func(context.Context, *thinker.Run) error { return errors.New("boom") })
	crashed := derives("t.crashed", "persona", "metric.value", func(context.Context, *thinker.Run) error {
		none := strings.Fields("")
		return errors.New(none[len(os.Args)])
	})
	report := b.play(t, counts("persona"), personas("cto", "engineer"), crashed, broken)
	equal(t, "lines", outcomes(report), []string{"t.feed done", "t.broken failed", "t.count done", "t.crashed failed"})
	equal(t, "sources", b.sources(t, "2 persona", note.DerivedFrom), []string{"Persona cto", "Persona engineer"})
	if line := lineOf(t, report, "t.crashed"); !strings.HasPrefix(line.Error, "panic: runtime error: index out of range") || !strings.Contains(line.Error, "runner_test.go") {
		t.Errorf("a crash does not say where: %s", line.Error)
	}
	if again := b.play(t, counts("persona"), personas("cto", "engineer")); len(again.Lines) != 0 || again.Changed || !again.Settled {
		t.Errorf("the second round did something: %+v", again)
	}
}

func TestKeptNotesStayWithTheirRelations(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	calls := 0
	// one metric per rule and one span the rule points to. What it made in any earlier run it keeps
	recall := func() thinker.Thinker {
		m := derivesManifest("t.recall", "rule", "metric.value")
		m.Produces = append(m.Produces, "code.span")
		return thinkertest.Fake{Manifest: m, OnRun: func(ctx context.Context, rc *thinker.Run) error {
			inputs, err := rc.Inputs[kind.Rule](ctx, "rule")
			if err != nil {
				return err
			}
			for _, r := range inputs {
				old, err := earlier(ctx, rc, r.Note)
				if err != nil {
					return err
				}
				if old != nil {
					spans, err := rc.Board.Outgoing(ctx, r.ID, board.RelationQuery{Type: note.Evidence, History: true})
					if err != nil {
						return err
					}
					span, err := rc.Board.Get(ctx, spans[0].Dst)
					if err != nil {
						return err
					}
					if err := errors.Join(rc.Keep(old), rc.Keep(span), rc.Keep(old)); err != nil {
						return err
					}
					continue
				}
				calls++
				id := r.Payload.RuleID
				if _, err := rc.Emit(metric("Count for "+id, 1, r.Subjects...), thinker.From(r.ID)); err != nil {
					return err
				}
				draft := rc.Draft("code.span", "Line for "+id, kind.CodeSpan{Path: id, Start: 1, End: 1, Text: id, Commit: "abc1234"}, note.About("file", id))
				draft.Locator = &note.Locator{Commit: "abc1234", Path: id, Start: 1, End: 1}
				span, err := rc.Emit(draft)
				if err != nil {
					return err
				}
				rc.Relate(note.Relation{Src: r.ID, Dst: span.ID, Type: note.Evidence})
			}
			return nil
		}}.Thinker()
	}
	b.play(t, rules("a", "b"), recall())
	b.play(t, rules("a"), recall())
	equal(t, "without b", b.summaries(t, "metric.value"), []string{"Count for a"})
	equal(t, "a relation of a replaced run", b.sources(t, "Count for b", note.DerivedFrom), nil)
	report := b.play(t, rules("a", "b", "c"), recall()) // b is found in the first run, which the run before did not hold
	if calls != 3 || lineOf(t, report, "t.recall").Notes != 6 {
		t.Errorf("%d notes were made, %+v", calls, report.Lines)
	}
	for _, id := range []string{"a", "b", "c"} {
		equal(t, "sources of "+id, b.sources(t, "Count for "+id, note.DerivedFrom), []string{"Rule " + id})
		equal(t, "evidence of "+id, b.sources(t, "Rule "+id, note.Evidence), []string{"Line for " + id})
	}
}

func TestAThinkerKeepsOnlyItsOwnNotes(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	thief := derives("t.thief", "rule", "", func(ctx context.Context, rc *thinker.Run) error {
		inputs, err := rc.RawInputs(ctx, "rule")
		if err != nil {
			return err
		}
		return rc.Keep(inputs[0])
	})
	if line := lineOf(t, b.play(t, rules("a"), thief), "t.thief"); line.Status != board.Failed || !strings.Contains(line.Error, "can only keep its own notes") {
		t.Errorf("got %+v", line)
	}
}

func TestAnEarlierInputSetSelectsItsRunAgain(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.play(t, rules("a", "b"), counts("rule"))
	b.play(t, rules("a", "c"), counts("rule"))
	report := b.play(t, rules("a", "b"), counts("rule"))
	if len(report.Lines) != 0 || !report.Changed {
		t.Errorf("got %+v", report)
	}
	equal(t, "rules", b.summaries(t, "rule"), []string{"Rule a", "Rule b"})
	// the run in between stated the source "a" too and did not take it away, and its own source "c" is gone
	equal(t, "sources", b.sources(t, "2 rule", note.DerivedFrom), []string{"Rule a", "Rule b"})
}

func TestAVanishedInputRetiresWhatWasDerivedFromIt(t *testing.T) {
	t.Parallel()
	links := derives("t.links", "rule", "", func(ctx context.Context, rc *thinker.Run) error {
		inputs, err := rc.RawInputs(ctx, "rule")
		if err != nil {
			return err
		}
		for _, r := range inputs[1:] {
			rc.Relate(note.Relation{Src: r.ID, Dst: inputs[0].ID, Type: note.RelatesTo})
		}
		return nil
	})
	b := newBench(t)
	relations := func(q board.RelationQuery) int {
		q.Type = note.RelatesTo
		found, err := b.board.Relations(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		return len(found)
	}
	b.play(t, rules("a", "b"), counts("rule"), links)
	if relations(board.RelationQuery{}) != 1 {
		t.Error("the relation was not written")
	}
	report := b.play(t, rules(), counts("rule"), links)
	equal(t, "metrics", b.summaries(t, "metric.value"), nil)
	if relations(board.RelationQuery{}) != 0 || relations(board.RelationQuery{History: true}) != 1 || !report.Changed {
		t.Error("a thinker that writes only relations was not retired")
	}
	equal(t, "lines", outcomes(report), []string{"t.rules done"})
	b.play(t, rules("a", "b"), counts("rule"), links)
	equal(t, "metrics", b.summaries(t, "metric.value"), []string{"2 rule"})
	b.play(t, rules(), counts("rule"), links) // the empty run is selected again
	equal(t, "metrics", b.summaries(t, "metric.value"), nil)
}

func TestAConsumerWithoutAWriterLosesItsOutput(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.play(t, rules("a"), counts("rule"))
	var said []string
	b.options = func(o *runner.Options) { o.Say = func(line string) { said = append(said, line) } }
	b.play(t, counts("rule"))
	equal(t, "said", said, []string{"left out, an input kind has no writer: t.count"})
	equal(t, "metrics", b.summaries(t, "metric.value"), nil)
}

func TestTheConfidenceOfARelationIsThatOfTheSelectedRun(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	play := func(confidence float64) *float64 {
		t.Helper()
		b.play(t, rules("a", "b"), thinkertest.Fake{
			Manifest: derivesManifest("t.conf", "rule", ""), OnFingerprint: func() any { return confidence },
			OnRun: func(_ context.Context, rc *thinker.Run) error {
				ids, err := rc.InputIDs("rule")
				if err != nil {
					return err
				}
				rc.Relate(note.Relation{Src: ids[1], Dst: ids[0], Type: note.RelatesTo, Confidence: &confidence})
				return nil
			},
		}.Thinker())
		found, err := b.board.Relations(t.Context(), board.RelationQuery{Type: note.RelatesTo})
		if err != nil || len(found) != 1 {
			t.Fatalf("got %v, %v", found, err)
		}
		return found[0].Confidence
	}
	for _, want := range []float64{0.8, 0.2, 0.8} {
		if got := play(want); got == nil || *got != want {
			t.Errorf("got %v, want %v", got, want)
		}
	}
}

func TestNotesOfAFrameThatIsNoLongerConfiguredDropOut(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	perSnapshot := thinkertest.Fake{
		Manifest: thinker.Manifest{ID: "t.per", Type: thinker.Feeder, Frame: note.SnapshotFrame, Produces: []string{"repo.snapshot"}},
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			draft := rc.Draft("repo.snapshot", "Snapshot "+rc.Frame.Label+" "+rc.Frame.Commit[:4],
				kind.RepoSnapshot{Label: rc.Frame.Label, Commit: rc.Frame.Commit, Date: rc.Frame.Date, Files: 1}, note.About("repo", "shop"))
			draft.Locator = &note.Locator{Commit: rc.Frame.Commit}
			_, err := rc.Emit(draft)
			return err
		},
	}.Thinker()
	head := slices.IndexFunc(b.repo.Snapshots, func(s snapshot) bool { return s.Label == "head" })
	b.repo.Snapshots[head].Ref = "main~1"
	b.play(t, perSnapshot)
	before := b.summaries(t, "repo.snapshot")
	b.repo.Snapshots[head].Ref = "main"
	b.play(t, perSnapshot)
	after := b.summaries(t, "repo.snapshot")
	if len(before) != 2 || len(after) != 2 || before[0] == after[0] || before[1] != after[1] {
		t.Errorf("before %v, after %v", before, after)
	}
	if all, err := b.board.Notes(t.Context(), board.Query{History: true}); err != nil || len(all) != 3 {
		t.Errorf("%d notes in the history, %v", len(all), err)
	}
	// a thinker that is no longer in the catalogue takes its notes out of the view too
	b.play(t, personas("cto"))
	equal(t, "snapshots", b.summaries(t, "repo.snapshot"), nil)
}

func TestOtherReadersKeepTheLastCompleteRound(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	perSnapshot := thinkertest.Fake{
		Manifest: thinker.Manifest{ID: "t.per", Type: thinker.Feeder, Frame: note.SnapshotFrame, Produces: []string{"persona"}},
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			draft := persona("cto")
			draft.Summary = "Persona of " + rc.Frame.Label
			_, err := rc.Emit(draft)
			return err
		},
	}.Thinker()
	b.play(t, perSnapshot)
	other := &bench{board: openAgain(t, b.board.Path())}
	both := []string{"Persona of head", "Persona of t0"}
	equal(t, "after the first round", other.summaries(t, "persona"), both)

	// the next round has one snapshot less, and it is stopped before it ends
	b.repo.Snapshots = slices.DeleteFunc(b.repo.Snapshots, func(s snapshot) bool { return s.Label != "head" })
	b.repo.Compare = nil
	ctx, stop := context.WithCancel(t.Context())
	stops := thinkertest.Fake{
		Manifest: thinker.Manifest{ID: "t.stops", Type: thinker.Feeder, Frame: note.RepoFrame, Produces: []string{"rule"}},
		OnRun:    func(context.Context, *thinker.Run) error { stop(); return nil },
	}.Thinker()
	if _, err := b.runner(t, perSnapshot, stops).Run(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	equal(t, "the round itself", b.summaries(t, "persona"), []string{"Persona of head"})
	equal(t, "everyone else", other.summaries(t, "persona"), both)
	b.play(t, perSnapshot)
	equal(t, "after a complete round", other.summaries(t, "persona"), []string{"Persona of head"})
}

func TestChangedCodeRunsAThinkerAgain(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.play(t, rules("a"), counts("rule"))
	b.options = func(o *runner.Options) {
		for i := range o.Thinkers {
			o.Thinkers[i].Code = "other code"
		}
	}
	equal(t, "lines", outcomes(b.play(t, rules("a"), counts("rule"))), []string{"t.rules done", "t.count done"})
	equal(t, "lines", outcomes(b.play(t, rules("a"), counts("rule"))), nil)
}

func TestTheRunnerSaysWhenItsPassesRunOut(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	var said []string
	b.options = func(o *runner.Options) { o.Say = func(line string) { said = append(said, line) } }
	looks := 0
	restless := thinkertest.Fake{
		Manifest: derivesManifest("t.restless", "rule", "metric.value"), OnFingerprint: func() any { looks++; return looks }, // new on every look
	}.Thinker()
	report := b.play(t, rules("a"), restless)
	if report.Settled || len(report.Lines) != 11 {
		t.Errorf("settled %v after %d runs", report.Settled, len(report.Lines))
	}
	if want := "not settled after 10 rounds, the last one still ran: t.restless. Run again."; !slices.Contains(said, want) {
		t.Errorf("said %v", said)
	}
	if want := "t.rules                repo           done          1 notes   0 rejected"; !strings.HasPrefix(said[0], want) {
		t.Errorf("got %q, want %q", said[0], want)
	}
}

func TestAFingerprintThatFailsEndsTheRound(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	broken := thinkertest.Fake{Manifest: derivesManifest("t.broken", "rule", ""), OnFingerprint: func() any { panic("no idea") }}.Thinker()
	report, err := b.runner(t, rules("a"), broken).Run(t.Context())
	if err == nil || !strings.Contains(err.Error(), "t.broken in repo: fingerprint: panic: no idea") || len(report.Lines) != 1 {
		t.Errorf("got %v, %+v", err, report)
	}
	if found, err := b.board.Meta(t.Context(), board.MetaThinkers, new([]string)); err != nil || found {
		t.Errorf("a broken round is recorded as the analysis: %v, %v", found, err)
	}
}

func TestOnlyAndMaxStageChooseWhatRuns(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	late := derivesManifest("t.late", "rule", "")
	late.Stage = 3
	all := []thinker.Thinker{rules("a"), counts("rule"), thinkertest.Fake{Manifest: late}.Thinker()}
	b.options = func(o *runner.Options) { o.MaxStage = 2 }
	equal(t, "up to stage 2", outcomes(b.play(t, all...)), []string{"t.rules done", "t.count done"})
	b.options = func(o *runner.Options) { o.Only = []string{} }
	equal(t, "nothing", outcomes(b.play(t, all...)), nil)
	b.options = func(o *runner.Options) { o.Only = []string{"t.late"} }
	equal(t, "one", outcomes(b.play(t, all...)), []string{"t.late done"})
	equal(t, "the others are not hidden", b.summaries(t, "metric.value"), []string{"1 rule"})
}

func TestRecordedFramesNeedNoCloneAndAddTheirThinker(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.options = func(o *runner.Options) { o.RecordedFrames = true }
	if _, err := runner.New(t.Context(), runner.Options{
		Repo: b.repo, Board: b.board, Gateway: llm.Fake{}, Env: thinkertest.NoEnv, RecordedFrames: true,
	}); err == nil {
		t.Error("a board without an analysis was accepted")
	}
	b.options = nil
	b.play(t, rules("a"))
	b.board = openAgain(t, b.board.Path()) // as another command does
	b.repo.Path = t.TempDir()
	b.options = func(o *runner.Options) { o.RecordedFrames, o.RecordRuns = true, true }
	r := b.runner(t, rules("a"), counts("rule"))
	report, err := r.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "lines", outcomes(report), []string{"t.count done"})
	equal(t, "metrics", b.summaries(t, "metric.value"), []string{"1 rule"})
	var recorded []string
	if _, err := b.board.Meta(t.Context(), board.MetaThinkers, &recorded); err != nil {
		t.Fatal(err)
	}
	equal(t, "thinkers", recorded, []string{"ask.cli", "t.rules", "t.count"})
	// a question overlaps other rounds, so its round names its runs
	var rounds []runner.Round
	if _, err := b.board.Meta(t.Context(), board.MetaRounds, &rounds); err != nil {
		t.Fatal(err)
	}
	if len(rounds) != 2 || rounds[0].Source != "run" || rounds[0].Runs != nil || !slices.Equal(rounds[1].Runs, []string{b.runs(t, "t.count")[0].ID}) {
		t.Errorf("got %+v", rounds)
	}
}

func TestTheCapOfFindingsIsThatOfTheRunsBehindThem(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	finder := func(count int) thinker.Thinker {
		m := derivesManifest("t.finder", "persona", "finding.candidate")
		m.Frame = note.SnapshotFrame
		return thinkertest.Fake{
			Manifest: m, OnFingerprint: func() any { return []int{b.repo.Limits.MaxCandidatesPerDetector, count} },
			OnRun: func(_ context.Context, rc *thinker.Run) error {
				for i := range min(count, rc.Repo.Limits.MaxCandidatesPerDetector) {
					finding := kind.New[kind.FindingCandidate]()
					finding.Detector, finding.Category, finding.Title = "t", "architecture", textOf(i, "finding")
					draft := rc.Draft("finding.candidate", finding.Title, finding, note.About("repo", "shop"))
					draft.FindingKey = "t:" + finding.Title
					if _, err := rc.Emit(draft); err != nil {
						return err
					}
				}
				return nil
			},
		}.Thinker()
	}
	caps := func() []int {
		t.Helper()
		found, err := b.board.FindingCaps(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		var out []int
		for _, detectors := range found {
			if limit := detectors["t"]; limit != nil {
				out = append(out, *limit)
			} else {
				out = append(out, -1)
			}
		}
		return out
	}
	play := func(limit, count int, only ...string) []string {
		t.Helper()
		b.repo.Limits.MaxCandidatesPerDetector = limit
		b.options = func(o *runner.Options) { o.Only = only }
		return outcomes(b.play(t, personas("cto"), finder(count)))
	}
	play(2, 2)
	equal(t, "first", caps(), []int{2, 2})
	play(100, 2, "t.feed")
	equal(t, "a round without the detector", caps(), []int{2, 2})
	play(100, 3)
	equal(t, "a larger cap", caps(), []int{100, 100})
	equal(t, "lines", play(2, 2), nil)
	equal(t, "the first runs again", caps(), []int{2, 2})
	// a board that lost the cap gets it back from a round that skips the detector for an unchanged input
	if err := b.board.SetMeta(t.Context(), "limits", map[string]any{}); err != nil {
		t.Fatal(err)
	}
	equal(t, "unknown", caps(), []int{-1, -1})
	play(2, 2)
	equal(t, "known again", caps(), []int{2, 2})
}
