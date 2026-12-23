package gate_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/gate"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
)

const (
	since = "2025-01-02T00:00:00Z"
	sha   = "1a2b3c4d5e6f7a8b9c0d1a2b3c4d5e6f7a8b9c0d"
)

// notesBoard is a board of notes in memory.
type notesBoard map[string]*note.Note

func (b notesBoard) Has(_ context.Context, id string) (bool, error) { return b[id] != nil, nil }

func (b notesBoard) GetMany(_ context.Context, ids []string) ([]*note.Note, error) {
	var out []*note.Note
	for _, id := range ids {
		if b[id] != nil {
			out = append(out, b[id])
		}
	}
	return out, nil
}

// put checks a draft and places it on the board.
func (b notesBoard) put(t *testing.T, draft note.Draft) *note.Note {
	t.Helper()
	n := checked(t, draft, 0)
	b[n.ID] = n
	return n
}

func checked(t *testing.T, draft note.Draft, level int) *note.Note {
	t.Helper()
	c, err := gate.Check(draft, "repo", level)
	if err != nil {
		t.Fatal(err)
	}
	return c.Note
}

func submit(t *testing.T, b notesBoard, s gate.Submission) gate.Result {
	t.Helper()
	s.RunID, s.Thinker, s.RecordedAt = "r_test", "test", "2026-11-28T00:00:00Z"
	result, err := gate.Submit(t.Context(), b, s)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func reasons(result gate.Result) string {
	var out []string
	for _, r := range result.Rejected {
		out = append(out, r.Reason)
	}
	return strings.Join(out, " | ")
}

func persona(id string) note.Draft {
	p := kind.New[kind.Persona]()
	p.PersonaID, p.Title, p.ImplicitQuestion = id, id, "What matters?"
	return note.Draft{
		Kind: "persona", Summary: "Persona " + id, Subjects: []note.Subject{note.About("persona", id)}, Payload: p, ValidFrom: note.Always,
	}
}

func rule(id string) note.Draft {
	return note.Draft{
		Kind: "rule", Summary: "Rule " + id, Subjects: []note.Subject{note.About("rule", id)}, ValidFrom: note.Always,
		Payload: map[string]any{"rule_id": id, "title": id, "type": "forbidden_dependency"},
	}
}

func metric(summary string) note.Draft {
	return note.Draft{
		Kind: "metric.value", Summary: summary, Subjects: []note.Subject{note.About("repo", "r")}, ValidFrom: note.Always,
		Payload: map[string]any{"metric": "repo.files", "scope": "repo", "value": 1},
	}
}

func span(path string, start, end int, text string) note.Draft {
	return note.Draft{
		Kind: "code.span", Summary: "Lines of " + path, Subjects: []note.Subject{note.About("file", path)}, ValidFrom: since,
		Payload: map[string]any{"path": path, "start": start, "end": end, "text": text, "commit": sha},
		Locator: &note.Locator{Commit: sha, Path: path, Start: start, End: end},
	}
}

func derived(n, from *note.Note) note.Relation {
	return note.Relation{Src: n.ID, Dst: from.ID, Type: note.DerivedFrom}
}

func TestAnIDIsAContentHashOfTheNoteAndItsFrame(t *testing.T) {
	t.Parallel()
	a, b := checked(t, persona("cto"), 0), checked(t, persona("cto"), 0)
	if a.ID != b.ID || !strings.HasPrefix(a.ID, "n_") {
		t.Errorf("got %s and %s", a.ID, b.ID)
	}
	c, err := gate.Check(persona("cto"), "snap:abc", 0)
	if err != nil || c.Note.ID == a.ID {
		t.Errorf("the same statement in another frame is another note: %v", err)
	}
	reworded := persona("cto")
	reworded.Summary = "Persona cto, reworded"
	if d := checked(t, reworded, 0); d.ID == a.ID {
		t.Error("a changed summary is a new note")
	}
	result := submit(t, notesBoard{}, gate.Submission{Notes: []*note.Note{a, b}})
	if len(result.Accepted) != 1 || result.Accepted[0].Thinker != "test" || result.Accepted[0].RunID != "r_test" {
		t.Errorf("two equal notes are one: %+v", result)
	}
}

func TestCheckRefuses(t *testing.T) {
	t.Parallel()
	change := func(draft note.Draft, with func(*note.Draft)) note.Draft {
		with(&draft)
		return draft
	}
	for _, tt := range []struct {
		name   string
		draft  note.Draft
		reason string
	}{
		{"an unknown kind", change(persona("cto"), func(d *note.Draft) { d.Kind = "nope" }), "unknown kind nope"},
		{"a payload of another shape", change(persona("cto"), func(d *note.Draft) { d.Payload = map[string]any{"title": 1} }),
			"payload does not match the schema: persona_id: Field required"},
		{"a missing locator", change(span("a", 1, 1, "x"), func(d *note.Draft) { d.Locator = nil }), "kind code.span needs a locator"},
		{"an empty locator", change(span("a", 1, 1, "x"), func(d *note.Draft) { d.Locator = &note.Locator{} }), "kind code.span needs a locator"},
		{"a locator above E0", change(metric("m"), func(d *note.Draft) { d.Locator = &note.Locator{Commit: "c"} }), "only E0 notes may carry a locator"},
		{"an empty summary", change(persona("cto"), func(d *note.Draft) { d.Summary = " \n" }), "summary is empty"},
		{"no subject", change(persona("cto"), func(d *note.Draft) { d.Subjects = nil }), "subject must be a non-empty list of {type, ref}"},
		{"a subject without a ref", change(persona("cto"), func(d *note.Draft) { d.Subjects = []note.Subject{{Type: "repo"}} }),
			"subject must be a non-empty list of {type, ref}"},
		{"an unknown status", change(persona("cto"), func(d *note.Draft) { d.Status = "done" }), "unknown status done"},
		{"no start of validity", change(persona("cto"), func(d *note.Draft) { d.ValidFrom = "" }), "valid_from is missing"},
		{"a level the kind does not have", change(persona("cto"), func(d *note.Draft) { d.Level = new(3) }), "level E3 is not allowed for kind persona"},
		{"a finding without a key", note.Draft{
			Kind: "finding.candidate", Summary: "f", Subjects: []note.Subject{note.About("repo", "r")}, ValidFrom: since,
			Payload: map[string]any{"detector": "hub", "category": "architecture", "title": "t"},
		}, "a finding needs a finding_key"},
	} {
		_, err := gate.Check(tt.draft, "repo", 2)
		if refusal, ok := errors.AsType[*gate.Refusal](err); !ok || refusal.Reason != tt.reason {
			t.Errorf("%s: got %v, want %q", tt.name, err, tt.reason)
		}
	}
}

func TestAPayloadOfAnotherKindIsAMistakeInTheCode(t *testing.T) {
	t.Parallel()
	draft := persona("cto")
	draft.Payload = kind.Rule{}
	_, err := gate.Check(draft, "repo", 0)
	if _, refused := errors.AsType[*gate.Refusal](err); err == nil || refused {
		t.Errorf("got %v", err)
	}
}

func TestCheckFillsTheEnvelope(t *testing.T) {
	t.Parallel()
	draft := metric("  two\nlines ")
	draft.Attachment = map[string]any{"b": 1, "a": 2}
	c, err := gate.Check(draft, "repo", 0) // a level the kind does not have: the first one of the kind counts
	if err != nil {
		t.Fatal(err)
	}
	if n := c.Note; n.Level != 2 || n.Summary != "two lines" || n.Status != note.Active || n.TimeModel != kind.State || n.Attachment == "" {
		t.Errorf("got %+v", n)
	}
	if string(c.Attachment) != `{"a":2,"b":1}` {
		t.Errorf("attachment %s", c.Attachment)
	}
}

func TestARelationNeedsBothNotesAndAKnownType(t *testing.T) {
	t.Parallel()
	a := checked(t, persona("cto"), 0)
	result := submit(t, notesBoard{}, gate.Submission{Notes: []*note.Note{a}, Relations: []note.Relation{
		{Src: a.ID, Dst: "n_missing", Type: note.RelatesTo}, {Src: a.ID, Dst: a.ID, Type: "likes"},
	}})
	want := []note.Rejection{
		{What: "relation", Reason: "note n_missing is not on the board", Kind: "relates_to", Summary: a.ID + " -> n_missing"},
		{What: "relation", Reason: "unknown relation type likes", Kind: "likes", Summary: a.ID + " -> " + a.ID},
	}
	if len(result.Accepted) != 1 || len(result.Relations) != 0 || !slices.Equal(result.Rejected, want) {
		t.Errorf("got %+v", result)
	}
}

func TestANoteFallsWithTheSourceItStandsOn(t *testing.T) {
	t.Parallel()
	b := notesBoard{}
	onBoard := b.put(t, rule("a"))
	orphan := checked(t, metric("No source"), 2)
	child := checked(t, note.Draft{
		Kind: "finding.candidate", Summary: "Child", Subjects: []note.Subject{note.About("repo", "r")}, ValidFrom: note.Always, FindingKey: "hub:r",
		Payload: map[string]any{"detector": "hub", "category": "architecture", "title": "Child"},
	}, 2)
	ranked := checked(t, note.Draft{
		Kind: "finding.ranked", Summary: "Rank 1", Subjects: []note.Subject{note.About("repo", "r")}, ValidFrom: note.Always,
		Payload: map[string]any{"finding": child.ID, "finding_key": "hub:r", "detector": "hub", "title": "t", "rank": 1, "score": 0.5, "factors": map[string]any{}},
	}, 2)
	// the orphan has no source, the child stands on it, and the rank is about the child
	result := submit(t, b, gate.Submission{
		Notes: []*note.Note{orphan, child, ranked}, Relations: []note.Relation{derived(child, orphan), derived(ranked, onBoard)},
	})
	if len(result.Accepted) != 0 || len(result.Relations) != 0 {
		t.Errorf("accepted %+v", result)
	}
	if want := "no derived_from relation | no derived_from relation | finding '" + child.ID + "' is not a note on the board"; reasons(result) != want {
		t.Errorf("got %q, want %q", reasons(result), want)
	}
	// with a source on the board all three stay, whatever their order is
	result = submit(t, b, gate.Submission{Notes: []*note.Note{orphan, child, ranked}, Relations: []note.Relation{
		derived(child, orphan), derived(ranked, onBoard), derived(orphan, onBoard),
	}})
	if len(result.Accepted) != 3 || len(result.Relations) != 3 {
		t.Errorf("got %+v", result)
	}
}

func TestModelEvidence(t *testing.T) {
	t.Parallel()
	b := notesBoard{}
	source := b.put(t, span("Foo.java", 3, 3, "import a.b.Bar;"))
	judge := func(claim string, quote *string, finding string) note.Draft {
		return note.Draft{
			Kind: "judgment", Summary: "Judgment", Subjects: []note.Subject{note.About("file", "Foo.java")}, ValidFrom: note.Always,
			Payload: map[string]any{
				"finding": finding, "verdict": "confirmed", "claim": claim, "impact": "i", "action": "a", "confidence": "low",
				"evidence": []any{map[string]any{"note": source.ID, "quote": quote}},
			},
		}
	}
	for _, tt := range []struct {
		name   string
		draft  note.Draft
		pack   []string // nil: the thinker names none
		reason string
	}{
		{"a true quote", judge("Foo imports `Bar`.", new("import a.b.Bar;"), source.ID), []string{source.ID}, ""},
		{"a made up quote", judge("x", new("import a.b.Baz;"), source.ID), []string{source.ID}, "quote is not in note " + source.ID + " word for word"},
		{"a note outside the pack", judge("x", nil, source.ID), []string{}, "cited note " + source.ID + " is not in the evidence pack"},
		{"no pack", judge("x", nil, source.ID), nil, "model output without an evidence pack"},
		{"an unknown pull request", judge("See #77.", nil, source.ID), []string{source.ID}, "cites #77, which is no pull request or issue of the evidence pack"},
		{"an unknown name", judge("Uses `Qux`.", nil, source.ID), []string{source.ID}, "names `Qux`, which is not in the evidence pack"},
		{"an unknown finding", judge("x", nil, "n_none"), []string{source.ID}, "finding 'n_none' is not a note on the board"},
		{"a name of code without marks is fine in a judgment", judge("InvoiceMailer fails.", nil, source.ID), []string{source.ID}, ""},
	} {
		n := checked(t, tt.draft, 3)
		s := gate.Submission{Model: true, Notes: []*note.Note{n}, Relations: []note.Relation{derived(n, source)}}
		if tt.pack != nil {
			s.Packs = map[string][]string{n.ID: tt.pack}
		}
		result := submit(t, b, s)
		if got, _, _ := strings.Cut(reasons(result), " | "); got != tt.reason || (len(result.Accepted) == 1) != (tt.reason == "") {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.reason)
		}
	}
}

