package thinker

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
)

// Registered is a thinker as the runner and the views get it.
type Registered struct {
	Thinker  Thinker
	Manifest Manifest
	Code     string // hash of the code it is made of, see HashSources
	Plugin   string // name of the plugin it comes from, "" for a built-in one
}

// Register reads the manifest of a thinker once.
func Register(t Thinker, code string) Registered {
	return Registered{Thinker: t, Manifest: t.Manifest(), Code: code}
}

// Source is the code of a package that thinkers are made of.
type Source struct {
	Package string // path inside the module: "internal/thinkers/history"
	Files   fs.FS  // its embedded *.go files
}

// HashSources returns the hash of the code of some packages, without their tests. It is part of the input set of the
// thinkers in them, so changed code runs again without a new version (docs/adr/0316). Code outside of the packages,
// such as the board, the gate or the kinds, is not part of it: a change there that alters results needs a new version.
func HashSources(sources ...Source) (string, error) {
	digest := sha256.New()
	ordered := slices.SortedFunc(slices.Values(sources), func(a, b Source) int { return strings.Compare(a.Package, b.Package) })
	for _, source := range ordered {
		names, err := fs.Glob(source.Files, "*.go")
		if err != nil {
			return "", fmt.Errorf("source of %s: %w", source.Package, err)
		}
		for _, name := range names { // sorted
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			text, err := fs.ReadFile(source.Files, name)
			if err != nil {
				return "", fmt.Errorf("source of %s: %w", source.Package, err)
			}
			_, _ = fmt.Fprintf(digest, "%s/%s %d\n%s", source.Package, name, len(text), text) // a hash takes everything
		}
	}
	return hex.EncodeToString(digest.Sum(nil))[:32], nil
}

// ExternalWriter is a command that writes run records of its own, beside the thinkers of the catalogue.
type ExternalWriter struct {
	ID       string
	Source   string // what it reads. A view draws it as a first input
	Produces []string
}

// AskWriter stands on the board as the thinker of a question somebody typed.
const AskWriter = "ask.cli"

// ExternalWriters returns the commands that write to a board.
func ExternalWriters() []ExternalWriter {
	return []ExternalWriter{{ID: AskWriter, Source: "question of a user", Produces: []string{"question"}}}
}

// CatalogError says that the manifests do not fit together.
type CatalogError struct {
	Reason string
}

func (e *CatalogError) Error() string { return e.Reason }

func catalogErrorf(format string, args ...any) error {
	return &CatalogError{Reason: fmt.Sprintf(format, args...)}
}

// DropStarved leaves out the thinkers that need a kind nobody writes, together with every thinker that then lacks an
// input. A partial catalogue, for example a test, still runs that way. dropped holds the ids of the thinkers left out.
func DropStarved(thinkers []Registered) (kept []Registered, dropped []string) {
	kept = slices.Clone(thinkers)
	for {
		written := make(map[string]bool)
		for _, t := range kept {
			for _, name := range t.Manifest.Produces {
				written[name] = true
			}
		}
		before := len(kept)
		kept = slices.DeleteFunc(kept, func(t Registered) bool {
			starved := slices.ContainsFunc(t.Manifest.Consumes, func(in Input) bool { return !in.Optional && !written[in.Kind] })
			if starved {
				dropped = append(dropped, t.Manifest.ID)
			}
			return starved
		})
		if len(kept) == before {
			slices.Sort(dropped)
			return kept, dropped
		}
	}
}

// Order checks the manifests and returns the thinkers in run order: each one behind the writers of the kinds it
// consumes, and among those that could run next the smallest id first. The error is a *CatalogError.
func Order(thinkers []Registered) ([]Registered, error) {
	byID := make(map[string]Registered, len(thinkers))
	writers := make(map[string][]string) // kind -> ids
	for _, t := range thinkers {
		m := t.Manifest
		if err := m.check(); err != nil {
			return nil, err
		}
		if _, twice := byID[m.ID]; twice {
			return nil, catalogErrorf("thinker id %s defined twice", m.ID)
		}
		byID[m.ID] = t
		for _, name := range m.Produces {
			writers[name] = append(writers[name], m.ID)
		}
	}
	readers := make(map[string][]string) // id -> ids of the thinkers that wait for it
	waiting := make(map[string]int)      // id -> how many writers it still waits for
	for _, t := range thinkers {
		id := t.Manifest.ID
		waiting[id] = 0
		for _, in := range t.Manifest.Consumes {
			if len(writers[in.Kind]) == 0 && !in.Optional {
				return nil, catalogErrorf("%s needs kind %s, but no thinker writes it", id, in.Kind)
			}
			for _, writer := range writers[in.Kind] {
				if writer != id && !slices.Contains(readers[writer], id) {
					readers[writer] = append(readers[writer], id)
					waiting[id]++
				}
			}
		}
	}
	return sortByInput(byID, readers, waiting)
}

func sortByInput(byID map[string]Registered, readers map[string][]string, waiting map[string]int) ([]Registered, error) {
	var ready []string
	for id, count := range waiting {
		if count == 0 {
			ready = append(ready, id)
		}
	}
	order := make([]Registered, 0, len(byID))
	for len(ready) > 0 {
		slices.Sort(ready)
		id := ready[0]
		ready = ready[1:]
		delete(waiting, id)
		order = append(order, byID[id])
		for _, reader := range readers[id] {
			waiting[reader]--
			if waiting[reader] == 0 {
				ready = append(ready, reader)
			}
		}
	}
	if len(waiting) > 0 {
		var stuck []string
		for id := range waiting {
			stuck = append(stuck, id)
		}
		slices.Sort(stuck)
		return nil, catalogErrorf("the note kinds form a cycle between: %s", strings.Join(stuck, ", "))
	}
	return order, nil
}

func (m Manifest) check() error {
	if m.ID == "" || m.Version == "" {
		return catalogErrorf("a thinker needs an id and a version: %q %q", m.ID, m.Version)
	}
	if !m.Type.valid() || m.Frame != note.RepoFrame && m.Frame != note.SnapshotFrame && m.Frame != note.PairFrame {
		return catalogErrorf("%s: unknown type or frame", m.ID)
	}
	for _, name := range m.Produces {
		if _, known := kind.Lookup(name); !known {
			return catalogErrorf("%s produces unknown kind %s", m.ID, name)
		}
	}
	for _, in := range m.Consumes {
		if _, known := kind.Lookup(in.Kind); !known {
			return catalogErrorf("%s consumes unknown kind %s", m.ID, in.Kind)
		}
		if in.Scope == OwnCommits && m.Frame == note.RepoFrame || in.Scope == History && m.Frame != note.SnapshotFrame {
			return catalogErrorf("%s: scope %s of %s does not fit the frame %s", m.ID, in.Scope, in.Kind, m.Frame)
		}
	}
	return nil
}
