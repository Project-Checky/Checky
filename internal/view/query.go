package view

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/note"
)

// Query is a question of a view to the board: which notes a block shows.
type Query struct {
	Kind  string                    `json:"kind"`
	Where map[string]jsontext.Value `json:"where"` // field -> value. Every entry must match
	From  string                    `json:"from"`  // bounds on valid_from, both inclusive: a day or a second. "": none
	To    string                    `json:"to"`
	Frame string                    `json:"frame"` // the key or the label of a frame. "": all
	Limit int                       `json:"limit"` // the first n notes. 0: all
}

// Lister reads the notes of a board.
type Lister interface {
	Notes(ctx context.Context, q board.Query) ([]*note.Note, error)
}

// RunQuery returns the current notes that match a query, sorted by valid_from, then id. The dashboard runs the same
// queries. A frame that is not among frames is taken for a key.
func RunQuery(ctx context.Context, b Lister, q Query, frames []note.Frame) ([]*note.Note, error) {
	conditions := make(map[string]jsontext.Value, len(q.Where))
	for field, wanted := range q.Where {
		value, err := canon.Canonicalize(wanted)
		if err != nil {
			return nil, fmt.Errorf("the value of %s in a query: %w", field, err)
		}
		conditions[field] = value
	}
	read := board.Query{Kind: q.Kind}
	if q.Frame != "" {
		read.Frames = []string{frameKey(q.Frame, frames)}
	}
	notes, err := b.Notes(ctx, read)
	if err != nil {
		return nil, fmt.Errorf("query of %s: %w", q.Kind, err)
	}
	notes = slices.DeleteFunc(slices.Clone(notes), func(n *note.Note) bool {
		if q.From != "" && upTo(n.ValidFrom, q.From) < q.From || q.To != "" && upTo(n.ValidFrom, q.To) > q.To {
			return true
		}
		for field, wanted := range conditions {
			if !matches(FieldValue(n, field), wanted) {
				return true
			}
		}
		return false
	})
	slices.SortFunc(notes, func(a, b *note.Note) int {
		return cmp.Or(strings.Compare(a.ValidFrom, b.ValidFrom), strings.Compare(a.ID, b.ID))
	})
	if q.Limit > 0 && len(notes) > q.Limit {
		notes = notes[:q.Limit]
	}
	return notes, nil
}

func frameKey(name string, frames []note.Frame) string {
	for _, f := range frames {
		if f.Key == name || f.Label == name {
			return f.Key
		}
	}
	return name
}

// upTo cuts a time to the length of a bound. A bound is a day or a second, and a day includes all of it.
func upTo(moment, bound string) string {
	return moment[:min(len(moment), len(bound))]
}

// matches compares two values in canonical JSON, in which equal values have the same text. A list matches when it
// contains the value.
func matches(value, wanted jsontext.Value) bool {
	if value.Kind() != jsontext.KindBeginArray {
		return bytes.Equal(value, wanted)
	}
	return slices.ContainsFunc(items(value), func(item jsontext.Value) bool { return bytes.Equal(item, wanted) })
}
