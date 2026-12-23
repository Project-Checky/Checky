// Package syntax reads source files with tree-sitter grammars: the imports, types and functions of a file, the tests
// a test file switches off, the HTTP routes a Java file declares and the HTTP calls a Java test makes. It also cuts
// Java and TypeScript files into tokens.
//
// It is the only package that knows the parser library. No syntax tree leaves it: every reader returns plain values,
// and the same bytes always give the same result.
package syntax

import (
	"embed"
	"strings"
)

// Source is the code of this package. It is part of the fingerprint of every thinker that uses it, so a changed reader
// makes those thinkers run again.
//
//go:embed *.go
var Source embed.FS

// Grammar names a tree-sitter grammar.
type Grammar string

// The grammars. TSX is TypeScript with JSX elements, which needs a grammar of its own because "<T>x" reads differently.
const (
	Java       Grammar = "java"
	TypeScript Grammar = "typescript"
	TSX        Grammar = "tsx"
	Go         Grammar = "go"
	PHP        Grammar = "php"
)

// GrammarOf returns the grammar that reads the file at path, by its suffix.
func GrammarOf(path string) (Grammar, bool) {
	switch strings.ToLower(path[strings.LastIndexByte(path, '.')+1:]) {
	case "java":
		return Java, true
	case "ts":
		return TypeScript, true
	case "tsx":
		return TSX, true
	case "go":
		return Go, true
	case "php":
		return PHP, true
	}
	return "", false
}
