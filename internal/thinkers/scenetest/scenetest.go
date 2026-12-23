// Package scenetest sets a board up for tests of thinkers that read many kinds of notes: recorded notes of an example
// repository, notes written by hand, or both. It serves the tests of every topic.
package scenetest

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"slices"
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
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// Scene is a board with the notes of a test and the round that ran on it.
//
// It differs from thinkertest.Bench in what a test of these packages needs: a given note may have a kind that no thinker
// declares, several writers can share the notes, and the test reads the log and the frames of the round.
type Scene struct {
	Repo    *config.Repo
	Board   *board.Board
	Gateway llm.Gateway // Fake, unless a test sets another one
	Lines   []string    // of the log of the last round
	Report  runner.Report

	given map[string]map[string][]note.Draft // writer -> label of the frame -> notes
	fails map[string]bool                    // labels of the frames in which the writers fail
}

// New returns an empty scene of the example repository shop. It has light snapshots at every quarter start.
func New(tb testing.TB) *Scene {
	tb.Helper()
	return &Scene{
		Repo: thinkertest.Repo(tb, "shop"), Board: thinkertest.NewBoard(tb), Gateway: llm.Fake{},
		given: make(map[string]map[string][]note.Draft),
	}
}

// Give puts notes on the board before the thinkers run, in the frame with this label.
func (s *Scene) Give(label string, drafts ...note.Draft) { s.GiveAs("test.given", label, drafts...) }

// GiveAs is Give for notes that a certain thinker has written. It has this id when all its notes are of one type of frame.
func (s *Scene) GiveAs(writer, label string, drafts ...note.Draft) {
	if s.given[writer] == nil {
		s.given[writer] = make(map[string][]note.Draft)
	}
	s.given[writer][label] = append(s.given[writer][label], drafts...)
}

// Clear takes back what was given in a frame.
func (s *Scene) Clear(label string) {
	for _, given := range s.given {
		delete(given, label)
	}
}

// Fail makes the writers of the given notes fail in the frames with these labels, and in no other.
func (s *Scene) Fail(labels ...string) {
	s.fails = make(map[string]bool)
	for _, label := range labels {
		s.fails[label] = true
	}
}

// Recorded returns the notes of a kind that the recorded round of shop has in a frame. A test may change them.
func Recorded(tb testing.TB, label, kindName string) []note.Draft {
	tb.Helper()
	recorded := thinkertest.Golden(tb, "shop")
	var drafts []note.Draft
	for _, run := range recorded.Runs {
		if !run.Current || run.Frame.Label != label {
			continue
		}
		for _, id := range run.OutputIDs {
			if n := recorded.Notes[id]; n.Kind == kindName {
				drafts = append(drafts, draftOf(n, recorded))
			}
		}
	}
	return drafts
}

func draftOf(n *note.Note, recorded *recordedtest.Recording) note.Draft {
	draft := note.Draft{
		Kind: n.Kind, Summary: n.Summary, Subjects: n.Subjects, Payload: n.Payload, ValidFrom: n.ValidFrom, ValidTo: n.ValidTo,
		Status: n.Status, Confidence: n.Confidence, Locator: n.Locator, FindingKey: n.FindingKey, Level: &n.Level,
	}
	if n.Attachment != "" {
		draft.Attachment = recorded.Attachments[n.Attachment]
	}
	return draft
}

// GiveRecorded gives all notes of these kinds of the recorded round of shop.
func (s *Scene) GiveRecorded(tb testing.TB, kinds ...string) {
	tb.Helper()
	for _, frame := range thinkertest.Frames(tb, "shop") {
		for _, kindName := range kinds {
			s.Give(frame.Label, Recorded(tb, frame.Label, kindName)...)
		}
	}
}

// Run runs the thinkers over the given notes. A given note that is refused fails the test.
func (s *Scene) Run(tb testing.TB, thinkers ...thinker.Thinker) {
	tb.Helper()
	var list []thinker.Registered
	for _, t := range thinkers {
		list = append(list, thinker.Register(t, "test"))
	}
	for _, name := range slices.Sorted(maps.Keys(s.given)) {
		types := make(map[note.FrameType]bool)
		for label := range s.given[name] {
			types[frameType(label)] = true
		}
		for frame := range types {
			id := name
			if len(types) > 1 {
				id += "." + string(frame)
			}
			list = append(list, thinker.Register(s.writer(id, name, frame), "test"))
		}
	}
	s.Lines = nil
	r, err := runner.New(tb.Context(), runner.Options{
		Repo: s.Repo, Board: s.Board, Thinkers: list, Gateway: s.Gateway, Env: thinkertest.NoEnv, DataDir: tb.TempDir(),
		Say: func(line string) { s.Lines = append(s.Lines, strings.TrimSpace(line)) },
	})
	if err != nil {
		tb.Fatal(err)
	}
	if s.Report, err = r.Run(tb.Context()); err != nil {
		tb.Fatal(err)
	}
	for _, line := range s.Report.Lines {
		if s.isWriter(line.Thinker) && !s.fails[line.Frame] && (line.Status != board.Done || line.Rejected > 0) {
			tb.Fatalf("the given notes were refused: %+v\n%s", line, strings.Join(s.Lines, "\n"))
		}
	}
}

func (s *Scene) isWriter(id string) bool {
	for name := range s.given {
		if strings.HasPrefix(id, name) {
			return true
		}
	}
	return false
}

func frameType(label string) note.FrameType {
	switch {
	case label == "repo":
		return note.RepoFrame
	case strings.Contains(label, ".."):
		return note.PairFrame
	default:
		return note.SnapshotFrame
	}
}

