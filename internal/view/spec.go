// Package view holds view specs: the catalogue of components, the check of a spec, and the board query.
//
// A view spec says which components show which notes and which queries. It never holds a number, a graph or code
// itself: the dashboard fetches those from the board. So a view cannot state a wrong fact, only choose badly.
//
// docs/views.md is the reference. The dashboard implements the same queries in TypeScript.
package view

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"iter"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
)

// Board is what the check of a view reads. A *board.Reader has it.
type Board interface {
	Lister
	Get(ctx context.Context, id string) (*note.Note, error)
	GetMany(ctx context.Context, ids []string) ([]*note.Note, error)
	IsCurrent(ctx context.Context, id string) (bool, error)
}

var _ Board = (*board.Reader)(nil)

// Spec is a view spec: a title and blocks. A model writes it, so it may be any JSON value until Validate finds no
// problem.
type Spec struct {
	root any
}

// Parse reads a spec from JSON text. The error only says that the text is no JSON.
func Parse(text []byte) (Spec, error) {
	root, err := Decode(text)
	return Spec{root: root}, err
}

// Of returns the spec of a view that a note holds. It shares nothing with the note.
func Of(title string, blocks []kind.Object) (Spec, error) {
	text, err := json.Marshal(struct {
		Title  string        `json:"title"`
		Blocks []kind.Object `json:"blocks"`
	}{title, blocks})
	if err != nil {
		return Spec{}, fmt.Errorf("read a view: %w", err)
	}
	return Parse(text)
}

// Parts returns the title and the blocks, and false when the spec has no text as title or no list of blocks.
func (s Spec) Parts() (title string, blocks []any, ok bool) {
	root, isObject := s.root.(*Object)
	if !isObject {
		return "", nil, false
	}
	title, hasTitle := root.Value("title").(string)
	blocks, hasBlocks := root.Value("blocks").([]any)
	return title, blocks, hasTitle && hasBlocks
}

// Blocks returns the blocks for the payload of a note. Entries that are no block are left out.
func (s Spec) Blocks() []kind.Object {
	out := []kind.Object{}
	for _, block := range objects(s.blocks()) {
		out = append(out, kind.ObjectOf(block))
	}
	return out
}

func (s Spec) blocks() any {
	if root, ok := s.root.(*Object); ok {
		return root.Value("blocks")
	}
	return nil
}

// objects returns the objects of a list with their places, nothing for another value.
func objects(list any) iter.Seq2[int, *Object] {
	return func(yield func(int, *Object) bool) {
		values, _ := list.([]any)
		for i, value := range values {
			if object, ok := value.(*Object); ok && !yield(i, object) {
				return
			}
		}
	}
}

// NamedNotes returns the id of every note the spec names, in the order of the blocks, each once. A query with an
// equality filter on "id" selects that one note, so it names it too (docs/adr/0183).
func (s Spec) NamedNotes() []string { return namedNotes(s.blocks()) }

func namedNotes(blocks any) []string {
	ids := []string{}
	seen := make(map[string]bool)
	walkIDs(blocks, func(id string) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	})
	return ids
}

func walkIDs(blocks any, visit func(id string)) {
	visitText := func(value any) {
		if id, ok := value.(string); ok {
			visit(id)
		}
	}
	for _, block := range objects(blocks) {
		component, _ := componentOf(block)
		for _, p := range component.props {
			value := block.Value(p.name)
			switch p.typ {
			case noteProp:
				visitText(value)
			case notesProp:
				list, _ := value.([]any)
				for _, id := range list {
					visitText(id)
				}
			case queryProp:
				if query, ok := value.(*Object); ok {
					if where, ok := query.Value("where").(*Object); ok {
						visitText(where.Value("id"))
					}
				}
			case blocksProp:
				walkIDs(value, visit)
			case tabsProp:
				for _, tab := range objects(value) {
					walkIDs(tab.Value("blocks"), visit)
				}
			}
		}
	}
}

// block is a block of a spec with its place in it.
type block struct {
	*Object

	path string
}

// allBlocks returns every block of a spec, nested ones too, each before those inside it.
func allBlocks(blocks any, path string) iter.Seq[block] {
	return func(yield func(block) bool) { walkBlocks(blocks, path, yield) }
}

func walkBlocks(blocks any, path string, yield func(block) bool) bool {
	for i, object := range objects(blocks) {
		here := fmt.Sprintf("%s[%d]", path, i)
		if !yield(block{object, here}) || !walkBlocks(object.Value("blocks"), here+".blocks", yield) {
			return false
		}
		for j, tab := range objects(object.Value("tabs")) {
			if !walkBlocks(tab.Value("blocks"), fmt.Sprintf("%s.tabs[%d].blocks", here, j), yield) {
				return false
			}
		}
	}
	return true
}

// graphProp returns the prop with the snapshot or pair of a component that draws a module graph.
func graphProp(b block) (name string, frame note.FrameType, ok bool) {
	component, _ := b.Value("component").(string)
	switch component {
	case "ModuleMap", "GraphFocus":
		return "snapshot", note.SnapshotFrame, true
	case "DiffGraph":
		return "pair", note.PairFrame, true
	}
	return "", "", false
}

// GraphFrameKeys returns the keys of the frames that have a module graph, by "<type>:<label>".
func GraphFrameKeys(frames []note.Frame) map[string]string {
	keys := make(map[string]string)
	for _, f := range frames {
		if !f.Light && (f.Type == note.SnapshotFrame || f.Type == note.PairFrame) {
			keys[string(f.Type)+":"+f.Label] = f.Key
		}
	}
	return keys
}

// NamedGraphFrames returns the key behind each graph the spec names by a label, by "<type>:<label>", nil for a label
// without a graph. frames comes from GraphFrameKeys. A label can move to another commit, so an answer about the past
// keeps what it meant.
func (s Spec) NamedGraphFrames(frames map[string]string) map[string]*string {
	bindings := make(map[string]*string)
	for b := range allBlocks(s.blocks(), "blocks") {
		prop, frame, ok := graphProp(b)
		if !ok {
			continue
		}
		label, ok := b.Value(prop).(string)
		if !ok {
			continue
		}
		ref := string(frame) + ":" + label
		bindings[ref] = nil
		if key, found := frames[ref]; found {
			bindings[ref] = &key
		}
	}
	return bindings
}
