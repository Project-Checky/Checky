package syntax

import (
	"fmt"
	"sync"

	ts "github.com/odvcencio/gotreesitter"
	golang "github.com/odvcencio/gotreesitter/grammars/go"
	"github.com/odvcencio/gotreesitter/grammars/java"
	"github.com/odvcencio/gotreesitter/grammars/php"
	"github.com/odvcencio/gotreesitter/grammars/tsx"
	"github.com/odvcencio/gotreesitter/grammars/typescript"
)

// grammar is a language with its queries. Both are read only once they are loaded, so all parsers share them.
type grammar struct {
	language *ts.Language
	symbols  *ts.Query
	disabled *ts.Query // nil for a language without markers that switch tests off
	calls    *ts.Query // Java only: the calls over HTTP of a test
}

// Loading a grammar unpacks its tables and compiles the queries. Most runs need two of the five.
var grammars = map[Grammar]func() (*grammar, error){
	Java: sync.OnceValues(func() (*grammar, error) {
		return compile(java.Language(), javaSymbols, javaAnnotations, javaCalls)
	}),
	TypeScript: sync.OnceValues(func() (*grammar, error) {
		return compile(typescript.Language(), typescriptSymbols, typescriptCallees, "")
	}),
	TSX: sync.OnceValues(func() (*grammar, error) {
		return compile(tsx.Language(), typescriptSymbols, typescriptCallees, "")
	}),
	Go:  sync.OnceValues(func() (*grammar, error) { return compile(golang.Language(), goSymbols, "", "") }),
	PHP: sync.OnceValues(func() (*grammar, error) { return compile(php.Language(), phpSymbols, "", "") }),
}

func load(name Grammar) (*grammar, error) {
	loader, ok := grammars[name]
	if !ok {
		return nil, fmt.Errorf("no grammar named %q", name)
	}
	loaded, err := loader()
	if err != nil {
		return nil, fmt.Errorf("load grammar %s: %w", name, err)
	}
	return loaded, nil
}

func compile(language *ts.Language, symbols, disabled, calls string) (*grammar, error) {
	loaded := &grammar{language: language}
	for _, part := range []struct {
		query  **ts.Query
		source string
	}{{&loaded.symbols, symbols}, {&loaded.disabled, disabled}, {&loaded.calls, calls}} {
		if part.source == "" {
			continue
		}
		query, err := ts.NewQuery(part.source, language)
		if err != nil {
			return nil, err
		}
		*part.query = query
	}
	return loaded, nil
}
