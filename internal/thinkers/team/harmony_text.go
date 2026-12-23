package team

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// fixed writes a value half away from zero on its exact binary value, like toFixed of JavaScript, so the port in
// dashboard/scripts/harmonyThemes.mjs writes the same digits.
func fixed(value float64, digits int) string {
	return new(big.Rat).SetFloat64(value).FloatString(digits)
}

// minutesText writes a duration. The unit follows the rounded figure, so 59.6 minutes reads "1.0 h" and not "60 min".
func minutesText(minutes float64) string {
	if text := fixed(minutes, 0); below(text, 60) {
		return text + " min"
	}
	if text := fixed(minutes/60, 1); below(text, 48) {
		return text + " h"
	}
	return fixed(minutes/1440, 1) + " d"
}

func below(text string, limit float64) bool {
	value, err := strconv.ParseFloat(text, 64)
	return err == nil && value < limit
}

// formatValues writes the values of one signal for one sentence, with one precision: "0.4%" and "1.2%".
func formatValues(id string, values ...float64) []string {
	return formatEach(values, formatterOf(ledger.signal(id).Unit, values))
}

func formatEach(values []float64, format func(float64) string) []string {
	texts := make([]string, len(values))
	for i, value := range values {
		texts[i] = format(value)
	}
	return texts
}

func formatterOf(unit string, values []float64) func(float64) string {
	whole, small, top := true, false, 0.0
	for _, value := range values {
		whole = whole && value == math.Trunc(value)
		small = small || value != 0 && math.Abs(value)*100 < 1
		top = max(top, math.Abs(value))
	}
	digits := 1
	switch {
	case unit == "minutes":
		return minutesText
	case unit == "share":
		if !small {
			digits = 0
		}
		return func(value float64) string { return fixed(value*100, digits) + "%" }
	case whole:
		digits = 0
	case top < 10:
		digits = 2
	}
	return func(value float64) string { return fixed(value, digits) }
}

func formatValue(id string, value float64) string { return formatValues(id, value)[0] }

func numberWord(n int) string {
	words := []string{"no", "one", "two", "three", "four", "five", "six"}
	if n < len(words) {
		return words[n]
	}
	return strconv.Itoa(n)
}

func countWord(n int, singular, plural string) string {
	return numberWord(n) + " " + textutil.Plural(n, singular, plural)
}

func joinClauses(parts []string) string {
	if len(parts) <= 2 {
		return strings.Join(parts, ", and ")
	}
	last := len(parts) - 1
	return strings.Join(parts[:last], ", ") + ", and " + parts[last]
}

// sentence starts a text with a capital letter and ends it with a period.
func sentence(text string) string {
	first, size := utf8.DecodeRuneInString(text)
	if size > 0 {
		text = string(unicode.ToUpper(first)) + text[size:]
	}
	if strings.HasSuffix(text, ".") {
		return text
	}
	return text + "."
}

// movement is what a signal did against its baseline.
type movement struct {
	way           string   // one of the kind.Movement constants, "" for not enough data
	baseline, now *float64 // nil when not stated
}

// movements are the signals of a note by id. A missing one has not enough data.
type movements map[string]movement

func (m movements) way(id string) string {
	if way := m[id].way; way != "" {
		return way
	}
	return kind.MovementNotEnoughData
}

// known returns those of the signals that can be compared with earlier quarters.
func (m movements) known(ids []string) []string {
	var found []string
	for _, id := range ids {
		if m.way(id) != kind.MovementNotEnoughData {
			found = append(found, id)
		}
	}
	return found
}

func (m movements) that(way string, ids []string) []string {
	var found []string
	for _, id := range ids {
		if m.way(id) == way {
			found = append(found, id)
		}
	}
	return found
}

// step says what one signal did: "the median time to merge fell from 19.0 h to 10.7 h".
func (m movements) step(id string) string {
	noun, move := ledger.signal(id).Noun, m[id]
	var verb string
	switch m.way(id) {
	case kind.MovementUp:
		verb = "rose"
	case kind.MovementDown:
		verb = "fell"
	case kind.MovementLevel:
		if move.now != nil {
			return noun + " held level at " + formatValue(id, *move.now)
		}
		return noun + " held level"
	default:
		return noun + " has no comparison"
	}
	if move.baseline == nil || move.now == nil {
		return noun + " " + verb
	}
	values := formatValues(id, *move.baseline, *move.now)
	return fmt.Sprintf("%s %s from %s to %s", noun, verb, values[0], values[1])
}

// steps says what the first limit signals did, and counts the rest by what they point to.
func (m movements) steps(ids []string, limit int, pointTo string) string {
	var parts []string
	for _, id := range ids[:min(limit, len(ids))] {
		parts = append(parts, m.step(id))
	}
	if more := len(ids) - limit; more > 0 {
		parts = append(parts, alsoPointing(more, pointTo))
	}
	return joinClauses(parts)
}

func alsoPointing(n int, to string) string {
	return fmt.Sprintf("%s also %s to %s", countWord(n, "more signal", "more signals"), textutil.Plural(n, "points", "point"), to)
}

// rest says what the signals that did not move did: level only where they are level, and plainly when they cannot say.
func (m movements) rest(ids []string) string {
	level, open := len(m.that(kind.MovementLevel, ids)), len(ids)-len(m.known(ids))
	has := textutil.Plural(open, "has", "have")
	others := func(n int) string { return countWord(n, "other signal", "other signals") }
	switch {
	case level > 0 && open > 0:
		return fmt.Sprintf("%s held level and %s %s no comparison yet", others(level), numberWord(open), has)
	case level > 0:
		return others(level) + " held level"
	case open > 0:
		return fmt.Sprintf("%s %s no comparison yet", others(open), has)
	}
	return ""
}

// held says that no signal moved.
func (m movements) held(ids []string, what string) string {
	level, open := len(m.that(kind.MovementLevel, ids)), len(ids)-len(m.known(ids))
	if open == 0 {
		return fmt.Sprintf("Each of the %s %s held level with the quarters before", numberWord(len(ids)), what)
	}
	return fmt.Sprintf("%s of the %s %s held level with the quarters before, and %s %s no comparison yet",
		textutil.Capitalize(numberWord(level)), numberWord(len(ids)), what, numberWord(open), textutil.Plural(open, "has", "have"))
}
