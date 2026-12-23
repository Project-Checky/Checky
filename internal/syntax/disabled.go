package syntax

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// Marker is a place in a test file that switches tests off. What counts as one is written in the documentation of the
// detector.disabled thinker and in docs/adr/0321.
type Marker struct {
	Line  int    // where the marker stands
	Start int    // the lines to show: from the marker, or a comment above it,
	End   int    // to the line that names the test or the class
	Sign  string // "@Disabled", "it.skip"
	Name  string // of the test; one in a nested class carries the names of the classes below the outermost one
	Group bool   // it stands on a class or a describe block
	Tests int    // how many tests it switches off
	Text  string // what stands next to the marker, "" when nothing does
}

// marker is a Marker while the tests it switches off are counted.
type marker struct {
	Marker

	span   span
	inside int // tests inside a group, also those with a marker of their own
}

// A file without one of these has no marker and is not parsed. The patterns run over bytes and mean ASCII words.
var markerSign = regexp.MustCompile(`@(?:\w+\.)*(?:Disabled|Ignore)\b|\.skip\b|\bxit\b|\bxtest\b|\bxdescribe\b`)

// SwitchedOff returns the markers of one test file that switch tests off, by line. The markers are those of Java and of
// TypeScript: a Go or PHP file has other ways to skip a test and gets none.
func (p *Parser) SwitchedOff(ctx context.Context, grammar Grammar, src []byte) ([]Marker, error) {
	if (grammar != Java && grammar != TypeScript && grammar != TSX) || !markerSign.Match(src) {
		return nil, nil
	}
	var found []Marker
	err := p.read(ctx, grammar, src, func(t *tree) {
		captures := t.captures(t.grammar.disabled)
		var markers []marker
		var tests []span
		if grammar == Java {
			markers, tests = javaMarkers(captures["annotation"], decode(src))
		} else {
			markers, tests = typescriptMarkers(captures["callee"])
		}
		found = countTests(markers, tests)
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// countTests gives every test to the innermost group marker around it. A group whose tests all carry a marker of their
// own switches off nothing more and is left out. A group with no test inside at all counts as one.
func countTests(markers []marker, tests []span) []Marker {
	slices.SortStableFunc(markers, func(a, b marker) int { return cmp.Compare(a.span.start, b.span.start) })
	marked := make(map[int]bool) // where a test with a marker of its own starts
	for i := range markers {
		if !markers[i].Group {
			marked[markers[i].span.start] = true
		}
	}
	for _, test := range tests {
		var innermost *marker
		for i := range markers {
			if markers[i].Group && markers[i].span.contains(test) {
				innermost = &markers[i]
				innermost.inside++
			}
		}
		if innermost != nil && !marked[test.start] {
			innermost.Tests++
		}
	}
	var found []Marker
	for _, m := range markers {
		if m.Group && m.inside == 0 {
			m.Tests = 1
		}
		if m.Tests > 0 {
			found = append(found, m.Marker)
		}
	}
	return found
}

// commentsAbove returns the comments that fill the lines right above n without a gap, the topmost first. A Javadoc
// block is not one of them: it says what the test does.
func commentsAbove(n node) []node {
	var found []node
	for {
		comment := n.previous()
		if !comment.isComment() || strings.HasPrefix(comment.text(), "/**") {
			break
		}
		before := comment.previous()
		behindCode := before.exists() && before.lastLine() == comment.line()
		if comment.lastLine() != n.line()-1 || behindCode {
			break
		}
		found = append(found, comment)
		n = comment
	}
	slices.Reverse(found)
	return found
}

// said returns what the comments say, on one line. A comment that starts with "@" is an annotation commented out.
func said(comments []node) string {
	var all []string
	for _, comment := range comments {
		words := textutil.Collapse(strings.Join(commentRows(comment.text()), " "))
		if words != "" && !strings.HasPrefix(words, "@") {
			all = append(all, words)
		}
	}
	return strings.Join(all, " ")
}

// commentRows returns the lines of a comment without its signs.
func commentRows(text string) []string {
	if strings.HasPrefix(text, "//") {
		return []string{textutil.TrimSpace(strings.TrimLeft(text, "/"))}
	}
	rows := strings.Split(inner(inner(text)), "\n")
	for i, row := range rows {
		rows[i] = textutil.TrimSpace(strings.TrimLeft(textutil.TrimSpace(row), "*"))
	}
	return rows
}

// firstLine returns the first of the lines to show: a comment above the marker, or the marker itself.
func firstLine(marker int, comments []node) int {
	for _, comment := range comments {
		marker = min(marker, comment.line())
	}
	return marker
}
