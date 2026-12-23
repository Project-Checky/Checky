package export

import (
	"context"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/note"
)

// omittedNotes says how many current notes of a kind the export does not hold in full, so a view can say "n not
// exported".
type omittedNotes struct {
	Notes     int            `json:"notes"`
	Envelopes int            `json:"envelopes"` // of them, exported without payload
	ByFrame   map[string]int `json:"by_frame"`  // by the label of the frame
	ByType    map[string]int `json:"by_type,omitzero"`
}

// omittedAttachments says which snapshots lack the attachment of a kind.
type omittedAttachments struct {
	Attachments int      `json:"attachments"`
	Frames      []string `json:"frames"` // labels
}

// omittedFields says which payload fields the notes of a kind lack.
type omittedFields struct {
	Fields []string `json:"payload_fields"`
	Notes  int      `json:"notes_without_these_fields"`
}

// notExported states what each rule left out, per kind with a rule. Kinds that are never exported on their own are not
// listed: board_kinds against kinds in the manifest gives their numbers.
func notExported(ctx context.Context, src *source, frames []note.Frame, r *rules, chosen *selection) (map[string]any, error) {
	labels := make(map[string]string)
	for _, f := range frames {
		labels[f.Key] = f.Label
	}
	label := func(n *note.Note) string {
		if name, known := labels[n.Frame]; known {
			return name
		}
		return n.Frame
	}
	out := make(map[string]any)
	for _, name := range []string{codeSpan, driftItem, findingCandidate, metricValue} {
		notes, err := src.ofKind(ctx, name)
		if err != nil {
			return nil, err
		}
		missing := omittedNotes{ByFrame: make(map[string]int)}
		for _, n := range notes {
			if chosen.inFull(n.ID) {
				continue
			}
			missing.Notes++
			missing.ByFrame[label(n)]++
			if chosen.envelopes[n.ID] {
				missing.Envelopes++
			}
		}
		if missing.Notes == 0 {
			continue
		}
		if name == driftItem {
			if missing.ByType, err = missingDriftTypes(ctx, src, chosen); err != nil {
				return nil, err
			}
		}
		out[name] = missing
	}
	for _, name := range r.attachmentOnlyLast {
		notes, err := src.ofKind(ctx, name)
		if err != nil {
			return nil, err
		}
		var without []string
		for _, n := range notes {
			if n.Attachment != "" && r.earlier[n.Frame] {
				without = append(without, label(n))
			}
		}
		if len(without) > 0 {
			slices.Sort(without)
			out[name] = omittedAttachments{Attachments: len(without), Frames: without}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(r.fieldsLeftOut)) {
		count := 0
		for id, n := range chosen.notes {
			if n.Kind == name && !chosen.envelopes[id] {
				count++
			}
		}
		if count > 0 {
			out[name] = omittedFields{Fields: r.fieldsLeftOut[name], Notes: count}
		}
	}
	return out, nil
}

func missingDriftTypes(ctx context.Context, src *source, chosen *selection) (map[string]int, error) {
	items, err := src.driftItems(ctx)
	if err != nil {
		return nil, err
	}
	byType := make(map[string]int)
	for _, item := range items {
		if !chosen.inFull(item.ID) {
			byType[item.Payload.Type]++
		}
	}
	return byType, nil
}
