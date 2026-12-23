package decisions

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/decisiontext"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

// maxKnown is how many decisions already on record go with a request.
const maxKnown = 15

// knownDecision is a decision on record.
type knownDecision struct {
	id       string // of its note
	date     string
	modules  []string
	keywords map[string]bool
	entry    knownEntry
}

// knownEntry is a decision on record as a request names it.
type knownEntry struct {
	ADR      string `json:"adr"`
	Title    string `json:"title"`
	Origin   string `json:"origin"`
	Date     string `json:"date"`
	Decision string `json:"decision"`
}

func newKnown(n thinker.Note[kind.ADR]) knownDecision {
	p, date := n.Payload, decisionDate(n)
	return knownDecision{
		id: n.ID, date: date, modules: modelrun.Modules(n.Note), keywords: decisiontext.Keywords(p.Title),
		entry: knownEntry{ADR: p.ADRID, Title: p.Title, Origin: p.Origin, Date: textutil.Truncate(date, len("2006-01-02")), Decision: p.Decision},
	}
}

// readKnown reads the records the team wrote. What this run confirms, keeps and writes joins them.
func (r *retro) readKnown(ctx context.Context) error {
	notes, err := r.rc.Board.Notes(ctx, board.Query{Kind: "adr"})
	if err != nil {
		return err
	}
	decisions, err := thinker.AllAs[kind.ADR](slices.DeleteFunc(notes, func(n *note.Note) bool { return n.Thinker == retroID }))
	if err != nil {
		return err
	}
	for _, n := range decisions {
		r.known = append(r.known, newKnown(n))
	}
	return nil
}

// newestFirst puts the decisions on record into the order knownFor needs.
func newestFirst(known []knownDecision) {
	slices.SortStableFunc(known, func(a, b knownDecision) int {
		return cmp.Or(strings.Compare(b.date, a.date), strings.Compare(b.id, a.id))
	})
}

// knownFor returns the decisions already on record a request names: those about a module of the occasion or with a
// title word of one of its changes. Most shared modules first, then most shared words, then in the order of known.
func knownFor(o *occasion, known []knownDecision) []knownEntry {
	modules, words := make(map[string]bool), make(map[string]bool)
	if o.step != nil {
		for _, module := range o.step.modules {
			modules[module] = true
		}
	}
	for _, c := range o.changes {
		for _, module := range c.Payload.Modules {
			modules[module] = true
		}
		for word := range decisiontext.Keywords(c.Payload.Title) {
			words[word] = true
		}
	}
	type match struct {
		modules, words int
		entry          knownEntry
	}
	var found []match
	for _, k := range known {
		m := match{entry: k.entry}
		for _, module := range k.modules {
			if modules[module] {
				m.modules++
			}
		}
		for word := range k.keywords {
			if words[word] {
				m.words++
			}
		}
		if m.modules > 0 || m.words > 0 {
			found = append(found, m)
		}
	}
	slices.SortStableFunc(found, func(a, b match) int {
		return cmp.Or(cmp.Compare(b.modules, a.modules), cmp.Compare(b.words, a.words))
	})
	var entries []knownEntry
	for _, m := range found[:min(maxKnown, len(found))] {
		entries = append(entries, m.entry)
	}
	return entries
}
