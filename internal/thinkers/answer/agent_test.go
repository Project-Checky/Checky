package answer

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/scope"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/view"
	"github.com/Project-Checky/Checky/internal/view/viewtest"
)

// In the recorded rounds work.facts and verdict.balance ran after the agent, which reads their notes without a
// declaration.
func TestTheRecordedRounds(t *testing.T) {
	t.Parallel()
	thinkertest.ReplayInOrder(t, agent{})
}

const (
	cycleText   = "Which modules depend on each other in a cycle?"
	hotspotText = "Where is the hotspot in orders?"
)

func cycleQuestion() viewtest.Question {
	return viewtest.Ask(cycleText, "2026-11-01T09:00:00Z", "engineer")
}

func hotspotQuestion() viewtest.Question {
	return viewtest.Ask(hotspotText, "2026-11-02T09:00:00Z", "")
}

func saved(q viewtest.Question) viewtest.Question {
	q.Saved = true
	return q
}

func bounded(q viewtest.Question, limit, asOf string) viewtest.Question {
	q.Scope, q.AsOf = limit, &asOf
	return q
}

// gateway is the fake gateway with a record of the requests.
type gateway struct {
	llm.Fake

	reuse    *float64                     // what the decision model says about every existing answer. nil: the rules of the fake
	views    []string                     // what the model returns, one after the other, the last one again and again. "": the fake view
	refuse   func(llm.ClaudeRequest) bool // nil: never
	identity string                       // "": that of the fake

	claude []llm.ClaudeRequest
	jev    []llm.JevRequest
}

func (g *gateway) Identity(purpose string) string {
	return cmp.Or(g.identity, g.Fake.Identity(purpose))
}

func (g *gateway) Claude(ctx context.Context, request llm.ClaudeRequest) (llm.Result, error) {
	g.claude = append(g.claude, request)
	if g.refuse != nil && g.refuse(request) {
		return llm.Result{}, llm.Errorf(llm.ErrRefused, "fake-claude stopped at max_tokens=4000 before the answer was complete")
	}
	answer := ""
	if len(g.views) > 0 {
		answer = g.views[0]
		if len(g.views) > 1 {
			g.views = g.views[1:]
		}
	}
	if answer != "" {
		request.Fake = func() any { return map[string]string{"view": answer} }
	}
	result, err := g.Fake.Claude(ctx, request)
	result.InputTokens, result.OutputTokens = 100, 20
	return result, err
}

func (g *gateway) Jev(ctx context.Context, request llm.JevRequest) (llm.Result, error) {
	g.jev = append(g.jev, request)
	if build := request.Fake; g.reuse != nil {
		request.Fake = func() any {
			answers, _ := build().(map[string]any)
			for name := range answers {
				if strings.HasPrefix(name, "reuse_") {
					answers[name] = llm.NoulAnswer{Noul: *g.reuse}
				}
			}
			return answers
		}
	}
	result, err := g.Fake.Jev(ctx, request)
	result.InputTokens = 10
	return result, err
}

func (g *gateway) wantCalls(t *testing.T, jev, claude int) {
	t.Helper()
	if len(g.jev) != jev || len(g.claude) != claude {
		t.Errorf("%d routings and %d views were asked for, want %d and %d", len(g.jev), len(g.claude), jev, claude)
	}
}

// sent is the input of a request as the model reads it.
type sent struct {
	Question   string   `json:"question"`
	Intent     string   `json:"intent"`
	Snapshots  []string `json:"snapshots"`
	Candidates []struct {
		ID   string         `json:"id"`
		Kind string         `json:"kind"`
		Data jsontext.Value `json:"data"`
	} `json:"candidates"`
}

