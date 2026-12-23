// Package thinkertest helps to test thinkers.
//
// A test of one rule builds a Bench: a board, some notes given by hand, and the real runner. A test of a whole thinker
// uses Replay: it runs the thinker on the golden round of an example repository in testdata and compares everything it
// writes with what is recorded there.
package thinkertest

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/recordedtest"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// Repo returns the configuration of an example repository in testdata, "shop" or "bazaar", with a clone of its own.
func Repo(tb testing.TB, example string) *config.Repo {
	tb.Helper()
	clones := tb.TempDir()
	if err := recordedtest.Clone(tb.Context(), example, clones, false); err != nil {
		tb.Fatal(err)
	}
	repo, err := recordedtest.OpenRepo(example, clones, false)
	if err != nil {
		tb.Fatal(err)
	}
	return repo
}

// NewBoard returns an empty board that is closed at the end of the test.
func NewBoard(tb testing.TB) *board.Board {
	tb.Helper()
	b, err := board.Open(tb.Context(), filepath.Join(tb.TempDir(), "board.sqlite"))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := b.Close(); err != nil {
			tb.Error(err)
		}
	})
	return b
}

// NoEnv is an environment without a variable but the one that switches the kept answers off.
func NoEnv(name string) string { return recordedtest.Env(name) }

// Fake is a thinker made of a manifest and functions.
type Fake struct {
	thinker.Manifest

	OnRun         func(ctx context.Context, rc *thinker.Run) error
	OnFingerprint func() any // nil: the thinker has none
}

// Thinker makes a thinker of the fake. A version and a stage that are not set get a usual value.
func (f Fake) Thinker() thinker.Thinker {
	if f.Version == "" {
		f.Version = "1.0.0"
	}
	if f.Stage == 0 {
		f.Stage = 1
	}
	return fake{f}
}

type fake struct{ f Fake }

func (f fake) Manifest() thinker.Manifest { return f.f.Manifest }

func (f fake) Run(ctx context.Context, rc *thinker.Run) error {
	if f.f.OnRun == nil {
		return nil
	}
	return f.f.OnRun(ctx, rc)
}

func (f fake) Fingerprint(context.Context, *thinker.Run) (any, error) {
	if f.f.OnFingerprint == nil {
		return nil, nil
	}
	return f.f.OnFingerprint(), nil
}

// Bench runs thinkers on a board of their own.
type Bench struct {
	Repo    *config.Repo
	Board   *board.Board
	Gateway llm.Gateway  // Fake, unless a test sets another one
	Say     func(string) // gets the lines of the runs and of Run.Logf, nil: nobody

	given map[string][]note.Draft // frame -> notes
}

// NewBench returns a bench for a repository.
func NewBench(tb testing.TB, repo *config.Repo) *Bench {
	tb.Helper()
	return &Bench{Repo: repo, Board: NewBoard(tb), Gateway: llm.Fake{}, given: make(map[string][]note.Draft)}
}

// Give puts notes on the board before the thinkers run, in the frame with this label ("repo", "head", "t0..head").
// They pass the gate as notes of another thinker. A draft without ValidFrom gets the date of its frame.
func (b *Bench) Give(label string, drafts ...note.Draft) {
	b.given[label] = append(b.given[label], drafts...)
}

// Run runs the thinkers once and returns what the runner reports about them, without the lines of the given notes. The
// kinds that the thinkers need and nobody gave are written by nobody: such a thinker does not run.
func (b *Bench) Run(tb testing.TB, thinkers ...thinker.Thinker) runner.Report {
	tb.Helper()
	var list []thinker.Registered
	for _, t := range thinkers {
		list = append(list, thinker.Register(t, "test"))
	}
	consumed := make(map[string]bool)
	var kinds []string
	for _, t := range list {
		for _, in := range t.Manifest.Consumes {
			if !consumed[in.Kind] {
				consumed[in.Kind] = true
				kinds = append(kinds, in.Kind)
			}
		}
	}
	for _, frame := range []note.FrameType{note.RepoFrame, note.SnapshotFrame, note.PairFrame} {
		list = append(list, thinker.Register(b.giver(frame, kinds), "test"))
	}
	r, err := runner.New(tb.Context(), runner.Options{
		Repo: b.Repo, Board: b.Board, Thinkers: list, Gateway: b.Gateway, Env: NoEnv, DataDir: tb.TempDir(),
		Say: b.Say,
	})
	if err != nil {
		tb.Fatal(err)
	}
	report, err := r.Run(tb.Context())
	if err != nil {
		tb.Fatal(err)
	}
	lines := report.Lines[:0:0]
	for _, line := range report.Lines {
		if !strings.HasPrefix(line.Thinker, giverID) {
			lines = append(lines, line)
			continue
		}
		if line.Status != board.Done || line.Rejected > 0 {
			tb.Fatalf("the given notes were refused: %+v", line)
		}
	}
	report.Lines = lines
	return report
}

const giverID = "test.given."

// giver is the thinker that writes the given notes of one type of frame.
func (b *Bench) giver(frame note.FrameType, kinds []string) thinker.Thinker {
	return Fake{
		Manifest: thinker.Manifest{
			ID: giverID + string(frame), Type: thinker.Feeder, Frame: frame, Detail: thinker.AllFrames, Produces: kinds,
			Sources: []string{"a test"},
		},
		OnFingerprint: func() any { return b.given },
		OnRun:         func(_ context.Context, rc *thinker.Run) error { return WriteGiven(rc, b.given[rc.Frame.Label]) },
	}.Thinker()
}

// WriteGiven emits notes of a test as the notes of a thinker. A draft without ValidFrom gets the date of the frame.
func WriteGiven(rc *thinker.Run, drafts []note.Draft) error {
	if len(drafts) == 0 {
		return nil
	}
	anchor, err := emitAnchor(rc)
	if err != nil {
		return err
	}
	for _, draft := range drafts {
		if draft.ValidFrom == "" {
			draft.ValidFrom = rc.Draft("", "", nil).ValidFrom
		}
		if _, err := rc.Emit(draft, thinker.From(anchor)); err != nil {
			return err
		}
	}
	return nil
}

// emitAnchor writes the note that all given notes are derived from: from level 1 on the gate asks for a source.
func emitAnchor(rc *thinker.Run) (string, error) {
	draft := rc.Draft("question", "What the given notes stand on", kind.Question{Text: new("Given by a test")}, note.About("repo", rc.Repo.Name))
	n, err := rc.Emit(draft)
	if err != nil {
		return "", err
	}
	if n == nil {
		return "", errors.New("the anchor of the given notes was refused")
	}
	return n.ID, nil
}

// Notes returns the current notes of a kind, sorted by id.
func Notes[T any](tb testing.TB, b *board.Board, kindName string) []thinker.Note[T] {
	tb.Helper()
	notes, err := b.Notes(tb.Context(), board.Query{Kind: kindName})
	if err != nil {
		tb.Fatal(err)
	}
	typed, err := thinker.AllAs[T](notes)
	if err != nil {
		tb.Fatal(err)
	}
	return typed
}

// Attachment reads the attachment of a note.
func Attachment[T any](tb testing.TB, b *board.Board, n *note.Note) T {
	tb.Helper()
	value, err := board.DecodeAttachment[T](b.Attachment(n))
	if err != nil {
		tb.Fatal(err)
	}
	return value
}
