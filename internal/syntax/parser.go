package syntax

import (
	"context"
	"fmt"
	"sync/atomic"

	ts "github.com/odvcencio/gotreesitter"
)

// Parser reads files one after the other. It keeps the parser state of every grammar it has met, so reading many files
// with one Parser is cheaper than a new one for each. It is not safe for concurrent use: give every goroutine its own,
// or take them from a Pool.
type Parser struct {
	parsers map[Grammar]*ts.Parser
}

// NewParser returns a parser for all grammars. A grammar is loaded when the first file needs it.
func NewParser() *Parser {
	return &Parser{parsers: make(map[Grammar]*ts.Parser)}
}

// read parses src and hands the tree to use. The tree is gone when read returns, so use must keep no node.
func (p *Parser) read(ctx context.Context, grammar Grammar, src []byte, use func(*tree)) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	loaded, err := load(grammar)
	if err != nil {
		return err
	}
	// The library is young and builds parts of a tree only when they are read. A defect it has with one odd file must
	// cost that file and not the round. Its parser may be left in any state, so the next file gets a new one.
	defer func() {
		if cause := recover(); cause != nil {
			delete(p.parsers, grammar)
			err = fmt.Errorf("read %s source: parser failed: %v", grammar, cause)
		}
	}()
	parser := p.parsers[grammar]
	if parser == nil {
		parser = ts.NewParser(loaded.language)
		p.parsers[grammar] = parser
	}

	var cancelled uint32
	stop := context.AfterFunc(ctx, func() { atomic.StoreUint32(&cancelled, 1) })
	defer stop()
	parser.SetCancellationFlag(&cancelled)

	// Strict: a parse that ran into a limit of the library returns the tree of a part of the file. Its symbols would
	// look complete, so such a file counts as one that could not be read.
	parsed, err := parser.ParseStrict(src)
	if parsed != nil {
		defer parsed.Release()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("parse %s source: %w", grammar, err)
	}
	use(&tree{grammar: loaded, root: parsed.RootNode(), src: src})
	return nil
}
