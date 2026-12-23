package evidence

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
)

var (
	// "rose by 12", "a rise of 12", "an increase of 12": the number that follows is the size of the change
	saysChange = compile(`\b(?:(`+rising+`)|(`+falling+`))\s+(?:\w+ly\s+)?by\s+`+approximately+`$|\ba[n]?\s+(?:(rise|increase|gain|growth)|`+
		`(drop|fall|decline|decrease|reduction|loss))\s+of\s+`+approximately+`$`, ignoreCase)
	// "fell 38%", "rose 5 percent": a verb of direction directly before a percentage
	saysPercent = compile(`\b(?:(`+rising+`)|(`+falling+`))\s+`+approximately+`$`, ignoreCase)
)

// CheckDirection checks that a text states only changes its notes record: of that size, in that direction and of the
// measure it names.
//
// The forms read: "rose by N", "fell by N", "a rise of N", "a drop of N", a verb of direction before a percentage ("fell
// 38%"), and "rose from A to B". A change is what a note records with a sign: the payload field delta, every quantity
// written with "+" or "-" ("-38%"), and values before and after with their units. A value before or after a change is
// no change: "20" in "fell from 32 to 20" does not vouch for "by 20". The clause names the measure ("Module edges rose
// by 14"), and only the changes of that metric count, so fan-in does not vouch for fan-out. When the notes hold a rise
// and a fall of the same size of that measure, the sentence could mean either, and it is refused too (docs/adr/0222,
// 0245).
func CheckDirection(text string, notes []*note.Note) string {
	runes := []rune(text)
	record := newChangeRecord(notes)
	for _, q := range quantities(runes) {
		if problem := record.checkSize(runes, q); problem != "" {
			return problem
		}
	}
	for _, t := range transitions(runes) {
		if problem := record.checkTransition(runes, t); problem != "" {
			return problem
		}
	}
	return ""
}

// changeRecord is what the notes of a text record about changes.
type changeRecord struct {
	notes   []*note.Note
	read    bool // changes and modules are filled. Most texts state no change
	changes []change
	modules map[string]bool // in lower case
}

func newChangeRecord(notes []*note.Note) *changeRecord {
	return &changeRecord{notes: notes}
}

func (r *changeRecord) fill() {
	if r.read {
		return
	}
	r.read = true
	r.modules = make(map[string]bool)
	for _, n := range r.notes {
		r.changes = append(r.changes, changesOf(n)...)
		for _, module := range n.Refs("module") {
			r.modules[strings.ToLower(module)] = true
		}
	}
}

func (r *changeRecord) checkSize(text []rune, q Quantity) string {
	from := max(0, q.Start-60)
	said, found := saysChange.find(text[from:q.Start], 0)
	if !found && q.Unit == "%" {
		said, found = saysPercent.find(text[from:q.Start], 0)
	}
	size := math.Abs(parse(q.Value)) // the word states the direction, also before a number with a sign ("by +20")
	if !found || size == 0 {
		return ""
	}
	r.fill()
	stated := strings.TrimLeft(q.Value, "+-") + q.Unit
	about := measureBefore(text, from+said.start())
	if said.has(3) || said.has(4) {
		about = measureAfter(text, q.End)
	}
	bound, known := r.changesFor(about)
	if !known {
		return fmt.Sprintf("states a change by %s of a measure that no listed note records a change of: name the measure as "+
			"the notes name it, or state the values before and after", stated)
	}
	records := func(value float64) bool {
		return slices.ContainsFunc(bound, func(c change) bool { return c.value == value && c.unit == q.Unit })
	}
	rises, falls, saysRise := records(size), records(-size), said.has(1) || said.has(3)
	switch {
	case !rises && !falls:
		return fmt.Sprintf("states a change by %s, and no listed note records a change of that size: "+
			"state the values before and after instead", stated)
	case rises && falls:
		return fmt.Sprintf("states a change by %s, and the listed notes record a rise and a fall of that size: "+
			"state the values before and after instead", stated)
	case saysRise && !rises:
		return fmt.Sprintf("states a rise by %s, and the listed notes record a fall by that amount", stated)
	case !saysRise && !falls:
		return fmt.Sprintf("states a fall by %s, and the listed notes record a rise by that amount", stated)
	}
	return ""
}

