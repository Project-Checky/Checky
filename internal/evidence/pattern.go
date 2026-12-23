package evidence

import (
	"strings"

	"github.com/dlclark/regexp2"
)

// pattern is a regular expression over the characters of a text. The checks need a look at what stands before a
// match ("no letter before it"), which package regexp cannot express, and positions in characters.
type pattern struct {
	re *regexp2.Regexp
}

// wordClass is what \w means here: every letter and digit of Unicode and the underscore. regexp2 leaves out some.
const wordClass = `\p{L}\p{N}_`

// compile reads an expression in which \w stands for wordClass and \d for every decimal digit of
// Unicode.
func compile(expr string, options ...regexp2.RegexOptions) pattern {
	var all regexp2.RegexOptions
	for _, option := range options {
		all |= option
	}
	return pattern{re: regexp2.MustCompile(expandClasses(expr), all)}
}

const ignoreCase = regexp2.IgnoreCase

func expandClasses(expr string) string {
	var out strings.Builder
	inClass := false
	for i := 0; i < len(expr); i++ {
		class := ""
		switch c := expr[i]; {
		case c == '[' && !inClass:
			inClass = true
		case c == ']':
			inClass = false
		case c != '\\' || i+1 == len(expr):
		case expr[i+1] == 'w':
			class = wordClass
		case expr[i+1] == 'd':
			class = `\p{Nd}`
		default: // an escaped sign, which may be a bracket
			out.WriteByte(c)
			i++
		}
		switch {
		case class == "":
			out.WriteByte(expr[i])
			continue
		case inClass:
			out.WriteString(class)
		default:
			out.WriteString("[" + class + "]")
		}
		i++
	}
	return out.String()
}

// match is one place where a pattern matches. Group 0 is the whole match.
type match struct {
	text []rune
	*regexp2.Match
}

func (m match) start() int { return m.Index }
func (m match) end() int   { return m.Index + m.Length }

// has reports whether a group took part in the match.
func (m match) has(group int) bool {
	g := m.GroupByNumber(group)
	return g != nil && len(g.Captures) > 0
}

func (m match) startOf(group int) int { return m.GroupByNumber(group).Index }

func (m match) endOf(group int) int {
	g := m.GroupByNumber(group)
	return g.Index + g.Length
}

// group returns the text of a group, empty when it took no part.
func (m match) group(group int) string {
	if !m.has(group) {
		return ""
	}
	return string(m.text[m.startOf(group):m.endOf(group)])
}

func (m match) whole() string { return m.group(0) }

// find returns the first match at or after a position. With \G at its start the pattern matches only right there.
func (p pattern) find(text []rune, from int) (match, bool) {
	if from > len(text) {
		return match{}, false
	}
	found, err := p.re.FindRunesMatchStartingAt(text, from)
	// the only error is a time limit, and no pattern has one
	return match{text: text, Match: found}, err == nil && found != nil
}

func (p pattern) matches(text string) bool {
	_, found := p.find([]rune(text), 0)
	return found
}

// all returns every match, in order, without overlaps.
func (p pattern) all(text []rune) []match {
	var out []match
	for m, found := p.find(text, 0); found; {
		out = append(out, m)
		next, err := p.re.FindNextMatch(m.Match)
		m, found = match{text: text, Match: next}, err == nil && next != nil
	}
	return out
}

// replace puts the result of with in place of every match.
func (p pattern) replace(text []rune, with func(match) string) []rune {
	var out []rune
	from := 0
	for _, m := range p.all(text) {
		out = append(out, text[from:m.start()]...)
		out = append(out, []rune(with(m))...)
		from = m.end()
	}
	return append(out, text[from:]...)
}
