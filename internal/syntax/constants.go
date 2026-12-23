package syntax

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

// resolver returns the value of a String constant by the text that refers to it: "PATH" or "Paths.ORDERS".
type resolver func(reference string) (string, bool)

// classScope resolves the constants of one class.
type classScope struct {
	owner  string
	fields map[string]node // name to value expression
	outer  resolver        // asked for a name the class does not have, nil when there is no more
}

func newClassScope(declaration, body node, outer resolver) *classScope {
	return &classScope{owner: declaration.field("name").text(), fields: constantFields(body), outer: outer}
}

func (c *classScope) constant(reference string) (string, bool) {
	return c.resolve(reference, nil)
}

// resolve knows the names it is in the middle of resolving, because source that does not compile may define a constant
// by itself.
func (c *classScope) resolve(reference string, resolving []string) (string, bool) {
	name := strings.TrimPrefix(reference, c.owner+".")
	value, ok := c.fields[name]
	if !ok {
		if c.outer == nil {
			return "", false
		}
		return c.outer(reference)
	}
	if slices.Contains(resolving, name) {
		return "", false
	}
	return javaString(value, func(other string) (string, bool) {
		return c.resolve(other, append(slices.Clip(resolving), name))
	})
}

// constantFields returns the "static final String" fields of a class body.
func constantFields(body node) map[string]node {
	fields := make(map[string]node)
	for _, field := range body.parts() {
		if field.kind() != "field_declaration" {
			continue
		}
		if name := field.field("type").text(); name != "String" && name != "java.lang.String" {
			continue
		}
		var static, final bool
		for _, modifier := range modifiersOf(field).children() {
			static = static || modifier.kind() == "static"
			final = final || modifier.kind() == "final"
		}
		if !static || !final {
			continue
		}
		for declarator := range field.fields("declarator") {
			if value := declarator.field("value"); value.exists() {
				fields[declarator.field("name").text()] = value
			}
		}
	}
	return fields
}

// javaFile resolves constants of other classes: those of the same file, and those of the repository.
type javaFile struct {
	pkg     string
	imports map[string]string      // simple name to full name
	classes map[string]*classScope // the top-level types
	lookup  func(class string) Constants
}

func newJavaFile(t *tree, lookup func(class string) Constants) *javaFile {
	file := &javaFile{imports: make(map[string]string), classes: make(map[string]*classScope), lookup: lookup}
	for _, entry := range t.rootNode().parts() {
		switch {
		case entry.kind() == "package_declaration":
			file.pkg = first(entry.parts()).text()
		case entry.kind() == "import_declaration":
			if !importsMembers(entry) {
				name := first(entry.parts()).text()
				file.imports[lastSegment(name)] = name
			}
		case isJavaType(entry):
			if body := entry.field("body"); body.exists() {
				scope := newClassScope(entry, body, nil)
				file.classes[scope.owner] = scope
			}
		}
	}
	return file
}

// importsMembers reports whether an import is static or a wildcard, and so names no class.
func importsMembers(statement node) bool {
	return slices.ContainsFunc(statement.children(), func(child node) bool {
		return child.kind() == "static" || child.kind() == "asterisk"
	})
}

// constant resolves "Owner.NAME" and "a.b.Owner.NAME".
func (f *javaFile) constant(reference string) (string, bool) {
	dot := strings.LastIndexByte(reference, '.')
	if dot < 0 {
		return "", false
	}
	owner, member := reference[:dot], reference[dot+1:]
	class := owner
	if !strings.Contains(owner, ".") {
		var imported bool
		if class, imported = f.imports[owner]; !imported {
			class = packagePrefix(f.pkg) + owner
		}
	}
	if scope, ok := f.classes[strings.TrimPrefix(class, packagePrefix(f.pkg))]; ok {
		return scope.constant(member)
	}
	value, ok := f.lookup(class)[member]
	return value, ok
}

// javaString returns the value of a String expression: a literal, a constant, or several of them joined with "+". A text
// block has none.
func javaString(n node, constant resolver) (string, bool) {
	switch n.kind() {
	case "string_literal":
		raw := n.text()
		if strings.HasPrefix(raw, `"""`) {
			return "", false
		}
		return unescape(inner(raw)), true
	case "identifier", "field_access":
		return constant(n.name())
	case "parenthesized_expression":
		return javaString(first(n.parts()), constant)
	case "binary_expression":
		if n.field("operator").text() != "+" {
			return "", false
		}
		left, ok := javaString(n.field("left"), constant)
		if !ok {
			return "", false
		}
		right, ok := javaString(n.field("right"), constant)
		return left + right, ok
	}
	return "", false
}

var (
	javaEscape  = regexp.MustCompile(`\\(?:u+[0-9a-fA-F]{4}|[0-3][0-7]{0,2}|[4-7][0-7]?|[btnfrs\\"'])`)
	javaEscapes = map[byte]uint16{
		'b': '\b', 't': '\t', 'n': '\n', 'f': '\f', 'r': '\r', 's': ' ', '\\': '\\', '"': '"', '\'': '\'',
	}
)

// unescape replaces the escapes of a Java literal. The result is built from UTF-16 units as in Java, because two
// escapes in a row can be the halves of one character. A half without its partner becomes U+FFFD.
func unescape(literal string) string {
	if !strings.Contains(literal, `\`) {
		return literal
	}
	var units []uint16
	from := 0
	for _, at := range javaEscape.FindAllStringIndex(literal, -1) {
		units = append(units, utf16.Encode([]rune(literal[from:at[0]]))...)
		units = append(units, escapedUnit(literal[at[0]+1:at[1]]))
		from = at[1]
	}
	units = append(units, utf16.Encode([]rune(literal[from:]))...)
	return string(utf16.Decode(units))
}

// escapedUnit returns the value of an escape without its backslash. The pattern above allows no code that does not fit.
func escapedUnit(code string) uint16 {
	if unit, ok := javaEscapes[code[0]]; ok {
		return unit
	}
	base := 8
	if code[0] == 'u' {
		code, base = strings.TrimLeft(code, "u"), 16
	}
	unit, err := strconv.ParseUint(code, base, 16)
	if err != nil {
		return 0xFFFD
	}
	return uint16(unit)
}
