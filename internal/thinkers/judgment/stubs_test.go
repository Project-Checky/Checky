package judgment

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// call is a request as the gateway of a test has seen it.
type call struct {
	purpose, system, text string
	schema                *jsonschema.Schema
	questions             []llm.Question
}

// gateway counts the calls. It can report tokens per call and change single answers.
type gateway struct {
	llm.Fake

	identity string // "": that of the fake
	tokens   int
	answer   func(c call, fake any) (any, error) // nil: the fake answer
	live     bool                                // requests are sent at the same time

	mu    sync.Mutex
	calls []call
}

func (g *gateway) Mode() llm.Mode {
	if g.live {
		return llm.ModeLive
	}
	return g.Fake.Mode()
}

func (g *gateway) Identity(purpose string) string {
	if g.identity != "" {
		return g.identity
	}
	return g.Fake.Identity(purpose)
}

func (g *gateway) reply(c call, answer any, model string) (llm.Result, error) {
	g.mu.Lock()
	g.calls = append(g.calls, c)
	g.mu.Unlock()
	if g.answer != nil {
		var err error
		if answer, err = g.answer(c, answer); err != nil {
			return llm.Result{}, err
		}
	}
	data, err := json.Marshal(answer)
	return llm.Result{Data: data, Model: model, Provider: "fake", InputTokens: g.tokens}, err
}

func (g *gateway) Claude(_ context.Context, r llm.ClaudeRequest) (llm.Result, error) {
	return g.reply(call{purpose: r.Purpose, system: r.System, text: r.User, schema: r.Schema}, r.Fake(), "fake-claude")
}

func (g *gateway) Jev(_ context.Context, r llm.JevRequest) (llm.Result, error) {
	text, _ := r.State.(string)
	return g.reply(call{purpose: r.Purpose, text: text, questions: r.Questions}, r.Fake(), "fake-jev")
}

func (g *gateway) of(purpose string) []call {
	return slices.DeleteFunc(slices.Clone(g.calls), func(c call) bool { return c.purpose != purpose })
}

// repository returns the example with the snapshots t0 and head and one pair.
func repository(t *testing.T) *config.Repo {
	t.Helper()
	repo := thinkertest.Repo(t, "shop")
	repo.QuarterlySince, repo.DailyLight = "", 0
	return repo
}

// newBench returns a bench with a counting gateway.
func newBench(t *testing.T, repo *config.Repo, answer func(call, any) (any, error)) (*thinkertest.Bench, *gateway) {
	t.Helper()
	g := &gateway{answer: answer}
	bench := thinkertest.NewBench(t, repo)
	bench.Gateway = g
	return bench, g
}

// frameKey returns the key of the snapshot with a label.
func frameKey(t *testing.T, b *board.Board, label string) string {
	t.Helper()
	var frames []note.Frame
	if _, err := b.Meta(t.Context(), board.MetaFrames, &frames); err != nil {
		t.Fatal(err)
	}
	for _, frame := range frames {
		if frame.Label == label {
			return frame.Key
		}
	}
	t.Fatalf("there is no frame %s", label)
	return ""
}

// runsOf returns the runs of a thinker in the head, in their order.
func runsOf(t *testing.T, b *board.Board, id string) []board.Run {
	t.Helper()
	runs, err := b.Runs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(runs, func(run board.Run) bool { return run.Thinker != id || run.Frame.Label != "head" })
}

// lastRun returns the last run of a thinker in the head.
func lastRun(t *testing.T, b *board.Board, id string) board.Run {
	t.Helper()
	runs := runsOf(t, b, id)
	if len(runs) == 0 {
		t.Fatalf("%s did not run", id)
	}
	return runs[len(runs)-1]
}

func reasons(run board.Run) []string {
	var out []string
	for _, r := range run.Rejected {
		out = append(out, r.Reason)
	}
	return out
}

func getNote(t *testing.T, b *board.Board, id string) *note.Note {
	t.Helper()
	n, err := b.Get(t.Context(), id)
	if err != nil || n == nil {
		t.Fatalf("note %s: %v, %v", id, n, err)
	}
	return n
}

func outgoing(t *testing.T, b *board.Board, id string, relation note.RelationType) []note.Relation {
	t.Helper()
	relations, err := b.Outgoing(t.Context(), id, board.RelationQuery{Type: relation})
	if err != nil {
		t.Fatal(err)
	}
	return relations
}

