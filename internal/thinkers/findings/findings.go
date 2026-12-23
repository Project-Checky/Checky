// Package findings holds the thinkers that detect conspicuous places, rank them and collect the code behind them.
package findings

import (
	"context"
	"embed"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/finding"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/hotspot"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/reviewrule"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

//go:embed *.go
var files embed.FS

// Thinkers returns the thinkers of this package.
func Thinkers() []thinker.Thinker {
	return []thinker.Thinker{
		detectorChange{},
		detectorReview{},
		detectorRules{},
		detectorStructure{},
		detectorUntested{},
		evidenceSpans{},
		rankScore{},
	}
}

// Sources returns the code the thinkers of this package are made of: this package and every shared library it uses.
func Sources() []thinker.Source {
	return []thinker.Source{
		{Package: "internal/thinkers/findings", Files: files},
		depgraph.Source, finding.Source, hotspot.Source, reviewrule.Source, stats.Source,
	}
}

// latest returns the last note of a kind in the frame of the run, or nil. It is for a kind the thinker does not
// declare, so its id belongs into the fingerprint.
func latest[T any](ctx context.Context, rc *thinker.Run, kindName string) (*thinker.Note[T], error) {
	notes, err := rc.Board.Notes(ctx, board.Query{Kind: kindName, Frames: []string{rc.Frame.Key}})
	if err != nil || len(notes) == 0 {
		return nil, err
	}
	n, err := thinker.As[T](notes[len(notes)-1])
	if err != nil {
		return nil, err
	}
	return &n, nil
}

// latestID returns the id of the note latest gives, nil without one.
func latestID(ctx context.Context, rc *thinker.Run, kindName string) (*string, error) {
	ids, err := rc.Board.NoteIDs(ctx, kindName, []string{rc.Frame.Key})
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return &ids[len(ids)-1], nil
}

// symbolsOf returns the symbols of the snapshot. Both are empty for a snapshot without a note.
func symbolsOf(ctx context.Context, rc *thinker.Run) (*thinker.Note[kind.CodeSymbols], kind.SymbolTable, error) {
	n, err := latest[kind.CodeSymbols](ctx, rc, "code.symbols")
	if err != nil || n == nil {
		return nil, kind.SymbolTable{}, err
	}
	table, err := rc.Attachment[kind.SymbolTable](n.Note)
	return n, table, err
}

// modulesOf returns the module of a file as a list, which is empty for a file without one.
func modulesOf(rc *thinker.Run, path string) []string {
	if module, _ := rc.Repo.Layout.Module(path); module != "" {
		return []string{module}
	}
	return nil
}
