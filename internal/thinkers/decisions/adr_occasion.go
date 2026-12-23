package decisions

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/decisiontext"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

const (
	maxItems       = 20 // differences of the graph per step
	maxModules     = 5  // modules of a step, by the weight of their differences
	maxStepChanges = 8
	batchSize      = 20 // changes per batch
)

// pastChange is a change with the time it was merged at.
type pastChange struct {
	thinker.Note[kind.Change]

	merged  string
	quarter string
}

func newPastChange(n thinker.Note[kind.Change]) (pastChange, error) {
	c := pastChange{Note: n, merged: cmp.Or(n.Payload.MergedAt, n.ValidFrom)}
	quarter, err := quarterOf(c.merged)
	if err != nil {
		return c, fmt.Errorf("change %s: %w", n.Payload.ChangeID, err)
	}
	c.quarter = quarter
	return c, nil
}

// quarterOf returns "2025-Q2" for a time in April, May or June 2025, by its date as written.
func quarterOf(date string) (string, error) {
	day, err := time.Parse("2006-01", textutil.Truncate(date, len("2006-01")))
	if err != nil {
		return "", err
	}
	return isotime.Quarter(day), nil
}

// draftID is the id of the draft a change leads: "derived-pr-123" or "derived-commit-<sha12>".
func (c pastChange) draftID() string {
	return "derived-" + strings.ReplaceAll(c.Payload.ChangeID, ":", "-")
}

// compareMerged sorts by the time of the merge, then by change id.
func compareMerged(a, b pastChange) int {
	return cmp.Or(strings.Compare(a.merged, b.merged), strings.Compare(a.Payload.ChangeID, b.Payload.ChangeID))
}

// The sorts of an occasion.
const (
	stepOccasion  = "step"
	batchOccasion = "batch"
)

// occasion is what a model is asked about once.
type occasion struct {
	key     string       // "step:<pair frame>" or "batch:<hash of its change ids>"
	changes []pastChange // the model reads
	own     []pastChange // no marker names yet: this occasion is the one that reads them for the record
	when    string       // it ended
	quarter string       // of when, "" when that is not known

	step *stepDetails // nil for a batch
}

// stepDetails is what only a step has.
type stepDetails struct {
	frame       note.Frame
	items       []thinker.Note[kind.DriftItem] // the largest differences
	modules     []string                       // the differences are about, sorted
	changepoint *note.Note                     // of this step, when it is one
}

func (o *occasion) sort() string {
	if o.step != nil {
		return stepOccasion
	}
	return batchOccasion
}

// title names the occasion in a text.
func (o *occasion) title() string {
	if o.step != nil {
		return fmt.Sprintf("the step from %s to %s", o.step.frame.LabelFrom, o.step.frame.LabelTo)
	}
	return textutil.Count(len(o.changes), "change") + " of " + o.changes[0].quarter
}

// mostDecisions bounds an answer. A step gives up to three drafts, a batch one per three changes. A pack without a
// change gives one: without a change to lead them, two decisions would share one id.
func (o *occasion) mostDecisions() int {
	const perStep, perBatch = 3, 7
	switch {
	case len(o.changes) == 0:
		return 1
	case o.step != nil:
		return perStep
	default:
		return min(perBatch, (len(o.changes)+2)/3)
	}
}

// openOccasions returns the occasions without a marker, the oldest first, so a later one knows what the earlier ones
// gave.
func (r *retro) openOccasions(ctx context.Context) ([]occasion, error) {
	var passed []pastChange
	for id, sort := range r.sorts {
		if decisiontext.PassedOn(sort) {
			passed = append(passed, r.changes[id])
		}
	}
	slices.SortFunc(passed, func(a, b pastChange) int { return strings.Compare(a.Payload.ChangeID, b.Payload.ChangeID) })

	taken := make(map[string]bool) // change ids that a marker or a step names
	for id := range r.covered {
		taken[id] = true
	}
	occasions, err := r.openSteps(ctx, passed)
	if err != nil {
		return nil, err
	}
	for _, o := range occasions {
		for _, c := range o.own {
			taken[c.Payload.ChangeID] = true
		}
	}
	// a change that would lead a reviewed decision is not asked about: a human said what it is
	unread := slices.DeleteFunc(passed, func(c pastChange) bool {
		_, reviewed := r.reviews[c.draftID()]
		return taken[c.Payload.ChangeID] || reviewed
	})
	for _, batch := range batches(unread) {
		o, err := batchOf(batch)
		if err != nil {
			return nil, err
		}
		occasions = append(occasions, o)
	}
	slices.SortStableFunc(occasions, func(a, b occasion) int { return strings.Compare(a.when, b.when) })
	return occasions, nil
}

