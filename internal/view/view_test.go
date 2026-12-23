package view_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/scope"
	"github.com/Project-Checky/Checky/internal/view"
	"github.com/Project-Checky/Checky/internal/view/viewtest"
)

// reading is a small board with what the tests of a view name.
type reading struct {
	*board.Board

	frames []note.Frame
}

func stage(t *testing.T) reading {
	t.Helper()
	s := viewtest.NewStage(t)
	s.Run(t, viewtest.Stubs{})
	return reading{s.Board, viewtest.Frames(t, s.Board)}
}

func (r reading) of(t *testing.T, kindName string, frames ...string) []*note.Note {
	t.Helper()
	notes, err := r.Notes(t.Context(), board.Query{Kind: kindName, Frames: frames})
	if err != nil {
		t.Fatal(err)
	}
	return notes
}

func (r reading) ids(t *testing.T, kindName string) []string { return noteIDs(r.of(t, kindName)) }

// one returns the first note of a kind whose field has a value.
func (r reading) one(t *testing.T, kindName, field, value string) *note.Note {
	t.Helper()
	for _, n := range r.of(t, kindName) {
		if string(view.FieldValue(n, field)) == value {
			return n
		}
	}
	t.Fatalf("no %s note has %s = %s", kindName, field, value)
	return nil
}

func (r reading) validate(t *testing.T, spec any, frames []note.Frame, question ...*note.Note) []string {
	t.Helper()
	problems, err := specOf(t, spec).Validate(t.Context(), r, frames, question...)
	if err != nil {
		t.Fatal(err)
	}
	return problems
}

func specOf(t *testing.T, value any) view.Spec {
	t.Helper()
	text, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	return parse(t, text)
}

type object = map[string]any

func titled(title string, blocks ...any) object { return object{"title": title, "blocks": blocks} }

func equal(t *testing.T, want, got any) {
	t.Helper()
	if diff := cmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}
}

func contains(t *testing.T, problems []string, part string) {
	t.Helper()
	if !slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, part) }) {
		t.Errorf("%q does not say %q", problems, part)
	}
}

func TestTheExampleOfTheConceptIsValid(t *testing.T) {
	t.Parallel()
	r := stage(t)
	ranked := r.ids(t, "finding.ranked")
	spec := titled("Coupling between the modules",
		object{"component": "FindingList", "notes": ranked[:3]},
		object{
			"component": "Chart", "mark": "line", "x": "valid_from", "y": "value", "color": "subject.ref",
			"query": object{"kind": "metric.value", "where": object{"metric": "module.instability"}, "from": "2025-03-01", "to": "2026-11-28"},
		},
		object{
			"component": "Table", "columns": []string{"summary", "valid_from"},
			"query": object{"kind": "drift.item", "where": object{"subject": "module:exam"}},
		},
		object{"component": "MascotCallout", "note": ranked[0]},
	)
	equal(t, []string(nil), r.validate(t, spec, nil))
	equal(t, []string(nil), r.validate(t, spec, r.frames))
	equal(t, ranked[:3], specOf(t, spec).NamedNotes())
}

func TestEveryComponentWithAllItsPropsIsValid(t *testing.T) {
	t.Parallel()
	r := stage(t)
	ranked, span, decisions := r.ids(t, "finding.ranked"), r.ids(t, "code.span")[0], r.ids(t, "adr")
	query := object{"kind": "metric.value", "where": object{"metric": "module.instability", "level": 2}, "frame": "head", "limit": 5}
	spec := titled("A view",
		object{"component": "ModuleMap", "snapshot": "head", "highlight": []string{"billing"}},
		object{"component": "GraphFocus", "module": "orders", "snapshot": "t0"},
		object{"component": "DiffGraph", "pair": "t0..head"},
		object{"component": "AdrTimeline", "notes": decisions},
		object{"component": "CodeExcerpt", "note": span},
		object{"component": "Stack", "blocks": []any{
			object{"component": "Tabs", "tabs": []any{
				object{"title": "Table", "blocks": []any{object{"component": "Table", "query": query, "columns": []string{"subject.ref", "value"}}}},
				object{"title": "Graph", "blocks": []any{object{"component": "Graph", "query": object{"kind": "adr"}}}},
			}},
			object{"component": "Timeline", "query": object{"kind": "adr"}, "at": "date"},
			object{"component": "Text", "text": "The first finding is a cycle.", "notes": ranked[:1]},
		}},
	)
	equal(t, []string(nil), r.validate(t, spec, r.frames))
	equal(t, slices.Sorted(slices.Values(append(decisions, span, ranked[0]))), slices.Sorted(slices.Values(specOf(t, spec).NamedNotes())))
}

