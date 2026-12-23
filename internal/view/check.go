package view

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/evidence"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// maxDepth is how deep blocks nest. Those inside Stack and Tabs count, the top level is depth 1.
const maxDepth = 3

// Validate checks a spec against the catalogue, the schemas of the kinds and the board, and returns the problems.
//
// With frames the labels of snapshots, pairs and frames are checked too, nil leaves that out. A visible heading follows
// the rule of a Text: the title against the notes the whole view names, the title of a tab against the notes its blocks
// name. question are notes whose numbers and references a heading may repeat.
func (s Spec) Validate(ctx context.Context, b Board, frames []note.Frame, question ...*note.Note) ([]string, error) {
	c := &checker{lookup: lookup{ctx: ctx, board: b, kinds: make(map[string][]*note.Note)}, frames: frames, question: question}
	c.spec(s.root)
	return c.problems, c.err
}

// checker collects the problems of one spec.
type checker struct {
	lookup

	frames   []note.Frame // nil: not checked
	question []*note.Note
	problems []string
}

// lookup reads the board for one check. It keeps the context and the first error of that one call, so the many small
// rules read like rules. After an error the problems mean nothing.
type lookup struct {
	ctx   context.Context
	board Board
	kinds map[string][]*note.Note // the current notes read so far
	err   error
}

func (l *lookup) ofKind(name string) []*note.Note {
	notes, found := l.kinds[name]
	if !found && l.err == nil {
		notes, l.err = l.board.Notes(l.ctx, board.Query{Kind: name})
		l.kinds[name] = notes
	}
	return notes
}

// sample returns the notes that show what the lists of a kind look like.
func (l *lookup) sample(name string) []*note.Note {
	notes := l.ofKind(name)
	return notes[max(0, len(notes)-40):]
}

func (l *lookup) many(ids []string) []*note.Note {
	if l.err != nil {
		return nil
	}
	var notes []*note.Note
	notes, l.err = l.board.GetMany(l.ctx, ids)
	return notes
}

// currentNote returns the note with an id, nil when the board has none or a newer one replaced it.
func (l *lookup) currentNote(id string) *note.Note {
	if l.err != nil {
		return nil
	}
	n, err := l.board.Get(l.ctx, id)
	if err != nil || n == nil {
		l.err = err
		return nil
	}
	current, err := l.board.IsCurrent(l.ctx, id)
	if l.err = err; !current {
		return nil
	}
	return n
}

func (l *lookup) hasModule(name string) bool {
	if l.err != nil {
		return true
	}
	subject := note.About("module", name)
	var notes []*note.Note
	notes, l.err = l.board.Notes(l.ctx, board.Query{Subject: &subject})
	return len(notes) > 0
}

func (c *checker) problem(path, format string, args ...any) {
	c.problems = append(c.problems, path+": "+fmt.Sprintf(format, args...))
}

func (c *checker) spec(root any) {
	spec, ok := root.(*Object)
	if !ok {
		c.problems = append(c.problems, "the view spec must be an object with title and blocks")
		return
	}
	for _, name := range unknownNames(spec, "title", "blocks") {
		c.problem("view", "unknown key %s", name)
	}
	if title, _ := spec.Value("title").(string); textutil.TrimSpace(title) == "" {
		c.problem("title", "must be a text")
	} else {
		c.heading(title, spec.Value("blocks"), "title")
	}
	c.blocks(spec.Value("blocks"), "blocks", 1)
}

// heading checks a title. It may state only what the notes below it, or the question, contain.
func (c *checker) heading(text string, blocks any, path string) {
	if problem := evidence.CheckText(text, c.many(namedNotes(blocks)), c.question); problem != "" {
		c.problem(path, "%s", problem)
	}
}

func (c *checker) blocks(value any, path string, depth int) {
	blocks, ok := value.([]any)
	if !ok {
		c.problem(path, "must be a list of blocks")
		return
	}
	for i, b := range blocks {
		c.block(b, fmt.Sprintf("%s[%d]", path, i), depth)
	}
}

