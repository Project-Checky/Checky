package runner_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func TestOneRefusesToPickBetweenTwoNotes(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	snaps := thinkertest.Fake{
		Manifest: thinker.Manifest{ID: "t.snaps", Type: thinker.Feeder, Frame: note.RepoFrame, Produces: []string{"repo.snapshot"}},
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			frames := rc.Snapshots()
			head := frames[len(frames)-1]
			for files := range 2 { // two notes about the same commit
				draft := rc.Draft("repo.snapshot", textOf(files, "files"),
					kind.RepoSnapshot{Label: head.Label, Commit: head.Commit, Date: head.Date, Files: files}, note.About("repo", "shop"))
				draft.Locator = &note.Locator{Commit: head.Commit}
				if _, err := rc.Emit(draft); err != nil {
					return err
				}
			}
			return nil
		},
	}.Thinker()
	reader := derivesManifest("t.reader", "repo.snapshot", "")
	reader.Frame = note.SnapshotFrame
	report := b.play(t, snaps, thinkertest.Fake{Manifest: reader, OnRun: func(ctx context.Context, rc *thinker.Run) error {
		found, err := rc.One[kind.RepoSnapshot](ctx, "repo.snapshot")
		if err == nil && found != nil {
			err = errors.New("a note was found")
		}
		return err
	}}.Thinker())
	for _, line := range report.Lines[1:] {
		failed := line.Status == board.Failed && strings.HasPrefix(line.Error, "t.reader asked for one repo.snapshot note in snap:")
		if line.Frame == "head" && !failed || line.Frame == "t0" && line.Status != board.Done {
			t.Errorf("got %+v", line)
		}
	}
}

func TestUndeclaredInputsAreRefused(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	m := derivesManifest("t.after", "persona", "metric.value")
	m.Consumes = append(m.Consumes, thinker.After("rule")...)
	curious := func(kindName string) thinker.Thinker {
		return thinkertest.Fake{Manifest: m, OnFingerprint: func() any { return kindName }, OnRun: func(ctx context.Context, rc *thinker.Run) error {
			if _, err := rc.RawInputs(ctx, kindName); err != nil {
				return err
			}
			_, err := rc.Emit(metric("m", 1))
			return err
		}}.Thinker()
	}
	for _, kindName := range []string{"rule", "adr"} {
		line := lineOf(t, b.play(t, personas("cto"), rules("a"), curious(kindName)), "t.after")
		if want := "t.after does not declare " + kindName + " in its manifest, or only to run after it"; line.Error != want {
			t.Errorf("got %q, want %q", line.Error, want)
		}
	}
	// a kind it only runs after makes it run again, and is no source of what it writes
	b.play(t, personas("cto"), rules("a"), curious("persona"))
	equal(t, "sources", b.sources(t, "m", note.DerivedFrom), []string{"Persona cto"})
	equal(t, "a new rule", outcomes(b.play(t, personas("cto"), rules("a", "b"), curious("persona"))), []string{"t.rules done", "t.after done"})
}

func TestDefaultSourcesLeaveOutLargeKinds(t *testing.T) {
	t.Parallel()
	var many []note.Draft
	for i := range 51 {
		many = append(many, rule(strings.Repeat("x", i+1)))
	}
	b := newBench(t)
	writer := func(id string, consumes []thinker.Input, options ...thinker.EmitOption) thinker.Thinker {
		m := derivesManifest(id, "rule", "metric.value")
		m.Consumes = consumes
		return thinkertest.Fake{Manifest: m, OnRun: func(_ context.Context, rc *thinker.Run) error {
			_, err := rc.Emit(metric(id, 1), options...)
			return err
		}}.Thinker()
	}
	report := b.play(t, feeds("t.rules", "rule", many...), personas("cto"),
		writer("t.both", thinker.Needs("rule", "persona")), writer("t.large", thinker.Needs("rule")), writer("t.none", thinker.Needs("rule"), thinker.From()))
	equal(t, "a small kind", b.sources(t, "t.both", note.DerivedFrom), []string{"Persona cto"})
	if got := b.sources(t, "t.large", note.DerivedFrom); len(got) != 51 {
		t.Errorf("%d sources when there is only a large kind", len(got))
	}
	if line := lineOf(t, report, "t.none"); line.Notes != 0 || line.Rejected != 1 || line.Status != board.Done {
		t.Errorf("a note without a source: %+v", line)
	}
}
