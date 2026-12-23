package syntax

import (
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// javaMarkers returns the markers of a Java test file, and where its test methods are.
func javaMarkers(annotations []node, source string) (markers []marker, tests []span) {
	var candidates []javaMarker
	var byDesign []span
	for _, annotation := range annotations {
		declaration := annotation.parent().parent()
		isMethod := declaration.kind() == "method_declaration"
		if annotation.parent().kind() != "modifiers" || (!isMethod && declaration.kind() != "class_declaration") {
			continue
		}
		name := lastSegment(annotation.field("name").text())
		switch {
		case name == "Disabled" || name == "Ignore":
			candidates = append(candidates, readJavaMarker(annotation, declaration, name, source))
		case !isMethod:
		case name == "Override" || strings.HasPrefix(name, "Before") || strings.HasPrefix(name, "After"):
			// An override takes an inherited test out for one subclass. A method that sets up or cleans up is no test.
			byDesign = append(byDesign, declaration.span())
		case strings.HasSuffix(name, "Test") || name == "TestFactory" || name == "TestTemplate":
			tests = append(tests, declaration.span())
		}
	}
	for _, candidate := range candidates {
		if candidate.counts(tests, byDesign) {
			markers = append(markers, candidate.marker)
		}
	}
	return markers, tests
}

type javaMarker struct {
	marker

	empty  bool // no statement in the body
	called bool // the file calls a method of that name
}

func (m *javaMarker) counts(tests, byDesign []span) bool {
	if m.Group {
		return true
	}
	// Without a test annotation this is a helper when the file calls the method, and then the marker switches nothing
	// off. Otherwise it is a test whose @Test gave way to the marker.
	if m.called && !slices.Contains(tests, m.span) {
		return false
	}
	// A test without a statement has nothing to enable.
	return !m.empty && !slices.Contains(byDesign, m.span)
}

func readJavaMarker(annotation, declaration node, name, source string) javaMarker {
	title, body := declaration.field("name"), declaration.field("body")
	text := annotationText(annotation)
	var comments []node
	if text == "" {
		// The comments right above the declaration and those between its annotations and its name.
		comments = commentsAbove(declaration)
		for _, child := range slices.Concat(annotation.parent().children(), declaration.children()) {
			if child.isComment() && child.start() < title.start() {
				comments = append(comments, child)
			}
		}
		text = said(comments)
	}
	if text == "" {
		text = javadocOnSwitch(declaration)
	}
	isMethod := declaration.kind() == "method_declaration"
	found := javaMarker{
		marker: marker{
			Marker: Marker{
				Line:  annotation.line(),
				Start: firstLine(annotation.line(), comments),
				End:   title.line(),
				Sign:  "@" + name,
				Name:  strings.Join(append(nestedClasses(declaration), title.text()), "."),
				Group: !isMethod,
				Text:  text,
			},
			span: declaration.span(),
		},
		empty:  !slices.ContainsFunc(body.named(), func(child node) bool { return !child.isComment() }),
		called: isCalledTwice(source, title.text()),
	}
	if isMethod {
		found.Tests = 1
	}
	return found
}

// annotationText returns the texts in the brackets of an annotation: "flaky, see #12" for ("flaky, " + "see #12").
func annotationText(annotation node) string {
	var text strings.Builder
	var walk func(node)
	walk = func(n node) {
		if n.kind() == "string_literal" {
			for _, part := range n.named() {
				text.WriteString(part.text())
			}
		}
		for _, child := range n.children() {
			walk(child)
		}
	}
	walk(annotation.field("arguments"))
	return textutil.Collapse(text.String())
}

// nestedClasses returns the names of the classes around a declaration, without the outermost one.
func nestedClasses(declaration node) []string {
	var names []string
	for around := declaration.parent(); around.exists(); around = around.parent() {
		if around.kind() == "class_declaration" {
			names = append(names, around.field("name").text())
		}
	}
	if len(names) == 0 {
		return nil
	}
	names = names[:len(names)-1]
	slices.Reverse(names)
	return names
}

var (
	paragraphBreak = regexp.MustCompile(`\n\n+|<p>`)
	switchWord     = regexp.MustCompile(`(?i)(?:^|[^\pL\pN_])(?:disabl|ignor|skip|enabl)`)
)

// javadocOnSwitch returns the paragraphs of the Javadoc block right above a declaration that speak of the switch. The
// others say what the test does.
func javadocOnSwitch(declaration node) string {
	block := declaration.previous()
	if !block.exists() || block.lastLine() != declaration.line()-1 || !strings.HasPrefix(block.text(), "/**") {
		return ""
	}
	var found []string
	for _, paragraph := range paragraphBreak.Split(strings.Join(commentRows(block.text()), "\n"), -1) {
		if switchWord.MatchString(paragraph) {
			found = append(found, textutil.Collapse(paragraph))
		}
	}
	return strings.Join(found, " ")
}

// isCalledTwice reports whether a method name stands before a bracket a second time: once is its declaration.
func isCalledTwice(source, name string) bool {
	if name == "" {
		return false
	}
	startsWord := textutil.IsWord(runeAt(name, 0)) // a name may start with "$"
	calls := 0
	for from := 0; ; {
		at := strings.Index(source[from:], name)
		if at < 0 {
			return false
		}
		start := from + at
		after := textutil.TrimLeftSpace(source[start+len(name):])
		if textutil.IsWord(runeBefore(source, start)) != startsWord && strings.HasPrefix(after, "(") {
			calls++
			if calls > 1 {
				return true
			}
		}
		from = start + 1
	}
}
