package gate

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/evidence"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
)

// Submission is everything a run states.
type Submission struct {
	RunID      string
	Thinker    string
	Model      bool // a model wrote it: every claim needs an evidence pack
	RecordedAt string

	Notes       []*note.Note      // each passed Check
	Attachments map[string][]byte // of the notes: hash and canonical JSON
	Relations   []note.Relation
	Packs       map[string][]string // id of a note -> ids of the notes the model saw when it wrote it
}

// Result is what a submission leaves: the accepted part, as board.RunResult takes it, and the refused one.
type Result struct {
	Accepted    []*note.Note
	Attachments map[string][]byte
	Relations   []note.Relation
	Rejected    []note.Rejection
}

// Submit checks the notes and relations of a run against each other and against the board.
func Submit(ctx context.Context, board Board, s Submission) (Result, error) {
	b := &batch{Submission: s, board: board, notes: make(map[string]*note.Note), present: make(map[string]bool)}
	for _, n := range s.Notes {
		reason, err := b.checkNote(ctx, n)
		if err != nil {
			return Result{}, err
		}
		if reason != "" {
			b.reject(n, reason)
			continue
		}
		n.RunID, n.Thinker, n.RecordedAt = s.RunID, s.Thinker, s.RecordedAt
		if b.notes[n.ID] == nil { // two equal notes of one run are one note
			b.order = append(b.order, n.ID)
		}
		b.notes[n.ID] = n
	}
	relations, err := b.checkRelations(ctx)
	if err != nil {
		return Result{}, err
	}
	if relations, err = b.dropOrphans(ctx, relations); err != nil {
		return Result{}, err
	}
	result := Result{Relations: relations, Rejected: b.rejected, Attachments: make(map[string][]byte)}
	for _, id := range b.order {
		n := b.notes[id]
		result.Accepted = append(result.Accepted, n)
		if n.Attachment != "" {
			result.Attachments[n.Attachment] = s.Attachments[n.Attachment]
		}
	}
	return result, nil
}

// batch is a submission under check.
type batch struct {
	Submission

	board    Board
	notes    map[string]*note.Note // accepted so far
	order    []string              // their ids in the order of the run
	present  map[string]bool       // what the board said about ids: a run names the same sources many times
	rejected []note.Rejection
}

func (b *batch) reject(n *note.Note, reason string) {
	b.rejected = append(b.rejected, Reject(n.Kind, n.Summary, reason))
}

// knows reports whether a note is accepted in this batch or on the board.
func (b *batch) knows(ctx context.Context, id string) (bool, error) {
	if b.notes[id] != nil {
		return true, nil
	}
	if found, asked := b.present[id]; asked {
		return found, nil
	}
	found, err := b.board.Has(ctx, id)
	if err != nil {
		return false, err
	}
	b.present[id] = found
	return found, nil
}

func (b *batch) checkNote(ctx context.Context, n *note.Note) (reason string, err error) {
	if reason, err = b.checkReferences(ctx, n); reason != "" || err != nil || !b.Model {
		return reason, err
	}
	return b.checkEvidence(ctx, n)
}

// checkReferences looks for the note that a finding rank, a judgment or a verdict is about.
func (b *batch) checkReferences(ctx context.Context, n *note.Note) (reason string, err error) {
	spec, _ := kind.Lookup(n.Kind)
	if len(spec.ReferenceFields) == 0 {
		return "", nil
	}
	fields, err := payloadFields(n)
	if err != nil {
		return "", err
	}
	for _, name := range spec.ReferenceFields {
		target, _ := fields[name].(string)
		known := false
		if target != "" {
			if known, err = b.knows(ctx, target); err != nil {
				return "", err
			}
		}
		if !known {
			return fmt.Sprintf("%s %s is not a note on the board", name, quoteID(target)), nil
		}
	}
	return "", nil
}

func payloadFields(n *note.Note) (map[string]any, error) {
	var fields map[string]any
	if err := json.Unmarshal(n.Payload, &fields); err != nil {
		return nil, fmt.Errorf("payload of the %s note %s: %w", n.Kind, n.ID, err)
	}
	return fields, nil
}

// checkEvidence checks what a model wrote against the notes it saw.
func (b *batch) checkEvidence(ctx context.Context, n *note.Note) (reason string, err error) {
	spec, _ := kind.Lookup(n.Kind)
	fields, err := payloadFields(n)
	if err != nil {
		return "", err
	}
	texts, cited := modelTexts(spec, fields), citations(spec, fields)
	if len(texts) == 0 && len(cited) == 0 {
		return "", nil
	}
	ids, packed := b.Packs[n.ID]
	if !packed {
		return "model output without an evidence pack", nil
	}
	pack, err := b.packNotes(ctx, ids)
	if err != nil {
		return "", err
	}
	for _, c := range cited {
		target := pack[c.note]
		if target == nil {
			return fmt.Sprintf("cited note %s is not in the evidence pack", c.note), nil
		}
		if !evidence.HasQuote(target, c.quote) {
			return fmt.Sprintf("quote is not in note %s word for word", target.ID), nil
		}
	}
	// a file with a line and a file path must come from the pack in every model text, a code name without back-ticks
	// in the kinds that have no code of their own (docs/adr/0181, 0199)
	shown := slices.Collect(maps.Values(pack))
	refs, checkCode := evidence.NewPack(shown), (*evidence.Pack).CheckCode
	switch n.Kind {
	case "adr":
		refs, checkCode = evidence.NewDecisionPack(shown), (*evidence.Pack).CheckCodeAndNames
	case "topic":
		checkCode = (*evidence.Pack).CheckCodeAndNames
	}
	if reason := refs.CheckReferences(texts...); reason != "" {
		return reason, nil
	}
	return checkCode(refs, texts...), nil
}

