package evidence

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/dlclark/regexp2"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// stopWords are the words of a clause that name no measure.
var stopWords = textutil.WordSet(`the a an of in at on for to from between and or its their this that these those number count
	total amount it they there which while since by with as has have had overall repo repository so then also both all is
	was were are been be here now over time period head snapshot saw we our you your much many some who what where how
	measured value however though still only just even sharply slightly strongly clearly`)

var prepositions = textutil.WordSet("of between in at for from across inside within among into")

// genericScope are the words that say where without naming a unit: "module edges", "production code".
var genericScope = textutil.WordSet("module repo repository code production project system app application whole codebase file line class package")

// metricWords are the words that name a metric. Each group is one word the text must use.
type metricWords struct {
	groups [][]string // each sorted
}

func groupsOf(groups ...string) metricWords {
	var m metricWords
	for _, group := range groups {
		m.groups = append(m.groups, slices.Sorted(strings.FieldsSeq(group)))
	}
	return m
}

func (m metricWords) equal(other metricWords) bool {
	return slices.EqualFunc(m.groups, other.groups, slices.Equal[[]string])
}

func (m metricWords) namedBy(words map[string]bool) bool {
	for _, group := range m.groups {
		if !slices.ContainsFunc(group, func(word string) bool { return words[word] }) {
			return false
		}
	}
	return true
}

func (m metricWords) contains(word string) bool {
	return slices.ContainsFunc(m.groups, func(group []string) bool { return slices.Contains(group, word) })
}

// metricNames are the metrics of a metric.value note by the name after the scope. A metric that is not listed needs
// every word of its name.
var metricNames = map[string]metricWords{
	"fan_in":            groupsOf("fanin incoming dependent"),
	"fan_out":           groupsOf("fanout outgoing"),
	"instability":       groupsOf("instability unstable stability"),
	"loc":               groupsOf("loc line code codebase"),
	"files":             groupsOf("file"),
	"in_cycle":          groupsOf("cycle"),
	"complexity":        groupsOf("complexity decision"),
	"churn_12m":         groupsOf("churn"),
	"modules":           groupsOf("module"),
	"module_edges":      groupsOf("edge dependency"),
	"cross_module_refs": groupsOf("reference ref import coupling"),
	"cycle_count":       groupsOf("cycle"),
	"file_cycle_count":  groupsOf("file", "cycle"),
	"resolution_rate":   groupsOf("resolution"),
}

func wordsOfMetric(metric string) metricWords {
	if metric == "" {
		return metricWords{}
	}
	name := metric[strings.LastIndexByte(metric, '.')+1:]
	if known, found := metricNames[name]; found {
		return known
	}
	return groupsOf(slices.Sorted(maps.Keys(contentWords(name)))...)
}

// stem brings a word to one form: "Dependencies" and "dependency" are the same.
func stem(word string) string {
	word = strings.ToLower(word)
	switch {
	case word == "prs":
		return "pr"
	case strings.HasSuffix(word, "ies") && len(word) > 4:
		return strings.TrimSuffix(word, "ies") + "y"
	case strings.HasSuffix(word, "sses"), strings.HasSuffix(word, "xes"):
		return word[:len(word)-2]
	case strings.HasSuffix(word, "s") && !strings.HasSuffix(word, "ss") && len(word) > 3:
		return word[:len(word)-1]
	}
	return word
}

var fanSpelling = regexp.MustCompile(`(?i)\bfan[-_ ]?(in|out)\b`)

// tokens returns the words of a text in one form: "fan-in", "fan in" and "fan_in" are "fanin", "Module edges" are
// "module" and "edge".
func tokens(text string) []string {
	text = strings.ReplaceAll(fanSpelling.ReplaceAllString(text, "fan${1}"), "_", " ")
	words := latinWord.FindAllString(text, -1)
	for i := range words {
		words[i] = stem(words[i])
	}
	return words
}

// contentWords returns the words of a text that may name a measure.
func contentWords(text string) map[string]bool {
	return contentOf(tokens(text))
}

func contentOf(tokens []string) map[string]bool {
	words := make(map[string]bool)
	for _, word := range tokens {
		if !stopWords[word] && len(word) > 1 {
			words[word] = true
		}
	}
	return words
}

// measure is what a statement of change is about, as its clause names it.
type measure struct {
	words  map[string]bool
	tokens []string // in order
	head   int      // how many tokens come before the first preposition
	clause string   // in lower case
}

var nounClause = compile(`\G\S*\s+(?:in|of)\s+([^.;:!?,]*)`)

// clauseStarts begin a new clause. "Between 2026-04 and pre-13013" does not.
var clauseStarts = []string{
	". ", ";", ": ", "!", "?", "\n", " while ", " but ", ", and ", " and its ", " and the ", " and their ", " and his ", " and her ",
}

// measureBefore reads the clause before a statement: "Module edges rose by 14".
func measureBefore(text []rune, start int) measure {
	before := string(text[:start])
	cut := -1
	for _, sign := range clauseStarts {
		cut = max(cut, strings.LastIndex(before, sign))
	}
	return newMeasure(before[cut+1:])
}

