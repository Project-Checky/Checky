package syntax

import (
	"context"
	"sync/atomic"

	"golang.org/x/sync/errgroup"

	"github.com/Project-Checky/Checky/internal/guard"
)

// Pool lends parsers to goroutines. It holds a fixed number of them, so it also bounds how many files are parsed at the
// same time. It is safe for concurrent use.
type Pool struct {
	parsers chan *Parser
}

// NewPool returns a pool of size parsers, at least one.
func NewPool(size int) *Pool {
	size = max(size, 1)
	pool := &Pool{parsers: make(chan *Parser, size)}
	for range size {
		pool.parsers <- NewParser()
	}
	return pool
}

// Do calls use with a parser that no other goroutine has. It waits until one is free or ctx ends. A call of Do inside
// use can wait forever; pass the parser on instead.
func (p *Pool) Do(ctx context.Context, use func(*Parser) error) error {
	select {
	case parser := <-p.parsers:
		defer func() { p.parsers <- parser }()
		return use(parser)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Each calls use for every index below n, on as many goroutines as the pool has parsers, and returns the first error,
// also a panic of use. After an error or the end of ctx no further index starts.
func (p *Pool) Each(ctx context.Context, n int, use func(ctx context.Context, parser *Parser, i int) error) error {
	group, ctx := errgroup.WithContext(ctx)
	var next atomic.Int64
	for range min(n, cap(p.parsers)) {
		group.Go(func() error {
			return p.Do(ctx, func(parser *Parser) error {
				for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
					if err := ctx.Err(); err != nil {
						return err
					}
					if err := guard.Safely(func() error { return use(ctx, parser, i) }); err != nil {
						return err
					}
				}
				return nil
			})
		})
	}
	return group.Wait()
}