func TestWhatIsNotInTheCatalogueOrOnTheBoardIsRefused(t *testing.T) {
	t.Parallel()
	r := stage(t)
	ranked, metric := r.ids(t, "finding.ranked")[0], r.ids(t, "metric.value")[0]
	table := func(query object, columns ...any) object {
		query["kind"] = "metric.value"
		return object{"component": "Table", "query": query, "columns": columns}
	}
	chart := func(mark, y string) object {
		return object{"component": "Chart", "query": object{"kind": "metric.value"}, "mark": mark, "x": "valid_from", "y": y}
	}
	for _, test := range []struct {
		want   string
		block  object
		frames []note.Frame
	}{
		{"unknown component Sparkline", object{"component": "Sparkline"}, nil},
		{"n_0000000000000000 is not a current note", object{"component": "FindingList", "notes": []string{"n_0000000000000000"}}, nil},
		{"takes finding.ranked", object{"component": "FindingList", "notes": []string{metric}}, nil},
		{"needs the prop notes", object{"component": "FindingList"}, nil},
		{"has no prop where", object{"component": "FindingList", "notes": []string{ranked}, "where": object{}}, nil},
		{"kind metric.nope is not registered", object{"component": "Graph", "query": object{"kind": "metric.nope"}}, nil},
		{"kind git.commit is not exported", object{"component": "Graph", "query": object{"kind": "git.commit"}}, nil},
		{"colour is not a field of metric.value", table(object{}, "colour"), nil},
		{"nope is not a field", table(object{"where": object{"nope": 1}}, "value"), nil},
		{"nope is not a field", chart("bar", "nope"), nil},
		{"must be one of line, bar", chart("pie", "value"), nil},
		{"YYYY-MM-DD", table(object{"from": "March 2025"}, "value"), nil},
		{"limit", table(object{"limit": 0}, "value"), nil},
		{"no key order", table(object{"order": "value"}, "value"), nil},
		{"about a module payments", object{"component": "GraphFocus", "module": "payments"}, nil},
		{"t9 is not a snapshot", object{"component": "ModuleMap", "snapshot": "t9"}, r.frames},
		{"t9 is not a frame", table(object{"frame": "t9"}, "value"), r.frames},
	} {
		t.Run(test.want, func(t *testing.T) {
			t.Parallel()
			problems := r.validate(t, titled("A view", test.block), test.frames)
			contains(t, problems, test.want)
			if len(problems) != 1 {
				t.Errorf("%d problems: %q", len(problems), problems)
			}
		})
	}
	equal(t, []string{"title: must be a text"}, r.validate(t, object{"blocks": []any{}}, nil))
	equal(t, []string{"the view spec must be an object with title and blocks"}, r.validate(t, []any{}, nil))
}

