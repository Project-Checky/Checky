package view

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
)

// Component is a building block of a view.
type Component struct {
	Name        string
	Description string

	props []prop
}

type prop struct {
	name     string
	typ      propType
	optional bool
	kind     string // of the notes the prop takes. "": any
}

// propType says what a prop takes, in the words of the prompt.
type propType string

const (
	textProp          propType = "text"
	noteProp          propType = "note id"
	notesProp         propType = "[note id]"
	queryProp         propType = "query"
	fieldProp         propType = "field"
	fieldsProp        propType = "[field]"
	rowsProp          propType = "field that holds a list or an object"
	fieldOrFieldsProp propType = "field | [field]"
	prepareProp       propType = "{filter?, derive?, group?, sort?, limit?}"
	showProp          propType = `{field: "bar" | "badge" | "delta"}`
	markProp          propType = `"line" | "bar"`
	snapshotProp      propType = "snapshot label"
	pairProp          propType = "pair label"
	moduleProp        propType = "module name"
	modulesProp       propType = "[module name]"
	blocksProp        propType = "[block]"
	tabsProp          propType = "[{title, blocks}]"
)

// components is the catalogue, in the order a model reads it.
var components = []Component{
	// domain components: they know what a finding, a module or a decision is
	{
		Name:        "FindingList",
		Description: "Ranked findings, each with its measurements, its judgment and the way to its code.",
		props: []prop{
			{name: "notes", typ: notesProp, kind: "finding.ranked"},
		},
	},
	{
		Name:        "ModuleMap",
		Description: "The modules of the repository and their dependencies at one snapshot (default: the latest).",
		props: []prop{
			{name: "snapshot", typ: snapshotProp, optional: true},
			{name: "highlight", typ: modulesProp, optional: true},
		},
	},
	{
		Name:        "GraphFocus",
		Description: "One module with the modules it uses and the modules that use it.",
		props: []prop{
			{name: "module", typ: moduleProp},
			{name: "snapshot", typ: snapshotProp, optional: true},
		},
	},
	{
		Name:        "DiffGraph",
		Description: "What changed in the module graph between two snapshots (default: from the first to the last snapshot).",
		props: []prop{
			{name: "pair", typ: pairProp, optional: true},
		},
	},
	{
		Name:        "AdrTimeline",
		Description: "Architecture decisions in order of time. List note ids for a scoped question or a cutoff.",
		props: []prop{
			{name: "notes", typ: notesProp, optional: true, kind: "adr"},
		},
	},
	{
		Name:        "CodeExcerpt",
		Description: "The lines of code of one code.span note.",
		props: []prop{
			{name: "note", typ: noteProp, kind: "code.span"},
		},
	},
	{
		Name:        "MascotCallout",
		Description: "The mascot points at one note. Without text it says the summary of the note.",
		props: []prop{
			{name: "note", typ: noteProp},
			{name: "text", typ: textProp, optional: true},
		},
	},
	// generic components: a board query plus a mapping of fields
	{
		Name: "Table",
		Description: `One row per note of the query. With rows (a list or object inside the payload, for example "signals" or ` +
			`"mix.rows"): one row per entry of it, and columns name fields of an entry. show: how a column is drawn: ` +
			`"bar" a bar beside the number, sized against the largest of the column; "badge" a pill for a word of few ` +
			`values; "delta" a number with its sign and an arrow. title: a short heading in plain words.`,
		props: []prop{
			{name: "query", typ: queryProp},
			{name: "columns", typ: fieldsProp},
			{name: "rows", typ: rowsProp, optional: true},
			{name: "prepare", typ: prepareProp, optional: true},
			{name: "show", typ: showProp, optional: true},
			{name: "title", typ: textProp, optional: true},
		},
	},
	{
		Name: "Chart",
		Description: "A line or bar chart over the notes of the query. With rows: one mark per entry of that list, and x, y and " +
			"color name fields of an entry. y may be a list of fields: then every field gets a small chart of its own, " +
			"side by side. title: a short heading in plain words.",
		props: []prop{
			{name: "query", typ: queryProp},
			{name: "mark", typ: markProp},
			{name: "x", typ: fieldProp},
			{name: "y", typ: fieldOrFieldsProp},
			{name: "color", typ: fieldProp, optional: true},
			{name: "rows", typ: rowsProp, optional: true},
			{name: "prepare", typ: prepareProp, optional: true},
			{name: "title", typ: textProp, optional: true},
		},
	},
	{
		Name: "Cards",
		Description: "A row of tiles, one per note of the query or, with rows, one per entry of that list: label (a short name of " +
			"a few words, never a summary), value? (the number or the word that stands large), compare? (the number the " +
			"value is set against, a baseline or a before: the tile shows the change) and text? (one sentence below). " +
			"For a handful of things, from two to eight; one number alone belongs in the Text. title: a short heading in " +
			"plain words.",
		props: []prop{
			{name: "query", typ: queryProp},
			{name: "label", typ: fieldProp},
			{name: "value", typ: fieldProp, optional: true},
			{name: "compare", typ: fieldProp, optional: true},
			{name: "text", typ: fieldProp, optional: true},
			{name: "rows", typ: rowsProp, optional: true},
			{name: "prepare", typ: prepareProp, optional: true},
			{name: "title", typ: textProp, optional: true},
		},
	},
	{
		Name: "Compare",
		Description: `Before and after, one line per note or per entry: label, then a track with the two numbers "from" and "to" ` +
			"as points and the change between them. For a baseline against the latest value, or one snapshot against " +
			"another. At most twenty lines. title: a short heading in plain words.",
		props: []prop{
			{name: "query", typ: queryProp},
			{name: "label", typ: fieldProp},
			{name: "from", typ: fieldProp},
			{name: "to", typ: fieldProp},
			{name: "rows", typ: rowsProp, optional: true},
			{name: "prepare", typ: prepareProp, optional: true},
			{name: "title", typ: textProp, optional: true},
		},
	},
	{
		Name:        "Graph",
		Description: "The notes of the query as nodes and the relations between them as edges.",
		props: []prop{
			{name: "query", typ: queryProp},
		},
	},
	{
		Name:        "Timeline",
		Description: "The notes of the query on a time axis. The prop at names the field that holds the time.",
		props: []prop{
			{name: "query", typ: queryProp},
			{name: "at", typ: fieldProp},
		},
	},
	{
		Name: "Text",
		Description: "A short text. It may only name numbers that occur in the notes it lists. A blank line starts a new " +
			`paragraph, lines that start with "- " are a list, and **two stars** mark the few words that matter.`,
		props: []prop{
			{name: "text", typ: textProp},
			{name: "notes", typ: notesProp, optional: true},
		},
	},
	{
		Name:        "Stack",
		Description: "Blocks below each other.",
		props: []prop{
			{name: "blocks", typ: blocksProp},
		},
	},
	{
		Name:        "Columns",
		Description: "Two or three small blocks side by side, for example Cards beside a Chart.",
		props: []prop{
			{name: "blocks", typ: blocksProp},
		},
	},
	{
		Name:        "Section",
		Description: "A heading in plain words above blocks that belong together.",
		props: []prop{
			{name: "title", typ: textProp},
			{name: "blocks", typ: blocksProp},
		},
	},
	{
		Name:        "Tabs",
		Description: "Blocks behind tabs.",
		props: []prop{
			{name: "tabs", typ: tabsProp},
		},
	},
}

