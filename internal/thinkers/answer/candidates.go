package answer

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/retrieve"
	"github.com/Project-Checky/Checky/internal/view"
)

const (
	candidateLimit = 40 // what the seeds and the search may give together
	seedLimit      = 10 // of these, how many may come from the kinds of the intent
	pinnedLimit    = 14 // how many the question may name itself: the sources of its box and pull requests
)

// kindsOf returns the kinds an intent is about. Their newest notes join the candidates, so a question like "what should
// we fix first" finds the ranked findings without naming a word of them.
func kindsOf(intent string) []string {
	switch intent {
	case "briefing":
		return []string{"briefing", "finding.ranked"}
	case "findings", "module": // a question about modules also finds the cycles and rule violations
		return []string{"finding.ranked"}
	case "drift":
		return []string{"drift.item", "drift.changepoint"}
	case "decisions":
		return []string{"adr", "rule"}
	case "history":
		return []string{"drift.changepoint"}
	}
	return nil
}

// factKinds hold the measured facts of the repository as lists: one note per repository, snapshot or pair. A search by
// words rarely finds them ("Facts of 60 modules ..."), and most questions about numbers are answered from them. The
// newest of each kind is always a candidate, with its lists and their fields (docs/adr/0352).
var factKinds = []string{
	"team.harmony", "work.facts", "flow.facts", "module.facts", "insights.facts", "news.facts", "cohort.report", "verdict.balance",
}

// pullRequestKinds are what is known about one pull request, in the order a reader needs it.
var pullRequestKinds = []string{"change.hotspots", "change", "change.review", "github.pull_request"}

// candidates returns the notes the view may show: those the question points at, those a search finds, the newest of the
// kinds of the intent, and the facts.
func (w *writer) candidates(ctx context.Context) ([]*note.Note, error) {
	var cutoff time.Time
	if w.asOf != "" {
		var err error
		if cutoff, err = isotime.ParseEnd(w.asOf); err != nil {
			return []*note.Note{}, nil // nothing is valid at a time that does not exist
		}
	}
	seeds, err := w.seeds(ctx, cutoff)
	if err != nil {
		return nil, err
	}
	pinned, err := w.pinned(ctx)
	if err != nil {
		return nil, err
	}
	// A question about a box searches with the box. The rest of the page is left out: every module name on it would be
	// an exact hit and crowd out the question.
	text := w.text
	if box := boxOf(w.question.Payload); box != "" {
		text += " " + box
	}
	found, err := retrieve.Find(ctx, w.rc.Board, retrieve.Query{Text: text, Scope: w.scope, AsOf: w.asOf, Limit: candidateLimit - len(seeds)})
	if err != nil {
		return nil, err
	}
	facts, err := w.facts(ctx)
	if err != nil {
		return nil, err
	}
	all := []*note.Note{}
	seen := make(map[string]bool)
	for _, n := range slices.Concat(w.inBounds(pinned), found, seeds, w.inBounds(facts)) {
		if !seen[n.ID] {
			seen[n.ID] = true
			all = append(all, n)
		}
	}
	return all, nil
}

// inBounds returns the notes inside the scope and the cutoff of the question.
func (w *writer) inBounds(notes []*note.Note) []*note.Note {
	return slices.DeleteFunc(slices.Clone(notes), func(n *note.Note) bool { return !w.scope.Has(n) || view.After(n.ValidFrom, w.asOf) })
}

func (w *writer) seeds(ctx context.Context, cutoff time.Time) ([]*note.Note, error) {
	var seeds []*note.Note
	for _, kind := range kindsOf(w.routing.intent) {
		notes, err := w.rc.Board.Notes(ctx, board.Query{Kind: kind})
		if err != nil {
			return nil, fmt.Errorf("candidates: %w", err)
		}
		for _, n := range notes {
			if w.scope.Has(n) && retrieve.Relevant(n, cutoff) {
				seeds = append(seeds, n)
			}
		}
	}
	seeds, err := newestByRank(seeds)
	return seeds[:min(seedLimit, len(seeds))], err
}

