package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The repo files hold two kinds of pattern. One with "**" or a {name} is a path pattern: "*" stays inside one
// folder, and "?" and "[" stand for themselves. Any other one is a shell pattern over the whole path, where "*"
// also crosses folders.

func compileGlob(pattern string) (*regexp.Regexp, error) {
	if !strings.Contains(pattern, "**") && !strings.Contains(pattern, "{") {
		return regexp.Compile(shellExpr(pattern))
	}
	compiled, err := compilePath(pattern)
	return compiled.expr, err
}

// pathPattern is a compiled path pattern. Capture i of the expression is the path segment named captures[i].
type pathPattern struct {
	expr     *regexp.Regexp
	captures []string
}

var pathToken = regexp.MustCompile(`\{([\pL\pN_]+)\}|\*\*/|\*\*|\*`)

func compilePath(pattern string) (pathPattern, error) {
	var out pathPattern
	var expr strings.Builder
	expr.WriteString(`^`)
	rest := 0
	for _, at := range pathToken.FindAllStringSubmatchIndex(pattern, -1) {
		expr.WriteString(regexp.QuoteMeta(pattern[rest:at[0]]))
		rest = at[1]
		switch pattern[at[0]:at[1]] {
		case "**/":
			expr.WriteString(`(?:.*/)?`)
		case "**":
			expr.WriteString(`.*`)
		case "*":
			expr.WriteString(`[^/]*`)
		default:
			name := pattern[at[2]:at[3]]
			if slices.Contains(out.captures, name) {
				return out, fmt.Errorf("pattern %q names {%s} twice", pattern, name)
			}
			out.captures = append(out.captures, name)
			expr.WriteString(`([^/]+)`)
		}
	}
	expr.WriteString(regexp.QuoteMeta(pattern[rest:]))
	expr.WriteString(`\n?\z`) // a file name may end with a line feed, which "." does not match
	compiled, err := regexp.Compile(expr.String())
	if err != nil {
		return out, fmt.Errorf("pattern %q: %w", pattern, err)
	}
	out.expr = compiled
	return out, nil
}

// shellExpr translates a shell pattern: "*" and "?" match any text and any character, [abc], [a-z] and [!abc] one
// character of a set. A bracket that is not closed stands for itself.
func shellExpr(pattern string) string {
	var expr strings.Builder
	expr.WriteString(`(?s)^`)
	runes := []rune(pattern)
	for i := 0; i < len(runes); i++ {
		switch runes[i] {
		case '*':
			expr.WriteString(`.*`)
		case '?':
			expr.WriteString(`.`)
		case '[':
			end := setEnd(runes, i+1)
			if end < 0 {
				expr.WriteString(`\[`)
				continue
			}
			expr.WriteString(setExpr(runes[i+1 : end]))
			i = end
		default:
			expr.WriteString(regexp.QuoteMeta(string(runes[i])))
		}
	}
	expr.WriteString(`\z`)
	return expr.String()
}

// setEnd returns the place of the bracket that closes a set, or -1. One right at the start belongs to the set.
func setEnd(runes []rune, start int) int {
	from := start
	if from < len(runes) && runes[from] == '!' {
		from++
	}
	if from < len(runes) && runes[from] == ']' {
		from++
	}
	if i := slices.Index(runes[from:], ']'); i >= 0 {
		return from + i
	}
	return -1
}

func setExpr(set []rune) string {
	negated := set[0] == '!'
	if negated {
		set = set[1:]
	}
	var members strings.Builder
	for i := 0; i < len(set); i++ {
		if i+2 >= len(set) || set[i+1] != '-' {
			fmt.Fprintf(&members, `\x{%x}`, set[i])
			continue
		}
		if set[i] <= set[i+2] { // a range that runs backwards holds nothing
			fmt.Fprintf(&members, `\x{%x}-\x{%x}`, set[i], set[i+2])
		}
		i += 2
	}
	switch {
	case members.Len() > 0 && negated:
		return `[^` + members.String() + `]`
	case members.Len() > 0:
		return `[` + members.String() + `]`
	case negated:
		return `.`
	default:
		return `[^\x{0}-\x{10ffff}]` // matches nothing
	}
}
