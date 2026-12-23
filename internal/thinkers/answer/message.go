package answer

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
	"github.com/Project-Checky/Checky/internal/view"
)

const (
	dataLimit     = 7000  // characters the data of one candidate may take in the prompt
	dataTotal     = 60000 // of all candidates together
	standingFrom  = 16    // a facts note behind this place among the candidates gets the short form of its data
	standingLimit = 2600
)

// message is the input of the model, in the order it reads it.
type message struct {
	Question       string      `json:"question"`
	Persona        string      `json:"persona"`
	Scope          string      `json:"scope"`
	AsOf           *string     `json:"as_of"`
	Intent         string      `json:"intent"`
	Snapshots      []string    `json:"snapshots"` // oldest first
	Pairs          []string    `json:"pairs"`
	GraphSnapshots []string    `json:"graph_snapshots"` // only key frames have a module graph on the dashboard
	GraphPairs     []string    `json:"graph_pairs"`
	Candidates     []candidate `json:"candidates"`
}

type candidate struct {
	ID      string       `json:"id"`
	Kind    string       `json:"kind"`
	Level   int          `json:"level"`
	Frame   string       `json:"frame"`
	Summary string       `json:"summary"`
	Subject []string     `json:"subject"`
	Data    *view.Object `json:"data,omitzero"` // what the payload holds, see outline
}

func (w *writer) message(candidates []*note.Note) (string, error) {
	data, err := outlines(candidates)
	if err != nil {
		return "", err
	}
	asked := w.question.Payload
	m := message{Question: w.text, Persona: w.routing.persona, Scope: asked.Scope, AsOf: asked.AsOf, Intent: w.routing.intent}
	labels := make(map[string]string)
	for _, f := range w.rc.Frames {
		labels[f.Key] = f.Label
		switch f.Type {
		case note.SnapshotFrame:
			m.Snapshots = append(m.Snapshots, f.Label)
			if !f.Light {
				m.GraphSnapshots = append(m.GraphSnapshots, f.Label)
			}
		case note.PairFrame:
			m.Pairs = append(m.Pairs, f.Label)
			if !f.Light {
				m.GraphPairs = append(m.GraphPairs, f.Label)
			}
		}
	}
	for _, n := range candidates {
		c := candidate{ID: n.ID, Kind: n.Kind, Level: n.Level, Frame: n.Frame, Summary: n.Summary, Data: data[n.ID]}
		if label, known := labels[n.Frame]; known {
			c.Frame = label
		}
		for _, s := range n.Subjects {
			c.Subject = append(c.Subject, s.Type+":"+s.Ref)
		}
		m.Candidates = append(m.Candidates, c)
	}
	text, err := json.Marshal(m, jsontext.WithIndent(" "))
	if err != nil {
		return "", fmt.Errorf("write a prompt: %w", err)
	}
	return string(text) + pageSection(asked.Context), nil
}

// pageSection returns the page of the user for the model, after the input. Without one the prompt has no such section.
func pageSection(page string) string {
	if page == "" {
		return ""
	}
	return "\n\n## What the user sees on the page\n\n" +
		"The user asked from a page of the dashboard. This is that page as text: its name and address, then its " +
		"boxes with their visible lines and the data of their charts, the boxes in view first. When the question " +
		"refers to it (\"this\", \"here\", \"the chart\", a box), relate the answer to what the user sees: show the " +
		"notes behind it. When it does not, answer the question alone. Note ids still come only from the candidates. " +
		"A section that starts with \"" + historyMark + "\" holds the last turns of the chat, newest last: a question may " +
		"refer to them, so resolve \"this\", \"it\", \"the second one\" from them first. " +
		"A section that starts with \"" + sourcesMark + "\" names the notes the box was built from. They are among the " +
		"candidates: look there first.\n\n" +
		page
}

// readView reads the view out of an answer. last is the view as the model wrote it, for the request that asks again.
func readView(result llm.Result) (spec view.Spec, last string, problems []string) {
	var answer struct {
		View jsontext.Value `json:"view"`
	}
	if err := result.Decode(&answer); err != nil {
		return spec, string(result.Data), []string{err.Error()}
	}
	text := []byte(answer.View)
	if len(text) == 0 {
		text = []byte("null")
	}
	last = string(text)
	if answer.View.Kind() == jsontext.KindString { // as the schema asks for it
		if err := json.Unmarshal(answer.View, &last); err != nil {
			return spec, last, []string{err.Error()}
		}
		text = []byte(last)
	}
	spec, err := view.Parse(text)
	if err != nil {
		return spec, last, []string{fmt.Sprintf("the view is not valid JSON: %v", err)}
	}
	return spec, last, nil
}

// outlines returns by id what the payloads of the candidates hold, as far as the prompt has room.
func outlines(candidates []*note.Note) (map[string]*view.Object, error) {
	type opened struct {
		*note.Note

		payload *view.Object
		room    int
	}
	var nested, plain []opened
	for i, n := range candidates {
		if n.Kind == "code.span" {
			continue
		}
		value, err := view.Decode(n.Payload)
		if err != nil {
			return nil, fmt.Errorf("payload of %s: %w", n.ID, err)
		}
		payload, ok := value.(*view.Object)
		if !ok {
			continue
		}
		one := opened{n, payload, dataLimit}
		// a facts note the search did not rank high is there to be known, not read: its lists and their fields
		if i >= standingFrom && slices.Contains(factKinds, n.Kind) {
			one.room = standingLimit
		}
		if holdsMore(payload) {
			nested = append(nested, one)
		} else {
			plain = append(plain, one)
		}
	}
	data := make(map[string]*view.Object)
	left := dataTotal
	// the notes that hold lists first: they are the ones a view cannot show without seeing inside
	for _, one := range slices.Concat(nested, plain) {
		if left <= 0 {
			break
		}
		found, err := outline(one.payload, one.room)
		if err != nil {
			return nil, err
		}
		if found == nil {
			continue
		}
		size, err := sizeOf(found)
		if err != nil {
			return nil, err
		}
		data[one.ID] = found
		left -= size
	}
	return data, nil
}