// newestByRank sorts the newest snapshot first, inside it by rank (where the kind has one), then id.
func newestByRank(notes []*note.Note) ([]*note.Note, error) {
	type ranked struct {
		*note.Note

		rank float64
	}
	list := make([]ranked, len(notes))
	for i, n := range notes {
		payload, err := note.PayloadOf[struct {
			Rank float64 `json:"rank"`
		}](n)
		if err != nil {
			return nil, err
		}
		list[i] = ranked{n, payload.Rank}
	}
	slices.SortStableFunc(list, func(a, b ranked) int {
		return cmp.Or(strings.Compare(b.ValidFrom, a.ValidFrom), cmp.Compare(a.rank, b.rank), strings.Compare(a.ID, b.ID))
	})
	sorted := make([]*note.Note, len(list))
	for i, r := range list {
		sorted[i] = r.Note
	}
	return sorted, nil
}

// facts returns the newest note of each facts kind. A kind with a note per pair gives those of all pairs that end last,
// at most three.
func (w *writer) facts(ctx context.Context) ([]*note.Note, error) {
	var facts []*note.Note
	for _, kind := range factKinds {
		notes, err := w.rc.Board.Notes(ctx, board.Query{Kind: kind}) // sorted by id
		if err != nil {
			return nil, fmt.Errorf("candidates: %w", err)
		}
		newest := ""
		for _, n := range notes {
			newest = max(newest, n.ValidFrom)
		}
		notes = slices.DeleteFunc(notes, func(n *note.Note) bool { return n.ValidFrom != newest })
		facts = append(facts, notes[:min(3, len(notes))]...)
	}
	return facts, nil
}

var (
	noteID            = regexp.MustCompile(`^n_[0-9a-f]{8,40}$`)
	pullRequestNumber = regexp.MustCompile(`(?:^|[^\pL\pN_/&])#([\pL\pN_]+)`) // the whole word, which must be a number
	digits            = regexp.MustCompile(`^\d{2,7}$`)
)

// pinned returns the notes a question points at itself: the notes behind the box it is about, and what the board holds
// about a pull request that the question or the box names (docs/adr/0351).
//
// A search by words does not find them: a facts note says "294 merged changes", not the title of the box built from it,
// and the notes of one pull request rank below every note that shares a word with the question.
func (w *writer) pinned(ctx context.Context) ([]*note.Note, error) {
	sources, err := w.rc.Board.GetMany(ctx, sourcesOf(w.question.Payload.Context))
	if err != nil {
		return nil, fmt.Errorf("notes behind the box: %w", err)
	}
	var pinned []*note.Note
	for _, n := range sources {
		current, err := w.rc.Board.IsCurrent(ctx, n.ID)
		if err != nil {
			return nil, err
		}
		if current {
			pinned = append(pinned, n)
		}
	}
	for _, number := range pullRequestsIn(w.text + " " + boxOf(w.question.Payload)) {
		subject := note.About("pr", number)
		about, err := w.rc.Board.Notes(ctx, board.Query{Subject: &subject})
		if err != nil {
			return nil, fmt.Errorf("notes about #%s: %w", number, err)
		}
		for _, kind := range pullRequestKinds {
			for _, n := range about {
				if n.Kind == kind {
					pinned = append(pinned, n)
				}
			}
		}
	}
	pinned = slices.DeleteFunc(pinned, func(n *note.Note) bool { return view.IsPrivate(n.Kind) })
	return pinned[:min(pinnedLimit, len(pinned))], nil
}

// sourcesOf returns the ids of the notes behind the box, from the section of the context that names them.
func sourcesOf(page string) []string {
	var ids []string
	for section := range strings.SplitSeq(page, "\n\n") {
		if strings.HasPrefix(section, sourcesMark) {
			ids = slices.DeleteFunc(strings.FieldsFunc(section, func(r rune) bool {
				return r != '_' && !unicode.IsLetter(r) && !unicode.IsNumber(r)
			}), func(word string) bool { return !noteID.MatchString(word) })
		}
	}
	return ids
}

// pullRequestsIn returns the first three numbers a text names as "#123". One digit is too often no pull request.
func pullRequestsIn(text string) []string {
	var numbers []string
	for _, match := range pullRequestNumber.FindAllStringSubmatch(text, -1) {
		if number := match[1]; len(numbers) < 3 && digits.MatchString(number) && !slices.Contains(numbers, number) {
			numbers = append(numbers, number)
		}
	}
	return numbers
}
