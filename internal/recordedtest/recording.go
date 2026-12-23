package recordedtest

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/note"
)

// Recording is what one or more rounds left on a board, and the requests of the last round.
type Recording struct {
	Frames      []note.Frame
	Runs        []Run // in their order
	Notes       map[string]*note.Note
	Attachments map[string]jsontext.Value // canonical JSON by hash
	Requests    []Request
	Problems    []string // rules of the board that are broken, and a round that did not settle
}

// Run is a run with what it states.
type Run struct {
	board.Run

	Current   bool
	Outputs   int             // how many notes it wrote or kept
	Relations []note.Relation // of a current run
}

// writer is a thinker in a frame.
type writer struct {
	thinker, frame string
}

func (r Run) writer() writer { return writer{r.Thinker, r.Frame.Key} }

// ReadBoard returns what is on a board. It knows no requests.
func ReadBoard(ctx context.Context, b *board.Board) (*Recording, error) {
	rec := &Recording{Notes: make(map[string]*note.Note), Attachments: make(map[string]jsontext.Value)}
	if _, err := b.Meta(ctx, board.MetaFrames, &rec.Frames); err != nil {
		return nil, err
	}
	runs, err := b.Runs(ctx)
	if err != nil {
		return nil, err
	}
	current, err := b.CurrentRunIDs(ctx)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		r := Run{Run: run, Current: current.Has(run.ID), Outputs: len(run.OutputIDs)}
		if r.Current {
			if r.Relations, err = b.Relations(ctx, board.RelationQuery{RunID: run.ID, History: true}); err != nil {
				return nil, err
			}
		}
		rec.Runs = append(rec.Runs, r)
	}
	notes, err := b.Notes(ctx, board.Query{History: true})
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		rec.Notes[n.ID] = n
		if n.Attachment == "" || rec.Attachments[n.Attachment] != nil {
			continue
		}
		if rec.Attachments[n.Attachment], err = b.Attachment(n).JSON(); err != nil {
			return nil, fmt.Errorf("attachment of %s: %w", n.ID, err)
		}
	}
	return rec, nil
}

// Of returns the part of a recording that one thinker wrote and asked in some frames, named by their keys. No frame
// means all of them.
func (rec *Recording) Of(thinker string, frames ...string) *Recording {
	part := *rec
	elsewhere := func(id, frame string) bool {
		return id != thinker || len(frames) > 0 && !slices.Contains(frames, frame)
	}
	part.Runs = slices.DeleteFunc(slices.Clone(rec.Runs), func(r Run) bool { return elsewhere(r.Thinker, r.Frame.Key) })
	part.Requests = slices.DeleteFunc(slices.Clone(rec.Requests), func(r Request) bool { return elsewhere(r.Thinker, r.Frame) })
	return &part
}

// Last returns the last run of a thinker in a frame, or nil.
func (rec *Recording) Last(thinker, frame string) *Run {
	for i := len(rec.Runs) - 1; i >= 0; i-- {
		if rec.Runs[i].writer() == (writer{thinker, frame}) {
			return &rec.Runs[i]
		}
	}
	return nil
}

func sortRuns(runs []Run) {
	slices.SortFunc(runs, func(a, b Run) int { return cmp.Compare(a.Seq, b.Seq) })
}