func TestAMalformedSpecGivesProblems(t *testing.T) {
	t.Parallel()
	r := stage(t)
	for _, block := range []string{
		`null`, `7`, `"Text"`, `{}`, `{"component": ["Text"]}`, `{"component": 7}`,
		`{"component": "FindingList", "notes": "n_1"}`, `{"component": "FindingList", "notes": [1, null, {}]}`,
		`{"component": "FindingList", "notes": []}`, `{"component": "CodeExcerpt", "note": ["n_1"]}`,
		`{"component": "Text", "text": 5, "notes": [1]}`, `{"component": "Text", "text": "Look here.", "notes": 5}`,
		`{"component": "MascotCallout", "note": 5, "text": "Look at 12."}`,
		`{"component": "Table", "query": "metric.value", "columns": "value"}`,
		`{"component": "Table", "query": {"kind": "metric.value", "where": [], "frame": 5, "limit": "5", "from": 5}, "columns": [1]}`,
		`{"component": "Table", "query": {"kind": "metric.value", "where": {"value": {"gt": 1}}}, "columns": []}`,
		`{"component": "Chart", "query": {"kind": "metric.value"}, "mark": ["line"], "x": null, "y": {}}`,
		`{"component": "GraphFocus", "module": 5, "snapshot": []}`, `{"component": "ModuleMap", "highlight": "billing"}`,
		`{"component": "Stack", "blocks": {"component": "Text"}}`, `{"component": "Tabs", "tabs": []}`,
		`{"component": "Tabs", "tabs": [{"title": 1, "blocks": []}, "x", {"title": "T"}]}`,
	} {
		if problems := r.validate(t, titled("A view", jsontext.Value(block)), nil); len(problems) == 0 {
			t.Errorf("no problem with %s", block)
		}
	}
	for _, text := range []string{`null`, `5`, `"view"`, `[]`, `{"title": 5, "blocks": "x"}`, `{"title": "T", "blocks": [], "note": "x"}`} {
		if problems := r.validate(t, jsontext.Value(text), nil); len(problems) == 0 {
			t.Errorf("no problem with %s", text)
		}
		equal(t, []string{}, parse(t, jsontext.Value(text)).NamedNotes())
	}
}

func TestParseReadsOneValue(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", "not json", "{", `{"title": }`, "{} {}", `{"title": "a"`} {
		if _, err := view.Parse([]byte(text)); err == nil {
			t.Errorf("%q is read", text)
		}
	}
	// of a name that stands twice the last value counts
	title, blocks, ok := parse(t, jsontext.Value(` {"title": "a", "blocks": [{}], "title": "b"} `)).Parts()
	if title != "b" || len(blocks) != 1 || !ok {
		t.Errorf("read %q, %v, %v", title, blocks, ok)
	}
}

func TestNestingDeeperThanThreeIsRefused(t *testing.T) {
	t.Parallel()
	r := stage(t)
	text := object{"component": "Text", "text": "Deep."}
	stack := func(inner any) object { return object{"component": "Stack", "blocks": []any{inner}} }
	equal(t, []string(nil), r.validate(t, titled("A view", stack(stack(text))), nil))
	equal(t, []string{"blocks[0].blocks[0].blocks[0].blocks[0]: nesting deeper than 3"}, r.validate(t, titled("A view", stack(stack(stack(text)))), nil))
	tabs := object{"component": "Tabs", "tabs": []any{object{"title": "One", "blocks": []any{stack(stack(text))}}}}
	contains(t, r.validate(t, titled("A view", tabs), nil), "nesting deeper than 3")
}

func TestAnUnknownPayloadFieldCountsOnlyWhenACurrentNoteHasIt(t *testing.T) {
	t.Parallel()
	r := stage(t)
	table := func(columns ...string) []string {
		return r.validate(t, titled("A view", object{"component": "Table", "query": object{"kind": "metric.value"}, "columns": columns}), nil)
	}
	equal(t, []string(nil), table("trend", "details.ca", "payload.value", "unit")) // trend is an extra field of the stub
	contains(t, table("trendy"), "trendy is not a field")
	contains(t, table("details.zz"), "details.zz is not a field")
}

