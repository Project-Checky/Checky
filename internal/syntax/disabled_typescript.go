package syntax

import (
	"slices"
	"strings"
)

var (
	typescriptTests     = []string{"it", "test", "fit", "it.only", "test.only"}
	typescriptOff       = []string{"it.skip", "test.skip", "xit", "xtest"}
	typescriptGroupsOff = []string{"describe.skip", "xdescribe", "test.describe.skip"}
)

// maxCallee is longer than any of the names above with ".each", so the text of a long expression is not read.
const maxCallee = 24

// typescriptMarkers returns the markers of a TypeScript test file, and where its tests are.
func typescriptMarkers(callees []node) (markers []marker, tests []span) {
	for _, callee := range callees {
		if callee.end()-callee.start() > maxCallee {
			continue
		}
		name, call := callee.name(), callee.parent()
		if group, ok := strings.CutSuffix(name, ".each"); ok { // it.each(table)(title, body): the test is the outer call
			outer := call.parent()
			if outer.kind() != "call_expression" || outer.field("function").span() != call.span() {
				continue
			}
			name, call = group, outer
		}
		// A title and a body. This leaves out test.skip(condition, reason) and test.skip() of Playwright.
		var given []node
		if arguments := call.field("arguments"); arguments.kind() == "arguments" {
			given = arguments.named()
		}
		titled := len(given) >= 2 && (given[0].kind() == "string" || given[0].kind() == "template_string")
		isOff, isGroup := slices.Contains(typescriptOff, name) && titled, slices.Contains(typescriptGroupsOff, name)
		if isOff || isGroup {
			found := readTypeScriptMarker(callee, call, name)
			if titled {
				found.Name, found.End = inner(given[0].text()), given[0].lastLine()
			}
			if isOff {
				found.Tests = 1
			}
			found.Group = isGroup
			markers = append(markers, found)
		}
		if isOff || (titled && slices.Contains(typescriptTests, name)) {
			tests = append(tests, call.span())
		}
	}
	return markers, tests
}

func readTypeScriptMarker(callee, call node, name string) marker {
	statement := call
	if around := call.parent(); around.kind() == "expression_statement" {
		statement = around
	}
	comments := commentsAbove(statement)
	return marker{
		Marker: Marker{
			Line:  callee.line(),
			Start: firstLine(callee.line(), comments),
			End:   callee.line(),
			Sign:  name,
			Name:  name,
			Text:  said(comments),
		},
		span: call.span(),
	}
}