// measureAfter reads the words behind the number: "a rise of 14 in module edges".
func measureAfter(text []rune, end int) measure {
	m, found := nounClause.find(text, end)
	if !found {
		return newMeasure("")
	}
	return newMeasure(m.group(1))
}

func newMeasure(clause string) measure {
	m := measure{tokens: tokens(clause), clause: strings.ToLower(clause)}
	m.words = contentOf(m.tokens)
	m.head = len(m.tokens)
	for i, token := range m.tokens {
		if i > 0 && prepositions[token] {
			m.head = i
			break
		}
	}
	return m
}

// metric returns the metric of Checky the clause names, if any: of the metrics whose groups all have a word of the
// clause, the one whose word stands last in the head part, then the one with more groups ("File cycles" is
// file_cycle_count, not cycle_count; "Module edges" is module_edges, not modules).
func (m measure) metric(words map[string]bool) (metricWords, bool) {
	type candidate struct {
		name  string
		words metricWords
		place int
	}
	var named, fan []candidate
	for name, metric := range metricNames {
		if !metric.namedBy(words) {
			continue
		}
		c := candidate{name: name, words: metric, place: -1}
		for i, token := range m.tokens {
			if !metric.contains(token) {
				continue
			}
			place := i
			if i < m.head {
				place += len(m.tokens)
			}
			c.place = max(c.place, place)
		}
		named = append(named, c)
		if name == "fan_in" || name == "fan_out" {
			fan = append(fan, c)
		}
	}
	if len(fan) > 0 {
		named = fan // "outgoing dependencies" are the fan-out of a module, not the module edges of the repository
	}
	if len(named) == 0 {
		return metricWords{}, false
	}
	best := slices.MaxFunc(named, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(a.place, b.place), cmp.Compare(len(a.words.groups), len(b.words.groups)), cmp.Compare(a.name, b.name))
	})
	return best.words, true
}

var (
	frameLabel   = compile(`\b[\w]+-\d[\w.-]*|\b\d[\w.:-]*`)
	fanBeforeEnd = regexp.MustCompile(`\bfan[-_ ](in|out)\b`)
	hyphenated   = compile(`(?<![\w-])([a-z][a-z0-9]*(?:-[a-z0-9]+)+)(?![\w-])`)
	ofName       = compile(`\bof\s+(?:the\s+)?([a-z][\w-]*)`)
	ownerName    = compile(`\b([a-z][\w-]*)'s\b`) // "lecture's"
)

// scope returns the modules and other units the clause names, in the order they stand: the names of modules of the
// notes, as whole names, every name with a hyphen ("client-shared"), and the word after "of" that names no measure
// ("Fan-in of lecture"). Frame labels ("pre-13013", "2026-04") are no names.
func (m measure) scope(modules map[string]bool) []string {
	plain := string(frameLabel.replace([]rune(m.clause), func(match) string { return " " }))
	text := []rune(fanBeforeEnd.ReplaceAllString(plain, "fan${1}"))
	type name struct {
		position int
		text     string
	}
	var found []name
	add := func(p pattern) {
		for _, m := range p.all(text) {
			found = append(found, name{m.startOf(1), m.group(1)})
		}
	}
	for module := range modules {
		add(compile(`(?<![\w-])(` + regexp2.Escape(module) + `)(?![\w-])`))
	}
	add(hyphenated)
	known := len(found)
	add(ofName)
	add(ownerName)
	unmeasured := slices.DeleteFunc(found[known:], func(n name) bool { return namesNoUnit(stem(n.text)) })
	found = found[:known+len(unmeasured)]
	slices.SortFunc(found, func(a, b name) int {
		return cmp.Or(cmp.Compare(a.position, b.position), cmp.Compare(a.text, b.text))
	})
	var names []string
	for _, n := range found {
		if !slices.Contains(names, n.text) {
			names = append(names, n.text)
		}
	}
	return names
}

// namesNoUnit reports whether a word behind "of" names a measure or says only where.
func namesNoUnit(word string) bool {
	if stopWords[word] || genericScope[word] {
		return true
	}
	for _, metric := range metricNames {
		if metric.contains(word) {
			return true
		}
	}
	return false
}

// edge is a dependency from one module to another.
type edge struct{ src, dst string }

var (
	fromTo = compile(`\bfrom\s+([a-z][\w-]*)\s+to\s+([a-z][\w-]*)`)
	toFrom = compile(`\bto\s+([a-z][\w-]*)\s+from\s+([a-z][\w-]*)`)
)

// statedEdge returns the dependency a clause states with "from" and "to", in either order.
func statedEdge(clause string) (edge, bool) {
	text := []rune(clause)
	if m, found := fromTo.find(text, 0); found {
		return edge{src: m.group(1), dst: m.group(2)}, true
	}
	if m, found := toFrom.find(text, 0); found {
		return edge{src: m.group(2), dst: m.group(1)}, true
	}
	return edge{}, false
}
