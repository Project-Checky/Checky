// Package retrieve finds the notes for a question without a model: exact keys, full text, then relations.
//
// Most questions name a module, a file or a role. For those an exact key hits better than similarity. Full text over
// the summaries covers the rest, and one or two relations further lie the evidence and what was derived from a hit.
// There are no embeddings.
package retrieve

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/scope"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/view"
)

const (
	graphSteps = 2
	fanLimit   = 50 // a note with more relations in one direction is a hub: no step from it in that direction
	graphPool  = 5  // notes one graph step may look at, as a multiple of the limit
)

// subjectTypes are the types a word of a question may name.
var subjectTypes = []string{"module", "file", "persona", "adr", "rule"}

// stopWords say nothing about the topic. Without this list "is" and "the" would count as full-text hits.
var stopWords = textutil.WordSet("a about an and are as at be by can did do does for from has have how i in is it its me my of " +
	"on or our should show tell that the there this to was we what when where which who why with you")

// Board is what a search reads. A *board.Reader has it.
type Board interface {
	Notes(ctx context.Context, q board.Query) ([]*note.Note, error)
	GetMany(ctx context.Context, ids []string) ([]*note.Note, error)
	IsCurrent(ctx context.Context, id string) (bool, error)
	Search(ctx context.Context, text string, limit int, kinds ...string) ([]*note.Note, error)
	Outgoing(ctx context.Context, id string, q board.RelationQuery) ([]note.Relation, error)
	Incoming(ctx context.Context, id string, q board.RelationQuery) ([]note.Relation, error)
}

var _ Board = (*board.Reader)(nil)

// Query is a question to the notes of a board.
type Query struct {
	Text  string
	Scope scope.Scope
	AsOf  string // a day or a time: nothing later is found. "": no cutoff
	Limit int
}

// Excluded reports whether a kind is never found. Who asks and what was answered is no evidence, and the text of
// comments and who wrote what stay off every answer (docs/adr/0315).
func Excluded(kindName string) bool {
	switch kindName {
	case "github.comment", "github.discussion", "comment.tone":
		return true
	}
	return view.IsPrivate(kindName)
}

// Find returns the current notes for a question, best first, at most q.Limit.
//
//  1. Exact: every word of the text is looked up in the subject index as a module name, a file path, a persona id, a
//     decision id and a rule id. The subject of the scope counts as named.
//  2. Full text over the summaries without stop words, within the scope.
//  3. Only when 1 and 2 give fewer than q.Limit notes: up to two relations further. Down along derived_from and
//     evidence, up along incoming derived_from.
//
// The order is fixed: exact (ranked findings first), full text, graph step (levels 2 to 4 first), then relevance at
// q.AsOf, then the newer note, then id. Without q.AsOf the newest note found sets the time, so no clock is read. A
// note that is superseded, rejected or not yet valid at that time is left out, and so are the Excluded kinds.
func Find(ctx context.Context, b Board, q Query) ([]*note.Note, error) {
	return find(ctx, b, q, Excluded)
}

func find(ctx context.Context, b Board, q Query, excluded func(kind string) bool) ([]*note.Note, error) {
	s := search{board: b, scope: q.Scope, excluded: excluded, found: make(map[string]hit)}
	if q.AsOf != "" {
		cutoff, err := isotime.ParseEnd(q.AsOf)
		if err != nil {
			return nil, nil // nothing is valid at a time that does not exist
		}
		s.cutoff = cutoff
	}
	for _, step := range []func(context.Context, Query) error{s.exact, s.fullText, s.related} {
		if err := step(ctx, q); err != nil {
			return nil, fmt.Errorf("search for %q: %w", q.Text, err)
		}
	}
	return s.ranked(q.Limit)
}

// tier says how a note was found. A smaller one is better.
type tier int

const (
	exactTier tier = iota
	textTier
	insightTier // over a relation, level 2 to 4
	sourceTier  // over a relation, another level
)

type hit struct {
	*note.Note

	tier tier
}

// search is one run of Find.
type search struct {
	board    Board
	scope    scope.Scope
	cutoff   time.Time // zero: none
	excluded func(kind string) bool
	found    map[string]hit
	order    []string // the ids in found as they came in
}

// add takes a note unless it was found before or must not be found. It reports whether it is new.
func (s *search) add(n *note.Note, how tier) bool {
	if _, known := s.found[n.ID]; known || s.excluded(n.Kind) || !Relevant(n, s.cutoff) {
		return false
	}
	s.found[n.ID] = hit{n, how}
	s.order = append(s.order, n.ID)
	return true
}

// Relevant reports whether a note counts at a time. The zero time asks for the start of the note itself, so only one
// that is superseded, rejected or without a valid time does not count.
func Relevant(n *note.Note, at time.Time) bool {
	if at.IsZero() {
		var err error
		if at, err = isotime.Parse(n.ValidFrom); err != nil {
			return false
		}
	}
	return board.Relevance(n, at) > 0
}

func (s *search) exact(ctx context.Context, q Query) error {
	subjects := subjectsIn(q.Text)
	if subject, limited := s.scope.Subject(); limited {
		subjects = append(subjects, subject)
	}
	for _, subject := range subjects {
		notes, err := s.board.Notes(ctx, board.Query{Subject: &subject})
		if err != nil {
			return err
		}
		s.addInScope(notes, exactTier)
	}
	return nil
}