func TestEvidenceOfAModelMustBeInItsPack(t *testing.T) {
	t.Parallel()
	b := notesBoard{}
	a, other := b.put(t, rule("a")), b.put(t, rule("b"))
	verdict := checked(t, note.Draft{
		Kind: "drift.verdict", Summary: "Verdict", Subjects: []note.Subject{note.About("repo", "r")}, ValidFrom: note.Always,
		Payload: map[string]any{"drift_item": a.ID, "verdict": "goal_unknown"},
	}, 3)
	evidence := note.Relation{Src: verdict.ID, Dst: other.ID, Type: note.Evidence}
	for _, tt := range []struct {
		name   string
		packs  map[string][]string
		reason string
	}{
		{"without a pack", nil, "a model states evidence without an evidence pack"},
		{"outside the pack", map[string][]string{verdict.ID: {a.ID}}, "evidence points to a note outside the evidence pack"},
		{"in the pack", map[string][]string{verdict.ID: {other.ID}}, ""},
	} {
		result := submit(t, b, gate.Submission{
			Model: true, Notes: []*note.Note{verdict}, Relations: []note.Relation{derived(verdict, a), evidence}, Packs: tt.packs,
		})
		if reasons(result) != tt.reason || len(result.Accepted) != 1 {
			t.Errorf("%s: got %q, want %q", tt.name, reasons(result), tt.reason)
		}
	}
	// also for a note that is already on the board
	result := submit(t, b, gate.Submission{Model: true, Relations: []note.Relation{{Src: a.ID, Dst: other.ID, Type: note.Evidence}}})
	if len(result.Relations) != 0 || !strings.Contains(reasons(result), "without an evidence pack") {
		t.Errorf("got %+v", result)
	}
}

