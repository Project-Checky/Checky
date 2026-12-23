package view

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/note"
)

// baseFields are the fields every note has. A payload field of the same name is reached with "payload." before it.
var baseFields = []string{"summary", "valid_from", "status", "level", "confidence", "id", "subject", "subject.ref"}

const payloadPrefix = "payload."

// FieldValue returns the value of a field of a note as canonical JSON, null when the note does not have it. A field of
// the payload may name an inner one with a dot ("factors.severity").
func FieldValue(n *note.Note, field string) jsontext.Value {
	switch field {
	case "summary":
		return quoted(n.Summary)
	case "valid_from":
		return quoted(n.ValidFrom)
	case "status":
		return quoted(string(n.Status))
	case "id":
		return quoted(n.ID)
	case "level":
		return jsontext.Value(strconv.Itoa(n.Level))
	case "confidence":
		return encoded(n.Confidence)
	case "subject":
		subjects := make([]string, len(n.Subjects))
		for i, s := range n.Subjects {
			subjects[i] = s.Type + ":" + s.Ref
		}
		return encoded(subjects)
	case "subject.ref":
		refs := make([]string, len(n.Subjects))
		for i, s := range n.Subjects {
			refs[i] = s.Ref
		}
		return encoded(refs)
	}
	if value, found := payloadValue(n.Payload, field); found {
		return value
	}
	return jsontext.Value("null")
}

func quoted(text string) jsontext.Value { return encoded(text) }

// encoded writes a value that always has a JSON form.
func encoded(value any) jsontext.Value {
	text, err := json.Marshal(value)
	if err != nil {
		return jsontext.Value("null")
	}
	return text
}

// payloadValue looks a field up in the text of a payload. A query looks at one field of thousands of notes, so it
// skips over all others instead of decoding them.
func payloadValue(payload jsontext.Value, field string) (jsontext.Value, bool) {
	dec := jsontext.NewDecoder(bytes.NewBuffer(payload)) // of a Buffer the decoder reads without a copy
	for part := range strings.SplitSeq(strings.TrimPrefix(field, payloadPrefix), ".") {
		if !enter(dec, part) {
			return nil, false
		}
	}
	value, err := dec.ReadValue()
	return value, err == nil
}

// enter moves behind the name of a field of the object that comes next.
func enter(dec *jsontext.Decoder, name string) bool {
	if dec.PeekKind() != jsontext.KindBeginObject {
		return false
	}
	if _, err := dec.ReadToken(); err != nil {
		return false
	}
	for dec.PeekKind() == jsontext.KindString {
		token, err := dec.ReadToken()
		if err != nil {
			return false
		}
		if token.String() == name {
			return true
		}
		if dec.SkipValue() != nil {
			return false
		}
	}
	return false
}

// items returns the elements of a JSON array.
func items(list jsontext.Value) []jsontext.Value {
	var out []jsontext.Value
	if json.Unmarshal(list, &out) != nil {
		return nil
	}
	return out
}

// member is a field of an object with its text.
type member struct {
	name  string
	value jsontext.Value
}

// members returns the fields of a JSON object in their order.
func members(object jsontext.Value) []member {
	dec := jsontext.NewDecoder(bytes.NewBuffer(object))
	if _, err := dec.ReadToken(); err != nil {
		return nil
	}
	var out []member
	for dec.PeekKind() == jsontext.KindString {
		token, err := dec.ReadToken()
		if err != nil {
			return out
		}
		name := token.String()
		value, err := dec.ReadValue()
		if err != nil {
			return out
		}
		out = append(out, member{name, value.Clone()})
	}
	return out
}

func isObject(value jsontext.Value) bool { return value.Kind() == jsontext.KindBeginObject }

// isNested reports whether a value is more than one value: an object, or a list of entries.
func isNested(value jsontext.Value) bool {
	switch value.Kind() {
	case jsontext.KindBeginObject:
		return true
	case jsontext.KindBeginArray:
		return slices.ContainsFunc(items(value), isObject)
	}
	return false
}

// entry is a row made of an entry of a list or an object inside a payload (docs/adr/0345). A plain value has the one
// field "value", and an entry of an object has its name in the field "key".
type entry struct {
	key   jsontext.Value // nil: from a list
	value jsontext.Value
}

// entriesOf returns the rows of the list or the object that a payload holds under a field.
func entriesOf(payload jsontext.Value, field string) []entry {
	value, _ := payloadValue(payload, field)
	var out []entry
	switch value.Kind() {
	case jsontext.KindBeginArray:
		for _, item := range items(value) {
			out = append(out, entry{value: item})
		}
	case jsontext.KindBeginObject:
		for _, m := range members(value) {
			out = append(out, entry{key: quoted(m.name), value: m.value})
		}
	}
	return out
}

// names returns the fields of the row.
func (e entry) names() []string {
	var names []string
	if e.key != nil {
		names = append(names, "key")
	}
	if !isObject(e.value) {
		return append(names, "value")
	}
	for _, m := range members(e.value) {
		if e.key == nil || m.name != "key" {
			names = append(names, m.name)
		}
	}
	return names
}

func (e entry) field(name string) (jsontext.Value, bool) {
	name = strings.TrimPrefix(name, payloadPrefix)
	if isObject(e.value) {
		if value, found := payloadValue(e.value, payloadPrefix+name); found {
			return value, true
		}
	} else if name == "value" {
		return e.value, true
	}
	if e.key != nil && name == "key" {
		return e.key, true
	}
	return nil, false
}

// fieldNames returns the fields of some rows, sorted, each once.
func fieldNames(entries []entry) []string {
	var names []string
	for _, e := range entries {
		names = append(names, e.names()...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}