// blockCheck is what the props of one block have in common.
type blockCheck struct {
	*Object

	component Component
	path      string
	depth     int
	kind      string // of the query. "": the block has none, or it was refused
	rows      string // the prop rows. "": one row per note
	shape     shape  // what the prop prepare makes of the rows
}

func (c *checker) block(value any, path string, depth int) {
	if depth > maxDepth {
		c.problem(path, "nesting deeper than %d", maxDepth)
		return
	}
	object, _ := value.(*Object)
	if object == nil {
		object = &Object{}
	}
	name, ok := object.Value("component").(string)
	if !ok {
		c.problem(path, "a block is an object with a component")
		return
	}
	component, ok := componentOf(object)
	if !ok {
		c.problem(path, "unknown component %s", name)
		return
	}
	b := blockCheck{Object: object, component: component, path: path, depth: depth}
	known := []string{"component"}
	for _, p := range component.props {
		known = append(known, p.name)
	}
	for _, unknown := range unknownNames(object, known...) {
		c.problem(path, "%s has no prop %s", name, unknown)
	}
	if query, stated := object.Lookup("query"); stated && component.has("query") {
		b.kind = c.query(query, path+".query")
	}
	if component.has("rows") {
		b.rows, _ = object.Value("rows").(string)
	}
	if prepare, stated := object.Lookup("prepare"); stated && b.kind != "" && component.has("prepare") {
		b.shape = c.prepare(prepare, b)
	}
	for _, p := range component.props {
		c.prop(p, b)
	}
	c.texts(b)
}

// texts checks the visible texts of a block.
func (c *checker) texts(b blockCheck) {
	if title, ok := b.Value("title").(string); ok && b.component.has("title") {
		if b.component.has("query") {
			c.heading(title, []any{b.Object}, b.path+".title")
		} else if b.component.has("blocks") { // the heading of a Section rests on the notes below it
			c.heading(title, b.Value("blocks"), b.path+".title")
		}
	}
	text, ok := b.Value("text").(string)
	if p, _ := b.component.prop("text"); !ok || p.typ != textProp {
		return
	}
	listed := []any{b.Value("note")}
	if b.component.has("notes") {
		listed, _ = b.Value("notes").([]any)
	}
	var ids []string
	for _, id := range listed {
		if id, ok := id.(string); ok {
			ids = append(ids, id)
		}
	}
	if problem := evidence.CheckText(text, c.many(ids), nil); problem != "" {
		c.problem(b.path+".text", "%s", problem)
	}
}

func (c *checker) prop(p prop, b blockCheck) {
	value, stated := b.Lookup(p.name)
	path := b.path + "." + p.name
	if !stated {
		if !p.optional {
			c.problem(b.path, "%s needs the prop %s", b.component.Name, p.name)
		}
		return
	}
	list, isList := value.([]any)
	switch p.typ {
	case notesProp, fieldsProp, modulesProp:
		if p.typ == fieldsProp && b.kind != "" && b.component.has("rows") {
			break
		}
		if !isList || !p.optional && len(list) == 0 {
			c.problem(path, "must be a list: %s", p.typ)
			return
		}
	}
	if !isList {
		list = []any{value}
	}
	switch p.typ {
	case textProp:
		if text, _ := value.(string); textutil.TrimSpace(text) == "" {
			c.problem(path, "must be a text")
		}
	case noteProp:
		c.note(value, p.kind, path)
	case notesProp:
		for _, id := range list {
			c.note(id, p.kind, path)
		}
	case fieldProp, fieldsProp, fieldOrFieldsProp:
		c.fields(p, value, list, b)
	case rowsProp:
		c.rows(value, b.kind, path)
	case showProp:
		c.show(value, b.Value("columns"), path)
	case markProp:
		if mark, _ := value.(string); !slices.Contains(marks, mark) {
			c.problem(path, "must be one of %s", strings.Join(marks, ", "))
		}
	case snapshotProp:
		c.label(value, note.SnapshotFrame, path)
	case pairProp:
		c.label(value, note.PairFrame, path)
	case moduleProp:
		c.module(value, path)
	case modulesProp:
		for _, name := range list {
			c.module(name, path)
		}
	case blocksProp:
		c.blocks(value, path, b.depth+1)
	case tabsProp:
		c.tabs(value, path, b.depth)
	case queryProp, prepareProp: // checked before the fields, which may name what they make
	}
}

