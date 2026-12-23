package decisions

import (
	"cmp"
	"iter"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/decisiontext"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

const (
	periodDays = 120 // two decisions this close in time are from the same period
	nearDays   = 45  // a draft and a written decision this close in time may be about the same change
)

// decisionPair is two decisions that may have something to do with each other.
type decisionPair struct {
	older, newer thinker.Note[kind.ADR]
}

// datedDecision is a decision with what can link it to another one.
type datedDecision struct {
	thinker.Note[kind.ADR]

	date   string
	day    time.Time
	hasDay bool // the date could be read

	modules, keywords, sources traits
}

// traits are sorted numbers of texts: every pair of decisions is compared, and numbers are quicker to compare.
type traits []int

// numbering gives each text a number of its own.
type numbering map[string]int

func (n numbering) of(texts iter.Seq[string]) traits {
	var numbers traits
	for text := range texts {
		number, known := n[text]
		if !known {
			number = len(n)
			n[text] = number
		}
		numbers = append(numbers, number)
	}
	slices.Sort(numbers)
	return numbers
}

func (t traits) overlap(other traits) bool {
	for i, j := 0, 0; i < len(t) && j < len(other); {
		switch cmp.Compare(t[i], other[j]) {
		case 0:
			return true
		case -1:
			i++
		default:
			j++
		}
	}
	return false
}

// decisionDate is the date of a decision, or the start of its validity when it states none.
func decisionDate(n thinker.Note[kind.ADR]) string {
	if n.Payload.Date != nil && *n.Payload.Date != "" {
		return *n.Payload.Date
	}
	return n.ValidFrom
}

func dated(n thinker.Note[kind.ADR], numbers numbering) datedDecision {
	d := datedDecision{
		Note: n, date: decisionDate(n), modules: numbers.of(slices.Values(modelrun.Modules(n.Note))),
		keywords: numbers.of(maps.Keys(decisiontext.Keywords(n.Payload.Title))), sources: numbers.of(slices.Values(n.Payload.Sources)),
	}
	day, err := isotime.Parse(textutil.Truncate(d.date, len("2006-01-02")))
	d.day, d.hasDay = day, err == nil
	return d
}

// decisionPairs returns up to limit pairs of decisions worth a question.
//
// Two decisions form a pair when they share a module, a keyword of the title or a cited source, or when a draft and a
// decision the team wrote are dated within nearDays of each other. A draft that names another decision in "continues"
// forms a pair with it that comes before all others. Pairs that share more of these come first. Of two that share as
// much the one from the same period does, so with many drafts the limit cuts the weakest. Then the older decisions
// come first.
func decisionPairs(decisions []thinker.Note[kind.ADR], limit int) []decisionPair {
	ordered := make([]datedDecision, len(decisions))
	numbers := make(numbering)
	for i, n := range decisions {
		ordered[i] = dated(n, numbers)
	}
	slices.SortFunc(ordered, func(a, b datedDecision) int {
		return cmp.Or(strings.Compare(a.date, b.date), strings.Compare(a.Payload.ADRID, b.Payload.ADRID), strings.Compare(a.ID, b.ID))
	})
	// The pairs grow with the square of the decisions, but few sorts of pairs exist. So each sort keeps its first pairs
	// only, and nothing has to be sorted.
	var bySort [maxShared + 1][2][]decisionPair
	for i := range ordered {
		older := &ordered[i]
		for j := i + 1; j < len(ordered); j++ {
			newer := &ordered[j]
			shared := older.shares(newer)
			if shared == 0 {
				continue
			}
			period := 0
			if days, known := older.daysTo(newer); !known || days > periodDays {
				period = 1
			}
			if found := &bySort[shared][period]; len(*found) < limit {
				*found = append(*found, decisionPair{older.Note, newer.Note})
			}
		}
	}
	var pairs []decisionPair
	for _, byPeriod := range slices.Backward(bySort[:]) {
		pairs = append(append(pairs, byPeriod[0]...), byPeriod[1]...)
	}
	return pairs[:max(0, min(limit, len(pairs)))]
}

const (
	continuesWeight = 3                   // more than most pairs share otherwise
	maxShared       = 4 + continuesWeight // a module, a keyword, a source, near in time, and one continues the other
)

// shares counts what two decisions have in common.
func (d *datedDecision) shares(newer *datedDecision) int {
	shared := 0
	for _, common := range []bool{
		d.modules.overlap(newer.modules), d.keywords.overlap(newer.keywords), d.sources.overlap(newer.sources), d.near(newer),
	} {
		if common {
			shared++
		}
	}
	// a draft that says it continues the other decision: this pair is always asked
	if continues(newer.Payload, d.Payload) || continues(d.Payload, newer.Payload) {
		shared += continuesWeight
	}
	return shared
}

func continues(draft, known kind.ADR) bool {
	return draft.Continues != nil && *draft.Continues == known.ADRID
}

// near reports whether one of the two is a written decision, the other one is not, and they are close in time.
func (d *datedDecision) near(newer *datedDecision) bool {
	if (d.Payload.Origin == kind.OriginDocumented) == (newer.Payload.Origin == kind.OriginDocumented) {
		return false
	}
	days, known := d.daysTo(newer)
	return known && days <= nearDays
}

func (d *datedDecision) daysTo(newer *datedDecision) (days int, known bool) {
	return int(newer.day.Sub(d.day) / (24 * time.Hour)), d.hasDay && newer.hasDay
}
