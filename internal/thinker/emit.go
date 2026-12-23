package thinker

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/Project-Checky/Checky/internal/gate"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// autoSourceLimit: inputs of a kind with more notes than this become sources only when named.
const autoSourceLimit = 50

// summaryLimit is how much of a refused item the record of a run shows.
const summaryLimit = 200

// Output is everything a run has handed over. The gate checks it when the run has ended.
type Output struct {
	Notes       []*note.Note
	Attachments map[string][]byte // of the notes: hash and canonical JSON
	Relations   []note.Relation
	Packs       map[string][]string // id of a note -> the evidence pack of a model
	Kept        []string            // ids of earlier notes that stay current
	Rejected    []note.Rejection    // what the thinker refused, and notes that failed their check
}

// Empty reports whether the run has stated nothing yet.
func (o Output) Empty() bool {
	return len(o.Notes) == 0 && len(o.Kept) == 0 && len(o.Relations) == 0
}

// Output returns what the run has handed over so far.
func (rc *Run) Output() Output { return rc.out }

// Draft starts a note that is valid from the date of the commit of this frame, or always in the repo frame. A note
// with another time sets ValidFrom, and a note.Draft that is built without this function states it itself.
func (rc *Run) Draft(kindName, summary string, payload any, about ...note.Subject) note.Draft {
	return note.Draft{
		Kind: kindName, Summary: summary, Payload: payload, Subjects: about, ValidFrom: cmp.Or(rc.Frame.Date, note.Always),
	}
}

// EmitOption says what a note stands on.
type EmitOption func(*emission)

type emission struct {
	sources    []string
	hasSources bool
	pack       []string
	hasPack    bool
}

// From names the notes a note was derived from. Without this option the inputs of the run are the sources, those of a
// kind with more than 50 notes only when all kinds are that large. From without ids states that there is no source.
func From(ids ...string) EmitOption {
	return func(e *emission) { e.sources, e.hasSources = append(e.sources, ids...), true }
}

// WithPack names the evidence pack that was sent to the model for a note. The gate checks the texts and the evidence of
// the note against it, and refuses the text of a model without one.
func WithPack(ids ...string) EmitOption {
	return func(e *emission) { e.pack, e.hasPack = append(e.pack, ids...), true }
}

// Emit hands a note to the gate. It returns the note with its id, or nil when its check failed: then the reason is on
// record, and the thinker goes on. An error means that the draft could not be read at all, for example a payload of
// another kind.
func (rc *Run) Emit(draft note.Draft, options ...EmitOption) (*note.Note, error) {
	var e emission
	for _, option := range options {
		option(&e)
	}
	checked, err := gate.Check(draft, rc.Frame.Key, rc.manifest.Level)
	if refusal, ok := errors.AsType[*gate.Refusal](err); ok {
		rc.out.Rejected = append(rc.out.Rejected, gate.Reject(draft.Kind, draft.Summary, refusal.Reason))
		return nil, nil // a refused note is no failure of the run
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rc.manifest.ID, err)
	}
	n := checked.Note
	rc.out.Notes = append(rc.out.Notes, n)
	if n.Attachment != "" {
		if rc.out.Attachments == nil {
			rc.out.Attachments = make(map[string][]byte)
		}
		rc.out.Attachments[n.Attachment] = checked.Attachment
	}
	if !e.hasSources && n.Level >= 1 {
		e.sources = rc.defaultSources()
	}
	for _, source := range e.sources {
		rc.Relate(note.Relation{Src: n.ID, Dst: source, Type: note.DerivedFrom})
	}
	if e.hasPack {
		if rc.out.Packs == nil {
			rc.out.Packs = make(map[string][]string)
		}
		slices.Sort(e.pack)
		rc.out.Packs[n.ID] = slices.Compact(e.pack)
	}
	return n, nil
}

func (rc *Run) defaultSources() []string {
	var small, all []string
	for _, in := range rc.inputs {
		all = append(all, in.IDs...)
		if len(in.IDs) <= autoSourceLimit {
			small = append(small, in.IDs...)
		}
	}
	if len(small) == 0 {
		return all
	}
	return small
}

// Keep carries a note of an earlier run of this thinker over unchanged, so it stays current. Use it when the part of the
// input a note was made from has not changed, for example a judgment whose finding and evidence are the same as
// before. The model is not asked again.
func (rc *Run) Keep(n *note.Note) error {
	if n.Thinker != rc.manifest.ID || n.ID == "" {
		return fmt.Errorf("%s can only keep its own notes, not %s of %q", rc.manifest.ID, n.ID, n.Thinker)
	}
	if !slices.Contains(rc.out.Kept, n.ID) {
		rc.out.Kept = append(rc.out.Kept, n.ID)
	}
	return nil
}

// Relate states a relation between two notes. One without an end, or from a note to itself, says nothing and is dropped.
func (rc *Run) Relate(rel note.Relation) {
	if rel.Src != "" && rel.Dst != "" && rel.Src != rel.Dst {
		rc.out.Relations = append(rc.out.Relations, rel)
	}
}

// Reject records something the thinker itself refused, for example a model answer that failed a check. The run of a
// model thinker with such a record is partial, so the next round asks again.
func (rc *Run) Reject(r note.Rejection) {
	r.Summary = textutil.Truncate(r.Summary, summaryLimit)
	rc.out.Rejected = append(rc.out.Rejected, r)
}
