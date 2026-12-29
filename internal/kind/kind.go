// Package kind is the registry of note kinds, with one payload struct per kind.
//
// A kind fixes the time model, the levels a note of this kind may sit on, and the shape of the payload. The
// payload structs are the contract between thinkers and views: they hold the fields the schema of a kind declares
// and every further field a thinker writes. In the struct tag "kind"
//
//   - required marks a field the schema demands,
//   - extra marks a field a thinker writes that the schema does not declare,
//   - free marks a declared field whose inner shape the schema leaves open,
//   - name=... is the name of the field in the schema when it differs from the key in the payload,
//
// and the tag "enum" lists the values a query may ask for.
//
// A field is absent from a payload only when its tag says omitzero. A nil pointer without that option is null, and
// an Optional tells absent, null and a value apart. Payloads are read and written with encoding/json/v2, so a nil
// list is [] and a nil map is {}.
package kind

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// TimeModel says how a note relates to time.
type TimeModel string

// The time models. An event fades with the half-life of its kind. A state holds for its snapshot and a decision
// until something supersedes it.
const (
	Event    TimeModel = "event"
	State    TimeModel = "state"
	Decision TimeModel = "decision"
)

// Audience says who may see the notes of a kind. It has no default, so nobody adds a kind without thinking about it.
type Audience int

// The audiences of a kind.
const (
	// Public notes are exported and can appear in answers. Plugins can read them.
	Public Audience = iota + 1
	// Private notes are exported, but no question, model or plugin finds them: who asks, what was asked and the answers.
	Private
	// BoardOnly notes never leave the board: what people wrote in comments, and who wrote it.
	BoardOnly
)

// AudienceOf returns the audience of a kind. A kind that is not registered could hold anything, so it is BoardOnly.
func AudienceOf(name string) Audience {
	if spec, known := Lookup(name); known {
		return spec.Audience
	}
	return BoardOnly
}

// Spec describes one kind.
type Spec struct {
	Kind         string
	Audience     Audience
	Levels       []int // levels a note of this kind may have (E0..E4), the default first
	TimeModel    TimeModel
	Stage        int
	Description  string
	Version      int
	HalfLifeDays float64 // events only: relevance halves after this many days. 0: it does not fade
	Weight       float64 // relevance weight of the kind when reading
	NeedsLocator bool    // E0 notes that must point outside the board
	OnlyLinked   bool    // exported only when another exported note points to it

	ExportAttachment bool

	TextFields      []string // payload fields with model-written text, checked by the gate
	TextTrees       []string // payload fields that hold a tree of blocks: every "text" and "title" inside is model-written text too
	CitationFields  []string // payload fields that cite notes: ids, or objects with "note"
	ReferenceFields []string // payload fields that hold the id of the note this one is about

	payload *model
}

// Lookup returns the description of a kind.
func Lookup(name string) (*Spec, bool) {
	i, found := slices.BinarySearchFunc(registry, name, func(s *Spec, name string) int { return cmp.Compare(s.Kind, name) })
	if !found {
		return nil, false
	}
	return registry[i], true
}

// All returns every kind, sorted by name. The result is shared: do not change it.
func All() []*Spec {
	return registry
}

// registry is written once, here, and only read afterwards.
var registry = sorted(slices.Concat(
	gitSpecs(), configSpecs(), codeSpecs(), historySpecs(), findingSpecs(), decisionSpecs(), changeSpecs(),
	driftSpecs(), briefingSpecs(), newsSpecs(), factsSpecs(), compareSpecs(), harmonySpecs(),
))

func sorted(specs []*Spec) []*Spec {
	slices.SortFunc(specs, func(a, b *Spec) int { return strings.Compare(a.Kind, b.Kind) })
	return specs
}

// define completes the description of a kind whose payload is a T.
func define[T any](s Spec) *Spec {
	if s.Audience < Public || s.Audience > BoardOnly {
		panic("kind: " + s.Kind + " does not say who may see it") // at the start of the program, so every test finds it
	}
	s.Version = 1
	s.Weight = 1
	s.payload = modelOf[T]()
	return &s
}

// Holds returns an error unless T is the payload struct of the kind. JSON would not tell: every struct can be read from
// the payload of another kind, with empty fields.
func (s *Spec) Holds[T any]() error {
	if want, got := s.payload.typ, reflect.TypeFor[T](); want != got {
		return fmt.Errorf("the payload of %s is a %s, not a %s", s.Kind, want, got)
	}
	return nil
}

// AllowsLevel reports whether a note of this kind may sit on the level.
func (s *Spec) AllowsLevel(level int) bool {
	return slices.Contains(s.Levels, level)
}

// Field is a payload field the schema of a kind declares.
type Field struct {
	Name     string   // in the schema, as prompts and views spell it
	Key      string   // in the payload
	Required bool     // a payload without it is refused
	Nullable bool     // null is a value of the field
	Enum     []string // the values the schema names, for a query that filters on the field. nil: any
}

// Fields returns the declared fields in the order of the schema. The result is shared: do not change it.
func (s *Spec) Fields() []Field {
	return s.payload.declared
}

// Field returns the declared field with this name in the schema.
func (s *Spec) Field(name string) (Field, bool) {
	i := slices.IndexFunc(s.payload.declared, func(f Field) bool { return f.Name == name })
	if i < 0 {
		return Field{}, false
	}
	return s.payload.declared[i], true
}
