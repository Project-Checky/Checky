package export

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
)

// selection is what an export holds, and what was left out.
type selection struct {
	notes     map[string]*note.Note
	current   board.IDs // of the whole board. A replaced note is here only because an exported one still points to it
	envelopes set       // notes that are exported without payload
	relations []note.Relation

	omittedSources  map[string]map[string]int // note id -> kind -> sources that are not exported
	omittedEvidence map[string]map[string]int // note id -> kind -> evidence that is not exported
}

// ids returns the ids of the notes, sorted.
func (s *selection) ids() []string {
	return slices.Sorted(maps.Keys(s.notes))
}

// inFull reports whether a note is exported with its payload.
func (s *selection) inFull(id string) bool {
	return s.notes[id] != nil && !s.envelopes[id]
}

// selectNotes returns the current notes of exported kinds, plus every note they point to, plus the relations between
// them, without what the rules leave out.
func selectNotes(ctx context.Context, src *source, r *rules) (*selection, error) {
	current, err := src.CurrentNoteIDs(ctx)
	if err != nil {
		return nil, err
	}
	stated, err := src.Relations(ctx, board.RelationQuery{})
	if err != nil {
		return nil, err
	}
	w := walk{
		src: src, rules: r, outgoing: make(map[string][]note.Relation), known: make(map[string]*note.Note),
		found: make(map[relationKey]bool),
		selection: &selection{
			notes: make(map[string]*note.Note), current: current, envelopes: make(set),
			omittedSources: make(map[string]map[string]int), omittedEvidence: make(map[string]map[string]int),
		},
	}
	for _, rel := range stated {
		w.outgoing[rel.Src] = append(w.outgoing[rel.Src], rel)
	}
	if err := w.start(ctx); err != nil {
		return nil, err
	}
	if err := w.follow(ctx); err != nil {
		return nil, err
	}
	// from an exported note to another one that something else brought in, for example evidence added later
	for _, rel := range stated {
		from, to := w.notes[rel.Src], w.notes[rel.Dst]
		if from != nil && to != nil && current.Has(rel.Src) && !r.withoutDetail(from) {
			w.add(rel)
		}
	}
	slices.SortFunc(w.relations, func(a, b note.Relation) int {
		return cmp.Or(cmp.Compare(a.Src, b.Src), cmp.Compare(a.Dst, b.Dst), cmp.Compare(a.Type, b.Type), cmp.Compare(a.Selector, b.Selector))
	})
	w.countOmitted()
	return w.selection, nil
}

type relationKey struct {
	src, dst string
	typ      note.RelationType
	selector string
}

// walk goes from note to note along the relations.
type walk struct {
	*selection

	src      *source
	rules    *rules
	outgoing map[string][]note.Relation // of the current runs, by the note they start at
	known    map[string]*note.Note      // the notes relations lead to. nil: not on the board
	found    map[relationKey]bool
	left     []leftOut
}

// leftOut is a relation that was not followed.
type leftOut struct {
	from   string
	typ    note.RelationType
	target *note.Note
}

func (w *walk) start(ctx context.Context) error {
	for _, spec := range kind.All() {
		if !w.rules.startsAlone(spec.Kind) {
			continue
		}
		notes, err := w.src.ofKind(ctx, spec.Kind)
		if err != nil {
			return err
		}
		for _, n := range notes {
			starts, err := w.rules.starts(n)
			if err != nil {
				return err
			}
			if starts {
				w.notes[n.ID] = n
			}
		}
	}
	return nil
}

func (w *walk) follow(ctx context.Context) error {
	queue := w.ids()
	for len(queue) > 0 {
		id := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		reached, err := w.step(ctx, w.notes[id])
		if err != nil {
			return err
		}
		queue = append(queue, reached...)
	}
	return nil
}

// step follows the relations of one note and returns the ids of the new notes to go on from.
func (w *walk) step(ctx context.Context, n *note.Note) (reached []string, err error) {
	relations, err := w.relationsOf(ctx, n)
	if err != nil {
		return nil, err
	}
	sources := 0
	for _, rel := range relations {
		if rel.Type == note.DerivedFrom {
			sources++
		}
	}
	crowded := sources > w.rules.sourcesPerNote
	for _, rel := range relations {
		if w.notes[rel.Dst] == nil {
			target := w.known[rel.Dst]
			if target == nil {
				continue
			}
			if crowded && rel.Type == note.DerivedFrom && onlyLinked(target.Kind) || !w.rules.follows(n, rel.Type, target) {
				w.left = append(w.left, leftOut{from: n.ID, typ: rel.Type, target: target})
				continue
			}
			if err := w.take(target); err != nil {
				return nil, err
			}
			if !w.rules.withoutDetail(target) { // the envelope of a finding ends the chain
				reached = append(reached, target.ID)
			}
		}
		w.add(rel)
	}
	return reached, nil
}

// relationsOf returns the relations that start at a note, and reads the notes they lead to.
func (w *walk) relationsOf(ctx context.Context, n *note.Note) ([]note.Relation, error) {
	relations := w.outgoing[n.ID]
	if !w.current.Has(n.ID) {
		// a replaced note is traced through the relations of the run that wrote it
		var err error
		if relations, err = w.src.OutgoingOfRevision(ctx, n); err != nil {
			return nil, err
		}
	}
	var unknown []string
	for _, rel := range relations {
		if _, asked := w.known[rel.Dst]; !asked && w.notes[rel.Dst] == nil {
			w.known[rel.Dst] = nil
			unknown = append(unknown, rel.Dst)
		}
	}
	if len(unknown) == 0 {
		return relations, nil
	}
	targets, err := w.src.GetMany(ctx, unknown)
	for _, target := range targets {
		w.known[target.ID] = target
	}
	return relations, err
}

func (w *walk) take(n *note.Note) error {
	envelope, err := w.rules.envelope(n)
	if err != nil {
		return err
	}
	w.notes[n.ID] = n
	if envelope {
		w.envelopes[n.ID] = true
	}
	return nil
}

// add keeps the first statement of a relation.
func (w *walk) add(rel note.Relation) {
	key := relationKey{rel.Src, rel.Dst, rel.Type, rel.Selector}
	if !w.found[key] {
		w.found[key] = true
		w.relations = append(w.relations, rel)
	}
}

// countOmitted counts only what really is not in the export: another note may have brought a target in.
func (w *walk) countOmitted() {
	for _, l := range w.left {
		if w.notes[l.target.ID] != nil {
			continue
		}
		counts := w.omittedEvidence
		if l.typ == note.DerivedFrom {
			counts = w.omittedSources
		}
		if counts[l.from] == nil {
			counts[l.from] = make(map[string]int)
		}
		counts[l.from][l.target.Kind]++
	}
}