// TestATextNamesOnlyNumbersOfTheNotesItLists checks that the blocks use the rules of evidence.CheckText, whose own test
// has every wording.
func TestATextNamesOnlyNumbersOfTheNotesItLists(t *testing.T) {
	t.Parallel()
	r := stage(t)
	metric := r.one(t, "metric.value", "value", "0.75")
	hotspot := r.one(t, "finding.candidate", "detector", `"hotspot"`)
	text := func(words string, notes ...string) object {
		return object{"component": "Text", "text": words, "notes": notes}
	}
	callout := func(words string) object {
		return object{"component": "MascotCallout", "note": hotspot.ID, "text": words}
	}
	for _, test := range []struct {
		name  string
		block object
		want  string // "": no problem
	}{
		{"of the note", text("The instability of billing is 0.75.", metric.ID), ""},
		{"single digits", object{"component": "Text", "text": "There are 2 modules and 1 cycle."}, ""},
		{"rounded", text("The instability of billing is about 0.8.", metric.ID), "states the number 0.8"},
		{"as percent", text("The instability is 75 percent.", metric.ID), "states the number 75"},
		{"without a note", object{"component": "Text", "text": "We found 12 problems."}, "states the number 12"},
		{"ms", text("Latency rose to 42ms.", metric.ID), "states the number 42ms,"},
		{"x", text("Coupling grew 37x.", metric.ID), "states the number 37x,"},
		{"k", text("It has 120k lines.", metric.ID), "states the number 120k,"},
		{"s", text("The build takes 90s.", metric.ID), "states the number 90s,"},
		{"another unit", text("The instability of billing is 0.75x of the limit.", metric.ID), "states the number 0.75x,"},
		{"a name", text("Look at `PaymentService`.", metric.ID), "`PaymentService`"},
		{"a callout", callout("Its hotspot value is 0.97."), ""},
		{"another callout", callout("Its hotspot value is 0.99."), "states the number 0.99"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			problems := r.validate(t, titled("A view", test.block), nil)
			if test.want == "" {
				equal(t, []string(nil), problems)
			} else {
				contains(t, problems, test.want)
			}
		})
	}
}

func TestAReplacedNoteIsRefused(t *testing.T) {
	t.Parallel()
	s := viewtest.NewStage(t)
	s.Run(t, viewtest.Stubs{})
	r := reading{Board: s.Board}
	before := r.one(t, "finding.ranked", "score", "0.42")
	s.Run(t, viewtest.Stubs{Score: 0.43})
	if n, err := s.Board.Get(t.Context(), before.ID); n == nil || err != nil {
		t.Fatalf("the replaced note is gone: %v", err)
	}
	contains(t, r.validate(t, titled("A view", object{"component": "FindingList", "notes": []string{before.ID}}), nil), "is not a current note")
}