// fields checks a prop that names fields. Only a block that can have rows takes a prepare, and only its fields must
// hold one value.
func (c *checker) fields(p prop, value any, list []any, b blockCheck) {
	path := b.path + "." + p.name
	if b.kind == "" || !b.component.has("rows") {
		switch p.typ {
		case fieldProp:
			c.field(value, b.kind, path)
		case fieldsProp:
			for _, field := range list {
				c.field(field, b.kind, path)
			}
		}
		return
	}
	for _, field := range list {
		name, _ := field.(string)
		switch {
		case name == "":
			c.problem(path, "a field is a text")
		case b.shape.grouped != nil:
			if !b.shape.grouped[name] {
				c.problem(path, "after the group the rows have only: %s", b.shape.groupedNames())
			}
		case !b.shape.made[name]:
			c.source(field, b, path)
		}
	}
}

func (c *checker) tabs(value any, path string, depth int) {
	tabs, _ := value.([]any)
	if len(tabs) == 0 {
		c.problem(path, "must be a list of {title, blocks}")
		return
	}
	for i, value := range tabs {
		here := fmt.Sprintf("%s[%d]", path, i)
		tab, ok := value.(*Object)
		if !ok {
			tab = &Object{}
		}
		title, hasTitle := tab.Value("title").(string)
		blocks, hasBlocks := tab.Lookup("blocks")
		if !hasTitle || !hasBlocks || tab.Len() != 2 {
			c.problem(here, "a tab is {title, blocks}")
			continue
		}
		c.heading(title, blocks, here+".title")
		c.blocks(blocks, here+".blocks", depth+1)
	}
}

func (c *checker) note(value any, kindName, path string) {
	var n *note.Note
	if id, ok := value.(string); ok {
		n = c.currentNote(id)
	}
	if n == nil {
		c.problem(path, "%s is not a current note on the board", shown(value))
	} else if kindName != "" && n.Kind != kindName {
		c.problem(path, "%s is a %s note, this prop takes %s", n.ID, n.Kind, kindName)
	}
}

func (c *checker) module(value any, path string) {
	if name, ok := value.(string); !ok || !c.hasModule(name) {
		c.problem(path, "no note on the board is about a module %s", shown(value))
	}
}

func (c *checker) label(value any, typ note.FrameType, path string) {
	label, _ := value.(string)
	if label == "" {
		c.problem(path, "must be a %s label", typ)
		return
	}
	if c.frames == nil {
		return
	}
	var keyLabels []string
	found := false
	for _, f := range c.frames {
		if f.Type != typ {
			continue
		}
		found = found || f.Label == label
		if !f.Light {
			keyLabels = append(keyLabels, f.Label)
		}
	}
	if !found {
		c.problem(path, "%s is not a %s of this repository", label, typ)
	} else if !slices.Contains(keyLabels, label) { // the dashboard draws graphs only for key frames (docs/adr/0183)
		c.problem(path, "%s is a light %s without a graph, use one of: %s", label, typ, strings.Join(keyLabels, ", "))
	}
}

