// Package gate is the write gate. Nothing reaches the board without passing it.
//
// Check looks at one note when a thinker states it: its schema, its time and its subjects. Submit looks at everything
// a run states: the targets of every relation and, for the output of a model, every piece of evidence. The gate
// writes nothing. What it accepts goes to the board with the end of the run, and what it refuses is recorded there.
package gate

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// Board is what the gate asks the board: is a note there, and what does it say.
type Board interface {
	Has(ctx context.Context, id string) (bool, error)
	GetMany(ctx context.Context, ids []string) ([]*note.Note, error)
}

// Refusal is the reason a note is not accepted. Any other error of Check is a mistake in the code of the thinker.
type Refusal struct {
	Reason string
}

func (r *Refusal) Error() string { return r.Reason }

func refuse(format string, args ...any) error {
	return &Refusal{Reason: fmt.Sprintf(format, args...)}
}

// Checked is a note that passed Check, with the canonical JSON of its attachment, nil for none.
type Checked struct {
	Note       *note.Note
	Attachment []byte
}

// Check makes a note of what a thinker states, with the id its content gives it. level is that of the thinker: a note
// that names none gets it when its kind allows it. A note that is refused gives a *Refusal.
func Check(draft note.Draft, frame string, level int) (Checked, error) {
	spec, known := kind.Lookup(draft.Kind)
	if !known {
		return Checked{}, refuse("unknown kind %s", draft.Kind)
	}
	n := &note.Note{
		Kind: draft.Kind, SchemaVersion: spec.Version, Level: levelOf(draft, spec, level), Summary: textutil.Collapse(draft.Summary),
		Subjects: draft.Subjects, TimeModel: spec.TimeModel, ValidFrom: draft.ValidFrom, ValidTo: draft.ValidTo,
		Status: draft.Status, Confidence: draft.Confidence, Locator: draft.Locator, FindingKey: draft.FindingKey, Frame: frame,
	}
	if n.Status == "" {
		n.Status = note.Active
	}
	if err := checkEnvelope(n, spec); err != nil {
		return Checked{}, err
	}
	payload, err := spec.Normalize(draft.Payload)
	if mismatch, ok := errors.AsType[*kind.PayloadError](err); ok {
		return Checked{}, refuse("payload does not match the schema: %v", mismatch)
	}
	if err != nil {
		return Checked{}, err
	}
	n.Payload = payload
	checked := Checked{Note: n}
	if draft.Attachment != nil {
		if n.Attachment, checked.Attachment, err = note.HashAttachment(draft.Attachment); err != nil {
			return Checked{}, fmt.Errorf("%s: %w", draft.Kind, err)
		}
	}
	if n.ID, err = n.ComputeID(); err != nil {
		return Checked{}, err
	}
	return checked, nil
}

func levelOf(draft note.Draft, spec *kind.Spec, level int) int {
	switch {
	case draft.Level != nil:
		return *draft.Level
	case spec.AllowsLevel(level):
		return level
	}
	return spec.Levels[0]
}

func checkEnvelope(n *note.Note, spec *kind.Spec) error {
	switch {
	case !spec.AllowsLevel(n.Level):
		return refuse("level E%d is not allowed for kind %s", n.Level, n.Kind)
	case n.Summary == "":
		return refuse("summary is empty")
	case !hasSubjects(n.Subjects):
		return refuse("subject must be a non-empty list of {type, ref}")
	case !n.Status.Valid():
		return refuse("unknown status %s", n.Status)
	case n.ValidFrom == "":
		return refuse("valid_from is missing")
	case n.Locator != nil && n.Level != 0:
		return refuse("only E0 notes may carry a locator")
	case spec.NeedsLocator && (n.Locator == nil || *n.Locator == note.Locator{}):
		return refuse("kind %s needs a locator", n.Kind)
	case n.Kind == "finding.candidate" && n.FindingKey == "":
		return refuse("a finding needs a finding_key")
	}
	return nil
}

func hasSubjects(subjects []note.Subject) bool {
	for _, s := range subjects {
		if s.Type == "" || s.Ref == "" {
			return false
		}
	}
	return len(subjects) > 0
}

// summaryLimit is how much of a refused note the record of a run shows.
const summaryLimit = 200

// Reject returns the record of a refused note.
func Reject(kindName, summary, reason string) note.Rejection {
	return note.Rejection{What: "note", Reason: reason, Kind: kindName, Summary: textutil.Truncate(summary, summaryLimit)}
}

// quoteID names the target of a reference in a reason. A payload without it has null.
func quoteID(id string) string {
	if id == "" {
		return "None"
	}
	return textutil.Quote(strings.ToValidUTF8(id, "\ufffd"))
}