func TestRunQuery(t *testing.T) {
	t.Parallel()
	r := stage(t)
	run := func(q view.Query) []*note.Note {
		t.Helper()
		if q.Kind == "" {
			q.Kind = "metric.value"
		}
		notes, err := view.RunQuery(t.Context(), r, q, r.frames)
		if err != nil {
			t.Fatal(err)
		}
		return notes
	}
	where := func(fields ...string) view.Query {
		q := view.Query{Where: make(map[string]jsontext.Value)}
		for i := 0; i < len(fields); i += 2 {
			q.Where[fields[i]] = jsontext.Value(fields[i+1])
		}
		return q
	}
	same := func(name string, want, got []*note.Note) {
		t.Helper()
		if diff := cmp.Diff(noteIDs(want), noteIDs(got)); diff != "" {
			t.Errorf("%s: %s", name, diff)
		}
	}
	everything := run(view.Query{})
	if len(everything) != 8 || !slices.IsSortedFunc(everything, func(a, b *note.Note) int { return strings.Compare(a.ValidFrom+a.ID, b.ValidFrom+b.ID) }) {
		t.Errorf("everything is %v", noteIDs(everything))
	}
	instability := run(where("metric", `"module.instability"`))
	if len(instability) != 4 {
		t.Errorf("%d notes about the instability", len(instability))
	}
	billing := run(where("metric", `"module.instability"`, "subject", `"module:billing"`))
	if len(billing) != 2 || string(view.FieldValue(billing[0], "value")) != "0.5" || string(view.FieldValue(billing[1], "value")) != "0.75" {
		t.Fatalf("billing at t0, then head: %v", billing)
	}
	same("a ref and a number", billing[1:], run(where("subject.ref", `"billing"`, "value", "0.75")))
	same("inside an object", instability, run(where("details.ca", "1.0", "level", "2")))
	same("true is not 1", nil, run(where("value", "true")))

	head, t0 := run(view.Query{Frame: "head"}), run(view.Query{Frame: "t0"})
	same("the key of a frame", head, run(view.Query{Frame: viewtest.Frame(t, r.Board, "head").Key}))
	same("the first half", everything[:4], t0)
	same("the second half", everything[4:], head)
	same("from a day", head, run(view.Query{From: "2025-03-01"}))
	same("a day as upper bound includes that day", t0, run(view.Query{To: "2025-02-10"}))
	same("the day before", nil, run(view.Query{To: "2025-02-09"}))
	same("a second", t0, run(view.Query{From: viewtest.T0, To: viewtest.T0}))
	same("a limit", everything[:3], run(view.Query{Limit: 3}))

	inList := where("files", `"`+viewtest.OrderService+`"`) // a list matches when it contains the value
	inList.Kind = "finding.candidate"
	if found := run(inList); len(found) != 2 || string(view.FieldValue(found[0], "detector")) != `"hotspot"` {
		t.Errorf("found %v", found)
	}
	same("a kind without notes", nil, run(view.Query{Kind: "question"}))
}

func TestFieldValue(t *testing.T) {
	t.Parallel()
	n := stage(t).one(t, "finding.ranked", "rank", "1")
	for field, want := range map[string]string{
		"subject": `["module:billing","module:orders"]`, "subject.ref": `["billing","orders"]`, "factors.severity": "0.9",
		"level": "2", "factors.nope": "null", "nope": "null", "id": `"` + n.ID + `"`, "status": `"active"`, "confidence": "null",
		"payload.rank": "1", "rank.of": "null", "summary": `"Fix 1: Cycle between billing and orders."`,
	} {
		if got := string(view.FieldValue(n, field)); got != want {
			t.Errorf("%s is %s, want %s", field, got, want)
		}
	}
}

func TestTheReferenceNamesEveryComponentAndQueryKey(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile(filepath.Join("..", "..", "docs", "views.md"))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"kind", "where", "from", "to", "frame", "limit"}
	for _, c := range view.Components() {
		names = append(names, c.Name)
		if !strings.Contains(view.CatalogueText(), "- "+c.Name+" ") {
			t.Errorf("the prompt does not name %s", c.Name)
		}
	}
	for _, name := range names {
		if !strings.Contains(string(text), "`"+name+"`") {
			t.Errorf("docs/views.md does not name %s", name)
		}
	}
}

// questionNote is a question that was just asked and is not on the board.
func questionNote(t *testing.T, text string) *note.Note {
	t.Helper()
	payload, err := json.Marshal(kind.Question{Text: &text})
	if err != nil {
		t.Fatal(err)
	}
	return &note.Note{ID: "n_question", Kind: "question", Summary: "Question: " + text, Payload: payload, ValidFrom: "2026-11-01T09:00:00Z"}
}

