// Package evidence checks what a text claims against the notes it stands on.
//
// A model may name only what its evidence pack shows: pull requests, issues, commits, files, lines and names of code
// (Pack.CheckReferences, Pack.CheckCode), and a text that lists notes may state only their numbers and changes
// (CheckText). The write gate refuses a note with such a problem, a thinker checks first because only it can ask the
// model again, and a view is checked the same way.
//
// A check returns the problem as a short text for the run record and for the model, or "" when there is none.
package evidence

import (
	"bytes"
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// Text returns all text of a note, one value per line, a number behind the key of its field ("fan_in:12"). The checks
// search in it, and a quote must stand in it word for word. skip leaves out top-level fields of the payload.
func Text(n *note.Note, skip ...string) string {
	lines := []string{n.ID, n.Summary}
	lines = appendValue(lines, jsontext.NewDecoder(bytes.NewReader(n.Payload)), "", skip)
	for _, s := range n.Subjects {
		lines = append(lines, s.Ref, s.Type)
	}
	if l := n.Locator; l != nil {
		if l.Commit != "" {
			lines = append(lines, l.Commit)
		}
		if l.End != 0 {
			lines = append(lines, "end:"+strconv.Itoa(l.End))
		}
		if l.Path != "" {
			lines = append(lines, l.Path)
		}
		if l.Start != 0 {
			lines = append(lines, "start:"+strconv.Itoa(l.Start))
		}
		if l.URL != nil {
			lines = append(lines, *l.URL)
		}
	}
	return strings.Join(lines, "\n")
}

// appendValue adds the texts of the next JSON value. A payload is valid JSON, so a reading error only ends it.
func appendValue(lines []string, dec *jsontext.Decoder, key string, skip []string) []string {
	token, err := dec.ReadToken()
	if err != nil {
		return lines
	}
	switch token.Kind() {
	case jsontext.KindString:
		lines = append(lines, token.String())
	case jsontext.KindNumber:
		text := number(token.String())
		if key != "" {
			text = key + ":" + text
		}
		lines = append(lines, text)
	case jsontext.KindBeginArray:
		for more(dec) {
			lines = appendValue(lines, dec, key, nil)
		}
		_, _ = dec.ReadToken() // the bracket
	case jsontext.KindBeginObject:
		for more(dec) {
			name, err := dec.ReadToken()
			if err != nil {
				return lines
			}
			field := name.String()
			if slices.Contains(skip, field) {
				if dec.SkipValue() != nil {
					return lines
				}
				continue
			}
			lines = appendValue(lines, dec, field, nil)
		}
		_, _ = dec.ReadToken() // the bracket
	}
	return lines
}

func more(dec *jsontext.Decoder) bool {
	switch dec.PeekKind() {
	case jsontext.KindEndArray, jsontext.KindEndObject, jsontext.KindInvalid:
		return false
	}
	return true
}

// number writes a JSON number as every text of Checky shows it.
func number(raw string) string {
	if !strings.ContainsAny(raw, ".eE") {
		return raw
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return raw
	}
	return textutil.Float(value)
}

// HasQuote reports whether a quote stands in the text of a note word for word. No quote is fine.
func HasQuote(n *note.Note, quote string) bool {
	return quote == "" || strings.Contains(Text(n), quote)
}