// Components returns the catalogue in its order. It is for tests that go through every component: they are in more than
// one package. The result is shared: do not change it.
func Components() []Component { return components }

func componentOf(block *Object) (Component, bool) {
	name, ok := block.Value("component").(string)
	if !ok {
		return Component{}, false
	}
	i := slices.IndexFunc(components, func(c Component) bool { return c.Name == name })
	if i < 0 {
		return Component{}, false
	}
	return components[i], true
}

func (c Component) prop(name string) (prop, bool) {
	i := slices.IndexFunc(c.props, func(p prop) bool { return p.name == name })
	if i < 0 {
		return prop{}, false
	}
	return c.props[i], true
}

func (c Component) has(name string) bool {
	_, found := c.prop(name)
	return found
}

// CatalogueText returns the components as text, one line each, for the prompt of a model.
func CatalogueText() string {
	lines := make([]string, len(components))
	for i, c := range components {
		props := make([]string, len(c.props))
		for j, p := range c.props {
			props[j] = p.String()
		}
		lines[i] = fmt.Sprintf("- %s {%s}: %s", c.Name, strings.Join(props, ", "), c.Description)
	}
	return strings.Join(lines, "\n")
}

func (p prop) String() string {
	text := p.name
	if p.optional {
		text += "?"
	}
	text += ": " + string(p.typ)
	if p.kind != "" {
		text += " of " + p.kind
	}
	return text
}