func holdsMore(payload *view.Object) bool {
	for _, value := range payload.All() {
		switch value.(type) {
		case []any, *view.Object:
			return true
		}
	}
	return false
}

func sizeOf(value *view.Object) (int, error) {
	text, err := prompt.JSON(value)
	return utf8.RuneCountInString(text), err
}

// outline returns what a payload holds, short enough for the prompt: the model sees what it can show. nil: nothing.
func outline(payload *view.Object, room int) (*view.Object, error) {
	var o outliner
	for _, texts := range []int{14, 6, 3} {
		o = outliner{texts: texts}
		o.collect(payload, "")
		out := &view.Object{}
		if o.values.Len() > 0 {
			out.Set("values", &o.values)
		}
		if len(o.lists) > 0 {
			lists := &view.Object{}
			for _, l := range o.lists {
				lists.Set(l.path, l.object(&l.fields))
			}
			out.Set("lists", lists)
		}
		size, err := sizeOf(out)
		if err != nil {
			return nil, err
		}
		if size <= room {
			if out.Len() == 0 {
				return nil, nil
			}
			return out, nil
		}
	}
	if len(o.lists) == 0 {
		return nil, nil
	}
	lists := &view.Object{}
	for _, l := range o.lists {
		names := slices.Sorted(slices.Values(l.fields.Names()))
		lists.Set(l.path, l.object(names[:min(40, len(names))]))
	}
	out := &view.Object{}
	out.Set("lists", lists)
	return out, nil
}

// outliner collects the single values of a payload by their path, and the lists with the fields of an entry.
type outliner struct {
	texts  int // how many texts of a field are shown
	values view.Object
	lists  []listOutline
}

type listOutline struct {
	path    string
	entries int
	fields  view.Object
}

func (l listOutline) object(fields any) *view.Object {
	out := &view.Object{}
	out.Set("entries", l.entries)
	out.Set("fields", fields)
	return out
}

func (o *outliner) collect(object *view.Object, prefix string) {
	for name, value := range object.All() {
		path := prefix + name
		switch value := value.(type) {
		case []any:
			if rows := objectsIn(value); len(rows) > 0 {
				o.addList(path, rows)
			} else {
				o.values.Set(path, shortList(value))
			}
		case *view.Object:
			inner := 0
			for _, v := range value.All() {
				if _, isObject := v.(*view.Object); isObject {
					inner++
				}
			}
			if value.Len() > 0 && inner == value.Len() || value.Len() > 8 && !holdsMore(value) {
				o.addList(path, rowsOf(value))
			} else {
				o.collect(value, path+".")
			}
		default:
			o.values.Set(path, shortText(value, 80))
		}
	}
}

func objectsIn(list []any) []*view.Object {
	var out []*view.Object
	for _, value := range list {
		if object, ok := value.(*view.Object); ok {
			out = append(out, object)
		}
	}
	return out
}

// rowsOf returns an object as rows, one per field, the way a block with the prop rows shows it.
func rowsOf(object *view.Object) []*view.Object {
	rows := make([]*view.Object, 0, object.Len())
	for name, value := range object.All() {
		row := &view.Object{}
		row.Set("key", name)
		if inner, ok := value.(*view.Object); ok {
			for field, v := range inner.All() {
				row.Set(field, v)
			}
		} else {
			row.Set("value", value)
		}
		rows = append(rows, row)
	}
	return rows
}

func shortList(list []any) []any {
	out := []any{}
	for _, value := range list[:min(4, len(list))] {
		out = append(out, shortText(value, 80))
	}
	if len(list) > 4 {
		out = append(out, fmt.Sprintf("... %d in all", len(list)))
	}
	return out
}

func shortText(value any, limit int) any {
	text, ok := value.(string)
	if !ok || utf8.RuneCountInString(text) <= limit {
		return value
	}
	return textutil.Truncate(text, limit-3) + "..."
}

// addList describes a list by the fields of an entry: the texts a field takes, or one example number.
func (o *outliner) addList(path string, rows []*view.Object) {
	seen := &view.Object{}
	for _, row := range rows[:min(300, len(rows))] {
		o.addRow(seen, row, "")
	}
	l := listOutline{path: path, entries: len(rows)}
	for name, value := range seen.All() {
		values, _ := value.([]any)
		if slices.ContainsFunc(values, func(v any) bool { _, isText := v.(string); return !isText }) {
			l.fields.Set(name, values[0])
			continue
		}
		var texts []any
		for _, v := range values[:min(o.texts, len(values))] {
			texts = append(texts, shortText(v, 60))
		}
		if len(values) > o.texts {
			texts = append(texts, "...")
		}
		l.fields.Set(name, texts)
	}
	o.lists = append(o.lists, l)
}

// addRow adds the single values of an entry to those seen, by dotted name. A list inside an entry is left out.
func (o *outliner) addRow(seen, row *view.Object, prefix string) {
	for name, value := range row.All() {
		switch value := value.(type) {
		case *view.Object:
			o.addRow(seen, value, prefix+name+".")
		case []any:
		default:
			values, _ := seen.Value(prefix + name).([]any)
			if len(values) <= o.texts && !slices.Contains(values, value) {
				values = append(values, value)
			}
			seen.Set(prefix+name, values)
		}
	}
}