func (r *changeRecord) checkTransition(text []rune, t transition) string {
	if t.direction == noVerb {
		return ""
	}
	said := textutil.Short6(t.before) + t.unitBefore + " to " + textutil.Short6(t.after) + t.unitAfter
	if t.direction == rise && t.after < t.before || t.direction == fall && t.after > t.before {
		return fmt.Sprintf("states a %s from %s, which is the other direction", t.direction, said)
	}
	r.fill()
	bound, _ := r.changesFor(measureBefore(text, t.position))
	first, last := decimals(text[t.position:])
	// the values are rounded as the text writes them: "0.999" is the recorded 0.99874
	recorded := slices.ContainsFunc(bound, func(c change) bool {
		return c.pair != nil && c.pair.unitBefore == t.unitBefore && c.pair.unitAfter == t.unitAfter &&
			textutil.Round(c.pair.before, first) == t.before && textutil.Round(c.pair.after, last) == t.after
	})
	if !recorded {
		return fmt.Sprintf("states a change from %s, and no listed note records these values before and after for that measure", said)
	}
	return ""
}

// changesFor returns the changes of the measure a clause names.
//
// The clause names a metric of Checky ("File cycles", "Fan-in"): only the changes of that metric count. It names
// modules or a dependency ("client-shared", "Fan-in of lecture", "from client-a to client-b"): only the changes of notes
// about them count, a dependency in its direction. A change without a metric belongs to the clause whose words its
// measurement shares most. A clause that names nothing ("It rose by 14") gets all changes. known is false when it names
// a measure that no note records a change of.
func (r *changeRecord) changesFor(m measure) (bound []change, known bool) {
	if len(m.words) == 0 {
		return r.changes, true
	}
	m.clause = strings.ReplaceAll(m.clause, "`", "") // a module name in back-ticks is the same name
	scope := m.scope(r.modules)
	about := scopeFilter(m.clause, scope)
	named := withoutNames(m.words, scope)

	changes := r.changes
	if metric, found := m.metric(named); found {
		bound = filter(changes, func(c change) bool { return c.metric.equal(metric) && about(c) })
		if len(bound) > 0 {
			return bound, true
		}
		// the change of another metric never vouches for it
		changes = filter(changes, func(c change) bool { return len(c.metric.groups) == 0 })
	}
	// "its commits rose from 1 to 8": the pair under "commits_before" and "commits_after"
	bound = filter(changes, func(c change) bool { return c.keyed && len(c.words) > 0 && within(c.words, named) && about(c) })
	if len(bound) > 0 {
		return bound, true
	}
	top := 0
	for _, c := range changes {
		score := 0
		if about(c) {
			score = shared(named, c.words)
		}
		if score > top {
			top, bound = score, nil
		}
		if score == top && top > 0 {
			bound = append(bound, c)
		}
	}
	return bound, top > 0
}

// withoutNames takes the words of the named units away, unless nothing would be left.
func withoutNames(words map[string]bool, names []string) map[string]bool {
	left := make(map[string]bool)
	for word := range words {
		left[word] = true
	}
	for _, name := range names {
		for word := range contentWords(name) {
			delete(left, word)
		}
	}
	if len(left) == 0 {
		return words
	}
	return left
}

// scopeFilter reports whether a change is about everything the clause names.
func scopeFilter(clause string, scope []string) func(change) bool {
	stated, isEdge := statedEdge(clause)
	return func(c change) bool {
		if c.edge != nil {
			if isEdge {
				return *c.edge == stated // "from a to b" and "to b from a" name exactly this dependency
			}
			src, dst := slices.Index(scope, c.edge.src), slices.Index(scope, c.edge.dst)
			if src >= 0 && dst >= 0 {
				return src < dst // the order of the names
			}
		}
		for _, name := range scope {
			switch {
			case c.subjects[name]:
			case c.edge != nil && (name == c.edge.src || name == c.edge.dst):
			case c.edge == nil && within(contentWords(name), c.words):
			default:
				return false
			}
		}
		return true
	}
}

func filter(changes []change, keep func(change) bool) []change {
	var kept []change
	for _, c := range changes {
		if keep(c) {
			kept = append(kept, c)
		}
	}
	return kept
}

// within reports whether every word of small is in large.
func within(small, large map[string]bool) bool {
	return shared(small, large) == len(small)
}

func shared(a, b map[string]bool) int {
	count := 0
	for word := range a {
		if b[word] {
			count++
		}
	}
	return count
}
