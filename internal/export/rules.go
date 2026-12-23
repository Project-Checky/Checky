package export

import (
	"cmp"
	"context"
	"slices"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// set is a set of ids or keys.
type set map[string]bool

// rules are the policy applied to one board: which note starts the export, and which one is only an envelope.
type rules struct {
	policy

	light      set    // keys of the light frames
	last       string // key of the last key snapshot, "" without one
	earlier    set    // keys of the key snapshots before it
	shown      set    // the findings a reader is led to: the top of each ranking and what a briefing names
	largeDrift set    // the largest drift items per key pair and type
}

func newRules(ctx context.Context, src *source, p policy, frames []note.Frame) (*rules, error) {
	r := &rules{policy: p, light: make(set), earlier: make(set)}
	r.sortFrames(frames)
	var err error
	if r.shown, err = shownFindings(ctx, src, p.findingsInDetail); err != nil {
		return nil, err
	}
	items, err := src.driftItems(ctx)
	if err != nil {
		return nil, err
	}
	r.largeDrift = r.largest(items)
	return r, nil
}

func (r *rules) sortFrames(frames []note.Frame) {
	for _, f := range frames {
		if f.Light {
			r.light[f.Key] = true
		}
	}
	// A light and a key snapshot may name the same commit ("prev" on the first day of a quarter). Its notes hold the
	// full analysis, so the frame is not light.
	for _, f := range frames {
		if !f.Light {
			delete(r.light, f.Key)
		}
	}
	keys := keySnapshots(frames)
	if len(keys) == 0 {
		return
	}
	r.last = keys[len(keys)-1].Key
	for _, f := range keys {
		if f.Key != r.last { // two labels may name the same commit: the last snapshot is never an earlier one
			r.earlier[f.Key] = true
		}
	}
}

func shownFindings(ctx context.Context, src *source, top int) (set, error) {
	shown := make(set)
	ranking, err := typed[kind.FindingRanked](ctx, src, "finding.ranked")
	if err != nil {
		return nil, err
	}
	for _, n := range ranking {
		if n.Payload.Rank <= top {
			shown[n.Payload.Finding] = true
		}
	}
	briefings, err := typed[kind.Briefing](ctx, src, "briefing")
	if err != nil {
		return nil, err
	}
	for _, n := range briefings {
		for _, item := range n.Payload.FixFirst {
			shown[item.Finding] = true
		}
	}
	return shown, nil
}

func (r *rules) largest(items []thinker.Note[kind.DriftItem]) set {
	type group struct{ frame, typ string }
	groups := make(map[group][]thinker.Note[kind.DriftItem])
	for _, item := range items {
		if !r.light[item.Frame] {
			g := group{item.Frame, item.Payload.Type}
			groups[g] = append(groups[g], item)
		}
	}
	large := make(set)
	for _, group := range groups {
		slices.SortFunc(group, func(a, b thinker.Note[kind.DriftItem]) int {
			return cmp.Or(cmp.Compare(b.Payload.Magnitude, a.Payload.Magnitude),
				cmp.Compare(a.Payload.Title, b.Payload.Title), cmp.Compare(a.ID, b.ID))
		})
		for _, item := range group[:min(len(group), r.driftItemsPerType)] {
			large[item.ID] = true
		}
	}
	return large
}

// starts reports whether a current note of an exported kind is exported on its own, not only when a relation leads to
// it.
func (r *rules) starts(n *note.Note) (bool, error) {
	light := r.light[n.Frame]
	switch {
	case n.Kind == codeSpan:
		return false, nil // only through the finding or the judgment that shows it
	case n.Kind == findingCandidate:
		return !r.withoutDetail(n), nil
	case n.Kind == driftItem && !light:
		return r.largeDrift[n.ID], nil
	case n.Kind == driftItem:
		item, err := note.PayloadOf[kind.DriftItem](n)
		return slices.Contains(r.lightDriftTypes, item.Type), err
	case !light:
		return true, nil
	case n.Kind == metricValue:
		return r.charted(n)
	default:
		return slices.Contains(r.lightKinds, n.Kind), nil
	}
}

// charted reports whether a trend chart reads a value of a light snapshot.
func (r *rules) charted(n *note.Note) (bool, error) {
	value, err := note.PayloadOf[kind.MetricValue](n)
	return value.Scope == "repo" || value.Scope == "module" && slices.Contains(r.lightModuleMetrics, value.Metric), err
}

// withoutDetail reports whether n is a finding of an earlier key snapshot that no ranking top and no briefing leads to.
func (r *rules) withoutDetail(n *note.Note) bool {
	return n.Kind == findingCandidate && r.earlier[n.Frame] && !r.shown[n.ID]
}

// envelope reports whether a note is exported without payload when a relation leads to it.
func (r *rules) envelope(n *note.Note) (bool, error) {
	switch {
	case r.withoutDetail(n):
		return true, nil
	case !r.light[n.Frame]:
		return false, nil
	case n.Kind == metricValue:
		charted, err := r.charted(n)
		return !charted, err
	default:
		return !slices.Contains(r.lightKinds, n.Kind), nil
	}
}

// follows reports whether a relation of a note leads the export to its target. It does not for the code span of a
// drift item or of a finding without detail, for a kind that is never exported, and for the sources of a team figure.
func (r *rules) follows(n *note.Note, typ note.RelationType, target *note.Note) bool {
	switch {
	case slices.Contains(r.neverExported, target.Kind):
		return false
	case typ == note.DerivedFrom && slices.Contains(r.withoutSources, n.Kind):
		return false
	case typ == note.Evidence && target.Kind == codeSpan:
		return n.Kind != driftItem && !r.withoutDetail(n)
	default:
		return true
	}
}

// attaches reports whether the attachment of a note is exported with it.
func (r *rules) attaches(n *note.Note) bool {
	if spec, known := kind.Lookup(n.Kind); !known || !spec.ExportAttachment || n.Attachment == "" || r.light[n.Frame] {
		return false
	}
	return !slices.Contains(r.attachmentOnlyLast, n.Kind) || !r.earlier[n.Frame]
}
