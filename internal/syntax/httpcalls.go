package syntax

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Segment is one part of a path between two slashes. It is open when a part of it is known only at run time: a path
// variable of a template, or a value a test puts in.
type Segment struct {
	Text string // "" for an open segment
	Open bool
}

// HTTPCall is a call of a test that names an HTTP verb and a path.
type HTTPCall struct {
	Method string
	Path   []Segment
}

func (c HTTPCall) equal(other HTTPCall) bool {
	return c.Method == other.Method && slices.Equal(c.Path, other.Path)
}

// open stands in a text for a part that only the running test knows.
const open = "\x00"

// Segments splits a path or a path template.
func Segments(path string) []Segment {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	segments := make([]Segment, len(parts))
	for i, part := range parts {
		if strings.ContainsAny(part, open+"{*") {
			segments[i] = Segment{Open: true}
		} else {
			segments[i] = Segment{Text: part}
		}
	}
	return segments
}

// HTTPCalls returns the calls over HTTP in a Java test file, each verb and path once, in the order of the file. What
// counts as a call, and what is not seen, is written at the test.map thinker and in docs/adr/0273.
func (p *Parser) HTTPCalls(ctx context.Context, src []byte) ([]HTTPCall, error) {
	var calls []HTTPCall
	err := p.read(ctx, Java, src, func(t *tree) {
		captures := t.captures(t.grammar.calls)
		test := newJavaTest(captures)
		for _, invocation := range captures["call"] {
			method, path, ok := test.httpCall(invocation)
			if !ok {
				continue
			}
			call := HTTPCall{Method: method, Path: Segments(path)}
			if !slices.ContainsFunc(calls, call.equal) {
				calls = append(calls, call)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return calls, nil
}

// maxHops bounds the variables and methods followed for one path, so a long chain of constants stays cheap.
const maxHops = 10

// javaTest reads the texts that expressions of a Java test file stand for.
type javaTest struct {
	methods []node
	// names with a value their declaration does not state: a parameter, a loop, catch or pattern variable, a local
	// without a value, an assignment
	open     map[string][]node
	assigned map[string]bool
	locals   map[string][]localVariable
	fields   map[string][]node
	returned map[string][]node // method name to what it returns
}

type localVariable struct {
	declarator node
	block      node
}

func newJavaTest(captures map[string][]node) *javaTest {
	t := &javaTest{
		methods:  captures["method"],
		open:     make(map[string][]node),
		assigned: make(map[string]bool),
		locals:   make(map[string][]localVariable),
		fields:   make(map[string][]node),
		returned: make(map[string][]node),
	}
	for _, name := range captures["unstated"] {
		t.open[name.text()] = append(t.open[name.text()], name)
	}
	for _, name := range captures["assigned"] {
		t.open[name.text()] = append(t.open[name.text()], name)
		t.assigned[name.text()] = true
	}
	for _, declarator := range captures["variable"] {
		name, declaration := declarator.field("name").text(), declarator.parent()
		switch kind := declaration.kind(); {
		case kind == "field_declaration" || kind == "constant_declaration":
			t.fields[name] = append(t.fields[name], declarator)
		case !declarator.field("value").exists(): // "String url;" or the parameter "String... urls"
			t.open[name] = append(t.open[name], declarator)
		case kind == "local_variable_declaration":
			t.locals[name] = append(t.locals[name], localVariable{declarator: declarator, block: declaration.parent()})
		}
	}
	for _, value := range captures["returned"] {
		around := t.methodsAround(value)
		if len(around) == 0 {
			continue
		}
		if method := around[len(around)-1]; method.kind() == "method_declaration" {
			name := method.field("name").text()
			t.returned[name] = append(t.returned[name], value)
		}
	}
	return t
}

// methodsAround returns the methods and constructors a node stands in, the innermost last.
func (t *javaTest) methodsAround(n node) []node {
	var around []node
	for _, method := range t.methods {
		if method.span().contains(n.span()) {
			around = append(around, method)
		}
	}
	return around
}

// httpCall returns the verb and the path of a call.
func (t *javaTest) httpCall(call node) (method, path string, ok bool) {
	arguments := call.field("arguments").named()
	stated := slices.IndexFunc(arguments, isVerbConstant)
	if stated >= 0 {
		method = arguments[stated].field("field").text()
		arguments = slices.Delete(arguments, stated, stated+1)
	} else if method = verbOf(call.field("name").text()); method == "" {
		return "", "", false
	}
	if len(arguments) == 0 {
		return "", "", false
	}
	path = t.value(arguments[0], nil)
	if end := strings.IndexAny(path, "?#"); end >= 0 {
		path = path[:end]
	}
	// Two open parts in a row may hide a slash, so the segments of such a path are not known. An empty segment is no
	// value of a path variable.
	ok = strings.HasPrefix(path, "/") && strings.Trim(path, "/") != "" &&
		!strings.Contains(path, open+open) && !strings.Contains(path, "//")
	return method, path, ok
}

// isVerbConstant reports whether an argument is HttpMethod.PUT or RequestMethod.PUT.
func isVerbConstant(argument node) bool {
	if argument.kind() != "field_access" {
		return false
	}
	owner := argument.field("object").text()
	return strings.HasSuffix(owner, "HttpMethod") || strings.HasSuffix(owner, "RequestMethod")
}

// verbOf returns the HTTP verb a method name starts with: GET for "getList", "" for "getter".
func verbOf(name string) string {
	if name == "multipart" { // MockMvc sends a multipart request as POST unless the call says otherwise
		return "POST"
	}
	for _, verb := range []string{"get", "post", "put", "delete", "patch"} {
		if rest, ok := strings.CutPrefix(name, verb); ok && !unicode.IsLower(runeAt(rest, 0)) {
			return strings.ToUpper(verb)
		}
	}
	return ""
}

var formatVerb = regexp.MustCompile(`%[-#+ 0,(\p{Nd}.$]*[a-zA-Z]`)

// value returns the text an expression stands for, with open for every part the file does not state. seen are the names
// that were followed to get here.
func (t *javaTest) value(n node, seen []string) string {
	switch n.kind() {
	case "string_literal":
		if raw := n.text(); !strings.HasPrefix(raw, `"""`) {
			return inner(raw)
		}
		return open
	case "parenthesized_expression":
		if parts := n.named(); len(parts) > 0 {
			return t.value(parts[0], seen)
		}
	case "binary_expression":
		if n.field("operator").text() == "+" {
			return t.value(n.field("left"), seen) + t.value(n.field("right"), seen)
		}
	case "identifier":
		name := n.text()
		if stated, ok := t.stated(n, name); ok && mayFollow(name, seen) {
			return t.value(stated, append(slices.Clip(seen), name))
		}
	case "method_invocation":
		if name := n.field("name").text(); mayFollow(name, seen) {
			return t.result(n, name, seen)
		}
	}
	return open
}

func mayFollow(name string, seen []string) bool {
	return len(seen) < maxHops && !slices.Contains(seen, name)
}

// stated returns the value of a variable at the place that uses it. A name stands for a value only when the file states
// it once: in the declaration above the use in a block around it, or else in the one field of that name.
func (t *javaTest) stated(use node, name string) (node, bool) {
	// A parameter of a method around the use hides a variable of that name. A variable that such a method assigns again
	// holds a value at the use that this reader does not follow.
	for _, method := range t.methodsAround(use) {
		if slices.ContainsFunc(t.open[name], func(other node) bool { return method.span().contains(other.span()) }) {
			return node{}, false
		}
	}
	for _, local := range slices.Backward(t.locals[name]) {
		if local.block.span().contains(use.span()) && local.declarator.end() <= use.start() {
			return local.declarator.field("value"), true
		}
	}
	// Not a field the file assigns somewhere, as a set-up method does.
	if fields := t.fields[name]; len(fields) == 1 && !t.assigned[name] {
		value := fields[0].field("value")
		return value, value.exists()
	}
	return node{}, false
}

// result returns the text a call stands for: a method of the test class that returns the path, or a filled template.
func (t *javaTest) result(call node, name string, seen []string) string {
	receiver := call.field("object")
	if !receiver.exists() || receiver.kind() == "this" {
		// With several returns the path is open.
		if returned := t.returned[name]; len(returned) == 1 {
			return t.value(returned[0], append(slices.Clip(seen), name))
		}
		return open
	}
	if name == "formatted" {
		return formatVerb.ReplaceAllLiteralString(t.value(receiver, seen), open)
	}
	arguments := call.field("arguments").named()
	if name == "format" && receiver.text() == "String" && len(arguments) > 0 {
		return formatVerb.ReplaceAllLiteralString(t.value(arguments[0], seen), open)
	}
	return open
}
