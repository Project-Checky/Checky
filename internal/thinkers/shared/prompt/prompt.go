// Package prompt puts notes into the form a model reads: cut to a size that cannot fill a request, with the texts a
// quote may be copied from set apart. An attachment never goes into a prompt.
package prompt

import (
	"bytes"
	"embed"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

//go:embed *.go
var files embed.FS

// Source is the code of this package, for the Sources of a topic that uses it.
var Source = thinker.Source{Package: "internal/thinkers/shared/prompt", Files: files}

const (
	maxItems = 20   // of a list
	maxChars = 2000 // of a text
)

// JSON writes v for the user message of a Claude request: the fields of a struct in their order, the keys of a map
// sorted, a blank behind every comma and colon.
func JSON(v any) (string, error) {
	text, err := json.Marshal(v, json.Deterministic(true), jsontext.SpaceAfterColon(true), jsontext.SpaceAfterComma(true))
	if err != nil {
		return "", fmt.Errorf("write a prompt: %w", err)
	}
	return string(text), nil
}

// State writes v for the decision model: cut as by Compact, as canonical JSON.
func State(v any) (string, error) {
	value, err := Compact(v)
	if err != nil {
		return "", err
	}
	text, err := canon.Canonicalize(value)
	return string(text), err
}

// Compact returns v as JSON in which no list has more than 20 items and no text more than 2000 characters, so one note
// cannot fill a prompt.
func Compact(v any) (jsontext.Value, error) {
	raw, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("write a prompt: %w", err)
	}
	var out bytes.Buffer
	if err := compact(jsontext.NewEncoder(&out), jsontext.NewDecoder(bytes.NewReader(raw))); err != nil {
		return nil, fmt.Errorf("cut a prompt: %w", err)
	}
	return bytes.TrimSpace(out.Bytes()), nil
}

func compact(enc *jsontext.Encoder, dec *jsontext.Decoder) error {
	switch dec.PeekKind() {
	case jsontext.KindString:
		token, err := dec.ReadToken()
		if err != nil {
			return err
		}
		return enc.WriteToken(jsontext.String(textutil.Truncate(token.String(), maxChars)))
	case jsontext.KindBeginArray:
		return copyGroup(enc, dec, jsontext.KindEndArray, func(i int) error {
			if i >= maxItems {
				return dec.SkipValue()
			}
			return compact(enc, dec)
		})
	case jsontext.KindBeginObject:
		return copyGroup(enc, dec, jsontext.KindEndObject, func(int) error {
			if err := copyToken(enc, dec); err != nil { // the name
				return err
			}
			return compact(enc, dec)
		})
	default:
		return copyToken(enc, dec)
	}
}

func copyGroup(enc *jsontext.Encoder, dec *jsontext.Decoder, end jsontext.Kind, item func(i int) error) error {
	if err := copyToken(enc, dec); err != nil {
		return err
	}
	for i := 0; dec.PeekKind() != end; i++ {
		if err := item(i); err != nil {
			return err
		}
	}
	return copyToken(enc, dec)
}

func copyToken(enc *jsontext.Encoder, dec *jsontext.Decoder) error {
	token, err := dec.ReadToken()
	if err != nil {
		return err
	}
	return enc.WriteToken(token)
}

// IDEnum is the schema of the id of one of these notes. An answer then cannot name another note.
func IDEnum(notes []*note.Note) *jsonschema.Schema {
	ids := make([]string, len(notes))
	for i, n := range notes {
		ids[i] = n.ID
	}
	return jsonschema.Enum(ids...)
}

// PullRequests returns the numbers of the pull requests a text about this pack may cite, as "#123", in their order.
func PullRequests(pack []*note.Note) ([]string, error) {
	var numbers []int
	for _, n := range pack {
		if n.Kind != "change" {
			continue
		}
		change, err := note.PayloadOf[struct {
			PRNumber int `json:"pr_number"` // null and absent read as 0
		}](n)
		if err != nil {
			return nil, err
		}
		if change.PRNumber != 0 {
			numbers = append(numbers, change.PRNumber)
		}
	}
	slices.Sort(numbers)
	names := []string{}
	for _, number := range slices.Compact(numbers) {
		names = append(names, fmt.Sprintf("#%d", number))
	}
	return names, nil
}