// packNotes returns the notes of a pack by id, from the board and from this batch.
func (b *batch) packNotes(ctx context.Context, ids []string) (map[string]*note.Note, error) {
	onBoard, err := b.board.GetMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	pack := make(map[string]*note.Note, len(ids))
	for _, n := range onBoard {
		pack[n.ID] = n
	}
	for _, id := range ids {
		if n := b.notes[id]; n != nil {
			pack[id] = n
		}
	}
	return pack, nil
}

// modelTexts returns the text fields of a payload, and every visible text of its trees of blocks.
func modelTexts(spec *kind.Spec, fields map[string]any) []string {
	var texts []string
	for _, name := range spec.TextFields {
		text, _ := fields[name].(string)
		texts = append(texts, text)
	}
	for _, name := range spec.TextTrees {
		texts = appendTreeTexts(texts, fields[name])
	}
	return texts
}

// appendTreeTexts finds every string under the key "text" or "title". The query of a block is no visible text: a filter
// such as where.text = "What changed in PR #42?" selects notes and states nothing.
func appendTreeTexts(texts []string, value any) []string {
	switch value := value.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(value)) {
			text, isText := value[key].(string)
			switch {
			case key == "query":
			case isText && (key == "text" || key == "title"):
				texts = append(texts, text)
			default:
				texts = appendTreeTexts(texts, value[key])
			}
		}
	case []any:
		for _, inner := range value {
			texts = appendTreeTexts(texts, inner)
		}
	}
	return texts
}

// citation names a note, with a quote from it or "".
type citation struct {
	note, quote string
}

func citations(spec *kind.Spec, fields map[string]any) []citation {
	var cited []citation
	for _, name := range spec.CitationFields {
		items, isList := fields[name].([]any)
		if !isList {
			items = []any{fields[name]}
		}
		for _, item := range items {
			switch item := item.(type) {
			case string:
				if item != "" || isList {
					cited = append(cited, citation{note: item})
				}
			case map[string]any:
				id, _ := item["note"].(string)
				quote, _ := item["quote"].(string)
				cited = append(cited, citation{note: id, quote: quote})
			}
		}
	}
	return cited
}

func (b *batch) checkRelations(ctx context.Context) ([]note.Relation, error) {
	var good []note.Relation
	for _, rel := range b.Relations {
		reason, err := b.checkRelation(ctx, rel)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			b.rejected = append(b.rejected, note.Rejection{
				What: "relation", Reason: reason, Kind: string(rel.Type), Summary: rel.Src + " -> " + rel.Dst,
			})
			continue
		}
		good = append(good, rel)
	}
	return good, nil
}

func (b *batch) checkRelation(ctx context.Context, rel note.Relation) (reason string, err error) {
	if !rel.Type.Valid() {
		return fmt.Sprintf("unknown relation type %s", rel.Type), nil
	}
	for _, id := range []string{rel.Src, rel.Dst} {
		known, err := b.knows(ctx, id)
		if err != nil {
			return "", err
		}
		if !known {
			return fmt.Sprintf("note %s is not on the board", id), nil
		}
	}
	if !b.Model || rel.Type != note.Evidence {
		return "", nil
	}
	pack, packed := b.Packs[rel.Src]
	switch {
	case !packed:
		return "a model states evidence without an evidence pack", nil
	case !slices.Contains(pack, rel.Dst):
		return "evidence points to a note outside the evidence pack", nil
	}
	return "", nil
}

// dropOrphans refuses the notes that lost what they stand on. From E1 on a note must say what it was derived from, and
// a source or a subject that was refused in this batch does not count, so it repeats until nothing changes.
func (b *batch) dropOrphans(ctx context.Context, relations []note.Relation) ([]note.Relation, error) {
	for {
		kept := relations[:0:0]
		derived := make(map[string]bool)
		for _, rel := range relations {
			src, err := b.knows(ctx, rel.Src)
			if err != nil {
				return nil, err
			}
			dst, err := b.knows(ctx, rel.Dst)
			if err != nil {
				return nil, err
			}
			if !src || !dst {
				continue
			}
			kept = append(kept, rel)
			if rel.Type == note.DerivedFrom {
				derived[rel.Src] = true
			}
		}
		relations = kept
		orphans, err := b.orphans(ctx, derived)
		if err != nil || len(orphans) == 0 {
			return relations, err
		}
		for _, o := range orphans {
			b.reject(b.notes[o.id], o.reason)
			delete(b.notes, o.id)
		}
		b.order = slices.DeleteFunc(b.order, func(id string) bool { return b.notes[id] == nil })
	}
}

type orphan struct{ id, reason string }

func (b *batch) orphans(ctx context.Context, derived map[string]bool) ([]orphan, error) {
	var sourceless, dangling []orphan
	for _, id := range b.order {
		n := b.notes[id]
		if n.Level >= 1 && !derived[id] {
			sourceless = append(sourceless, orphan{id, "no derived_from relation"})
			continue
		}
		reason, err := b.checkReferences(ctx, n)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			dangling = append(dangling, orphan{id, reason})
		}
	}
	return append(sourceless, dangling...), nil
}
