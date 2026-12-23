package kind

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/Project-Checky/Checky/internal/canon"
)

// defaulter is a payload with a default that is not the zero value of Go.
type defaulter interface{ setDefaults() }

// validator is a payload with a rule beyond the types of its fields.
type validator interface{ validate() error }

// New returns a payload with the defaults of its kind. Use it where a field with a default, such as
// Persona.TopN or PullReview.ReviewsComplete, is not always set.
func New[T any]() T {
	var payload T
	if d, ok := any(&payload).(defaulter); ok {
		d.setDefaults()
	}
	return payload
}

// Decode reads a stored payload. A field the payload lacks gets the default of the kind.
func Decode[T any](raw []byte) (T, error) {
	payload := New[T]()
	if err := json.Unmarshal(raw, &payload); err != nil {
		var none T
		return none, payloadError(err)
	}
	return payload, nil
}

// PayloadError says which field of a payload does not match the schema of its kind.
type PayloadError struct {
	Path   string // "evidence.1.note", or "" for the payload as a whole
	Reason string
}

func (e *PayloadError) Error() string {
	if e.Path == "" {
		return e.Reason
	}
	return e.Path + ": " + e.Reason
}

// Normalize checks a payload and returns its canonical JSON, the form that is hashed and stored.
//
// The payload is the struct of the kind, or a pointer to it: then every field is stated as it is, and an unset one
// with a default is not filled (see New). Or it is JSON text or a map, for a payload that a file states: then
// missing fields get the default of the kind, and fields the kind does not know are kept.
//
// A payload that does not match is a *PayloadError.
func (s *Spec) Normalize(payload any) (jsontext.Value, error) {
	value := reflect.ValueOf(payload)
	for value.Kind() == reflect.Pointer && !value.IsNil() {
		value = value.Elem()
	}
	switch {
	case !value.IsValid() || value.Kind() == reflect.Pointer:
		return nil, &PayloadError{Reason: "the payload is missing"}
	case value.Type() == s.payload.typ:
		return s.normalizeStruct(value)
	case value.Kind() == reflect.Struct:
		return nil, fmt.Errorf("a payload of kind %s is a %s, not a %s", s.Kind, s.payload.typ, value.Type())
	}
	return s.normalizeJSON(value.Interface())
}

func (s *Spec) normalizeStruct(value reflect.Value) (jsontext.Value, error) {
	target := reflect.New(s.payload.typ)
	target.Elem().Set(value)
	if err := validate(target.Interface()); err != nil {
		return nil, err
	}
	out, err := canon.Marshal(value.Interface())
	if err != nil {
		return nil, payloadError(err)
	}
	return out, nil
}

func (s *Spec) normalizeJSON(payload any) (jsontext.Value, error) {
	if text, ok := payload.([]byte); ok {
		payload = jsontext.Value(text)
	}
	raw, err := canon.Marshal(payload)
	if err != nil {
		return nil, payloadError(err)
	}
	full, err := s.payload.complete(raw, "")
	if err != nil {
		return nil, err
	}
	// the check covers the declared fields. Reading the struct covers the others, and it is what readers do later
	target := reflect.New(s.payload.typ)
	if err := json.Unmarshal(full, target.Interface()); err != nil {
		return nil, payloadError(err)
	}
	if err := validate(target.Interface()); err != nil {
		return nil, err
	}
	return full, nil
}

func validate(payload any) error {
	if v, ok := payload.(validator); ok {
		return v.validate()
	}
	return nil
}

// payloadError turns an error of the JSON package into one that names the field like all other checks.
func payloadError(err error) error {
	var semantic *json.SemanticError
	if !errors.As(err, &semantic) {
		return &PayloadError{Reason: err.Error()}
	}
	var path []string
	for token := range semantic.JSONPointer.Tokens() {
		path = append(path, token)
	}
	reason := "the value has no JSON form"
	if semantic.JSONKind != 0 && semantic.GoType != nil {
		reason = shapeOf(semantic.GoType, false).expected()
	}
	if semantic.Err != nil {
		reason += ": " + semantic.Err.Error()
	}
	return &PayloadError{Path: strings.Join(path, "."), Reason: reason}
}

// inRange checks a number that may be nil.
func inRange(path string, value *float64, low, high float64) error {
	switch {
	case value == nil:
		return nil
	case *value < low:
		return &PayloadError{Path: path, Reason: fmt.Sprintf("Input should be greater than or equal to %v", low)}
	case *value > high:
		return &PayloadError{Path: path, Reason: fmt.Sprintf("Input should be less than or equal to %v", high)}
	}
	return nil
}