func TestHeadingsFollowTheRuleOfAText(t *testing.T) {
	t.Parallel()
	r := stage(t)
	metric := r.one(t, "metric.value", "metric", `"module.instability"`)
	text := object{"component": "Text", "text": "The instability of the module.", "notes": []string{metric.ID}}
	equal(t, []string(nil), r.validate(t, titled("Instability "+string(view.FieldValue(metric, "value")), text), nil))
	equal(t, []string{"title: states the number 37, which no listed note contains"}, r.validate(t, titled("Billing has 37 cycles", text), nil))
	tabs := object{"component": "Tabs", "tabs": []any{object{"title": "Billing has 82 cycles", "blocks": []any{text}}}}
	equal(t, []string{"blocks[0].tabs[0].title: states the number 82, which no listed note contains"}, r.validate(t, titled("Overview", tabs), nil))
	// a number of the question may stand in the title
	if problems := r.validate(t, titled("The year 2025", text), nil); len(problems) == 0 {
		t.Error("the title may state a number that nobody asked about")
	}
	equal(t, []string(nil), r.validate(t, titled("The year 2025", text), nil, questionNote(t, "What happened in 2025?")))
}

func TestAQueryFilterOnIDNamesTheNote(t *testing.T) {
	t.Parallel()
	r := stage(t)
	spec := func(id string) object {
		return titled("One value", object{"component": "Stack", "blocks": []any{object{
			"component": "Table", "query": object{"kind": "metric.value", "where": object{"id": id}}, "columns": []string{"value"},
		}}})
	}
	metric := r.ids(t, "metric.value")[0]
	equal(t, []string{metric}, specOf(t, spec(metric)).NamedNotes())
	equal(t, []string(nil), r.validate(t, spec(metric), nil))
	equal(t, []string{"blocks[0].blocks[0].query.where.id: n_0000000000000000 is not a current note on the board"},
		r.validate(t, spec("n_0000000000000000"), nil))
}

func TestGraphComponentsTakeOnlyKeySnapshots(t *testing.T) {
	t.Parallel()
	r := stage(t)
	frames := append(slices.Clone(r.frames), note.Frame{
		Type: note.SnapshotFrame, Key: "snap:light", Label: "2025-Q1", Commit: strings.Repeat("c", 40), Date: "2025-03-31T00:00:00Z", Light: true,
	})
	equal(t, []string(nil), r.validate(t, titled("A view", object{"component": "ModuleMap", "snapshot": "head"}), frames))
	equal(t, []string{"blocks[0].snapshot: 2025-Q1 is a light snapshot without a graph, use one of: t0, head"},
		r.validate(t, titled("A view", object{"component": "GraphFocus", "module": "orders", "snapshot": "2025-Q1"}), frames))
}

// queriesOf returns the queries of the blocks of the first tab of a spec, or of the spec without tabs.
func queriesOf(t *testing.T, spec view.Spec) []view.Query {
	t.Helper()
	type block struct {
		Query view.Query `json:"query"`
		Tabs  []struct {
			Blocks []struct {
				Query view.Query `json:"query"`
			} `json:"blocks"`
		} `json:"tabs"`
	}
	var queries []view.Query
	for _, b := range spec.Blocks() {
		one, err := kind.DecodeObject[block](b)
		if err != nil {
			t.Fatal(err)
		}
		if len(one.Tabs) == 0 {
			queries = append(queries, one.Query)
			continue
		}
		for _, inner := range one.Tabs[0].Blocks {
			queries = append(queries, inner.Query)
		}
	}
	return queries
}