// targets returns where the relations of a note lead to, sorted.
func targets(t *testing.T, b *board.Board, id string, relation note.RelationType) []string {
	t.Helper()
	var ids []string
	for _, r := range outgoing(t, b, id, relation) {
		ids = append(ids, r.Dst)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func modulesAsSubjects(modules []string) []note.Subject {
	var subjects []note.Subject
	for _, module := range modules {
		subjects = append(subjects, note.About("module", module))
	}
	return subjects
}

// stub writes given notes in every frame of a type. What it writes must follow from its state.
func stub(id string, frame note.FrameType, state any, produces []string, write func(rc *thinker.Run, root string) error) thinkertest.Fake {
	return thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: id, Type: thinker.Feeder, Level: 2, Stage: 1, Frame: frame, Produces: append(produces, "question"), Sources: []string{"a test"},
		},
		OnFingerprint: func() any { return state },
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			root, err := rc.Emit(rc.Draft("question", "What the notes of "+id+" stand on", kind.Question{Text: new(id)}, note.About("repo", "shop")))
			if err != nil {
				return err
			}
			return write(rc, root.ID)
		},
	}
}

func modules() []string {
	return []string{"billing", "orders", "inventory", "notifications", "shared"}
}

func moduleOf(index int) string {
	if index < len(modules()) {
		return modules()[index]
	}
	return fmt.Sprintf("extra%d", index)
}

// findings is what the stub of the findings writes.
type findings struct {
	Count       int
	Revision    int    // changes only the code span of finding 1
	NotAnalysed int    // the finding with this index only says that a source is missing. 0: none
	Selector    string // the graph edge the evidence relation of finding 1 points to: another value changes that relation and no note
	Shift       int    // moves every finding down by this many ranks, and changes no candidate
}

// stub writes, per snapshot, the dependency graph, the candidates with one code span each, and the ranking. Finding 1 is
// a module cycle between billing and orders, the others are hubs: finding i has 10 + i - 1 incoming dependencies.
// Finding 2 has a span of 100 lines.
func (f findings) stub() thinker.Thinker {
	kinds := []string{"code.dependency_graph", "code.span", "finding.candidate", "finding.ranked"}
	return stub("t.findings", note.SnapshotFrame, f, kinds, func(rc *thinker.Run, root string) error {
		draft := rc.Draft("code.dependency_graph", "Dependency graph with 5 modules and 1 edge.", kind.DependencyGraph{
			Commit: rc.Frame.Commit, Modules: []kind.ModuleNode{{Name: "billing", Files: 2, LOC: 40}, {Name: "orders", Files: 2, LOC: 40}},
			ModuleEdges: []kind.ModuleEdge{{Src: "billing", Dst: "orders", Weight: 2}},
		}, note.About("repo", "shop"))
		draft.Attachment = kind.FileGraph{Files: []string{"SECRET_ATTACHMENT.java"}, FileModule: []int{0}, Modules: modules()}
		graph, err := rc.Emit(draft, thinker.From(root))
		if err != nil {
			return err
		}
		for i := range f.Count {
			if err := f.write(rc, graph.ID, i); err != nil {
				return err
			}
		}
		return nil
	}).Thinker()
}

func (f findings) candidate(i int) (candidate kind.FindingCandidate, code string) {
	candidate = kind.New[kind.FindingCandidate]()
	candidate.Category = kind.CategoryArchitecture
	if i > 0 {
		lines := make([]string, 3)
		if i == 1 {
			lines = make([]string, 100)
		}
		for k := range lines {
			lines[k] = fmt.Sprintf("        int value%d = %d;", k, k)
		}
		candidate.Detector, candidate.Modules = kind.DetectorHub, []string{moduleOf(i)}
		candidate.Title = fmt.Sprintf("Module %s is a hub with %d incoming dependencies", moduleOf(i), 10+i)
		candidate.Measures = kind.ObjectOf(map[string]int{"fan_in": 10 + i, "fan_out": 4})
		return candidate, strings.Join(lines, "\n")
	}
	code = "import com.example.shop.orders.service.OrderService;\n\n    private final OrderService orders = new OrderService();"
	if f.Revision > 0 {
		code += fmt.Sprintf("\n    // revision %d", f.Revision)
	}
	candidate.Detector, candidate.Modules = kind.DetectorModuleCycle, []string{"billing", "orders"}
	candidate.Title = "Module cycle between billing and orders"
	candidate.Measures = kind.ObjectOf(map[string]int{"modules": 2, "edges": 3})
	candidate.GraphSelectors = []string{"billing->orders", "orders->billing"}
	return candidate, code
}

