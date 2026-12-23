package syntax

import (
	"bytes"
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/kind"
)

// Symbols are the imports, types and functions of one file.
//
// Numbers: LOC counts the lines that are not blank, comments too. The complexity of a function is 1 plus the decision
// points inside it: if, loops, catch, ternary, case, "&&", "||", and "??" in TypeScript and PHP; in Go a case of a
// switch or a select; in PHP also elseif, an arm of match, "and" and "or". A decision point belongs to the innermost
// function. The complexity of a file is its number of functions plus all its decision points.
type Symbols struct {
	kind.FileSymbols // without Language, which the caller knows from the repository

	SyntaxError bool // the parser had to recover, so some symbols may be missing
}

// Symbols reads the symbols of one file.
func (p *Parser) Symbols(ctx context.Context, grammar Grammar, src []byte) (*Symbols, error) {
	symbols, err := p.symbols(ctx, grammar, src)
	if err != nil || grammar != Go || !symbols.SyntaxError || bytes.HasSuffix(src, []byte("\n")) {
		return symbols, err
	}
	// The grammar wants a line break behind a declaration, and without it the last one of the file can get lost. Go
	// accepts such a file, so it is read again with the line break. A file that is still broken keeps the first reading.
	repaired, err := p.symbols(ctx, grammar, append(slices.Clip(src), '\n'))
	if err != nil {
		return nil, err
	}
	if repaired.SyntaxError {
		return symbols, nil
	}
	return repaired, nil
}

func (p *Parser) symbols(ctx context.Context, grammar Grammar, src []byte) (*Symbols, error) {
	var symbols *Symbols
	err := p.read(ctx, grammar, src, func(t *tree) { symbols = readSymbols(grammar, t) })
	if err != nil {
		return nil, err
	}
	return symbols, nil
}

func readSymbols(grammar Grammar, t *tree) *Symbols {
	captures := t.captures(t.grammar.symbols)
	functions := functionsOf(captures["function"], captures["decision"])
	symbols := &Symbols{
		FileSymbols: kind.FileSymbols{
			LOC:        countLines(t.src),
			Complexity: len(functions) + len(captures["decision"]),
			Types:      typesOf(captures["type"]),
			Functions:  functions,
		},
		SyntaxError: t.broken(),
	}
	switch grammar {
	case Java:
		readJavaNames(symbols, t, captures)
	case Go:
		readGoNames(symbols, captures)
	case PHP:
		readPHPNames(symbols, captures)
	case TypeScript, TSX:
		readTypeScriptImports(symbols, captures)
	}
	slices.SortStableFunc(symbols.Imports, func(a, b kind.Import) int {
		return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Name, b.Name))
	})
	return symbols
}

// countLines counts the lines with something on them. A line ends at "\n", "\r" or both.
func countLines(src []byte) int {
	lines := 0
	blank := true
	for _, b := range src {
		switch b {
		case '\n', '\r':
			blank = true
		case ' ', '\t', '\v', '\f':
		default:
			if blank {
				lines++
			}
			blank = false
		}
	}
	return lines
}

var typeKinds = map[string]string{
	"class_declaration":           "class",
	"abstract_class_declaration":  "class",
	"interface_declaration":       "interface",
	"enum_declaration":            "enum",
	"record_declaration":          "record",
	"annotation_type_declaration": "annotation",
	"trait_declaration":           "trait",
	"type_alias_declaration":      "type",
	"type_spec":                   "type",
}

// typesOf returns the declarations around the given names, in the order of the file. The qualified name of a type has
// the enclosing types in front: "Outer.Inner".
func typesOf(names []node) []kind.TypeDecl {
	type open struct {
		qualified string
		end       int
	}
	var around []open
	types := make([]kind.TypeDecl, 0, len(names))
	for _, name := range names {
		declaration := name.parent()
		for len(around) > 0 && around[len(around)-1].end <= declaration.start() {
			around = around[:len(around)-1]
		}
		decl := kind.TypeDecl{
			Name:  name.text(),
			Kind:  cmp.Or(typeKinds[declaration.kind()], "type"),
			Start: declaration.line(),
			End:   declaration.lastLine(),
		}
		decl.Qualified = decl.Name
		if len(around) > 0 {
			decl.Qualified = around[len(around)-1].qualified + "." + decl.Name
		}
		around = append(around, open{qualified: decl.Qualified, end: declaration.end()})
		types = append(types, decl)
	}
	return types
}

// functionsOf returns the functions around the given names, and counts every decision for the innermost function that
// contains it.
func functionsOf(names, decisions []node) []kind.Function {
	spans := make([]span, 0, len(names))
	functions := make([]kind.Function, 0, len(names))
	for _, name := range names {
		declaration := name.parent()
		spans = append(spans, declaration.span())
		functions = append(functions, kind.Function{
			Name: name.text(), Start: declaration.line(), End: declaration.lastLine(), Complexity: 1,
		})
	}

	var around []int // functions that are open at the current position, the innermost last
	closeBefore := func(position int) {
		for len(around) > 0 && spans[around[len(around)-1]].end <= position {
			around = around[:len(around)-1]
		}
	}
	next := 0
	for _, decision := range decisions {
		position := decision.start()
		for ; next < len(spans) && spans[next].start <= position; next++ {
			closeBefore(spans[next].start)
			around = append(around, next)
		}
		closeBefore(position)
		if len(around) > 0 {
			functions[around[len(around)-1]].Complexity++
		}
	}
	return functions
}

func readTypeScriptImports(symbols *Symbols, captures map[string][]node) {
	for _, how := range []string{"import", "export", "dynamic"} {
		for _, module := range captures[how] {
			symbols.Imports = append(symbols.Imports, kind.Import{Name: inner(module.text()), Line: module.line(), Kind: how})
		}
	}
}

// lineOf maps each name a file uses to the first line that uses it.
type lineOf map[string]int

func (lines lineOf) add(name string, line int) {
	if first, ok := lines[name]; !ok || line < first {
		lines[name] = line
	}
}

func (lines lineOf) refs() []kind.NameRef {
	refs := make([]kind.NameRef, 0, len(lines))
	for _, name := range slices.Sorted(maps.Keys(lines)) {
		refs = append(refs, kind.NameRef{Name: name, Line: lines[name]})
	}
	return refs
}
