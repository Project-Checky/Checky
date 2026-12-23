package syntax

import "strings"

// slashReader decides whether a "/" in TypeScript divides or starts a regular expression. That depends on the tokens
// before it.
type slashReader struct {
	previous, beforePrevious string

	afterControl bool   // previous is the ")" of "if (...)"
	closedBlock  bool   // previous is a "}" that closed a block of statements
	parentheses  []bool // for every open "(": it belongs to if, while, for or with
	braces       []bool // for every open "{": it opened a block of statements
}

// tokens after which an expression starts, so a "/" there starts a regular expression
var expressionFollows = wordSet("( [ { , ; : ? = ! ~ + - * / % & | ^ < > => == === != !== <= >= && || ?? ** << >> >>> ... " +
	"+= -= *= /= %= **= &= |= ^= <<= >>= >>>= &&= ||= ??=")

var (
	expressionFollowsWord = wordSet("return throw case yield await delete void typeof new in of instanceof else do default")
	controlHeads          = wordSet("if while for with")
	blockFollowsWord      = wordSet("else do try finally")
	memberAccess          = wordSet(". ?.")
)

type set map[string]bool

func wordSet(words string) set {
	s := make(set)
	for word := range strings.FieldsSeq(words) {
		s[word] = true
	}
	return s
}

// startsRegex reports whether a "/" after the tokens read so far starts a regular expression.
func (s *slashReader) startsRegex() bool {
	if s.previous == "}" {
		return s.closedBlock // "{a: 1} / 2 / 3" divides
	}
	return s.afterControl || s.previous == "" || expressionFollows[s.previous] ||
		(expressionFollowsWord[s.previous] && !memberAccess[s.beforePrevious])
}

// read takes the next token.
func (s *slashReader) read(word string) {
	s.closedBlock, s.afterControl = false, false
	switch word {
	case "{":
		s.braces = append(s.braces, s.opensBlock())
	case "}":
		s.closedBlock = true // code that does not balance: a block
		if last := len(s.braces) - 1; last >= 0 {
			s.closedBlock = s.braces[last]
			s.braces = s.braces[:last]
		}
	case "(":
		s.parentheses = append(s.parentheses, controlHeads[s.previous] && !memberAccess[s.beforePrevious])
	case ")":
		if last := len(s.parentheses) - 1; last >= 0 {
			s.afterControl = s.parentheses[last]
			s.parentheses = s.parentheses[:last]
		}
	}
	s.beforePrevious, s.previous = s.previous, word
}

// opensBlock reports whether a "{" after the previous token opens a block of statements, not an object literal or a JSX
// expression. It follows the rule braceIsBlock of the acorn tokenizer, see docs/adr/0246.
func (s *slashReader) opensBlock() bool {
	switch s.previous {
	case "", ")", ";", "}", "=>":
		return true
	case "{", ":": // a label or a case inside a block; a property value inside an object
		return len(s.braces) > 0 && s.braces[len(s.braces)-1]
	}
	if blockFollowsWord[s.previous] {
		return true
	}
	if expressionFollows[s.previous] || expressionFollowsWord[s.previous] {
		return false // "= {", "({", "return {": an object literal
	}
	return true // a name: the body of a class, an interface, an enum, a namespace
}
