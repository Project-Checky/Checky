package syntax

import (
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// readPHPNames adds namespace, imports and refs, with "." in place of the backslash, so that a PHP name reads like a
// Java one for the resolver. A name written in full in code is an import of its own.
//
// Left out: "use function", "use const", and the files that require and include name. Read them when a repository
// without namespaces shows too few edges.
func readPHPNames(symbols *Symbols, captures map[string][]node) {
	if namespaces := captures["package"]; len(namespaces) > 0 {
		symbols.Package = dotted(namespaces[0])
	}
	statements := make([]span, 0, len(captures["import"]))
	for _, use := range captures["import"] {
		statements = append(statements, use.span())
		symbols.Imports = append(symbols.Imports, phpImports(use)...)
	}
	for _, full := range captures["qualified"] {
		inStatement := slices.ContainsFunc(statements, func(use span) bool {
			return use.start <= full.start() && full.start() < use.end
		})
		if inStatement {
			continue
		}
		name := dotted(full)
		// Not exact: a relative name counts from the namespace here, also when a use clause gives its first part
		// another meaning.
		absolute := strings.HasPrefix(textutil.TrimLeftSpace(full.text()), `\`)
		if !absolute && symbols.Package != "" {
			name = symbols.Package + "." + name
		}
		symbols.Imports = append(symbols.Imports, kind.Import{Name: name, Line: full.line()})
	}

	used := make(lineOf)
	for _, ref := range captures["ref"] {
		if name := ref.text(); startsUpper(name) {
			used.add(name, ref.line())
		}
	}
	symbols.Refs = used.refs()
}

// phpImports returns the classes one use statement names: "use A\B;", "use A\B, C\D;" or "use A\{B, C};".
func phpImports(use node) []kind.Import {
	if importsNoClass(use) {
		return nil
	}
	var prefix string
	var clauses, grouped []node
	for _, part := range use.named() {
		switch part.kind() {
		case "namespace_name":
			if prefix == "" {
				prefix = dotted(part) + "."
			}
		case "namespace_use_clause":
			clauses = append(clauses, part)
		case "namespace_use_group":
			for _, clause := range part.named() {
				if clause.kind() == "namespace_use_clause" {
					grouped = append(grouped, clause)
				}
			}
		}
	}
	var imports []kind.Import
	for _, clause := range append(clauses, grouped...) {
		if !importsNoClass(clause) {
			name := prefix + dotted(first(clause.named()))
			imports = append(imports, kind.Import{Name: name, Line: clause.line()})
		}
	}
	return imports
}

// importsNoClass reports whether a use statement or one of its clauses starts with "function" or "const".
func importsNoClass(use node) bool {
	return slices.ContainsFunc(use.children(), func(child node) bool {
		return child.kind() == "function" || child.kind() == "const"
	})
}

func dotted(name node) string {
	parts := strings.FieldsFunc(name.name(), func(r rune) bool { return r == '\\' })
	return strings.Join(parts, ".")
}
