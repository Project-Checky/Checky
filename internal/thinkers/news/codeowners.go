package news

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// codeownersPaths are where GitHub looks for the file, in its order.
var codeownersPaths = []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"}

// ownerRule is one line of a CODEOWNERS file.
type ownerRule struct {
	pattern *regexp.Regexp
	owners  []string
}

// readOwnerRules returns the rules of a CODEOWNERS file in its order. The patterns are those of gitignore: a slash at the
// start or in the middle ties a pattern to the root, a name matches a file or a folder with all below it, "*" stays inside
// one folder, "**" crosses folders.
func readOwnerRules(text string) ([]ownerRule, error) {
	var rules []ownerRule
	for _, line := range textutil.Lines(text) {
		stated, _, _ := strings.Cut(line, "#")
		fields := textutil.Fields(stated)
		if len(fields) == 0 {
			continue
		}
		pattern, err := compileOwnerPattern(fields[0])
		if err != nil {
			return nil, fmt.Errorf("pattern %q of CODEOWNERS: %w", fields[0], err)
		}
		rules = append(rules, ownerRule{pattern: pattern, owners: fields[1:]})
	}
	return rules, nil
}

func compileOwnerPattern(pattern string) (*regexp.Regexp, error) {
	var expr strings.Builder
	expr.WriteString("^")
	if !strings.Contains(strings.TrimRight(pattern, "/"), "/") {
		expr.WriteString("(?:.*/)?")
	}
	for body := strings.Trim(pattern, "/"); body != ""; {
		size := 1
		switch {
		case strings.HasPrefix(body, "**/"):
			expr.WriteString("(?:.*/)?")
			size = 3
		case strings.HasPrefix(body, "**"):
			expr.WriteString(".*")
			size = 2
		case body[0] == '*':
			expr.WriteString("[^/]*")
		case body[0] == '?':
			expr.WriteString("[^/]")
		default:
			if size = strings.IndexAny(body, "*?"); size < 0 {
				size = len(body)
			}
			expr.WriteString(regexp.QuoteMeta(body[:size]))
		}
		body = body[size:]
	}
	if !strings.HasSuffix(pattern, "/*") {
		expr.WriteString("(?:/.*)?")
	}
	expr.WriteString("$")
	return regexp.Compile(expr.String())
}

// ownersOf returns the owners of a file: those of the last rule that matches it, as GitHub reads the file.
func ownersOf(path string, rules []ownerRule) []string {
	for _, rule := range slices.Backward(rules) {
		if rule.pattern.MatchString(path) {
			return rule.owners
		}
	}
	return nil
}
