package evidence

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// CheckText checks a text of a view: it selects, it does not calculate, so its numbers and names must come from the
// notes it lists.
//
// Every number with two or more digits must occur, with the same value and the same unit, in the text of the listed
// notes: "42ms" in a note vouches for "42ms" and "42 ms", not for "42", "42s" or "42 seconds". A payload key that names
// a unit vouches for it too ("duration_seconds": 42 for "42 seconds"). A number that names a counted thing ("23 files")
// needs that thing next to the number in a note, or in the key of its field (docs/adr/0245). Changes follow
// CheckDirection, pull requests, commits and names in back-ticks follow Pack.CheckReferences.
//
// The notes of context, such as the question, vouch for all of this but for code: a citation of code needs a listed
// note even if the question mentions it.
func CheckText(text string, notes, context []*note.Note) string {
	all := slices.Concat(notes, context)
	if problem := checkNumbers([]rune(text), all); problem != "" {
		return problem
	}
	if problem := CheckDirection(text, all); problem != "" {
		return problem
	}
	if problem := NewPack(all).CheckReferences(text); problem != "" {
		return problem
	}
	return NewPack(notes).CheckCodeAndNames(text)
}

// measured is a number with its unit.
type measured struct {
	value float64
	unit  string
}

func checkNumbers(text []rune, notes []*note.Note) string {
	stated := slices.DeleteFunc(quantities(text), func(q Quantity) bool { return countDigits(q.Value) < 2 })
	if len(stated) == 0 {
		return ""
	}
	known := knownNumbers(notes)
	var things map[float64]map[string]bool
	for _, q := range stated {
		value := parse(q.Value)
		// a number without a sign may state the size of a negative value of a note ("fell by 0.12" for -0.12). A number
		// with a sign must have that sign in a note: "+$1,200" is not "-$1,200"
		signed := q.Value[0] == '+' || q.Value[0] == '-'
		if !known[measured{value, q.Unit}] && (signed || !known[measured{-value, q.Unit}]) {
			return fmt.Sprintf("states the number %s%s, which no listed note contains", q.Value, q.Unit)
		}
		if q.Unit != "" {
			continue
		}
		noun := nounAfter(text, q.End)
		if noun == "" {
			continue
		}
		if things == nil {
			things = countedThings(notes)
		}
		// a number that the notes hold only as other things: "23 files" for "23 commits". A number the notes hold
		// without a thing says nothing about it, so it passes
		if held := things[math.Abs(value)]; len(held) > 0 && !held[noun] {
			return fmt.Sprintf("states %s as %s, and the listed notes hold %s as %s", q.Value, noun, q.Value,
				strings.Join(slices.Sorted(maps.Keys(held)), ", "))
		}
	}
	return ""
}

func countDigits(text string) int {
	count := 0
	for _, r := range text {
		if unicode.IsDigit(r) {
			count++
		}
	}
	return count
}

// keyUnits are the units of measure that a payload key names at its end: "duration_seconds", "size_bytes".
var keyUnits = map[string]string{
	"ms": "ms", "seconds": "s", "secs": "s", "minutes": "min", "hours": "h", "days": "d", "weeks": "w", "months": "mo",
	"years": "y", "pct": "%", "percent": "%", "usd": "USD", "eur": "EUR", "bytes": "B",
}

func knownNumbers(notes []*note.Note) map[measured]bool {
	known := make(map[measured]bool)
	for _, n := range notes {
		for _, q := range Quantities(Text(n)) {
			known[measured{parse(q.Value), q.Unit}] = true
		}
		payload := fieldsOf(n)
		addKeyUnits(known, payload, "")
		value, isNumber := payload["value"].(float64)
		unit, hasUnit := payload["unit"].(string)
		if !isNumber || !hasUnit || payload["scope"] == "file_table" {
			continue
		}
		if unit != "%" {
			unit = unitName(unit)
		}
		if unit != "" {
			known[measured{value, unit}] = true
		}
	}
	return known
}

// addKeyUnits finds the numbers whose key names a unit of measure: "duration_seconds": 42 vouches for "42 seconds".
func addKeyUnits(known map[measured]bool, value any, key string) {
	switch value := value.(type) {
	case map[string]any:
		for name, inner := range value {
			addKeyUnits(known, inner, name)
		}
	case []any:
		for _, inner := range value {
			addKeyUnits(known, inner, key)
		}
	case float64:
		parts := strings.Split(strings.ToLower(key), "_")
		if unit := keyUnits[parts[len(parts)-1]]; unit != "" && len(parts) > 1 && !slices.ContainsFunc(parts, namesWindow) {
			known[measured{value, unit}] = true
		}
	}
}

