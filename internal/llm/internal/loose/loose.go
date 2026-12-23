// Package loose reads JSON that a model or another program wrote. A repeated name counts with its last value and
// broken UTF-8 is replaced: an answer that was paid for is not thrown away for either.
package loose

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// Clean returns data as valid JSON in which no object repeats a name. The names keep their order. The error says that
// data is not one JSON value.
func Clean(data []byte) (jsontext.Value, error) {
	value := jsontext.Value(bytes.TrimSpace(data))
	if value.IsValid() {
		return value, nil
	}
	// The decoder would mix the values of a repeated name instead of taking the last one, so the repetition has to go
	// before anything is decoded.
	value = value.Clone()
	if err := value.Compact(jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true)); err != nil {
		return nil, err
	}
	return dropRepeated(value)
}

func dropRepeated(value jsontext.Value) (jsontext.Value, error) {
	kind := value.Kind()
	if kind != jsontext.KindBeginObject && kind != jsontext.KindBeginArray {
		return json.Marshal(value, jsontext.AllowInvalidUTF8(true))
	}
	dec := jsontext.NewDecoder(bytes.NewReader(value), jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))
	if _, err := dec.ReadToken(); err != nil {
		return nil, err
	}
	var parts []jsontext.Value // the items of an array, or `"name":value` of an object
	places := map[string]int{}
	for dec.PeekKind() != jsontext.KindEndObject && dec.PeekKind() != jsontext.KindEndArray {
		var part []byte
		at := len(parts)
		if kind == jsontext.KindBeginObject {
			name, err := dec.ReadToken()
			if err != nil {
				return nil, err
			}
			if earlier, ok := places[name.String()]; ok {
				at = earlier
			}
			places[name.String()] = at
			if part, err = json.Marshal(name.String(), jsontext.AllowInvalidUTF8(true)); err != nil {
				return nil, err
			}
			part = append(part, ':')
		}
		raw, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		inner, err := dropRepeated(raw.Clone())
		if err != nil {
			return nil, err
		}
		part = append(part, inner...)
		if at < len(parts) {
			parts[at] = part
		} else {
			parts = append(parts, part)
		}
	}
	out := []byte{byte(kind)}
	for i, part := range parts {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, part...)
	}
	if kind == jsontext.KindBeginObject {
		return append(out, '}'), nil
	}
	return append(out, ']'), nil
}

// Unmarshal decodes data into v.
func Unmarshal(data []byte, v any) error {
	value, err := Clean(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(value, v)
}

// Marshal encodes v with the keys of maps sorted.
func Marshal(v any) ([]byte, error) {
	return json.Marshal(v, json.Deterministic(true), jsontext.AllowInvalidUTF8(true))
}