func readSent(t *testing.T, request llm.ClaudeRequest) sent {
	t.Helper()
	text, _, _ := strings.Cut(request.User, "\n\n")
	var s sent
	if err := json.Unmarshal([]byte(text), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s sent) candidateIDs() []string {
	var ids []string
	for _, c := range s.Candidates {
		ids = append(ids, c.ID)
	}
	return ids
}

// desk is a stage on which the agent answers.
type desk struct {
	*viewtest.Stage
}

func newDesk(t *testing.T) desk {
	t.Helper()
	return desk{viewtest.NewStage(t)}
}

// ask plays a round with these questions. A nil gateway is a plain one.
func (d desk) ask(t *testing.T, g *gateway, stubs viewtest.Stubs) ([]runner.Line, *gateway) {
	t.Helper()
	if g == nil {
		g = &gateway{}
	}
	d.Gateway = g
	return d.Run(t, stubs, agent{}).Lines, g
}

func questions(all ...viewtest.Question) viewtest.Stubs { return viewtest.Stubs{Questions: all} }

func (d desk) answers(t *testing.T) []thinker.Note[kind.Answer] {
	t.Helper()
	return thinkertest.Notes[kind.Answer](t, d.Board, "answer")
}

func (d desk) only(t *testing.T) thinker.Note[kind.Answer] {
	t.Helper()
	answers := d.answers(t)
	if len(answers) != 1 {
		t.Fatalf("%d answers are current, want 1", len(answers))
	}
	return answers[0]
}

func (d desk) questionOf(t *testing.T, a thinker.Note[kind.Answer]) thinker.Note[kind.Question] {
	t.Helper()
	n, err := d.Board.Get(t.Context(), a.Payload.Question)
	if err != nil {
		t.Fatal(err)
	}
	q, err := thinker.As[kind.Question](n)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func (d desk) byText(t *testing.T) map[string]thinker.Note[kind.Answer] {
	t.Helper()
	out := make(map[string]thinker.Note[kind.Answer])
	for _, a := range d.answers(t) {
		out[*d.questionOf(t, a).Payload.Text] = a
	}
	return out
}

// related returns the ids a note leads to by a type of relation, sorted.
func (d desk) related(t *testing.T, id string, typ note.RelationType) []string {
	t.Helper()
	relations, err := d.Board.Outgoing(t.Context(), id, board.RelationQuery{Type: typ, History: true})
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, r := range relations {
		ids = append(ids, r.Dst)
	}
	slices.Sort(ids)
	return ids
}

func (d desk) many(t *testing.T, ids []string) []*note.Note {
	t.Helper()
	notes, err := d.Board.GetMany(t.Context(), ids)
	if err != nil {
		t.Fatal(err)
	}
	return notes
}

func specOf(t *testing.T, a thinker.Note[kind.Answer]) view.Spec {
	t.Helper()
	spec, err := view.Of(a.Payload.Title, a.Payload.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func (d desk) wantValid(t *testing.T, a thinker.Note[kind.Answer]) {
	t.Helper()
	problems, err := specOf(t, a).Validate(t.Context(), d.Board, viewtest.Frames(t, d.Board))
	if err != nil || len(problems) > 0 {
		t.Errorf("the view of %q has the problems %q, %v", a.Payload.Title, problems, err)
	}
}

func equal(t *testing.T, want, got any) {
	t.Helper()
	if diff := gocmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}
}

func wantLine(t *testing.T, lines []runner.Line, status board.RunStatus, notes, rejected int) {
	t.Helper()
	if len(lines) != 1 || lines[0].Status != status || lines[0].Notes != notes || lines[0].Rejected != rejected {
		t.Errorf("the agent ran as %+v, want %s with %d notes and %d refused", lines, status, notes, rejected)
	}
}

func wantNoRun(t *testing.T, lines []runner.Line) {
	t.Helper()
	if len(lines) > 0 {
		t.Errorf("the agent ran: %+v", lines)
	}
}

func sortedIDs(ids ...string) []string { return slices.Sorted(slices.Values(ids)) }

func viewText(t *testing.T, title string, blocks ...any) string {
	t.Helper()
	text, err := json.Marshal(map[string]any{"title": title, "blocks": blocks}, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

type object = map[string]any

func TestManifest(t *testing.T) {
	t.Parallel()
	m := agent{}.Manifest()
	if m.ID != "answer.agent" || m.Type != thinker.LLM || m.Level != 4 || m.Stage != 4 || m.Frame != note.RepoFrame ||
		m.Trigger != thinker.OnQuestion || m.TokenBudget != 200000 || !slices.Equal(m.Produces, []string{"answer"}) {
		t.Errorf("the manifest is %+v", m)
	}
	var needed []string
	for _, in := range m.Consumes {
		if !in.Optional {
			needed = append(needed, in.Kind)
		}
	}
	equal(t, []string{"question"}, needed)
	names := []string{"module.instability", `"frame"?`}
	for _, c := range view.Components() {
		names = append(names, c.Name)
	}
	for _, name := range names {
		if !strings.Contains(systemPrompt(), name) {
			t.Errorf("the prompt does not name %s", name)
		}
	}
	// the optional inputs place the agent behind the thinkers whose notes it shows
	one := func(id string, needs []thinker.Input, produces ...string) thinker.Registered {
		return thinker.Register(thinkertest.Fake{Manifest: thinker.Manifest{
			ID: id, Type: thinker.Deterministic, Frame: note.RepoFrame, Consumes: needs, Produces: produces, Sources: []string{"a test"},
		}}.Thinker(), "")
	}
	ordered, err := thinker.Order([]thinker.Registered{
		thinker.Register(agent{}, ""), one("s.feed", nil, "module.map", "question", "adr"),
		one("s.snapshot", thinker.Needs("module.map"), "finding.ranked"),
	})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range ordered {
		ids = append(ids, r.Manifest.ID)
	}
	equal(t, []string{"s.feed", "s.snapshot", "answer.agent"}, ids)
}

func TestAnAnswerWithItsRelations(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	lines, g := d.ask(t, nil, questions(cycleQuestion()))
	wantLine(t, lines, board.Done, 1, 0)
	g.wantCalls(t, 1, 1)
	if lines[0].InputTokens != 110 || lines[0].OutputTokens != 20 {
		t.Errorf("counted %d and %d tokens", lines[0].InputTokens, lines[0].OutputTokens)
	}
	request := g.claude[0]
	if request.Purpose != "answer.agent" || request.System != systemPrompt() || request.Schema != answerSchema || request.MaxTokens != 4000 {
		t.Errorf("asked with purpose %q, %d tokens", request.Purpose, request.MaxTokens)
	}
	a := d.only(t)
	q := d.questionOf(t, a)
	if a.Level != 4 || a.Thinker != "answer.agent" || a.Frame != "repo" || a.ValidFrom != q.ValidFrom || !slices.Equal(a.Subjects, q.Subjects) {
		t.Errorf("the note is %+v", a.Note)
	}
	p := a.Payload
	if p.Persona != "engineer" || p.Intent != "findings" || p.Model != "fake-claude" || p.Title != cycleText || !strings.Contains(a.Summary, "Which modules depend") {
		t.Errorf("the payload is %+v", p)
	}
	d.wantValid(t, a)

	type block struct {
		Component string     `json:"component"`
		Notes     []string   `json:"notes"`
		Query     view.Query `json:"query"`
	}
	var blocks []block
	for _, b := range p.Blocks {
		one, err := kind.DecodeObject[block](b)
		if err != nil {
			t.Fatal(err)
		}
		blocks = append(blocks, one)
	}
	if len(blocks) != 3 || blocks[0].Component != "FindingList" || blocks[1].Component != "Table" || blocks[2].Component != "Text" {
		t.Fatalf("the blocks are %+v", blocks)
	}
	listed := d.many(t, blocks[0].Notes)
	head := viewtest.Frame(t, d.Board, "head")
	if len(listed) != 2 || slices.ContainsFunc(listed, func(n *note.Note) bool { return n.Kind != "finding.ranked" || n.Frame != head.Key }) {
		t.Errorf("lists %v, want the two findings of the later snapshot", listed)
	}
	equal(t, view.Query{Kind: "metric.value", Where: map[string]jsontext.Value{"metric": jsontext.Value(`"module.instability"`)}}, blocks[1].Query)

	shown := sortedIDs(specOf(t, a).NamedNotes()...)
	equal(t, []string{q.ID}, d.related(t, a.ID, note.Answers))
	equal(t, shown, d.related(t, a.ID, note.RelatesTo))
	equal(t, sortedIDs(append(shown, q.ID)...), d.related(t, a.ID, note.DerivedFrom))

	input := readSent(t, request)
	equal(t, cycleText, input.Question)
	equal(t, []string{"t0", "head"}, input.Snapshots)
	for _, id := range shown {
		if !slices.Contains(input.candidateIDs(), id) {
			t.Errorf("%s is shown and was no candidate", id)
		}
	}
	var raw struct {
		Candidates []map[string]jsontext.Value `json:"candidates"`
	}
	if err := json.Unmarshal([]byte(request.User), &raw); err != nil {
		t.Fatal(err)
	}
	delete(raw.Candidates[0], "data")
	equal(t, []string{"frame", "id", "kind", "level", "subject", "summary"}, slices.Sorted(maps.Keys(raw.Candidates[0])))
}

func TestThePersonaIsRoutedWhenTheQuestionHasNone(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	_, g := d.ask(t, nil, questions(cycleQuestion(), hotspotQuestion()))
	a := d.byText(t)[hotspotText]
	if a.Payload.Persona != "cto" || a.Payload.Intent != "findings" {
		t.Errorf("routed to %s, %s", a.Payload.Persona, a.Payload.Intent)
	}
	equal(t, []note.Subject{note.About("repo", "shop")}, a.Subjects)
	var asked [][]string
	for _, request := range g.jev {
		var names []string
		for _, q := range request.Questions {
			names = append(names, q.Name)
		}
		asked = append(asked, names)
	}
	equal(t, [][]string{{"intent", "persona"}, {"intent"}}, asked) // the newest question first, the persona only when it is missing
	g.wantCalls(t, 2, 2)
}

func TestAnAnswerIsKeptInTheSecondRound(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.ask(t, nil, questions(cycleQuestion()))
	first := d.only(t)
	lines, g := d.ask(t, nil, questions(cycleQuestion()))
	wantNoRun(t, lines) // same questions, nothing stale
	g.wantCalls(t, 0, 0)

	lines, g = d.ask(t, nil, questions(cycleQuestion(), hotspotQuestion())) // a new question makes the agent run
	wantLine(t, lines, board.Done, 2, 0)
	g.wantCalls(t, 1, 1) // only the new question reaches a model
	equal(t, hotspotText, readSent(t, g.claude[0]).Question)
	if answers := d.byText(t); answers[cycleText].ID != first.ID || len(answers) != 2 {
		t.Errorf("%d answers, the first is %s, was %s", len(answers), answers[cycleText].ID, first.ID)
	}
}

func TestAKeptAnswerKeepsItsRelationsCurrent(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.ask(t, nil, questions(cycleQuestion()))
	first := d.only(t)
	current := func() []note.Relation {
		relations, err := d.Board.Outgoing(t.Context(), first.ID, board.RelationQuery{})
		if err != nil {
			t.Fatal(err)
		}
		return relations
	}
	before := current()
	who := viewtest.Ask("Who changed billing?", "2026-11-03T09:00:00Z", "cto")
	for _, all := range [][]viewtest.Question{{cycleQuestion(), hotspotQuestion()}, {cycleQuestion(), hotspotQuestion(), who}} {
		_, g := d.ask(t, nil, questions(all...)) // a new run of the agent, the first answer is kept
		g.wantCalls(t, 1, 1)
		equal(t, before, current())
		for _, r := range before {
			if r.Type == note.DerivedFrom {
				continue
			}
			incoming, err := d.Board.Incoming(t.Context(), r.Dst, board.RelationQuery{Type: r.Type})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(incoming, func(in note.Relation) bool { return in.Src == first.ID }) || r.Type == note.Answers && len(incoming) != 1 {
				t.Errorf("%s of %s has lost the first answer", r.Type, r.Dst)
			}
		}
	}
}

func TestAnAnswerDropsOutWithItsQuestion(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.ask(t, nil, questions(cycleQuestion()))
	first := d.only(t)
	d.ask(t, nil, questions(cycleQuestion(), hotspotQuestion()))
	if n := len(d.answers(t)); n != 2 {
		t.Errorf("%d answers", n)
	}
	// the second question is taken out of the list, as when a saved question leaves the repo file
	_, g := d.ask(t, nil, questions(cycleQuestion()))
	g.wantCalls(t, 0, 0)
	equal(t, first.ID, d.only(t).ID)
	if asked := thinkertest.Notes[kind.Question](t, d.Board, "question"); len(asked) != 1 || *asked[0].Payload.Text != cycleText {
		t.Errorf("the questions are %v", asked)
	}
}

func TestAnAnswerOfOtherModelsIsNotKeptOrReused(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.ask(t, nil, questions(saved(cycleQuestion())))
	fake := d.only(t)
	again := saved(viewtest.Ask(cycleText, "2026-11-04T09:00:00Z", "engineer")) // an answer of the same models would be reused
	_, g := d.ask(t, &gateway{identity: "live:some-model:low:jev-latest"}, questions(saved(cycleQuestion()), again))
	g.wantCalls(t, 2, 2)
	for _, request := range g.jev {
		if slices.ContainsFunc(request.Questions, func(q llm.Question) bool { return q.Type == llm.Noul }) {
			t.Error("the answer of the other models was offered")
		}
	}
	for _, a := range d.answers(t) {
		if a.ID == fake.ID || a.Payload.InputKey == fake.Payload.InputKey {
			t.Errorf("the answer of the other models is still shown: %s", a.ID)
		}
	}
	// back to the first models: their answer is found again and kept, with its relations
	_, g = d.ask(t, nil, questions(saved(cycleQuestion()), again))
	if len(g.claude) != 1 || !slices.ContainsFunc(d.answers(t), func(a thinker.Note[kind.Answer]) bool { return a.ID == fake.ID }) {
		t.Errorf("%d views were asked for, or the first answer is not back", len(g.claude))
	}
	for _, typ := range []note.RelationType{note.Answers, note.RelatesTo, note.DerivedFrom} {
		if relations, err := d.Board.Outgoing(t.Context(), fake.ID, board.RelationQuery{Type: typ}); err != nil || len(relations) == 0 {
			t.Errorf("the first answer has no current %s, %v", typ, err)
		}
	}
}

func TestAFittingAnswerIsShownAgain(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.ask(t, nil, questions(cycleQuestion()))
	first := d.only(t)
	const otherText = "Which modules are in a cycle with each other?"
	again := viewtest.Ask(otherText, "2026-11-03T09:00:00Z", "engineer")
	lines, g := d.ask(t, &gateway{reuse: new(0.9)}, questions(cycleQuestion(), again))
	g.wantCalls(t, 1, 0)
	equal(t, "reuse_0", g.jev[0].Questions[1].Name)
	wantLine(t, lines, board.Done, 2, 0)
	second := d.byText(t)[otherText]
	if second.ID == first.ID || second.Payload.Model != "reused" {
		t.Errorf("the answer is %s of %s", second.ID, second.Payload.Model)
	}
	equal(t, specOf(t, first).NamedNotes(), specOf(t, second).NamedNotes())
	equal(t, first.Payload.Title, second.Payload.Title)
	equal(t, d.related(t, first.ID, note.RelatesTo), d.related(t, second.ID, note.RelatesTo))
	equal(t, []string{second.Payload.Question}, d.related(t, second.ID, note.Answers))
}

func TestReuseNeedsMoreThanTheThreshold(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.ask(t, nil, questions(cycleQuestion()))
	const otherText = "Which modules are in a cycle with each other?"
	other := viewtest.Ask(otherText, "2026-11-03T09:00:00Z", "engineer")
	_, g := d.ask(t, &gateway{reuse: new(0.8)}, questions(cycleQuestion(), other))
	if len(g.claude) != 1 || d.byText(t)[otherText].Payload.Model != "fake-claude" {
		t.Errorf("%d views were asked for", len(g.claude))
	}
	same := viewtest.Ask(cycleText, "2026-11-04T09:00:00Z", "engineer") // the same words, asked later
	_, g = d.ask(t, nil, questions(cycleQuestion(), other, same))
	if len(g.claude) != 0 {
		t.Error("the fake asks again for the same words")
	}
	var again []string
	for _, a := range d.answers(t) {
		if a.Payload.Model == "reused" {
			again = append(again, d.questionOf(t, a).ValidFrom)
		}
	}
	equal(t, []string{"2026-11-04T09:00:00Z"}, again)
}

// TestWhichAnswersAreOffered is about docs/adr/0228 and docs/adr/0300: whose question reaches the routing of another one.
func TestWhichAnswersAreOffered(t *testing.T) {
	t.Parallel()
	page := func(q viewtest.Question) viewtest.Question {
		q.Context = "The user asks about the box Findings.\nTwo cycles.\n\nPage /findings"
		return q
	}
	same := viewtest.Ask(cycleText, "2026-11-04T09:00:00Z", "engineer")
	for _, test := range []struct {
		name          string
		before, asked viewtest.Question
		savedOnly     string
		offered       bool
		pages         [2]string // of the question and of the existing answer, as the decision model reads them
	}{
		{name: "typed", before: cycleQuestion(), asked: same, offered: true},
		{name: "typed on the public dashboard", before: cycleQuestion(), asked: same, savedOnly: "1"},
		{name: "saved on the public dashboard", before: saved(cycleQuestion()), asked: same, savedOnly: "1", offered: true},
		{name: "asked from a page, now without one", before: page(cycleQuestion()), asked: same},
		{
			name: "both from a page", before: page(cycleQuestion()), asked: page(same), offered: true,
			pages: [2]string{"The user asks about the box Findings. Two cycles. Page /findings", "The user asks about the box Findings. Two cycles. Page /findings"},
		},
		{name: "now from a page", before: cycleQuestion(), asked: page(same), offered: true, pages: [2]string{"The user asks about the box Findings. Two cycles. Page /findings", ""}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			d := newDesk(t)
			d.Env = func(name string) string {
				if name == "CHECKY_REUSE_SAVED_ONLY" {
					return test.savedOnly
				}
				return thinkertest.NoEnv(name)
			}
			d.ask(t, nil, questions(test.before))
			_, g := d.ask(t, nil, questions(test.before, test.asked))
			state, ok := g.jev[0].State.(routingState)
			if !ok || (len(state.Existing) == 1) != test.offered {
				t.Fatalf("the decision model read %+v", g.jev[0].State)
			}
			pages := [2]string{textOr(state.Question.Page, "")}
			if test.offered {
				pages[1] = textOr(state.Existing[0].Page, "")
			}
			equal(t, test.pages, pages)
		})
	}
}

func TestAnAnswerIsBuiltAgainWhenAShownNoteIsReplaced(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	both := questions(saved(cycleQuestion()), saved(hotspotQuestion()))
	d.ask(t, nil, both)
	before := d.byText(t)
	replaced := ""
	for _, n := range thinkertest.Notes[kind.FindingRanked](t, d.Board, "finding.ranked") {
		if n.Payload.Rank == 1 && n.ValidFrom == viewtest.Head {
			replaced = n.ID
		}
	}
	if !slices.Contains(specOf(t, before[cycleText]).NamedNotes(), replaced) {
		t.Fatalf("the answer does not show %s", replaced)
	}
	both.Score = 0.43
	lines, g := d.ask(t, nil, both)
	wantLine(t, lines, board.Done, 2, 0)
	g.wantCalls(t, 2, 2) // both answers showed the replaced finding
	after := d.byText(t)
	for _, text := range []string{cycleText, hotspotText} {
		if after[text].ID == before[text].ID || slices.Contains(specOf(t, after[text]).NamedNotes(), replaced) {
			t.Errorf("the answer to %q shows the replaced finding", text)
		}
		d.wantValid(t, after[text])
	}
	if n, err := d.Board.Get(t.Context(), before[cycleText].ID); n == nil || err != nil { // it is just not current
		t.Errorf("the old answer is gone, %v", err)
	}
	lines, g = d.ask(t, nil, both)
	wantNoRun(t, lines)
	g.wantCalls(t, 0, 0)
}

func TestAReplacedNoteOfAKindThatIsNoInputCountsToo(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	plain := questions(saved(viewtest.Ask("How is billing doing?", "2026-11-02T10:00:00Z", "engineer")))
	moved := plain
	moved.Bump = 0.125 // new metrics, the same findings
	d.ask(t, nil, plain)
	before := d.only(t)
	metrics := func(a thinker.Note[kind.Answer]) []*note.Note {
		return slices.DeleteFunc(d.many(t, specOf(t, a).NamedNotes()), func(n *note.Note) bool { return n.Kind != "metric.value" })
	}
	if len(metrics(before)) == 0 {
		t.Fatal("the answer shows no metric")
	}
	lines, g := d.ask(t, nil, moved)
	wantLine(t, lines, board.Done, 1, 0)
	g.wantCalls(t, 1, 1)
	after := d.only(t)
	if after.ID == before.ID {
		t.Error("the answer is the old one")
	}
	for _, n := range metrics(after) {
		if current, err := d.Board.IsCurrent(t.Context(), n.ID); err != nil || !current {
			t.Errorf("shows the replaced %s, %v", n.Summary, err)
		}
	}
	lines, _ = d.ask(t, nil, moved)
	wantNoRun(t, lines)

	// the old metrics come back: the first answer shows current notes again. It is kept, no model is asked
	lines, g = d.ask(t, nil, plain)
	wantLine(t, lines, board.Done, 1, 0)
	g.wantCalls(t, 0, 0)
	equal(t, before.ID, d.only(t).ID)
	equal(t, sortedIDs(specOf(t, before).NamedNotes()...), d.related(t, before.ID, note.RelatesTo))
	// and forth again: this input set had a run, the runner selects it with its answer and its relations
	lines, g = d.ask(t, nil, moved)
	wantNoRun(t, lines)
	g.wantCalls(t, 0, 0)
	equal(t, after.ID, d.only(t).ID)
	equal(t, sortedIDs(specOf(t, after).NamedNotes()...), d.related(t, after.ID, note.RelatesTo))
}

func TestASavedAnswerIsRebuiltAndAStaleTypedOneStays(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	both := questions(saved(cycleQuestion()), hotspotQuestion())
	d.ask(t, nil, both)
	before := d.byText(t)
	both.Score = 0.43
	_, g := d.ask(t, nil, both)
	after := d.byText(t)
	if after[cycleText].ID == before[cycleText].ID || after[hotspotText].ID != before[hotspotText].ID || len(g.claude) != 1 {
		t.Errorf("%d views were asked for", len(g.claude))
	}
}

func TestATypedQuestionWithoutAnAnswerIsAnsweredOnce(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	typed := questions(hotspotQuestion())
	d.ask(t, nil, typed)
	if _, answered := d.byText(t)[hotspotText]; !answered {
		t.Error("the question has no answer")
	}
	typed.Score = 0.43
	_, g := d.ask(t, nil, typed)
	g.wantCalls(t, 0, 0)
}

// TestCheckyAskAnswersOnlyItsOwnQuestion is the rule of docs/adr/0290.
func TestCheckyAskAnswersOnlyItsOwnQuestion(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.ask(t, nil, questions(saved(cycleQuestion())))
	before := d.only(t)
	who := viewtest.Ask("Who changed billing?", "2026-11-03T09:00:00Z", "cto")
	asked := questions(saved(cycleQuestion()), hotspotQuestion(), who)
	asked.Score = 0.43 // so the saved answer is stale
	draft := hotspotQuestion().Draft("shop")
	n := &note.Note{Kind: draft.Kind, Summary: draft.Summary, Subjects: draft.Subjects, ValidFrom: draft.ValidFrom, Status: note.Active, Frame: "repo"}
	spec, _ := kind.Lookup("question")
	var err error
	if n.Payload, err = spec.Normalize(draft.Payload); err != nil {
		t.Fatal(err)
	}
	if d.Question, err = n.ComputeID(); err != nil {
		t.Fatal(err)
	}
	_, g := d.ask(t, nil, asked)
	g.wantCalls(t, 1, 1)
	answers := d.byText(t)
	if _, answered := answers[hotspotText]; !answered || len(answers) != 2 || answers[cycleText].ID != before.ID {
		t.Errorf("answered %v", slices.Collect(maps.Keys(answers)))
	}
}

func TestAViewThatFailsTheCheckTwiceIsRemembered(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	bad := viewText(t, "A view", object{"component": "Sparkline"}, object{"component": "FindingList", "notes": []string{"n_0000000000000000"}})
	lines, g := d.ask(t, &gateway{views: []string{bad}}, questions(cycleQuestion()))
	wantLine(t, lines, board.Partial, 1, 1) // a run with a question it could not answer is not finished
	g.wantCalls(t, 1, 2)
	failed := d.only(t) // an answer without blocks that says why
	if len(failed.Payload.Blocks) > 0 || !strings.Contains(failed.Payload.Error, "failed the check twice") || failed.Payload.Title != noAnswer {
		t.Errorf("the answer is %+v", failed.Payload)
	}
	equal(t, []string{}, d.related(t, failed.ID, note.RelatesTo))
	first, second := g.claude[0].User, g.claude[1].User
	for _, part := range []string{"unknown component Sparkline", "not in the candidate list", bad} {
		if !strings.Contains(second, part) {
			t.Errorf("the second request does not say %s", part)
		}
	}
	if !strings.HasPrefix(second, first) {
		t.Error("the second request does not start with the first")
	}
	runs, err := d.Board.Runs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if last := runs[len(runs)-1]; last.Thinker != AgentID || !strings.Contains(last.Rejected[0].Reason, "failed the check twice") {
		t.Errorf("on record is %+v", last)
	}

	// the next ask of another question does not ask the failed one again
	_, g = d.ask(t, &gateway{views: []string{bad}}, questions(cycleQuestion(), hotspotQuestion()))
	g.wantCalls(t, 1, 2)
	equal(t, hotspotText, readSent(t, g.claude[0]).Question)
	equal(t, failed.ID, d.byText(t)[cycleText].ID)

	seven := slices.Repeat([]any{object{"component": "Text", "text": "One."}}, 7)
	for _, text := range []string{"not json", viewText(t, "Too many", seven...)} {
		another := viewtest.Ask(fmt.Sprintf("Another question %d", len(text)), "2026-11-05T09:00:00Z", "cto")
		_, g := d.ask(t, &gateway{views: []string{text}}, questions(cycleQuestion(), another))
		if len(g.claude) != 2 || slices.ContainsFunc(d.answers(t), func(a thinker.Note[kind.Answer]) bool { return len(a.Payload.Blocks) > 0 }) {
			t.Errorf("%s: %d views were asked for", text, len(g.claude))
		}
	}
}

func TestARefusalCostsOnlyItsOwnQuestion(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	refusing := func() *gateway {
		return &gateway{refuse: func(r llm.ClaudeRequest) bool { return strings.Contains(r.User, hotspotText) }}
	}
	both := questions(cycleQuestion(), saved(hotspotQuestion()))
	lines, _ := d.ask(t, refusing(), both)
	wantLine(t, lines, board.Partial, 2, 1)
	answers := d.byText(t)
	if len(answers[cycleText].Payload.Blocks) == 0 || len(answers[hotspotText].Payload.Blocks) > 0 ||
		!strings.Contains(answers[hotspotText].Payload.Error, "max_tokens") {
		t.Errorf("the answers are %+v", answers)
	}
	// the unfinished run is run again. It keeps both notes: the refused question is not asked again
	lines, g := d.ask(t, refusing(), both)
	wantLine(t, lines, board.Done, 2, 0)
	g.wantCalls(t, 0, 0)
	lines, _ = d.ask(t, refusing(), both)
	wantNoRun(t, lines)

	both.Bump = 0.01 // one of the candidates of the refused question is replaced: it is asked again
	_, g = d.ask(t, nil, both)
	if len(g.claude) == 0 || len(d.byText(t)[hotspotText].Payload.Blocks) == 0 {
		t.Error("the refused question has no answer")
	}
}

func TestAQuestionWithoutTextIsTheQuestionOfItsPersona(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	q := viewtest.Ask("", "2026-11-06T09:00:00Z", "engineer")
	q.Text = nil
	_, g := d.ask(t, nil, questions(q))
	const implicit = "How does the system hang together?"
	equal(t, implicit, readSent(t, g.claude[0]).Question)
	if a := d.only(t); a.Payload.Persona != "engineer" || !strings.Contains(a.Summary, implicit) {
		t.Errorf("the answer is %q for %s", a.Summary, a.Payload.Persona)
	}
}

func TestScopeAndCutoffBindTheFinalView(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.ask(t, nil, questions(cycleQuestion()))
	t0 := viewtest.Frame(t, d.Board, "t0")
	late := ""
	for _, n := range thinkertest.Notes[kind.FindingRanked](t, d.Board, "finding.ranked") {
		if n.ValidFrom == viewtest.Head && n.Payload.Rank == 1 {
			late = n.ID
		}
	}
	const text = "How unstable was orders?"
	scoped := bounded(viewtest.Ask(text, "2026-11-03T09:00:00Z", "engineer"), "module:orders", t0.Date)
	_, g := d.ask(t, &gateway{views: []string{
		viewText(t, "Orders", object{"component": "FindingList", "notes": []string{late}}),
		viewText(t, "Orders", object{
			"component": "Table", "columns": []string{"subject.ref", "value"},
			"query": object{"kind": "metric.value", "where": object{"metric": "module.instability"}},
		}),
	}}, questions(cycleQuestion(), scoped))
	if !strings.Contains(g.claude[1].User, "after the cutoff") {
		t.Error("the finding of the head was not refused")
	}
	a := d.byText(t)[text]
	block, err := kind.DecodeObject[struct {
		Query view.Query `json:"query"`
	}](a.Payload.Blocks[0])
	if err != nil {
		t.Fatal(err)
	}
	equal(t, map[string]jsontext.Value{"metric": jsontext.Value(`"module.instability"`), "subject": jsontext.Value(`"module:orders"`)}, block.Query.Where)
	rows, err := view.RunQuery(t.Context(), d.Board, block.Query, viewtest.Frames(t, d.Board))
	if err != nil || len(rows) == 0 {
		t.Fatalf("%d rows, %v", len(rows), err)
	}
	for _, n := range rows {
		if n.Frame != t0.Key || n.Subjects[0].Ref != "orders" {
			t.Errorf("shows %q", n.Summary)
		}
	}
}

func TestAReusedViewIsBoundToTheNewQuestion(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.ask(t, nil, questions(cycleQuestion()))
	t0 := viewtest.Frame(t, d.Board, "t0")
	same := bounded(viewtest.Ask(cycleText, "2026-11-04T09:00:00Z", "engineer"), "module:orders", t0.Date)
	_, g := d.ask(t, &gateway{reuse: new(1.0)}, questions(cycleQuestion(), same))
	g.wantCalls(t, 1, 1)
	for _, a := range d.answers(t) {
		if d.questionOf(t, a).Payload.Scope == "" {
			continue
		}
		// the earlier view shows findings of the head, after the cutoff: it is not reused, a new view is built
		equal(t, "fake-claude", a.Payload.Model)
		outside, err := specOf(t, a).OutOfBounds(t.Context(), d.Board, viewtest.Frames(t, d.Board), scope.Parse("module:orders"), t0.Date)
		if err != nil || len(outside) > 0 {
			t.Errorf("shows %q, %v", outside, err)
		}
	}
}

func TestAQueryFilterOnIDNamesACandidateAndIsShown(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.ask(t, nil, questions(cycleQuestion()))
	table := func(kindName, id string) string {
		return viewText(t, "One note", object{
			"component": "Table", "query": object{"kind": kindName, "where": object{"id": id}}, "columns": []string{"summary"},
		})
	}
	persona := thinkertest.Notes[kind.Persona](t, d.Board, "persona")[0].ID // on the board, but never a candidate
	_, g := d.ask(t, &gateway{views: []string{table("persona", persona)}}, questions(cycleQuestion(), hotspotQuestion()))
	if !strings.Contains(g.claude[1].User, "note "+persona+" is not in the candidate list") {
		t.Error("the persona was not refused")
	}

	const text = "What is the instability of billing?"
	g = &gateway{views: []string{""}}
	first := ""
	g.refuse = func(r llm.ClaudeRequest) bool { // shows the first candidate through a query filter on its id
		c := readSent(t, r).Candidates[0]
		first, g.views = c.ID, []string{table(c.Kind, c.ID)}
		return false
	}
	d.ask(t, g, questions(cycleQuestion(), hotspotQuestion(), viewtest.Ask(text, "2026-11-05T09:00:00Z", "engineer")))
	g.wantCalls(t, 1, 1)
	a := d.byText(t)[text]
	if len(a.Payload.Blocks) == 0 {
		t.Errorf("no answer: %s", a.Payload.Error)
	}
	equal(t, []string{first}, d.related(t, a.ID, note.RelatesTo))
}

func TestAModuleQuestionSeesTheRankedFindings(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	_, g := d.ask(t, nil, questions(viewtest.Ask("Which module uses which?", "2026-11-06T09:00:00Z", "engineer")))
	input := readSent(t, g.claude[0])
	equal(t, "module", input.Intent)
	seen := false
	for _, c := range input.Candidates {
		seen = seen || c.Kind == "finding.ranked"
	}
	if !seen {
		t.Error("no finding is a candidate")
	}
	equal(t, []string{"finding.ranked"}, kindsOf("module")) // seeded, not left to the full-text search
}

func TestAHistoricalGraphIsRebuiltWhenItsLabelMoves(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	q := viewtest.Ask("How did the modules fit together?", "2026-11-03T09:00:00Z", "engineer")
	q.AsOf, q.Saved = new("2025-03-01"), true
	graph := viewText(t, "Module map", object{"component": "ModuleMap", "snapshot": "head"})
	fallback := viewText(t, "Earlier modules", object{"component": "Text", "text": "No matching map."})
	snapshots := slices.Clone(d.Repo.Snapshots)
	run := func(snapshot config.Snapshot, g *gateway) runner.Report {
		snapshot.Label = "head"
		d.Repo.Snapshots, d.Repo.Compare, d.Gateway = []config.Snapshot{snapshot}, nil, g
		return d.RunOnly(t, questions(q).Feed(), agent{})
	}
	component := func(a thinker.Note[kind.Answer]) string {
		block, err := kind.DecodeObject[struct {
			Component string `json:"component"`
		}](a.Payload.Blocks[0])
		if err != nil {
			t.Fatal(err)
		}
		return block.Component
	}
	run(snapshots[0], &gateway{views: []string{graph}})
	before, first := d.only(t), viewtest.Frame(t, d.Board, "head").Key
	equal(t, "ModuleMap", component(before))
	equal(t, map[string]*string{"snapshot:head": &first}, before.Payload.GraphFrames)
	equal(t, []string{}, specOf(t, before).NamedNotes())

	wantNoRun(t, run(snapshots[0], &gateway{views: []string{fallback}}).Lines)

	g := &gateway{views: []string{graph, fallback}}
	moved := run(snapshots[len(snapshots)-1], g)
	if viewtest.Frame(t, d.Board, "head").Key == first {
		t.Fatal("the label did not move")
	}
	if len(moved.Lines) != 1 || moved.Lines[0].Thinker != AgentID {
		t.Errorf("ran %+v", moved.Lines)
	}
	g.wantCalls(t, 1, 2)
	if !strings.Contains(g.claude[1].User, "after the cutoff") {
		t.Error("the graph of the moved label was not refused")
	}
	if after := d.only(t); after.ID == before.ID || component(after) != "Text" {
		t.Errorf("shows a %s", component(after))
	}
}

func TestTheSameRefusalAfterAReplacedCandidateCostsNothingOnARetry(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	refusing := func() *gateway { return &gateway{refuse: func(llm.ClaudeRequest) bool { return true }} }
	one := questions(saved(hotspotQuestion()))
	lines, g := d.ask(t, refusing(), one)
	wantLine(t, lines, board.Partial, 1, 1)
	g.wantCalls(t, 1, 1)
	old := d.only(t)
	one.Bump = 0.01
	lines, g = d.ask(t, refusing(), one)
	wantLine(t, lines, board.Partial, 1, 1)
	g.wantCalls(t, 1, 1)
	failed := d.only(t)
	if failed.ID == old.ID || failed.Payload.Error != old.Payload.Error {
		t.Errorf("the second refusal is %s: %s", failed.ID, failed.Payload.Error)
	}
	equal(t, sortedIDs(append(readSent(t, g.claude[0]).candidateIDs(), failed.Payload.Question)...), d.related(t, failed.ID, note.DerivedFrom))

	lines, g = d.ask(t, refusing(), one)
	wantLine(t, lines, board.Done, 1, 0)
	g.wantCalls(t, 0, 0)
	equal(t, failed.ID, d.only(t).ID)
}

func TestAMalformedViewCostsOnlyTheRetryOfItsQuestion(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	bad := viewText(t, "A view", object{"component": "Text", "text": "Overview.", "notes": 7})
	lines, g := d.ask(t, &gateway{views: []string{"", bad}}, questions(cycleQuestion(), hotspotQuestion()))
	g.wantCalls(t, 2, 3)
	wantLine(t, lines, board.Partial, 2, 1)
	if lines[0].InputTokens != 320 || lines[0].OutputTokens != 60 {
		t.Errorf("counted %d and %d tokens", lines[0].InputTokens, lines[0].OutputTokens)
	}
	equal(t, hotspotText, readSent(t, g.claude[0]).Question)
	const problem = "blocks[0].notes: must be a list"
	answers := d.byText(t)
	if !strings.Contains(g.claude[2].User, problem) || len(answers[hotspotText].Payload.Blocks) == 0 || !strings.Contains(answers[cycleText].Payload.Error, problem) {
		t.Errorf("the answers are %+v", answers)
	}
	lines, g = d.ask(t, nil, questions(cycleQuestion(), hotspotQuestion()))
	wantLine(t, lines, board.Done, 2, 0)
	g.wantCalls(t, 0, 0)
}
