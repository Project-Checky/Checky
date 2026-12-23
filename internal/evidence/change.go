package evidence

import (
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// change is a change that a note records.
type change struct {
	value    float64 // NaN when the two values have different units
	unit     string
	metric   metricWords // no groups: the note names no metric
	subjects map[string]bool
	words    map[string]bool // of the measurement: its sentence, or the key of a pair ("commits" of "commits_before")
	pair     *pair           // the values before and after, when the note has them
	keyed    bool            // the pair stands under keys that name its measurement ("commits_before")
	edge     *edge           // the dependency a drift item measures
}

// pair is a value before and after a change.
type pair struct {
	before, after         float64
	unitBefore, unitAfter string
}

func (p pair) difference() float64 {
	if p.unitBefore != p.unitAfter {
		return math.NaN()
	}
	return p.after - p.before
}

const approximately = `(?:about\s+|around\s+|roughly\s+|nearly\s+|almost\s+)?`

const (
	rising  = `increas(?:e|ed|es|ing)|rose|ris(?:e|es|en|ing)|grew|grow(?:s|n|ing)?|climb(?:ed|s)?|gain(?:ed|s)?|up|higher`
	falling = `decreas(?:e|ed|es|ing)|fell|fall(?:s|en|ing)?|drop(?:ped|s)?|shrank|shrink(?:s)?|declin(?:e|ed|es)|` +
		`reduc(?:e|ed|es)|lost|down|lower`
)

var (
	fromBefore = compile(`\bfrom\s+`+approximately+`$`, ignoreCase)
	// between the two values only a unit word and "to": a sign or a currency belongs to the second one
	toBetween = compile(`^\s*(?:[A-Za-z%]+\s+)?to\s+\z`)
	// "rose from 32 to 20": a verb of change directly before "from"
	changeVerb = compile(`\b(?:(`+rising+`)|(`+falling+`|cut)|went|moved|changed|shifted|goes|go|grown)\s+(?:\w+ly\s+)?$`, ignoreCase)
)

// direction is what the verb before "from A to B" says.
type direction int

const (
	noVerb    direction = iota // "from 2025 to 2026" may be a period
	undecided                  // "went" and the like
	rise
	fall
)

func (d direction) String() string {
	if d == rise {
		return "rise"
	}
	return "fall"
}

// transition is a "from A to B" of a text.
type transition struct {
	position  int
	direction direction
	pair
}

func transitions(text []rune) []transition {
	var found []transition
	numbers := quantities(text)
	for i := 1; i < len(numbers); i++ {
		a, b := numbers[i-1], numbers[i]
		windowStart := max(0, a.Start-30)
		before, isFrom := fromBefore.find(text[windowStart:a.Start], 0)
		if !isFrom || !toBetween.matches(string(text[a.End:b.Start])) {
			continue
		}
		at := windowStart + before.start()
		t := transition{position: at, pair: pair{before: parse(a.Value), after: parse(b.Value), unitBefore: a.Unit, unitAfter: b.Unit}}
		verbStart := max(0, at-30)
		if verb, said := changeVerb.find(text[verbStart:at], 0); said {
			t.position = verbStart + verb.start()
			switch {
			case verb.has(1):
				t.direction = rise
			case verb.has(2):
				t.direction = fall
			default:
				t.direction = undecided
			}
		}
		found = append(found, t)
	}
	return found
}

func parse(number string) float64 {
	value, _ := strconv.ParseFloat(asciiDigits(number), 64) // the pattern lets only digits, a sign and a point through
	return value
}

// genericKeys name no measurement: "weight_before" is about what the summary of the note names.
var genericKeys = textutil.WordSet("weight value count score share level size total amount")

// keyedPair is a pair of a payload with the words of its key: none for "before" and "after", "weight" for
// "weight_before" and "weight_after".
type keyedPair struct {
	key           string
	before, after float64
}

func beforeAfter(holder map[string]any) []keyedPair {
	var found []keyedPair
	for _, key := range slices.Sorted(maps.Keys(holder)) {
		before, isNumber := holder[key].(float64)
		parts := strings.Split(key, "_")
		if !isNumber || !slices.Contains(parts, "before") {
			continue
		}
		partner := slices.Clone(parts)
		for i := range partner {
			if partner[i] == "before" {
				partner[i] = "after"
			}
		}
		if after, isNumber := holder[strings.Join(partner, "_")].(float64); isNumber {
			words := slices.DeleteFunc(parts, func(part string) bool { return part == "before" })
			found = append(found, keyedPair{key: strings.Join(words, " "), before: before, after: after})
		}
	}
	return found
}

// deltaLine is a change that a note recorded with its direction: the payload field "delta", as Text writes it.
var deltaLine = compile(`(?:^|(?<=\n))\w*delta\w*:(-?\d+(?:\.\d+)?)(?:$|(?=\n))`, ignoreCase)

var sentenceEnd = compile(`(?<=[.;!?])\s+|\n`)

// changesOf returns every recorded change of a note. A note that names its metric (payload "metric", also inside
// "measures") binds the changes of its own measurement to that metric and its subjects. A pair under keys of their own
// ("commits_before") belongs to the words of its key, and a quantity with a sign or a change from A to B in a sentence
// to the words of that sentence.
func changesOf(n *note.Note) []change {
	payload := fieldsOf(n)
	measures := measuresOf(payload)
	text := []rune(Text(n))
	base := change{metric: wordsOfMetric(metricOf(payload, measures)), subjects: make(map[string]bool)}
	for _, s := range n.Subjects {
		base.subjects[strings.ToLower(s.Ref)] = true
	}
	found := payloadChanges(n, payload, measures, base)
	for _, sentence := range split(text, sentenceEnd) {
		found = append(found, sentenceChanges(sentence, base)...)
	}
	if deltas := deltaLine.all(text); len(deltas) > 0 {
		words := contentWords(string(text))
		for _, m := range deltas {
			c := base
			c.value, c.words = parse(m.group(1)), words
			found = append(found, c)
		}
	}
	src, isEdge := measures["src"].(string)
	dst, hasEnd := measures["dst"].(string)
	if isEdge && hasEnd {
		for i := range found {
			found[i].edge = &edge{src: strings.ToLower(src), dst: strings.ToLower(dst)}
		}
	}
	return found
}

func measuresOf(payload map[string]any) map[string]any {
	measures, _ := payload["measures"].(map[string]any)
	return measures
}

func metricOf(payload, measures map[string]any) string {
	if metric := stringOf(payload["metric"]); metric != "" {
		return metric
	}
	return stringOf(measures["metric"])
}

func payloadChanges(n *note.Note, payload, measures map[string]any, base change) []change {
	unit := unitName(stringOf(payload["unit"]))
	// a dependency that a drift item adds or removes has no value on the other side: it is 0 there
	held, missing := "", ""
	switch payload["type"] {
	case "edge_removed":
		held, missing = "weight_before", "weight_after"
	case "new_usage":
		held, missing = "weight_after", "weight_before"
	}
	if _, stated := measures[missing]; !stated && measures[held] != nil {
		measures = maps.Clone(measures)
		measures[missing] = 0.0
	}
	var found []change
	for _, holder := range []map[string]any{payload, measures} {
		for _, kept := range beforeAfter(holder) {
			c := base
			if kept.key != "" {
				c.metric = metricWords{} // only "before" and "after" are the measurement of the metric of the note
			}
			c.pair = &pair{before: kept.before, after: kept.after, unitBefore: unit, unitAfter: unit}
			c.value, c.unit = c.pair.difference(), unit
			c.words = contentWords(kept.key)
			for word := range c.words {
				c.keyed = c.keyed || !genericKeys[word]
			}
			if !c.keyed {
				c.words = contentWords(kept.key + " " + n.Summary)
			}
			found = append(found, c)
		}
	}
	return found
}

func sentenceChanges(sentence []rune, base change) []change {
	var found []change
	base.words = contentWords(string(sentence))
	for _, q := range quantities(sentence) {
		if q.Value[0] == '+' || q.Value[0] == '-' {
			c := base
			c.value, c.unit = parse(q.Value), q.Unit
			found = append(found, c)
		}
	}
	for _, t := range transitions(sentence) {
		if t.direction == noVerb {
			continue // "lines from 120 to 134" is a range
		}
		c := base
		c.pair = &t.pair
		c.value, c.unit = t.difference(), t.unitBefore
		found = append(found, c)
	}
	return found
}

func split(text []rune, at pattern) [][]rune {
	var parts [][]rune
	from := 0
	for _, m := range at.all(text) {
		parts = append(parts, text[from:m.start()])
		from = m.end()
	}
	return append(parts, text[from:])
}

var decimalPlaces = regexp.MustCompile(`from\s+\S*?([-+]?\d[\d,]*(?:\.(\d+))?)\S*\s+(?:[A-Za-z%]+\s+)?to\s+\D{0,4}\d[\d,]*(?:\.(\d+))?`)

// decimals returns the decimal places of the two values of the "from A to B" at the start of text.
func decimals(text []rune) (first, last int) {
	found := decimalPlaces.FindStringSubmatch(string(text))
	if found == nil {
		return 6, 6
	}
	return len(found[2]), len(found[3])
}