// changePack is a pull request 13013 whose title names issue 42, and a code span.
func changePack(t *testing.T, b notesBoard) (ids []string) {
	t.Helper()
	b.put(t, note.Draft{
		Kind: "github.pull_request", Summary: `PR #13013 "Fix issue #42 in the scheduler", merged on 2025-01-02.`,
		Subjects: []note.Subject{note.About("pr", "13013")}, ValidFrom: "2025-01-01T00:00:00Z", Locator: &note.Locator{URL: new("u")},
		Payload: map[string]any{"number": 13013, "title": "Fix issue #42 in the scheduler", "created_at": "2025-01-01", "url": "u"},
	})
	b.put(t, span("src/sched/Scheduler.java", 10, 12, "class Scheduler { void runJob() {} }"))
	return slices.Sorted(maps.Keys(b))
}

func TestADraftOfADecisionNamesOnlyWhatItsPackShows(t *testing.T) {
	t.Parallel()
	b := notesBoard{}
	ids := changePack(t, b)
	for decision, reason := range map[string]string{
		"The changes suggest that the team decided this in PR #42.":                      "pull request #42",
		"The changes suggest that the team decided this in PR #13013.":                   "",
		"The changes suggest a move to src/billing/InvoiceAdapter.java:100.":             "InvoiceAdapter.java:100",
		"The changes suggest that InvoiceAdapter took over.":                             "InvoiceAdapter",
		"The changes suggest this since commit 1234567.":                                 "commit 1234567",
		"The changes suggest that the Scheduler in src/sched/Scheduler.java:11 runs it.": "",
	} {
		n := checked(t, note.Draft{
			Kind: "adr", Summary: "Derived decision (draft): scheduler", Subjects: []note.Subject{note.About("adr", "derived-1")}, ValidFrom: since,
			Payload: map[string]any{
				"adr_id": "derived-1", "title": "Scheduler", "origin": "derived", "adr_status": "proposed", "decision": decision, "sources": ids[:1],
			},
		}, 3)
		result := submit(t, b, gate.Submission{
			Model: true, Notes: []*note.Note{n}, Relations: []note.Relation{derived(n, b[ids[0]])}, Packs: map[string][]string{n.ID: ids},
		})
		if got := reasons(result); (len(result.Accepted) == 1) != (reason == "") || !strings.Contains(got, reason) {
			t.Errorf("%q: got %q, want %q", decision, got, reason)
		}
	}
}

