package export

import (
	"cmp"
	"context"
	"slices"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// source is one state of a board. It reads the current notes of a kind once, because several parts of an export need
// them.
type source struct {
	*board.Reader

	kinds map[string][]*note.Note
	drift []thinker.Note[kind.DriftItem] // nil: not read
}

func newSource(r *board.Reader) *source {
	return &source{Reader: r, kinds: make(map[string][]*note.Note)}
}

// ofKind returns the current notes of a kind, sorted by id.
func (s *source) ofKind(ctx context.Context, name string) ([]*note.Note, error) {
	if known, found := s.kinds[name]; found {
		return known, nil
	}
	notes, err := s.Notes(ctx, board.Query{Kind: name})
	if err != nil {
		return nil, err
	}
	s.kinds[name] = notes
	return notes, nil
}

// driftItems returns the current drift items with their payload, sorted by id.
func (s *source) driftItems(ctx context.Context) ([]thinker.Note[kind.DriftItem], error) {
	if s.drift != nil {
		return s.drift, nil
	}
	items, err := typed[kind.DriftItem](ctx, s, driftItem)
	s.drift = items
	return items, err
}

func typed[T any](ctx context.Context, s *source, name string) ([]thinker.Note[T], error) {
	notes, err := s.ofKind(ctx, name)
	if err != nil {
		return nil, err
	}
	return thinker.AllAs[T](notes)
}

// recordedFrames returns the frames of the last analysis, as the runner resolved and stored them. An export describes
// what was analysed, not where the clone is now. A board without that record, whose first round has not ended, falls
// back to the frames of its runs.
func recordedFrames(ctx context.Context, r *board.Reader) ([]note.Frame, error) {
	var stored []note.Frame
	if _, err := r.Meta(ctx, board.MetaFrames, &stored); err != nil || len(stored) > 0 {
		return stored, err
	}
	runs, err := r.Runs(ctx)
	if err != nil {
		return nil, err
	}
	current, err := r.CurrentRunIDs(ctx)
	if err != nil {
		return nil, err
	}
	var frames []note.Frame
	for _, run := range runs {
		if !current.Has(run.ID) || run.Frame.Key == "" {
			continue
		}
		at := slices.IndexFunc(frames, func(f note.Frame) bool { return f.Key == run.Frame.Key })
		if at < 0 {
			frames = append(frames, run.Frame)
			continue
		}
		frames[at] = run.Frame
	}
	order := []note.FrameType{note.RepoFrame, note.SnapshotFrame, note.PairFrame}
	slices.SortStableFunc(frames, func(a, b note.Frame) int {
		return cmp.Or(cmp.Compare(slices.Index(order, a.Type), slices.Index(order, b.Type)),
			cmp.Compare(a.Date, b.Date), cmp.Compare(a.Label, b.Label))
	})
	return frames, nil
}

// keySnapshots returns the key snapshots by date, and those of the same moment in the order of the analysis.
func keySnapshots(frames []note.Frame) []note.Frame {
	var out []note.Frame
	for _, f := range frames {
		if f.Type == note.SnapshotFrame && !f.Light {
			out = append(out, f)
		}
	}
	slices.SortStableFunc(out, func(a, b note.Frame) int { return cmp.Compare(a.Date, b.Date) })
	return out
}
