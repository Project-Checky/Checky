// Package note holds the envelope of everything on the board, and the relation between two notes.
//
// One envelope carries every kind of content. The payload differs per kind, see package kind.
package note

import (
	"encoding/json/jsontext"
	"fmt"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
)

// Always is the start of validity of a note that holds always: hand-written rules, personas, the module map.
const Always = "1970-01-01T00:00:00Z"

// Status is the state of the thing a note is about.
type Status string

// The statuses of a note.
const (
	Proposed   Status = "proposed"
	Active     Status = "active"
	Stale      Status = "stale"
	Superseded Status = "superseded"
	Rejected   Status = "rejected"
)

// Valid reports whether s is one of the known statuses.
func (s Status) Valid() bool {
	switch s {
	case Proposed, Active, Stale, Superseded, Rejected:
		return true
	}
	return false
}

// Subject is a thing a note is about.
type Subject struct {
	Type string `json:"type"` // module | file | repo | pr | issue | commit | person | persona | rule | adr
	Ref  string `json:"ref"`
}

// About returns a subject.
func About(typ, ref string) Subject {
	return Subject{Type: typ, Ref: ref}
}

// Locator says where the source of an E0 note stands outside the board. A place states only what is known of it.
type Locator struct {
	Commit string `json:"commit,omitzero"`
	Path   string `json:"path,omitzero"`
	Start  int    `json:"start,omitzero"` // the first line. 0: the file as a whole
	End    int    `json:"end,omitzero"`
	// URL is a pointer because a code.span states an empty address for a repository that is not on GitHub.
	URL *string `json:"url,omitzero"`
}

// Draft is a note as a thinker states it. The write gate checks it and makes the Note.
type Draft struct {
	Kind       string
	Summary    string
	Subjects   []Subject
	Payload    any // the payload struct of the kind, or JSON text, see kind.Spec.Normalize
	ValidFrom  string
	ValidTo    string // "": no end
	Status     Status // "": Active
	Confidence *float64
	Locator    *Locator // only on E0
	FindingKey string   // findings only: detector plus subject
	Attachment any      // a large structure, stored as a file next to the board. nil: none
	Level      *int     // nil: the level of the thinker when the kind allows it, else the first level of the kind
}

// Note is one entry on the board. It is not changed once it has an id.
type Note struct {
	ID            string
	Kind          string
	SchemaVersion int
	Level         int
	Summary       string
	Subjects      []Subject
	TimeModel     kind.TimeModel
	ValidFrom     string
	ValidTo       string // "": no end
	RecordedAt    string
	Status        Status
	Confidence    *float64
	Payload       jsontext.Value // canonical JSON, read it with PayloadOf
	Locator       *Locator
	FindingKey    string // "": none
	Frame         string // key of the frame
	RunID         string
	Thinker       string
	Attachment    string // hash of the attachment, "": none
}

// attachmentHashLength is longer than that of an id: the hash is also the name of a file.
const attachmentHashLength = 32

// HashAttachment returns the hash of an attachment and the canonical JSON it is made of.
func HashAttachment(attachment any) (hash string, data []byte, err error) {
	data, err = canon.Marshal(attachment)
	if err != nil {
		return "", nil, fmt.Errorf("attachment: %w", err)
	}
	return canon.HashBytes(data, attachmentHashLength), data, nil
}

// ComputeID returns the id of the note: a content hash of everything a reader sees, which is kind, summary, status,
// confidence, subjects, time, payload, locator and frame. The same input gives the same id, and any visible change
// is a new note. The frame is part of it, so the same statement about two snapshots is two notes.
func (n *Note) ComputeID() (string, error) {
	hash, err := canon.Hash(map[string]any{
		"kind":        n.Kind,
		"summary":     n.Summary,
		"status":      n.Status,
		"confidence":  n.Confidence,
		"subject":     n.Subjects,
		"valid_from":  n.ValidFrom,
		"valid_to":    nullable(n.ValidTo),
		"payload":     n.Payload,
		"locator":     n.Locator,
		"finding_key": nullable(n.FindingKey),
		"attachment":  nullable(n.Attachment),
		"frame":       n.Frame,
	}, idLength)
	if err != nil {
		return "", fmt.Errorf("id of a note of kind %s: %w", n.Kind, err)
	}
	return "n_" + hash, nil
}

const idLength = 16

// Refs returns the refs of the subjects of one type, in their order.
func (n *Note) Refs(typ string) []string {
	var refs []string
	for _, s := range n.Subjects {
		if s.Type == typ {
			refs = append(refs, s.Ref)
		}
	}
	return refs
}

// PayloadOf reads the payload of a note into the struct of its kind.
func PayloadOf[T any](n *Note) (T, error) {
	payload, err := kind.Decode[T](n.Payload)
	if err != nil {
		return payload, fmt.Errorf("payload of the %s note %s: %w", n.Kind, n.ID, err)
	}
	return payload, nil
}

// Exported is the form of a note in the export and in the output of a command. The attachment itself is not part
// of it. A writer that adds fields embeds it.
type Exported struct {
	ID            string         `json:"id"`
	Kind          string         `json:"kind"`
	SchemaVersion int            `json:"schema_version"`
	Level         int            `json:"level"`
	Summary       string         `json:"summary"`
	Subjects      []Subject      `json:"subject"`
	TimeModel     kind.TimeModel `json:"time_model"`
	ValidFrom     string         `json:"valid_from"`
	ValidTo       *string        `json:"valid_to"`
	RecordedAt    string         `json:"recorded_at"`
	Status        Status         `json:"status"`
	Confidence    *float64       `json:"confidence"`
	Payload       jsontext.Value `json:"payload"`
	Locator       *Locator       `json:"locator"`
	Frame         string         `json:"frame"`
	FindingKey    *string        `json:"finding_key"`
	Thinker       string         `json:"thinker"`
	HasAttachment bool           `json:"has_attachment"`
}

// Export returns the exported form.
func (n *Note) Export() Exported {
	return Exported{
		ID: n.ID, Kind: n.Kind, SchemaVersion: n.SchemaVersion, Level: n.Level, Summary: n.Summary,
		Subjects: n.Subjects, TimeModel: n.TimeModel, ValidFrom: n.ValidFrom, ValidTo: nullable(n.ValidTo),
		RecordedAt: n.RecordedAt, Status: n.Status, Confidence: n.Confidence, Payload: n.Payload, Locator: n.Locator,
		Frame: n.Frame, FindingKey: nullable(n.FindingKey), Thinker: n.Thinker, HasAttachment: n.Attachment != "",
	}
}

// nullable is null in JSON for a text that is not set.
func nullable(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func textOf(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