// query checks a query and returns its kind when a view may query it, so the fields can be checked.
func (c *checker) query(value any, path string) string {
	query, _ := value.(*Object)
	if query == nil {
		query = &Object{}
	}
	name, ok := query.Value("kind").(string)
	if !ok {
		c.problem(path, "a query is an object with a kind")
		return ""
	}
	for _, unknown := range unknownNames(query, "kind", "where", "from", "to", "frame", "limit") {
		c.problem(path, "a query has no key %s", unknown)
	}
	spec, found := kind.Lookup(name)
	switch {
	case !found:
		c.problem(path, "kind %s is not registered", name)
		return ""
	case spec.OnlyLinked:
		c.problem(path, "kind %s is not exported, so a view cannot query it", name)
		return ""
	case IsPrivate(name):
		c.problem(path, "kind %s holds what readers asked, so a view cannot query it", name)
		return ""
	}
	if where, stated := query.Lookup("where"); stated {
		if conditions, ok := where.(*Object); ok {
			for field, wanted := range conditions.All() {
				c.condition(field, wanted, spec, path+".where")
			}
		} else {
			c.problem(path+".where", "must be an object {field: value}")
		}
	}
	for _, bound := range []string{"from", "to"} {
		if moment, stated := query.Lookup(bound); stated && !isMoment(moment) {
			c.problem(path+"."+bound, "must be a valid YYYY-MM-DD or YYYY-MM-DDTHH:MM:SSZ")
		}
	}
	if frame, stated := query.Lookup("frame"); stated {
		c.frame(frame, path+".frame")
	}
	c.limit(query, path)
	return name
}

func isMoment(value any) bool {
	text, ok := value.(string)
	if !ok || !datePattern.MatchString(text) {
		return false
	}
	_, err := isotime.ParseEnd(text)
	return err == nil
}

func (c *checker) frame(value any, path string) {
	name, _ := value.(string)
	if name == "" {
		c.problem(path, "must be a frame key or a label")
	} else if c.frames != nil && !slices.ContainsFunc(c.frames, func(f note.Frame) bool { return f.Key == name || f.Label == name }) {
		c.problem(path, "%s is not a frame of this repository", name)
	}
}

func (c *checker) limit(holder *Object, path string) {
	value, stated := holder.Lookup("limit")
	if limit, whole := wholeNumber(value); stated && (!whole || limit < 1) {
		c.problem(path+".limit", "must be a whole number from 1")
	}
}

// condition checks one entry of where.
func (c *checker) condition(field string, wanted any, spec *kind.Spec, path string) {
	c.field(field, spec.Kind, path)
	switch wanted := wanted.(type) {
	case *Object, []any:
		c.problem(path, "the value of %s must be text, a number, true, false or null", field)
		return
	case string:
		if field != "id" && field != "subject" && field != "subject.ref" {
			c.knownText(field, wanted, spec, path)
		}
	}
	if field == "id" { // selects one note: it must exist and be current, like a note prop
		c.note(wanted, spec.Kind, path+".id")
	}
}

// knownText refuses a text that no note of the kind has and that its schema does not name. It is a guess
// ("category": "hotspot"), and the block would show an empty table. A number or a subject may well match nothing
// (docs/adr/0245).
func (c *checker) knownText(field, wanted string, spec *kind.Spec, path string) {
	if declared, found := spec.Field(strings.TrimPrefix(field, payloadPrefix)); found && slices.Contains(declared.Enum, wanted) {
		return
	}
	notes, text := c.ofKind(spec.Kind), canonicalText(wanted)
	held := make(map[string]jsontext.Value)
	for _, n := range notes {
		value := FieldValue(n, field)
		if matches(value, text) {
			return
		}
		switch value.Kind() {
		case jsontext.KindNull:
		case jsontext.KindBeginArray:
			for _, item := range items(value) {
				held[string(item)] = item
			}
		default:
			held[string(value)] = value
		}
	}
	var values []string
	for _, raw := range held {
		value, err := Decode(raw)
		if err == nil {
			values = append(values, shown(value))
		}
	}
	slices.Sort(values)
	values = slices.Compact(values)
	list := "none"
	if len(values) > 0 {
		list = strings.Join(values[:min(8, len(values))], ", ")
		if len(values) > 8 {
			list += ", ..."
		}
	}
	c.problem(path, "no %s note has %s = %s; its values are: %s", spec.Kind, field, textutil.Quote(wanted), list)
}