func (s *search) fullText(ctx context.Context, q Query) error {
	words := slices.DeleteFunc(strings.FieldsFunc(q.Text, func(r rune) bool { return !textutil.IsWord(r) }), func(word string) bool {
		return stopWords[strings.ToLower(word)]
	})
	// filtered in the search itself: thousands of excluded summaries would otherwise take every slot
	var kinds []string
	for _, spec := range kind.All() {
		if !s.excluded(spec.Kind) {
			kinds = append(kinds, spec.Kind)
		}
	}
	notes, err := s.board.Search(ctx, strings.Join(words, " "), q.Limit+10, kinds...)
	if err != nil {
		return err
	}
	s.addInScope(notes, textTier)
	return nil
}

func (s *search) addInScope(notes []*note.Note, how tier) {
	for _, n := range notes {
		if s.scope.Has(n) {
			s.add(n, how)
		}
	}
}

func (s *search) related(ctx context.Context, q Query) error {
	if len(s.found) >= q.Limit {
		return nil
	}
	frontier := s.order
	for range graphSteps {
		var ids []string
		listed := make(map[string]bool)
		for _, from := range frontier {
			neighbours, err := s.neighbours(ctx, s.found[from].Note)
			if err != nil {
				return err
			}
			for _, id := range neighbours {
				if _, known := s.found[id]; !known && !listed[id] {
					listed[id] = true
					ids = append(ids, id)
				}
			}
		}
		notes, err := s.board.GetMany(ctx, ids[:min(len(ids), graphPool*q.Limit)])
		if err != nil {
			return err
		}
		frontier = nil
		for _, n := range notes {
			current, err := s.board.IsCurrent(ctx, n.ID)
			if err != nil {
				return err
			}
			how := sourceTier
			if n.Level >= 2 && n.Level <= 4 {
				how = insightTier
			}
			if current && s.add(n, how) {
				frontier = append(frontier, n.ID)
			}
		}
	}
	return nil
}

func (s *search) neighbours(ctx context.Context, n *note.Note) ([]string, error) {
	var ids []string
	// the sources of the team figure are the review records of single pull requests, with logins: no step goes down
	if n.Kind != "team.harmony" {
		for _, typ := range []note.RelationType{note.DerivedFrom, note.Evidence} {
			relations, err := s.board.Outgoing(ctx, n.ID, board.RelationQuery{Type: typ})
			if err != nil {
				return nil, err
			}
			if len(relations) <= fanLimit {
				for _, r := range relations {
					ids = append(ids, r.Dst)
				}
			}
		}
	}
	relations, err := s.board.Incoming(ctx, n.ID, board.RelationQuery{Type: note.DerivedFrom})
	if err != nil {
		return nil, err
	}
	if len(relations) <= fanLimit {
		for _, r := range relations {
			ids = append(ids, r.Src)
		}
	}
	return ids, nil
}

// candidate is a found note with what decides its place.
type candidate struct {
	hit

	relevance float64
	rank      int  // of a named finding, else 0
	top       bool // a ranked finding about a named subject comes first, also when the direct hits fill the limit
}

func (s *search) ranked(limit int) ([]*note.Note, error) {
	moment := s.cutoff
	if moment.IsZero() {
		newest := ""
		for _, h := range s.found {
			newest = max(newest, h.ValidFrom)
		}
		moment, _ = isotime.Parse(newest) // a found note has a valid time, see Relevant
	}
	candidates := make([]candidate, 0, len(s.found))
	for _, id := range s.order {
		h := s.found[id]
		c := candidate{hit: h, relevance: board.Relevance(h.Note, moment)}
		if h.Kind == "finding.ranked" && h.tier == exactTier {
			finding, err := note.PayloadOf[struct {
				Rank int `json:"rank"`
			}](h.Note)
			if err != nil {
				return nil, err
			}
			c.top, c.rank = true, finding.Rank
		}
		candidates = append(candidates, c)
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		return cmp.Or(
			cmp.Compare(a.tier, b.tier), trueFirst(a.top, b.top), cmp.Compare(b.relevance, a.relevance),
			strings.Compare(b.ValidFrom, a.ValidFrom), cmp.Compare(a.rank, b.rank), strings.Compare(a.ID, b.ID))
	})
	notes := make([]*note.Note, min(limit, len(candidates)))
	for i := range notes {
		notes[i] = candidates[i].Note
	}
	return notes, nil
}

func trueFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	default:
		return 1
	}
}

// subjectsIn returns every word of the text as a possible subject, as written and in lower case.
func subjectsIn(text string) []note.Subject {
	var subjects []note.Subject
	seen := make(map[string]bool)
	for word := range strings.FieldsFuncSeq(text, func(r rune) bool { return !textutil.IsWord(r) && !strings.ContainsRune("./#-", r) }) {
		word = strings.Trim(word, ".#-/")
		for _, ref := range []string{word, strings.ToLower(word)} {
			if ref == "" || seen[ref] {
				continue
			}
			seen[ref] = true
			for _, typ := range subjectTypes {
				subjects = append(subjects, note.About(typ, ref))
			}
		}
	}
	return subjects
}