func TestBindWritesScopeAndCutoffIntoEveryQuery(t *testing.T) {
	t.Parallel()
	r := stage(t)
	t0 := viewtest.Frame(t, r.Board, "t0")
	spec := specOf(t, titled("Orders", object{"component": "Tabs", "tabs": []any{object{"title": "A", "blocks": []any{
		object{
			"component": "Table", "query": object{"kind": "metric.value", "where": object{"metric": "module.instability"}},
			"columns": []string{"subject.ref", "value"},
		},
		object{"component": "Chart", "mark": "line", "x": "valid_from", "y": "value", "query": object{"kind": "metric.value", "to": "2099-01-01"}},
	}}}}))
	equal(t, []string(nil), spec.Bind(scope.Parse("module:orders"), t0.Date))
	queries := queriesOf(t, spec)
	if len(queries) != 2 {
		t.Fatalf("%d queries", len(queries))
	}
	for _, q := range queries {
		if string(q.Where["subject"]) != `"module:orders"` || q.To != t0.Date {
			t.Errorf("bound to %+v", q)
		}
		rows, err := view.RunQuery(t.Context(), r, q, r.frames)
		if err != nil || len(rows) == 0 {
			t.Fatalf("%d rows, %v", len(rows), err)
		}
		for _, n := range rows {
			if n.Frame != t0.Key || !slices.Equal(n.Refs("module"), []string{"orders"}) {
				t.Errorf("shows %q of %s", n.Summary, n.Frame)
			}
		}
	}
	other := specOf(t, titled("x", object{
		"component": "Table", "query": object{"kind": "metric.value", "where": object{"subject": "module:billing"}}, "columns": []string{"value"},
	}))
	equal(t, []string{"blocks[0].query.where: the question is about module:orders, the query reads module:billing"},
		other.Bind(scope.Parse("module:orders"), ""))
}

func outOfBounds(t *testing.T, r reading, spec object, limit, asOf string) []string {
	t.Helper()
	problems, err := specOf(t, spec).OutOfBounds(t.Context(), r, r.frames, scope.Parse(limit), asOf)
	if err != nil {
		t.Fatal(err)
	}
	return problems
}

func TestNotesAndGraphsOutsideScopeOrCutoffAreRefused(t *testing.T) {
	t.Parallel()
	r := stage(t)
	t0, head := viewtest.Frame(t, r.Board, "t0"), viewtest.Frame(t, r.Board, "head")
	late := r.of(t, "finding.ranked", head.Key)[0].ID
	billing := ""
	for _, n := range r.of(t, "metric.value", t0.Key) {
		if n.Subjects[0].Ref == "billing" {
			billing = n.ID
		}
	}
	problems := outOfBounds(t, r, titled("x",
		object{"component": "FindingList", "notes": []string{late}},
		object{"component": "MascotCallout", "note": billing},
		object{"component": "ModuleMap"},
		object{"component": "GraphFocus", "module": "billing", "snapshot": "t0"},
		object{"component": "DiffGraph", "pair": "t0..head"},
	), "module:orders", t0.Date)
	contains(t, problems, "note "+late+" is from 2026-10-05, after the cutoff")
	contains(t, problems, "note "+billing+" is not about module:orders")
	contains(t, problems, "blocks[2]: ModuleMap needs a snapshot that ends at the cutoff")
	contains(t, problems, "blocks[3]: the question is about the module orders, not billing")
	contains(t, problems, "blocks[4]: t0..head is from")
	equal(t, []string(nil), outOfBounds(t, r, titled("x", object{"component": "GraphFocus", "module": "orders", "snapshot": "t0"}), "module:orders", t0.Date))
}

func TestVisibleCodeMentionsNeedListedEvidence(t *testing.T) {
	t.Parallel()
	r := stage(t)
	span := r.ids(t, "code.span")[0]
	const text = "Inspect src/missing.py:7 and MissingSymbol()."
	problems := r.validate(t, titled(text,
		object{"component": "Text", "text": text},
		object{"component": "MascotCallout", "note": span, "text": text},
		object{"component": "Tabs", "tabs": []any{object{"title": text, "blocks": []any{object{"component": "Text", "text": "Overview"}}}}},
	), nil, questionNote(t, text))
	var places []string
	for _, p := range problems {
		place, _, _ := strings.Cut(p, ":")
		places = append(places, place)
		if !strings.Contains(p, "src/missing.py:7") {
			t.Errorf("%q does not name the line", p)
		}
	}
	equal(t, []string{"title", "blocks[0].text", "blocks[1].text", "blocks[2].tabs[0].title"}, places)
	spanText := func(words string) []string {
		return r.validate(t, titled("A view", object{"component": "Text", "text": words, "notes": []string{span}}), nil)
	}
	contains(t, spanText("Inspect MissingSymbol()."), "MissingSymbol")
	contains(t, spanText("Inspect "+viewtest.InvoiceService+":7."), "no note of the evidence pack shows that line")
	equal(t, []string(nil), spanText("Inspect "+viewtest.InvoiceService+":3 and InvoiceService."))
}

