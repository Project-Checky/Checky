package syntax_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/syntax"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func TestPoolGivesTheSameResultAsOneParser(t *testing.T) {
	sources := []struct {
		grammar syntax.Grammar
		source  string
	}{{syntax.Java, javaSource}, {syntax.TypeScript, typescriptSource}, {syntax.Go, goSource}, {syntax.PHP, phpSource}}
	const size, files = 3, 200
	var active, most atomic.Int32
	found := make([]*syntax.Symbols, files)
	err := syntax.NewPool(size).Each(t.Context(), files, func(ctx context.Context, parser *syntax.Parser, i int) error {
		now := active.Add(1)
		defer active.Add(-1)
		for old := most.Load(); now > old && !most.CompareAndSwap(old, now); old = most.Load() {
		}
		var err error
		file := sources[i%len(sources)]
		found[i], err = parser.Symbols(ctx, file.grammar, []byte(file.source))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if most.Load() > size {
		t.Errorf("%d files at the same time", most.Load())
	}
	for i, symbols := range found {
		file := sources[i%len(sources)]
		equal(t, string(file.grammar), symbols, symbolsOf(t, file.grammar, file.source))
	}
}

func TestPoolStopsAtAnError(t *testing.T) {
	broken := errors.New("no such blob")
	pool := syntax.NewPool(1)
	calls := 0
	err := pool.Each(t.Context(), 10, func(context.Context, *syntax.Parser, int) error {
		calls++
		return broken
	})
	if !errors.Is(err, broken) || calls != 1 {
		t.Errorf("got %v after %d calls", err, calls)
	}
	// The parser is back in the pool.
	if err := pool.Do(t.Context(), func(*syntax.Parser) error { return nil }); err != nil {
		t.Error(err)
	}
}

func TestPoolWaitsNoLongerThanItsContext(t *testing.T) {
	pool := syntax.NewPool(1)
	err := pool.Do(t.Context(), func(*syntax.Parser) error {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		return pool.Do(ctx, func(*syntax.Parser) error {
			t.Error("the only parser is in use")
			return nil
		})
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}

func TestParserStopsWithItsContext(t *testing.T) {
	source := []byte("class A {" + strings.Repeat("int f(int a) { return a > 1 ? f(a - 1) : 0; }\n", 200_000) + "}")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond) // the whole file takes seconds
	defer cancel()
	parser := syntax.NewParser()
	if _, err := parser.Symbols(ctx, syntax.Java, source); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
	// A parser that was stopped still reads the next file.
	symbols, err := parser.Symbols(t.Context(), syntax.Java, []byte("class B {}"))
	if err != nil || len(symbols.Types) != 1 {
		t.Errorf("after a stop: %v, %v", symbols, err)
	}
}

func TestUnknownGrammar(t *testing.T) {
	if _, err := syntax.NewParser().Symbols(t.Context(), "cobol", nil); err == nil {
		t.Error("no error")
	}
}

// A panic in another goroutine than that of the run would end the process, and with it the round.
func TestAPanicInThePoolFailsOnlyItsRun(t *testing.T) {
	t.Parallel()
	pool := syntax.NewPool(2)
	parses := func(id string, use func()) thinker.Thinker {
		return thinkertest.Fake{
			Manifest: thinker.Manifest{ID: id, Type: thinker.Feeder, Frame: note.RepoFrame, Produces: []string{"question"}, Sources: []string{"a test"}},
			OnRun: func(ctx context.Context, _ *thinker.Run) error {
				return pool.Each(ctx, 20, func(context.Context, *syntax.Parser, int) error {
					use()
					return nil
				})
			},
		}.Thinker()
	}
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	report := bench.Run(t, parses("t.a", func() { panic("odd file") }), parses("t.b", func() {}))
	if len(report.Lines) != 2 || report.Lines[0].Status != board.Failed || report.Lines[1].Status != board.Done {
		t.Fatalf("got %+v", report.Lines)
	}
	if text := report.Lines[0].Error; !strings.HasPrefix(text, "panic: odd file") || !strings.Contains(text, "pool_test.go") {
		t.Errorf("the run does not say where: %s", text)
	}
}