func (f findings) write(rc *thinker.Run, graph string, i int) error {
	candidate, code := f.candidate(i)
	path := fmt.Sprintf("server/src/main/java/com/example/shop/%s/service/Service%d.java", moduleOf(i), i)
	end := 3 + len(textutil.Lines(code)) - 1
	candidate.Files, candidate.Commit = []string{path}, rc.Frame.Commit
	candidate.Locations = []kind.Location{{Path: path, Start: 3, End: end, Role: "import"}}
	if f.NotAnalysed == i && i > 0 {
		candidate.AnalysisStatus = kind.NotAnalysed
	}
	draft := rc.Draft("code.span", fmt.Sprintf("Lines 3 to %d of %s", end, path),
		kind.CodeSpan{Path: path, Start: 3, End: end, Text: code, Language: "java", Commit: rc.Frame.Commit, Role: "import"}, note.About("file", path))
	draft.Locator, draft.Level = &note.Locator{Commit: rc.Frame.Commit, Path: path, Start: 3, End: end}, new(0)
	span, err := rc.Emit(draft)
	if err != nil {
		return err
	}
	about, key := modulesAsSubjects(candidate.Modules), candidate.Detector+":"+strings.Join(candidate.Modules, "|")
	draft = rc.Draft("finding.candidate", candidate.Title+".", candidate, about...)
	draft.FindingKey = key
	n, err := rc.Emit(draft, thinker.From(graph))
	if err != nil {
		return err
	}
	rc.Relate(note.Relation{Src: n.ID, Dst: span.ID, Type: note.Evidence})
	if i == 0 {
		selector := f.Selector
		if selector == "" {
			selector = "billing->orders"
		}
		rc.Relate(note.Relation{Src: n.ID, Dst: graph, Type: note.Evidence, Selector: selector})
	}
	ranked := kind.New[kind.FindingRanked]()
	ranked.Finding, ranked.FindingKey, ranked.Detector, ranked.Title = n.ID, key, candidate.Detector, candidate.Title
	ranked.Rank, ranked.Score = i+1+f.Shift, textutil.Round(0.9-0.05*float64(i), 3)
	ranked.Factors = kind.RankFactors{Severity: 0.5, Reach: 0.8, Activity: 0.7, Confidence: 1}
	_, err = rc.Emit(rc.Draft("finding.ranked", fmt.Sprintf("Rank %d: %s.", ranked.Rank, ranked.Title), ranked, about...), thinker.From(n.ID))
	return err
}

// ranking returns the ranked findings of the head, in their order.
func ranking(t *testing.T, b *board.Board) []thinker.Note[kind.FindingRanked] {
	t.Helper()
	head := frameKey(t, b, "head")
	ranked := slices.DeleteFunc(thinkertest.Notes[kind.FindingRanked](t, b, "finding.ranked"), func(n thinker.Note[kind.FindingRanked]) bool { return n.Frame != head })
	slices.SortFunc(ranked, func(a, b thinker.Note[kind.FindingRanked]) int { return a.Payload.Rank - b.Payload.Rank })
	return ranked
}

// wantSameRanking checks that a model changed no rank, no score and no ranked note.
func wantSameRanking(t *testing.T, b *board.Board, before []thinker.Note[kind.FindingRanked]) {
	t.Helper()
	same := func(a, b thinker.Note[kind.FindingRanked]) bool {
		return a.ID == b.ID && a.Payload.Score == b.Payload.Score
	}
	if !slices.EqualFunc(ranking(t, b), before, same) {
		t.Error("the ranking has changed")
	}
}

func containsAll(all, part []string) bool {
	return !slices.ContainsFunc(part, func(item string) bool { return !slices.Contains(all, item) })
}

// budgeted is a thinker with another token budget.
type budgeted struct {
	thinker.Thinker
	thinker.Fingerprinter

	tokens int
}

func (b budgeted) Manifest() thinker.Manifest {
	m := b.Thinker.Manifest()
	m.TokenBudget = b.tokens
	return m
}

func mustDecode[T any](t *testing.T, text string) T {
	t.Helper()
	var value T
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("%v in %s", err, text)
	}
	return value
}
