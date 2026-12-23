package answer

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
	"github.com/Project-Checky/Checky/internal/view"
)

// earlier knows the answers of this thinker, and whether what they show is still current.
type earlier struct {
	rc      *thinker.Run
	frames  map[string]string // see view.GraphFrameKeys
	current map[string]bool   // ids of the current answers
}

func readEarlier(ctx context.Context, rc *thinker.Run) (*earlier, error) {
	answers, err := rc.Board.Notes(ctx, board.Query{Kind: "answer"})
	if err != nil {
		return nil, fmt.Errorf("current answers: %w", err)
	}
	e := &earlier{rc: rc, frames: view.GraphFrameKeys(rc.Frames), current: make(map[string]bool)}
	for _, a := range answers {
		if a.Thinker == AgentID {
			e.current[a.ID] = true
		}
	}
	return e, nil
}

// to returns every answer to a question, also the ones a later answer replaced: the current one first, then by id.
func (e *earlier) to(ctx context.Context, questionID string) ([]thinker.Note[kind.Answer], error) {
	relations, err := e.rc.Board.Incoming(ctx, questionID, board.RelationQuery{Type: note.Answers, History: true})
	if err != nil {
		return nil, fmt.Errorf("answers to %s: %w", questionID, err)
	}
	ids := make([]string, len(relations))
	for i, r := range relations {
		ids[i] = r.Src
	}
	notes, err := e.rc.Board.GetMany(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("answers to %s: %w", questionID, err)
	}
	notes = slices.DeleteFunc(notes, func(n *note.Note) bool { return n.Thinker != AgentID })
	slices.SortStableFunc(notes, func(a, b *note.Note) int {
		switch {
		case e.current[a.ID] == e.current[b.ID]:
			return 0
		case e.current[a.ID]:
			return -1
		default:
			return 1
		}
	})
	return thinker.AllAs[kind.Answer](notes)
}

// stale returns the ids of the shown notes that are not current any more. None: the answer is fresh.
//
// The relations of an answer follow from its blocks, so those of a replaced run say the same as those of the current
// one. An answer without blocks shows nothing. It counts the candidates it was derived from.
func (e *earlier) stale(ctx context.Context, a thinker.Note[kind.Answer]) ([]string, error) {
	typ := note.RelatesTo
	if a.Payload.Error != "" {
		typ = note.DerivedFrom
	}
	relations, err := e.rc.Board.Outgoing(ctx, a.ID, board.RelationQuery{Type: typ, History: true})
	if err != nil {
		return nil, fmt.Errorf("notes of the answer %s: %w", a.ID, err)
	}
	var ids []string
	for _, r := range relations {
		if typ == note.DerivedFrom && r.Dst == a.Payload.Question {
			continue
		}
		current, err := e.rc.Board.IsCurrent(ctx, r.Dst)
		if err != nil {
			return nil, fmt.Errorf("notes of the answer %s: %w", a.ID, err)
		}
		if !current {
			ids = append(ids, r.Dst)
		}
	}
	return ids, nil
}

// fresh reports whether an answer still holds for its question: this version of the thinker wrote it with the models in
// use now, everything it shows is current, and a label of a historical question still names the same commit. An answer
// of the fake gateway is so not kept or reused in a live run, and the other way round.
func (e *earlier) fresh(ctx context.Context, a thinker.Note[kind.Answer], q thinker.Note[kind.Question]) (bool, error) {
	key, err := modelrun.InputKey(e.rc, a.Payload.Question)
	if err != nil || a.Payload.InputKey != key {
		return false, err
	}
	stale, err := e.stale(ctx, a)
	if err != nil || len(stale) > 0 {
		return false, err
	}
	if cutoffOf(q) == "" {
		return true, nil
	}
	spec, err := view.Of(a.Payload.Title, a.Payload.Blocks)
	if err != nil {
		return false, err
	}
	sameKey := func(a, b *string) bool { return a == b || a != nil && b != nil && *a == *b }
	return maps.EqualFunc(a.Payload.GraphFrames, spec.NamedGraphFrames(e.frames), sameKey), nil
}

// keepable returns the answer that stays for a question without a model, nil when it has to be answered.
func (e *earlier) keepable(ctx context.Context, q thinker.Note[kind.Question]) (*thinker.Note[kind.Answer], error) {
	written, err := e.to(ctx, q.ID)
	if err != nil {
		return nil, err
	}
	for _, a := range written {
		if fresh, err := e.fresh(ctx, a, q); err != nil {
			return nil, err
		} else if fresh {
			return &a, nil
		}
	}
	// checky ask answers only its own question. A run of the analysis answers only saved questions again: a typed
	// question belongs to one login, and its answer is rebuilt when that login asks again (docs/adr/0295). Until then
	// its current answer stays, also a stale one. A typed question nobody answered yet, for example because its command
	// was stopped, is answered once.
	mine := q.ID == e.rc.Question || e.rc.Question == "" && q.Payload.Saved
	if !mine && len(written) > 0 && e.current[written[0].ID] {
		return &written[0], nil
	}
	return nil, nil
}