// IsPrivate reports whether a kind holds who asked what and what was answered (docs/adr/0228). No view built by a
// model may read these kinds, so a typed question of one login never reaches the prompt of another login's question
// (docs/adr/0298).
func IsPrivate(kindName string) bool {
	switch kindName {
	case "question", "answer", "persona":
		return true
	}
	return false
}

// QueryableKindsText returns the kinds a query may read, each with the payload fields its schema names.
func QueryableKindsText() string {
	var lines []string
	for _, spec := range kind.All() {
		if spec.OnlyLinked || IsPrivate(spec.Kind) {
			continue
		}
		var fields []string
		for _, field := range spec.Fields() {
			fields = append(fields, field.Name)
		}
		lines = append(lines, fmt.Sprintf("- %s: %s. %s", spec.Kind, strings.Join(fields, ", "), spec.Description))
	}
	return strings.Join(lines, "\n")
}

// QueryGrammar explains to a model how a query is written.
const QueryGrammar = `query = {"kind": kind, "where"?: {field: value}, "from"?: date, "to"?: date, "frame"?: frame, "limit"?: n}
- kind: one note kind. The query returns the current notes of this kind.
- where: every entry must match. The value is text, a number, true, false or null. A field that
  holds a list matches when the list contains the value.
- from, to: bounds on valid_from, both inclusive. "YYYY-MM-DD" or "YYYY-MM-DDTHH:MM:SSZ".
- frame: a snapshot label ("t0", "head"), a pair label ("t0..head") or "repo". Without it the
  notes of all snapshots are returned together.
- limit: the first n notes. The order is valid_from, then id.

field = "summary" | "valid_from" | "status" | "level" | "confidence" | "id"
      | "subject" (a list of "type:ref", for example "module:exam") | "subject.ref"
      | a payload field of the kind, dotted for nested values ("factors.severity").
        "payload.<name>" reaches a payload field that has the name of a base field.`

// PrepareGrammar explains to a model how the rows of a block are shaped.
const PrepareGrammar = `prepare = {"filter"?: {field: value}, "derive"?: [{"name": new field, "op": op, "of": [field, field]}],
           "group"?: {"by": field, "agg": [{"name": new field, "op": agg, "field"?: field}]},
           "sort"?: {"by": field, "dir"?: "asc" | "desc"}, "limit"?: n}
The dashboard runs these steps on the rows of the block, in this order: filter, derive, group, sort, limit.
So you prepare the data and every number is still computed from the board.
- filter: keep the rows where every entry matches. The value is text, a number, true or false (equal), a list
  (one of them) or {"gt" | "gte" | "lt" | "lte" | "ne": number}.
- derive: a new field per row from two fields a and b: "diff" a - b, "ratio" a / b, "pct_change" (a - b) / b
  (the change of a against b, shown as a signed percentage), "sum" a + b.
- group: one row per value of "by". agg: "count" (no field), "sum", "mean", "median", "min", "max" of a field.
  After a group the rows have only "by" and the new fields.
- sort, limit: order the rows and keep the first n. Use them: the most important row comes first.
A new field can be used like any field of the row: as a column, as y, as value.`

// The names a prepare and a show may use.
var (
	deriveOps  = []string{"diff", "ratio", "pct_change", "sum"}
	groupOps   = []string{"count", "sum", "mean", "median", "min", "max"}
	filterOps  = []string{"gt", "gte", "lt", "lte", "ne"}
	showStyles = []string{"bar", "badge", "delta"}
	marks      = []string{"line", "bar"}
)
