package view

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"iter"
	"slices"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// Object is a JSON object that keeps the order of its fields. The order of a spec decides the order of the problems a
// model reads, and the order of a prompt is the order of the payload.
//
// A value is nil, a bool, a string, a Number, a []any or an *Object, or anything else that encodes as JSON when the
// object is only written.
type Object struct {
	names  []string
	values map[string]any
}

// Number is a JSON number as it was written, so 2.0 is told apart from 2.
type Number string

// MarshalJSONTo writes the number.
func (n Number) MarshalJSONTo(enc *jsontext.Encoder) error {
	return enc.WriteValue(jsontext.Value(n))
}

// Set puts a field at the end, or gives the field of that name another value.
func (o *Object) Set(name string, value any) {
	if o.values == nil {
		o.values = make(map[string]any)
	}
	if _, found := o.values[name]; !found {
		o.names = append(o.names, name)
	}
	o.values[name] = value
}

// Lookup returns the value of a field and whether the object has it.
func (o *Object) Lookup(name string) (any, bool) {
	value, found := o.values[name]
	return value, found
}

// Value returns the value of a field, nil without one.
func (o *Object) Value(name string) any { return o.values[name] }

// Len returns the number of fields.
func (o *Object) Len() int { return len(o.names) }

// Names returns the names of the fields in their order. The result is shared: do not change it.
func (o *Object) Names() []string { return o.names }

// All returns the fields in their order.
func (o *Object) All() iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		for _, name := range o.names {
			if !yield(name, o.values[name]) {
				return
			}
		}
	}
}

// MarshalJSONTo writes the fields in their order.
func (o *Object) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for name, value := range o.All() {
		if err := enc.WriteToken(jsontext.String(name)); err != nil {
			return err
		}
		if err := json.MarshalEncode(enc, value); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

var errMoreText = errors.New("more text behind the JSON value")

// Decode reads one JSON value, with objects as *Object. Of a name that stands twice the last value counts.
func Decode(text []byte) (any, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(text), jsontext.AllowDuplicateNames(true))
	value, err := decode(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.ReadToken(); err == nil {
		return nil, errMoreText
	} else if !errors.Is(err, io.EOF) {
		return nil, err
	}
	return value, nil
}

func decode(dec *jsontext.Decoder) (any, error) {
	token, err := dec.ReadToken()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
	switch token.Kind() {
	case jsontext.KindTrue, jsontext.KindFalse:
		return token.Bool(), nil
	case jsontext.KindString:
		return token.String(), nil
	case jsontext.KindNumber:
		return Number(token.String()), nil
	case jsontext.KindBeginArray:
		items := []any{}
		for dec.PeekKind() != jsontext.KindEndArray {
			item, err := decode(dec)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		_, err := dec.ReadToken()
		return items, err
	case jsontext.KindBeginObject:
		object := &Object{}
		for dec.PeekKind() != jsontext.KindEndObject {
			name, err := dec.ReadToken()
			if err != nil {
				return nil, err
			}
			field := name.String()
			value, err := decode(dec)
			if err != nil {
				return nil, err
			}
			object.Set(field, value)
		}
		_, err := dec.ReadToken()
		return object, err
	default:
		return nil, nil
	}
}

// wholeNumber returns the value of a number that is written without a fraction or an exponent.
func wholeNumber(value any) (int, bool) {
	number, ok := value.(Number)
	if !ok {
		return 0, false
	}
	whole, err := strconv.Atoi(string(number))
	return whole, err == nil
}

// shown writes a value into a message: a text as it is, everything else as a reader of the prompt knows it.
func shown(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return literal(value)
}

func literal(value any) string {
	switch v := value.(type) {
	case bool:
		if v {
			return "True"
		}
		return "False"
	case string:
		return textutil.Quote(v)
	case Number:
		if x, err := strconv.ParseFloat(string(v), 64); err == nil && strings.ContainsAny(string(v), ".eE") {
			return textutil.Float(x)
		}
		return string(v)
	case []any:
		items := make([]string, len(v))
		for i, item := range v {
			items[i] = literal(item)
		}
		return "[" + strings.Join(items, ", ") + "]"
	case *Object:
		fields := make([]string, 0, v.Len())
		for name, inner := range v.All() {
			fields = append(fields, textutil.Quote(name)+": "+literal(inner))
		}
		return "{" + strings.Join(fields, ", ") + "}"
	default:
		return "None"
	}
}

// unknownNames returns the fields of an object that are not among the known ones, sorted.
func unknownNames(object *Object, known ...string) []string {
	return slices.Sorted(func(yield func(string) bool) {
		for _, name := range object.names {
			if !slices.Contains(known, name) && !yield(name) {
				return
			}
		}
	})
}