func TestTheTextInsideTheBlocksOfAnAnswerIsChecked(t *testing.T) {
	t.Parallel()
	b := notesBoard{}
	changePack(t, b)
	question := b.put(t, note.Draft{
		Kind: "question", Summary: "Question: what runs the jobs?", Subjects: []note.Subject{note.About("repo", "shop")}, ValidFrom: since,
		Payload: map[string]any{"text": "What runs the jobs?", "intent": "question"},
	})
	tabs := func(title, text string) any {
		return map[string]any{"component": "Tabs", "tabs": []any{
			map[string]any{"title": title, "blocks": []any{map[string]any{"component": "Text", "text": text}}},
		}}
	}
	for _, tt := range []struct {
		name   string
		block  any
		reason string
	}{
		{"a text deep inside", tabs("Scheduler", "See src/ghost.component.ts:991 for the fix."), "ghost.component.ts:991"},
		{"a title", tabs("Since PR #42", "It runs."), "pull request #42"},
		{"what the pack shows", tabs("Scheduler", "The Scheduler in src/sched/Scheduler.java:11 runs every job, see PR #13013."), ""},
		{"the filter of a query is no visible text", map[string]any{
			"component": "Table", "query": map[string]any{"kind": "question", "where": map[string]any{"text": "What changed in PR #42?"}},
		}, ""},
	} {
		n := checked(t, note.Draft{
			Kind: "answer", Summary: "Answer", Subjects: []note.Subject{note.About("repo", "shop")}, ValidFrom: since,
			Payload: map[string]any{"question": question.ID, "title": "The scheduler", "blocks": []any{tt.block}},
		}, 4)
		result := submit(t, b, gate.Submission{
			Model: true, Notes: []*note.Note{n}, Relations: []note.Relation{derived(n, question)},
			Packs: map[string][]string{n.ID: slices.Collect(maps.Keys(b))},
		})
		if got := reasons(result); (len(result.Accepted) == 1) != (tt.reason == "") || !strings.Contains(got, tt.reason) {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.reason)
		}
	}
}