func TestABoundDecisionTimelineNeedsMatchingIDs(t *testing.T) {
	t.Parallel()
	r := stage(t)
	decision := r.ids(t, "adr")[0]
	open := titled("Decisions", object{"component": "AdrTimeline"})
	empty := titled("Decisions", object{"component": "AdrTimeline", "notes": []string{}})
	named := titled("Decisions", object{"component": "AdrTimeline", "notes": []string{decision}})
	needsIDs := []string{"blocks[0]: AdrTimeline needs decision note ids for a scope or cutoff"}
	equal(t, needsIDs, outOfBounds(t, r, open, "module:billing", ""))
	equal(t, needsIDs, outOfBounds(t, r, open, "", "2025-01-01"))
	equal(t, []string(nil), outOfBounds(t, r, open, "", ""))
	equal(t, needsIDs, outOfBounds(t, r, empty, "", "2025-01-01"))
	equal(t, []string{"note " + decision + " is not about module:billing"}, outOfBounds(t, r, named, "module:billing", ""))
	contains(t, outOfBounds(t, r, named, "", "2024-02-29"), "after the cutoff")
	equal(t, []string(nil), outOfBounds(t, r, named, "adr:ADR-0001", "2024-03-01"))
}

func TestBindingUsesTheEarlierInstantOnTheSameDay(t *testing.T) {
	t.Parallel()
	r := stage(t)
	const day, morning = "2026-10-05", "2026-10-05T09:00:00Z"
	for _, bounds := range [][2]string{{day, morning}, {morning, day}} {
		spec := specOf(t, titled("Earlier metrics", object{
			"component": "Table", "query": object{"kind": "metric.value", "to": bounds[0]}, "columns": []string{"summary"},
		}))
		equal(t, []string(nil), spec.Bind(scope.Scope{}, bounds[1]))
		q := queriesOf(t, spec)[0]
		equal(t, morning, q.To)
		notes, err := view.RunQuery(t.Context(), r, q, r.frames)
		if err != nil || len(notes) == 0 || slices.ContainsFunc(notes, func(n *note.Note) bool { return n.ValidFrom != viewtest.T0 }) {
			t.Errorf("shows %v, %v", notes, err)
		}
	}
}

func TestAQueryValueThatNoNoteHasIsRefused(t *testing.T) {
	t.Parallel()
	r := stage(t)
	table := func(query object) []string {
		query["kind"] = "metric.value"
		return r.validate(t, titled("A view", object{"component": "Table", "query": query, "columns": []string{"summary"}}), nil)
	}
	contains(t, table(object{"where": object{"metric": "module.hotspots"}}),
		"no metric.value note has metric = 'module.hotspots'; its values are: module.fan_in")
	// a value that exists passes, also when the bounds leave nothing; a number may match nothing
	equal(t, []string(nil), table(object{"where": object{"metric": "module.fan_in"}, "from": "2099-01-01"}))
	equal(t, []string(nil), table(object{"where": object{"value": 12345}}))
}

func TestAViewCannotQueryWhoAskedWhat(t *testing.T) {
	t.Parallel()
	r := stage(t)
	for _, private := range []string{"question", "answer", "persona"} {
		problems := r.validate(t, titled("A view", object{
			"component": "Table", "query": object{"kind": private, "where": object{"text": "Not a real question"}}, "columns": []string{"summary"},
		}), nil)
		contains(t, problems, "kind "+private+" holds what readers asked")
		if strings.Contains(strings.Join(problems, "\n"), "its values are") || strings.Contains(view.QueryableKindsText(), "- "+private+":") {
			t.Errorf("%s is shown: %q", private, problems)
		}
	}
}
