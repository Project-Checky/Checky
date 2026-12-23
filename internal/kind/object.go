package kind

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
)

// Extra holds the fields of a payload that this version does not know. It keeps them for a payload whose fields
// come from a file a human or another program wrote.
type Extra map[string]jsontext.Value

// Object is a JSON object whose type depends on the rest of the payload, such as the measures of a finding, which
// each detector states in its own way. The zero value is the empty object. An Object is not changed once made.
type Object struct {
	value any // a struct or map, or the jsontext.Value that was read
}

// ObjectOf wraps a value that encodes as a JSON object. An error shows when the payload is encoded.
func ObjectOf(value any) Object {
	return Object{value: value}
}

// DecodeObject reads an object into the type its detector or component states. Fields T does not name are ignored,
// so a reader can ask for a part.
func DecodeObject[T any](o Object) (T, error) {
	var out T
	if same, ok := o.value.(T); ok {
		return same, nil
	}
	raw, err := o.JSON()
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("read a %T: %w", out, err)
	}
	return out, nil
}

// JSON returns the text of the object.
func (o Object) JSON() (jsontext.Value, error) {
	if raw, ok := o.value.(jsontext.Value); ok {
		return raw, nil
	}
	raw, err := json.Marshal(o)
	if err != nil {
		return nil, fmt.Errorf("encode an object: %w", err)
	}
	return raw, nil
}

// MarshalJSONTo writes the wrapped value, {} for the zero Object.
func (o Object) MarshalJSONTo(enc *jsontext.Encoder) error {
	if o.value == nil {
		return enc.WriteValue(jsontext.Value("{}"))
	}
	return json.MarshalEncode(enc, o.value)
}

// IsZero reports whether nothing was put in or read. An Object that was read as {} is not zero.
func (o Object) IsZero() bool {
	return o.value == nil
}

var errNoObject = errors.New("not a JSON object")

// UnmarshalJSONFrom keeps the text of the object.
func (o *Object) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	// null reads as the zero value of every type, and it is written back as null
	if k := dec.PeekKind(); k != jsontext.KindBeginObject && k != jsontext.KindNull {
		return errNoObject
	}
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}
	o.value = raw.Clone()
	return nil
}