func batchOf(changes []pastChange) (occasion, error) {
	ids := make([]string, len(changes))
	when := ""
	for i, c := range changes {
		ids[i] = c.Payload.ChangeID
		when = max(when, c.merged)
	}
	slices.Sort(ids)
	key, err := canon.Hash(ids, 16)
	return occasion{key: batchOccasion + ":" + key, changes: changes, own: changes, when: when, quarter: changes[0].quarter}, err
}

func (r *retro) openSteps(ctx context.Context, passed []pastChange) ([]occasion, error) {
	points, err := r.rc.Inputs[kind.DriftChangepoint](ctx, "drift.changepoint")
	if err != nil {
		return nil, err
	}
	var open []occasion
	for _, frame := range r.closed {
		key := stepKey(frame)
		if slices.ContainsFunc(r.markers, func(m kind.ADROccasion) bool { return m.Key == key }) {
			continue
		}
		step := newStep(frame, r.items[frame.Key])
		for _, point := range points {
			if point.Payload.FromCommit == frame.CommitFrom && point.Payload.ToCommit == frame.Commit {
				step.changepoint = point.Note
			}
		}
		o := occasion{key: key, changes: stepChanges(frame, step.modules, passed), when: frame.Date, step: step}
		if o.when != "" {
			if o.quarter, err = quarterOf(o.when); err != nil {
				return nil, fmt.Errorf("frame %s: %w", frame.Key, err)
			}
		}
		// A step that closes after its changes were read in batches reads them once more, as what happened in that time.
		// They stay with the marker that named them first: one change, one marker.
		for _, c := range o.changes {
			if !r.covered[c.Payload.ChangeID] {
				o.own = append(o.own, c)
			}
		}
		open = append(open, o)
	}
	return open, nil
}

func stepKey(frame note.Frame) string {
	return stepOccasion + ":" + frame.Key
}

// newStep picks the largest differences of a step and the modules with the most weight in them.
func newStep(frame note.Frame, items []thinker.Note[kind.DriftItem]) *stepDetails {
	items = slices.SortedFunc(slices.Values(items), func(a, b thinker.Note[kind.DriftItem]) int {
		return cmp.Or(cmp.Compare(b.Payload.Magnitude, a.Payload.Magnitude), strings.Compare(a.ID, b.ID))
	})
	items = items[:min(maxItems, len(items))]
	weight := make(map[string]float64)
	var modules []string
	for _, item := range items {
		for _, module := range item.Payload.Modules {
			if _, known := weight[module]; !known {
				modules = append(modules, module)
			}
			weight[module] += item.Payload.Magnitude
		}
	}
	slices.SortFunc(modules, func(a, b string) int {
		return cmp.Or(cmp.Compare(weight[b], weight[a]), strings.Compare(a, b))
	})
	modules = modules[:min(maxModules, len(modules))]
	slices.Sort(modules)
	return &stepDetails{frame: frame, items: items, modules: modules}
}

// stepChanges returns the changes merged in a step that touch the modules of its differences.
//
// Changes with a pull request number and an intent text come first, then those with most shared modules, most files,
// and by id. Only the first maxStepChanges are used.
func stepChanges(frame note.Frame, modules []string, changes []pastChange) []pastChange {
	type candidate struct {
		pastChange

		undocumented, overlap int
	}
	var found []candidate
	for _, c := range changes {
		if c.merged <= frame.DateFrom || c.merged > frame.Date {
			continue
		}
		overlap := 0
		for _, module := range modules {
			if slices.Contains(c.Payload.Modules, module) {
				overlap++
			}
		}
		if overlap == 0 && len(modules) > 0 {
			continue
		}
		undocumented := 1
		if hasPull(c.Payload) && c.Payload.Intent != "" {
			undocumented = 0
		}
		found = append(found, candidate{c, undocumented, overlap})
	}
	slices.SortFunc(found, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(a.undocumented, b.undocumented), cmp.Compare(b.overlap, a.overlap),
			cmp.Compare(b.Payload.Files, a.Payload.Files), strings.Compare(a.ID, b.ID))
	})
	var first []pastChange
	for _, c := range found[:min(maxStepChanges, len(found))] {
		first = append(first, c.pastChange)
	}
	return first
}

// batches cuts changes into batches of up to batchSize, per quarter, the oldest quarter first.
//
// The changes of one module (the first a change names) stand together, and changes that link the same issue count as
// one module. A module with batchSize changes or more fills batches of its own. What is left of it shares a batch with
// the next modules, and no module is split to fill one.
//
// A later run cuts what is left of a quarter the same way, because whole batches leave from the front.
func batches(changes []pastChange) [][]pastChange {
	byQuarter := make(map[string][]pastChange)
	var quarters []string
	for _, c := range changes {
		if byQuarter[c.quarter] == nil {
			quarters = append(quarters, c.quarter)
		}
		byQuarter[c.quarter] = append(byQuarter[c.quarter], c)
	}
	slices.Sort(quarters)
	var out [][]pastChange
	for _, quarter := range quarters {
		out = append(out, batchesOfQuarter(byQuarter[quarter])...)
	}
	return out
}

