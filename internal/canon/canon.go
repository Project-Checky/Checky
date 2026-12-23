// Package canon writes canonical JSON, the basis of every content hash and note id.
//
// The canonical form is the text encoding/json writes for a value with HTML escaping switched off, with the keys
// of every object sorted, also those of structs, and without white space or a final newline. Two values with the
// same content give the same bytes, wherever they came from: 10.0 and 10 are both written as 10.
//
// Values are encoded with encoding/json/v2. A nil slice is [] and a nil map is {}, as the readers of a note
// expect. The option omitempty leaves out what encodes as null, "", [] or {}, but not 0 and false: use omitzero.
package canon

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// Marshal returns the canonical JSON of v. NaN and infinite numbers are an error, they have no JSON form.
func Marshal(v any) ([]byte, error) {
	data, err := json.Marshal(v, jsontext.AllowInvalidUTF8(true))
	if err != nil {
		return nil, fmt.Errorf("canonical JSON: %w", err)
	}
	return Canonicalize(data)
}

// Canonicalize returns the canonical form of one JSON value given as text. An object that names a key twice is
// an error, because readers disagree on which of the two counts.
func Canonicalize(data []byte) ([]byte, error) {
	r := reader{dec: jsontext.NewDecoder(bytes.NewReader(data), jsontext.AllowInvalidUTF8(true))}
	out, err := r.value(make([]byte, 0, len(data)))
	if err != nil {
		return nil, fmt.Errorf("canonical JSON: %w", err)
	}
	if _, err := r.dec.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, errors.New("canonical JSON: more text behind the value")
	}
	return out, nil
}

// Hash returns the first n hex digits of the SHA-256 of the canonical JSON of v.
func Hash(v any, n int) (string, error) {
	data, err := Marshal(v)
	if err != nil {
		return "", err
	}
	return HashBytes(data, n), nil
}

// HashBytes returns the first n hex digits of the SHA-256 of data.
func HashBytes(data []byte, n int) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:n]
}

type reader struct {
	dec *jsontext.Decoder
}

// member is one entry of an object: its key, and where key and value stand in the output.
type member struct {
	name       string
	start, end int
}

func (r reader) value(dst []byte) ([]byte, error) {
	tok, err := r.dec.ReadToken()
	if err != nil {
		return nil, err
	}
	switch tok.Kind() {
	case jsontext.KindString:
		return appendString(dst, tok.String())
	case jsontext.KindNumber:
		return appendNumber(dst, tok.String())
	case jsontext.KindBeginObject:
		return r.object(dst)
	case jsontext.KindBeginArray:
		return r.array(dst)
	default:
		return append(dst, tok.String()...), nil
	}
}

func (r reader) array(dst []byte) ([]byte, error) {
	dst = append(dst, '[')
	for i := 0; r.dec.PeekKind() != jsontext.KindEndArray; i++ {
		if i > 0 {
			dst = append(dst, ',')
		}
		var err error
		if dst, err = r.value(dst); err != nil {
			return nil, err
		}
	}
	if _, err := r.dec.ReadToken(); err != nil {
		return nil, err
	}
	return append(dst, ']'), nil
}

func (r reader) object(dst []byte) ([]byte, error) {
	dst = append(dst, '{')
	first := len(dst)
	var members []member
	for r.dec.PeekKind() != jsontext.KindEndObject {
		key, err := r.dec.ReadToken()
		if err != nil {
			return nil, err
		}
		m := member{name: key.String(), start: len(dst)}
		if dst, err = appendString(dst, m.name); err != nil {
			return nil, err
		}
		dst = append(dst, ':')
		if dst, err = r.value(dst); err != nil {
			return nil, err
		}
		m.end = len(dst)
		dst = append(dst, ',')
		members = append(members, m)
	}
	if _, err := r.dec.ReadToken(); err != nil {
		return nil, err
	}
	byName := func(a, b member) int { return cmp.Compare(a.name, b.name) }
	if !slices.IsSortedFunc(members, byName) {
		written := slices.Clone(dst[first:])
		slices.SortFunc(members, byName)
		dst = dst[:first]
		for _, m := range members {
			dst = append(dst, written[m.start-first:m.end-first]...)
			dst = append(dst, ',')
		}
	}
	if len(members) > 0 {
		dst = dst[:len(dst)-1] // the comma behind the last member
	}
	return append(dst, '}'), nil
}

func appendString(dst []byte, s string) ([]byte, error) {
	start := len(dst)
	dst, err := jsontext.AppendQuote(dst, s)
	if err != nil {
		return nil, err
	}
	// encoding/json escapes the two line separators of Unicode also without HTML escaping
	if strings.ContainsAny(s, "\u2028\u2029") {
		text := strings.NewReplacer("\u2028", `\u2028`, "\u2029", `\u2029`).Replace(string(dst[start:]))
		dst = append(dst[:start], text...)
	}
	return dst, nil
}

// appendNumber keeps a whole number digit for digit, so an id beyond 2^53 is not rounded, and writes every other
// number as encoding/json writes the float64.
func appendNumber(dst []byte, text string) ([]byte, error) {
	if !strings.ContainsAny(text, ".eE") {
		return append(dst, text...), nil
	}
	x, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, fmt.Errorf("number %s: %w", text, err)
	}
	return jsontext.AppendFloat(dst, x, 64), nil
}
