// Package modelrun holds what every thinker with a model needs: the snapshots it may spend money on, a way to
// recognise work it already did, and the checks of the write gate before a note is emitted, so a refused answer can be
// asked again.
package modelrun

import (
	"cmp"
	"context"
	"embed"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/evidence"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

//go:embed *.go
var files embed.FS

// Source is the code of this package, for the Sources of a topic that uses it. That topic uses shared/prompt too.
var Source = thinker.Source{Package: "internal/thinkers/shared/modelrun", Files: files}

// InModelSnapshots reports whether the frame is one of the snapshots the limit model_snapshots names. A model works on
// no other snapshot.
func InModelSnapshots(rc *thinker.Run) bool {
	return slices.Contains(rc.Repo.Limits.ModelSnapshots, rc.Frame.Label)
}

// TopRanked returns the first count ranked findings of the inputs, in the order of the ranking.
func TopRanked(ctx context.Context, rc *thinker.Run, count int) ([]thinker.Note[kind.FindingRanked], error) {
	ranked, err := rc.Inputs[kind.FindingRanked](ctx, "finding.ranked")
	if err != nil {
		return nil, err
	}
	slices.SortFunc(ranked, func(a, b thinker.Note[kind.FindingRanked]) int {
		return cmp.Or(cmp.Compare(a.Payload.Rank, b.Payload.Rank), strings.Compare(a.ID, b.ID))
	})
	return ranked[:min(count, len(ranked))], nil
}

// Modules returns the modules in the subject of a note, sorted, each once.
func Modules(n *note.Note) []string {
	modules := n.Refs("module")
	slices.Sort(modules)
	return slices.Compact(modules)
}

// InputKey returns one hash for "the same input": the thinker, its version, the models and the ids of the notes that
// went in, in any order. A note stores it as input_key.
//
// Note ids are content hashes, so the same key means that the same content went in. A switch from fake to live, or to
// another model for this thinker, gives another key, so the model is asked again.
func InputKey(rc *thinker.Run, ids ...string) (string, error) {
	return inputKey(rc, rc.Models.Identity(), ids)
}

// InputKeyOf is InputKey for a request that holds more than the notes themselves: a cut text, or data from relations
// such as the selectors of an edge. sent is that request, in its order, as any JSON value.
func InputKeyOf(rc *thinker.Run, sent any, ids ...string) (string, error) {
	hash, err := canon.Hash(sent, 32)
	if err != nil {
		return "", fmt.Errorf("input key: %w", err)
	}
	return inputKey(rc, rc.Models.Identity(), ids, hash)
}

// InputKeyWithoutModel is InputKey for a note no model wrote: it stays the same with other models.
func InputKeyWithoutModel(rc *thinker.Run, ids ...string) (string, error) {
	return inputKey(rc, nil, ids)
}

func inputKey(rc *thinker.Run, identity any, ids []string, more ...any) (string, error) {
	ids = slices.Compact(slices.Sorted(slices.Values(ids)))
	manifest := rc.Manifest()
	key, err := canon.Hash(append([]any{manifest.ID, manifest.Version, identity, ids}, more...), 16)
	if err != nil {
		return "", fmt.Errorf("input key: %w", err)
	}
	return key, nil
}

// Earlier returns the notes this thinker has derived from the note anchor in this frame with the same input key,
// sorted by id. Run.Keep makes such a note current again with its relations.
//
// The lookup reads the history of relations. So a note is also found when the run that wrote it was replaced, for
// example after an item left the top findings and came back.
func Earlier(ctx context.Context, rc *thinker.Run, anchor, key string) ([]*note.Note, error) {
	relations, err := rc.Board.Incoming(ctx, anchor, board.RelationQuery{Type: note.DerivedFrom, History: true})
	if err != nil {
		return nil, fmt.Errorf("earlier answers: %w", err)
	}
	var ids []string
	for _, r := range relations {
		ids = append(ids, r.Src)
	}
	slices.Sort(ids)
	derived, err := rc.Board.GetMany(ctx, slices.Compact(ids))
	if err != nil {
		return nil, fmt.Errorf("earlier answers: %w", err)
	}
	var found []*note.Note
	for _, n := range derived {
		if n.Thinker != rc.Manifest().ID || n.Frame != rc.Frame.Key {
			continue
		}
		payload, err := note.PayloadOf[struct {
			InputKey string `json:"input_key"`
		}](n)
		if err != nil {
			return nil, err
		}
		if payload.InputKey == key {
			found = append(found, n)
		}
	}
	return found, nil
}

// GateProblem returns the reason the write gate would refuse a note a model wrote for, or "".
//
// Every cited note must be in the pack, every quote must stand in it word for word, and every pull request, issue,
// commit, file and name in back-ticks of the texts must be known to the pack. The gate checks again. The thinker
// checks first, because only it can ask again.
func GateProblem(pack []*note.Note, texts []string, cited []kind.EvidenceRef) string {
	for _, ref := range cited {
		i := slices.IndexFunc(pack, func(n *note.Note) bool { return n.ID == ref.Note })
		if i < 0 {
			return fmt.Sprintf("cited note %s is not in the evidence pack", ref.Note)
		}
		if ref.Quote != nil && !evidence.HasQuote(pack[i], *ref.Quote) {
			return fmt.Sprintf("the quote %s is not in note %s word for word", textutil.Quote(*ref.Quote), ref.Note)
		}
	}
	known := evidence.NewPack(pack)
	return cmp.Or(known.CheckReferences(texts...), known.CheckCode(texts...))
}