func batchesOfQuarter(changes []pastChange) [][]pastChange {
	groups := groupsOf(changes)
	ordered := slices.SortedFunc(slices.Values(changes), func(a, b pastChange) int {
		return cmp.Or(strings.Compare(groups[a.Payload.ChangeID], groups[b.Payload.ChangeID]), compareMerged(a, b))
	})
	var out [][]pastChange
	var rest []pastChange
	for len(ordered) > 0 {
		group := groups[ordered[0].Payload.ChangeID]
		end := slices.IndexFunc(ordered, func(c pastChange) bool { return groups[c.Payload.ChangeID] != group })
		if end < 0 {
			end = len(ordered)
		}
		members := ordered[:end]
		ordered = ordered[end:]
		for len(members) >= batchSize {
			out = append(out, members[:batchSize])
			members = members[batchSize:]
		}
		if len(rest)+len(members) > batchSize {
			out = append(out, rest)
			rest = nil
		}
		rest = append(rest, members...)
	}
	if len(rest) > 0 {
		out = append(out, rest)
	}
	return out
}

// groupsOf names the group of every change by its id: its first module, or the first one among all changes that hang
// together with it through issues.
func groupsOf(changes []pastChange) map[string]string {
	groups := make(map[string]string, len(changes))
	linked := make(map[int][]string)
	for _, c := range changes {
		id := c.Payload.ChangeID
		groups[id] = ""
		if len(c.Payload.Modules) > 0 {
			groups[id] = slices.Min(c.Payload.Modules)
		}
		for _, issue := range c.Payload.IssueNumbers {
			linked[issue] = append(linked[issue], id)
		}
	}
	for moved := true; moved; { // until every chain of shared issues ends in one group
		moved = false
		for _, ids := range linked {
			first := groups[ids[0]]
			for _, id := range ids {
				first = min(first, groups[id])
			}
			for _, id := range ids {
				moved = moved || groups[id] != first
				groups[id] = first
			}
		}
	}
	return groups
}

// readMarkers finds the markers of this version and these models in the whole history of the board.
func (r *retro) readMarkers(ctx context.Context) (err error) {
	if r.me, err = modelrun.InputKey(r.rc); err != nil {
		return err
	}
	notes, err := r.rc.Board.Notes(ctx, board.Query{Kind: "adr.occasion", Frames: []string{r.rc.Frame.Key}, History: true})
	if err != nil {
		return err
	}
	markers, err := thinker.AllAs[kind.ADROccasion](notes)
	if err != nil {
		return err
	}
	open := make(map[string]bool)
	for _, frame := range r.closed {
		open[stepKey(frame)] = true
	}
	// steps first, then by id: which of two markers counts must not depend on more than that
	slices.SortStableFunc(markers, func(a, b thinker.Note[kind.ADROccasion]) int {
		return cmp.Compare(batchLast(a.Payload), batchLast(b.Payload))
	})
	answered := make(map[string]bool)
	for _, marker := range markers {
		p := marker.Payload
		if marker.Thinker != retroID || p.AskedBy != r.me || answered[p.Key] || (p.Occasion == stepOccasion && !open[p.Key]) ||
			slices.ContainsFunc(p.Changes, func(id string) bool { return r.covered[id] || r.changes[id].Note.Note == nil }) {
			continue
		}
		r.earlier = append(r.earlier, marker)
		r.markers = append(r.markers, p)
		answered[p.Key] = true
		for _, id := range p.Changes {
			r.covered[id] = true
		}
	}
	return nil
}

func batchLast(marker kind.ADROccasion) int {
	if marker.Occasion == stepOccasion {
		return 0
	}
	return 1
}

// keepAnswered keeps the earlier markers with their drafts.
func (r *retro) keepAnswered(ctx context.Context) error {
	for _, marker := range r.earlier {
		if err := r.rc.Keep(marker.Note); err != nil {
			return err
		}
		notes, err := r.rc.Board.GetMany(ctx, marker.Payload.Drafts)
		if err != nil {
			return err
		}
		drafts, err := thinker.AllAs[kind.ADR](notes)
		if err != nil {
			return err
		}
		for _, draft := range drafts {
			if r.written[draft.Payload.ADRID] {
				continue
			}
			if err := r.rc.Keep(draft.Note); err != nil {
				return err
			}
			r.written[draft.Payload.ADRID] = true
			r.known = append(r.known, newKnown(draft))
			r.kept++
		}
	}
	return nil
}
