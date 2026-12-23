package prompt

import (
	"bytes"
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// maxSpanLines is how many lines of a code span a model sees.
const maxSpanLines = 60

// Entry is a note as a model sees it.
type Entry struct {
	ID      string         `json:"id"`
	Kind    string         `json:"kind"`
	Summary string         `json:"summary"`
	Payload jsontext.Value `json:"payload"`
}

// EntryWith returns a note with a payload in place of its own, for example a part of it, cut as by Compact.
func EntryWith(n *note.Note, payload any) (Entry, error) {
	sent, err := Compact(payload)
	return Entry{ID: n.ID, Kind: n.Kind, Summary: n.Summary, Payload: sent}, err
}

// QuotableEntry is a note as a model sees it that may quote from the note.
type QuotableEntry struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	Quotable []string       `json:"quotable"` // the only texts a quote may be copied from
	Payload  jsontext.Value `json:"payload"`  // the fields of the note as data
	// Pointers is data to navigate with that is no text of the note. It cannot be quoted and is no name of the pack.
	Pointers *Pointers `json:"pointers,omitzero"`
}

// Pointers name places in a note.
type Pointers struct {
	Selectors []string `json:"selectors"` // edges of a dependency graph
}

// QuotableEntryOf returns a note with its whole payload, cut as by Compact, and the texts of it.
//
// Quotable is the summary, then every text of the payload as it is sent that has a blank or a line break in it. Names,
// paths and ids are left out: a model names them, it does not quote them. Each of these texts is a part of one text of
// the note, so a line of them stands word for word in what the write gate searches (evidence.Text).
func QuotableEntryOf(n *note.Note) (QuotableEntry, error) {
	sent, err := Compact(n.Payload)
	if err != nil {
		return QuotableEntry{}, err
	}
	texts, err := quotable(n.Summary, sent)
	return QuotableEntry{ID: n.ID, Kind: n.Kind, Quotable: texts, Payload: sent}, err
}

func quotable(summary string, sent jsontext.Value) ([]string, error) {
	texts := []string{summary}
	dec := jsontext.NewDecoder(bytes.NewReader(sent))
	for dec.PeekKind() != jsontext.KindInvalid {
		token, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		if token.Kind() != jsontext.KindString {
			continue
		}
		if in, position := dec.StackIndex(dec.StackDepth()); in == jsontext.KindBeginObject && position%2 == 1 {
			continue // the name of a field
		}
		if text := token.String(); strings.ContainsAny(text, " \n") && !slices.Contains(texts, text) {
			texts = append(texts, text)
		}
	}
	return texts, nil
}

// PointerEntry returns a dependency graph with edges to look at. The two ends of an edge stand apart in the note and
// its payload is too large to send, so only the summary can be quoted.
func PointerEntry(graph *note.Note, selectors []string) QuotableEntry {
	return QuotableEntry{
		ID: graph.ID, Kind: graph.Kind, Quotable: []string{graph.Summary}, Payload: jsontext.Value("{}"),
		Pointers: &Pointers{Selectors: selectors[:min(maxItems, len(selectors))]},
	}
}

// SpanEntry returns a code span cut to 60 lines. The code stands once, as the last quotable text, and the payload says
// where it is from. A whole file is never sent.
func SpanEntry(span thinker.Note[kind.CodeSpan]) (QuotableEntry, error) {
	p := span.Payload
	place := struct {
		Path          string `json:"path"`
		Start         int    `json:"start"`
		End           int    `json:"end"`
		Role          string `json:"role"`
		CutAfterLines int    `json:"cut_after_lines,omitzero"`
	}{Path: p.Path, Start: p.Start, End: p.End, Role: p.Role}
	lines := textutil.Lines(p.Text)
	if len(lines) > maxSpanLines {
		place.CutAfterLines = maxSpanLines
		lines = lines[:maxSpanLines]
	}
	payload, err := Compact(place)
	return QuotableEntry{
		ID: span.ID, Kind: span.Kind, Quotable: []string{span.Summary, strings.Join(lines, "\n")}, Payload: payload,
	}, err
}
