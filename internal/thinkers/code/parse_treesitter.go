package code

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/syntax"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// maxErrorFiles is how many files with a syntax error the payload names.
const maxErrorFiles = 50

// parseTreesitter writes the imports, types and functions of every source file of a snapshot.
//
// It reads production and test files of the configured languages (Java, TypeScript, Go, PHP). Generated and other files
// are skipped. What the numbers count is written at syntax.Symbols.
//
// A file with syntax errors is still read (the parser recovers) and counted in syntax_errors. failed counts files that
// could not be read or parsed at all.
//
// Two snapshots share most of their files, so a blob is parsed once and its symbols are kept, see symbolCache. The
// result depends on the content only (docs/adr/0031).
type parseTreesitter struct {
	cache symbolCache
}

func (*parseTreesitter) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "parse.treesitter", Version: "1.2.0", Type: thinker.Deterministic, Level: 1, Stage: 1,
		Frame: note.SnapshotFrame, Detail: thinker.AllFrames,
		Consumes: thinker.Own("repo.snapshot"),
		Produces: []string{"code.symbols"},
	}
}

// EndRound forgets the files that no snapshot of the round had.
func (p *parseTreesitter) EndRound() { p.cache.endRound() }

// parsedFile is a file of the snapshot with what the parser made of it.
type parsedFile struct {
	entry  kind.SnapshotFile
	source source
}

func (p *parseTreesitter) Run(ctx context.Context, rc *thinker.Run) error {
	snapshots, err := rc.Inputs[kind.RepoSnapshot](ctx, "repo.snapshot")
	if err != nil {
		return err
	}
	own := slices.IndexFunc(snapshots, func(n thinker.Note[kind.RepoSnapshot]) bool { return n.Payload.Commit == rc.Frame.Commit })
	if own < 0 {
		return nil
	}
	snapshot := snapshots[own]
	tree, err := rc.Attachment[kind.SnapshotFiles](snapshot.Note)
	if err != nil {
		return err
	}
	var wanted []parsedFile
	var sources []source
	for _, entry := range tree.Files {
		grammar, ok := syntax.GrammarOf(entry.Path)
		if ok && deref(entry.Language) != "" && (entry.Role == config.RoleProduction || entry.Role == config.RoleTest) {
			file := parsedFile{entry, source{grammar, entry.Blob}}
			wanted = append(wanted, file)
			sources = append(sources, file.source)
		}
	}
	symbols, err := p.cache.read(ctx, rc.Git, sources)
	if err != nil {
		return err
	}
	return writeSymbols(rc, snapshot.ID, wanted, symbols)
}

func writeSymbols(rc *thinker.Run, snapshot string, wanted []parsedFile, symbols map[source]symbolsOrError) error {
	table := kind.SymbolTable{Files: make(map[string]kind.FileSymbols, len(wanted))}
	payload := kind.CodeSymbols{
		Commit: rc.Frame.Commit, Files: len(wanted),
		ByLanguage: make(map[string]kind.SymbolStats), ByRole: make(map[string]kind.SymbolStats),
	}
	var total kind.SymbolStats
	var failed unreadable
	for _, file := range wanted {
		entry, read := file.entry, symbols[file.source]
		if read.err != nil {
			failed.files = append(failed.files, unreadableFile{entry.Path, read.err})
			continue
		}
		found := read.symbols.FileSymbols
		found.Language = *entry.Language
		table.Files[entry.Path] = found
		if read.symbols.SyntaxError {
			payload.SyntaxErrors++
			if payload.SyntaxErrors <= maxErrorFiles {
				payload.SyntaxErrorFiles = append(payload.SyntaxErrorFiles, entry.Path)
			}
		}
		payload.ByLanguage[found.Language] = plus(payload.ByLanguage[found.Language], found)
		payload.ByRole[entry.Role] = plus(payload.ByRole[entry.Role], found)
		total = plus(total, found)
	}
	failed.report(rc, "code.symbols")
	payload.Parsed, payload.Failed = len(table.Files), len(failed.files)

	var parts []string
	for _, language := range slices.Sorted(maps.Keys(payload.ByLanguage)) {
		parts = append(parts, fmt.Sprintf("%d %s", payload.ByLanguage[language].Files, language))
	}
	summary := fmt.Sprintf("Symbols of %s at %s: %d of %d files parsed (%s), %d failed, %d lines, %d functions",
		rc.Repo.Name, rc.Frame.Label, payload.Parsed, payload.Files, cmp.Or(strings.Join(parts, ", "), "none"), payload.Failed,
		total.LOC, total.Functions)
	draft := rc.Draft("code.symbols", summary, payload, note.About("repo", rc.Repo.Name))
	draft.Attachment = table
	if _, err := rc.Emit(draft, thinker.From(snapshot)); err != nil {
		return err
	}
	rc.Logf("%s", summary)
	return nil
}

func plus(stats kind.SymbolStats, file kind.FileSymbols) kind.SymbolStats {
	stats.Files++
	stats.LOC += file.LOC
	stats.Functions += len(file.Functions)
	stats.Types += len(file.Types)
	return stats
}

// source is a blob and the grammar that reads it, which the name of the file decides.
type source struct {
	grammar syntax.Grammar
	blob    string
}

// symbolsOrError is the result for one source. One unreadable file must not stop the snapshot, so its error is a
// result as well, and it is kept: it would only happen again.
type symbolsOrError struct {
	symbols *syntax.Symbols
	err     error
}

// symbolCache keeps the symbols of the files of the last round. checky watch is one process that lives for days: it
// parses only the changed files of a new head, and the files of old heads do not pile up.
type symbolCache struct {
	mu    sync.Mutex
	files map[source]symbolsOrError
	used  map[source]bool // in this round
}

// read returns the symbols of every source and parses those that are not kept.
func (c *symbolCache) read(ctx context.Context, git *gitrepo.Repo, sources []source) (map[source]symbolsOrError, error) {
	found, missing := c.kept(sources)
	blobs := make([]string, len(missing))
	for i, s := range missing {
		blobs[i] = s.blob
	}
	parsed := make([]symbolsOrError, len(missing))
	err := eachBlob(ctx, git, blobs, func(ctx context.Context, parser *syntax.Parser, i int, read func() ([]byte, error)) error {
		var symbols *syntax.Symbols
		data, err := read()
		if err == nil {
			symbols, err = parser.Symbols(ctx, missing[i].grammar, data)
		}
		parsed[i] = symbolsOrError{symbols, err}
		return ctx.Err() // when the run is over every file fails, which says nothing about them
	})
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, s := range missing {
		c.files[s] = parsed[i]
		found[s] = parsed[i]
	}
	return found, nil
}

// kept returns what is known already, and the other sources, each once.
func (c *symbolCache) kept(sources []source) (found map[source]symbolsOrError, missing []source) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.files == nil {
		c.files, c.used = make(map[source]symbolsOrError), make(map[source]bool)
	}
	found = make(map[source]symbolsOrError, len(sources))
	asked := make(map[source]bool)
	for _, s := range sources {
		c.used[s] = true
		if kept, ok := c.files[s]; ok {
			found[s] = kept
		} else if !asked[s] {
			asked[s] = true
			missing = append(missing, s)
		}
	}
	return found, missing
}

func (c *symbolCache) endRound() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.used) == 0 { // an idle round of checky watch reads nothing, and the next one may need the files
		return
	}
	maps.DeleteFunc(c.files, func(s source, _ symbolsOrError) bool { return !c.used[s] })
	clear(c.used)
}
