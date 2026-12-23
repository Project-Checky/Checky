package note

// RelationType says how two notes hang together.
type RelationType string

// The types of a relation.
const (
	DerivedFrom RelationType = "derived_from"
	Evidence    RelationType = "evidence"
	Supersedes  RelationType = "supersedes"
	Patches     RelationType = "patches"
	Violates    RelationType = "violates"
	RelatesTo   RelationType = "relates_to"
	Answers     RelationType = "answers"
)

// Valid reports whether t is one of the known types.
func (t RelationType) Valid() bool {
	switch t {
	case DerivedFrom, Evidence, Supersedes, Patches, Violates, RelatesTo, Answers:
		return true
	}
	return false
}

// Relation leads from one note to another.
type Relation struct {
	Src        string       `json:"from"`
	Dst        string       `json:"to"`
	Type       RelationType `json:"type"`
	Selector   string       `json:"selector"` // points into a large note, for example an edge "a->b" of a graph
	Confidence *float64     `json:"confidence"`
}

// Rejection is a note, a relation or an answer that was refused, kept in the run record.
type Rejection struct {
	What    string `json:"what"`
	Reason  string `json:"reason"`
	Kind    string `json:"kind"`
	Summary string `json:"summary"`
}