// namesWindow finds a part of a key that makes it a window of time: "commits_last_30_days" counts commits, not days.
func namesWindow(part string) bool {
	switch part {
	case "per", "last", "since", "window", "in":
		return true
	}
	return part != "" && strings.Trim(part, "0123456789") == ""
}

// countedNouns are the counted things a number in a text may name: "23 files" (docs/adr/0245).
var countedNouns = func() map[string]bool {
	nouns := map[string]bool{"pr": true}
	for word := range counted {
		switch word {
		case "others", "times", "days", "weeks", "months", "years":
		default:
			nouns[stem(word)] = true
		}
	}
	return nouns
}()

// metricNouns are the counted things of a metric: "23" of repo.module_edges is 23 edges, not 23 modules.
var metricNouns = map[string]string{
	"fan_in": "module", "fan_out": "module", "loc": "line", "files": "file", "churn_12m": "commit", "modules": "module",
	"module_edges": "edge", "cross_module_refs": "reference", "cycle_count": "cycle", "file_cycle_count": "cycle",
}

var endsNoun = textutil.WordSet("and or but of in at to by from was were is are with")

var phraseEnd = regexp.MustCompile(`[.,;:!?()\n]`)

// nounName brings the names of one counted thing together. The stem of a word stands for its singular.
func nounName(word string) string {
	switch name := stem(word); name {
	case "dependency":
		return "edge"
	case "ref":
		return "reference"
	default:
		return name
	}
}

// nounAfter returns the counted thing that a number names: the last of the counted nouns in a row within the next three
// words, so the head of a compound ("680 module edges" counts edges, "23 recently changed files" files). "PRs" and
// "pull requests" are "pr". It is "" when a word such as "and" or "of" comes first ("23 of the files").
func nounAfter(text []rune, end int) string {
	if end >= len(text) || text[end] != ' ' && text[end] != '\u00a0' {
		return ""
	}
	phrase := string(text[end:min(end+60, len(text))])
	words := latinWord.FindAllString(strings.ToLower(phraseEnd.Split(phrase, 2)[0]), 4)
	found := ""
	for i, word := range words[:min(3, len(words))] {
		switch {
		case endsNoun[word]:
			return found
		case word == "pull" && strings.HasPrefix(at(words, i+1), "request"):
			return "pr"
		case countedNouns[stem(word)]:
			found = nounName(word)
		case found != "":
			return found // the compound ends: "23 files changed"
		}
	}
	return found
}

// lastNoun returns the counted thing the name of a field or a metric ends with: "file_edges" counts edges.
func lastNoun(name string) string {
	for _, token := range slices.Backward(tokens(name)) {
		if countedNouns[token] {
			return nounName(token)
		}
	}
	return ""
}

func nounOfMetric(metric string) string {
	name := metric[strings.LastIndexByte(metric, '.')+1:]
	if noun := metricNouns[name]; noun != "" {
		return noun
	}
	return lastNoun(name)
}

var keyedNumber = compile(`^([\w.]+):[-+]?[\d.]+\z`)

// countedThings returns, for every number of the notes, the counted things it is written with: the noun right after
// it, the last noun of the key of its field ("commits": 23), the unit and the metric of a metric.value note, and the
// metric of the values before and after of a drift item.
func countedThings(notes []*note.Note) map[float64]map[string]bool {
	things := make(map[float64]map[string]bool)
	add := func(value float64, noun string) {
		value = math.Abs(value)
		if noun == "" {
			return
		}
		if things[value] == nil {
			things[value] = make(map[string]bool)
		}
		things[value][noun] = true
	}
	for _, n := range notes {
		text := []rune(Text(n))
		for _, q := range quantities(text) {
			value := parse(q.Value)
			add(value, nounAfter(text, q.End))
			if m, keyed := keyedNumber.find(lineAt(text, q.End), 0); keyed {
				add(value, lastNoun(m.group(1)))
			}
		}
		payload := fieldsOf(n)
		measures := measuresOf(payload)
		metric := nounOfMetric(metricOf(payload, measures))
		if value, isNumber := payload["value"].(float64); isNumber && payload["scope"] != "file_table" {
			noun := metric
			if unit := stringOf(payload["unit"]); countedNouns[stem(unit)] {
				noun = nounName(unit)
			}
			add(value, noun)
		}
		for _, kept := range beforeAfter(measures) {
			add(kept.before, metric)
			add(kept.after, metric)
		}
	}
	return things
}

// lineAt returns the line around a position.
func lineAt(text []rune, position int) []rune {
	start, end := position, position
	for start > 0 && text[start-1] != '\n' {
		start--
	}
	for end < len(text) && text[end] != '\n' {
		end++
	}
	return text[start:end]
}