// writer is the thinker that writes the given notes of one type of frame. It also runs in the frames without a note.
func (s *Scene) writer(id, name string, frame note.FrameType) thinker.Thinker {
	produces := []string{"question"}
	for _, drafts := range s.given[name] {
		for _, draft := range drafts {
			if !slices.Contains(produces, draft.Kind) {
				produces = append(produces, draft.Kind)
			}
		}
	}
	slices.Sort(produces)
	given, fails := maps.Clone(s.given[name]), s.fails
	return thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: id, Type: thinker.Feeder, Frame: frame, Detail: thinker.AllFrames, Produces: produces, Sources: []string{"a test"},
		},
		OnFingerprint: func() any { return []any{given, fails} },
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			if fails[rc.Frame.Label] {
				return errors.New("the test lets this run fail")
			}
			return thinkertest.WriteGiven(rc, given[rc.Frame.Label])
		},
	}.Thinker()
}

// Frame returns a frame of the round by its label.
func (s *Scene) Frame(tb testing.TB, label string) note.Frame {
	tb.Helper()
	var frames []note.Frame
	if _, err := s.Board.Meta(tb.Context(), board.MetaFrames, &frames); err != nil {
		tb.Fatal(err)
	}
	i := slices.IndexFunc(frames, func(f note.Frame) bool { return f.Label == label })
	if i < 0 {
		tb.Fatalf("the round has no frame %s", label)
	}
	return frames[i]
}

// Notes returns the current notes of a kind in the frame with this label, "" for all frames, sorted by id.
func (s *Scene) Notes[T any](tb testing.TB, label, kindName string) []thinker.Note[T] {
	tb.Helper()
	query := board.Query{Kind: kindName}
	if label != "" {
		query.Frames = []string{s.Frame(tb, label).Key}
	}
	notes, err := s.Board.Notes(tb.Context(), query)
	if err != nil {
		tb.Fatal(err)
	}
	typed, err := thinker.AllAs[T](notes)
	if err != nil {
		tb.Fatal(err)
	}
	return typed
}

// Findings returns the candidates of a detector at a snapshot by their key, "" for all detectors.
func (s *Scene) Findings(tb testing.TB, label, detector string) map[string]thinker.Note[kind.FindingCandidate] {
	tb.Helper()
	found := make(map[string]thinker.Note[kind.FindingCandidate])
	for _, n := range s.Notes[kind.FindingCandidate](tb, label, "finding.candidate") {
		if detector == "" || n.Payload.Detector == detector {
			found[n.FindingKey] = n
		}
	}
	return found
}

// Target is where a relation leads to.
type Target struct {
	Kind, Selector string
}

// Targets returns where the relations of a type from a note lead to, sorted.
func (s *Scene) Targets(tb testing.TB, id string, typ note.RelationType) []Target {
	tb.Helper()
	var targets []Target
	for _, n := range s.Related(tb, id, typ) {
		targets = append(targets, Target{n.Kind, n.Selector})
	}
	slices.SortFunc(targets, func(a, b Target) int { return strings.Compare(a.Kind+" "+a.Selector, b.Kind+" "+b.Selector) })
	return targets
}

// Related is a note with the relation that leads to it.
type Related struct {
	*note.Note

	Selector string
}

// Related returns the notes the relations of a type from a note lead to.
func (s *Scene) Related(tb testing.TB, id string, typ note.RelationType) []Related {
	tb.Helper()
	relations, err := s.Board.Outgoing(tb.Context(), id, board.RelationQuery{Type: typ})
	if err != nil {
		tb.Fatal(err)
	}
	var related []Related
	for _, relation := range relations {
		n, err := s.Board.Get(tb.Context(), relation.Dst)
		if err != nil {
			tb.Fatal(err)
		}
		if n == nil {
			tb.Fatalf("%s leads to %s, which is not on the board", id, relation.Dst)
		}
		related = append(related, Related{n, relation.Selector})
	}
	return related
}

// LastRun returns the last run of a thinker in the frame with this label.
func (s *Scene) LastRun(tb testing.TB, id, label string) board.Run {
	tb.Helper()
	runs, err := s.Board.Runs(tb.Context())
	if err != nil {
		tb.Fatal(err)
	}
	for _, run := range slices.Backward(runs) {
		if run.Thinker == id && run.Frame.Label == label {
			return run
		}
	}
	tb.Fatalf("%s has no run in %s", id, label)
	return board.Run{}
}

// Said reports whether a line of the log holds the text.
func (s *Scene) Said(text string) bool {
	return slices.ContainsFunc(s.Lines, func(line string) bool { return strings.Contains(line, text) })
}

// EditPayload changes the payload of a draft that Recorded returned.
func EditPayload[T any](tb testing.TB, draft *note.Draft, edit func(*T)) {
	tb.Helper()
	draft.Payload = edited(tb, draft.Payload, edit)
}

// EditAttachment changes the attachment of a draft that Recorded returned.
func EditAttachment[T any](tb testing.TB, draft *note.Draft, edit func(*T)) {
	tb.Helper()
	draft.Attachment = edited(tb, draft.Attachment, edit)
}

func edited[T any](tb testing.TB, raw any, edit func(*T)) T {
	tb.Helper()
	text, ok := raw.(jsontext.Value)
	if !ok {
		tb.Fatalf("a %T is not from a recorded note", raw)
	}
	var value T
	if err := json.Unmarshal(text, &value); err != nil {
		tb.Fatal(err)
	}
	edit(&value)
	return value
}

// Decode reads the measures or the details of a finding.
func Decode[T any](tb testing.TB, o kind.Object) T {
	tb.Helper()
	value, err := kind.DecodeObject[T](o)
	if err != nil {
		tb.Fatal(err)
	}
	return value
}
