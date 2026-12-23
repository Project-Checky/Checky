package drift

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/scenetest"
)

type answers = map[string]llm.NoulAnswer

// gateway remembers the requests to the decision model and can change their answers.
type gateway struct {
	llm.Fake

	mode     llm.Mode
	identity string
	answer   func(state string, fake answers) (any, error) // nil: the fake answers

	mu    sync.Mutex
	calls []call
}

type call struct {
	state     string
	questions []llm.Question
}

func (g *gateway) Mode() llm.Mode {
	if g.mode == "" {
		return g.Fake.Mode()
	}
	return g.mode
}

func (g *gateway) Identity(purpose string) string {
	if g.identity == "" {
		return g.Fake.Identity(purpose)
	}
	return g.identity
}

func (g *gateway) Jev(ctx context.Context, request llm.JevRequest) (llm.Result, error) {
	state, _ := request.State.(string)
	g.mu.Lock()
	g.calls = append(g.calls, call{state, request.Questions})
	g.mu.Unlock()
	result, err := g.Fake.Jev(ctx, request)
	if err != nil || g.answer == nil {
		return result, err
	}
	fake, _ := request.Fake().(answers)
	changed, err := g.answer(state, fake)
	if err != nil {
		return llm.Result{}, err
	}
	result.Data, err = canon.Marshal(changed)
	return result, err
}

const (
	usesOrders = "New usage: billing uses orders"
	newCycle   = "New module cycle between billing and orders"
	usesBill   = "New usage: notifications uses billing"
	lessFanOut = "Fan-out of inventory fell from 2 to 1"
)

// driftItems are four differences between t0 and head, the largest first.
func driftItems() []kind.DriftItem {
	return []kind.DriftItem{
		{
			Type: kind.DriftNewUsage, Title: usesOrders, Direction: kind.Neutral, Magnitude: 0.9, Modules: []string{"billing", "orders"},
			Measures: kind.DriftMeasures{Src: "billing", Dst: "orders", WeightAfter: new(2)}, Changes: []string{"pr:10"},
		},
		{
			Type: kind.DriftCycleAdded, Title: newCycle, Direction: kind.Worse, Magnitude: 0.8, Modules: []string{"billing", "orders"},
			Measures: kind.DriftMeasures{Modules: []string{"billing", "orders"}},
		},
		{
			Type: kind.DriftNewUsage, Title: usesBill, Direction: kind.Neutral, Magnitude: 0.6, Modules: []string{"notifications", "billing"},
			Measures: kind.DriftMeasures{Src: "notifications", Dst: "billing", WeightAfter: new(1)},
		},
		{
			Type: kind.DriftMetricDelta, Title: lessFanOut, Direction: kind.Better, Magnitude: 0.2, Modules: []string{"inventory"},
			Measures: kind.DriftMeasures{Metric: "module.fan_out", Before: some(2), After: some(1), Delta: some(-1), Relative: some(-0.5)},
		},
	}
}

func itemNotes(items ...kind.DriftItem) []note.Draft {
	var drafts []note.Draft
	for _, item := range items {
		item.FromCommit, item.ToCommit = "earlier", "later"
		var about []note.Subject
		for _, module := range item.Modules {
			about = append(about, note.About("module", module))
		}
		if len(about) == 0 {
			about = append(about, note.About("repo", "shop"))
		}
		drafts = append(drafts, note.Draft{Kind: "drift.item", Summary: item.Title + ".", Subjects: about, Payload: item})
	}
	return drafts
}

func changeNotes(changes ...kind.Change) []note.Draft {
	var drafts []note.Draft
	for _, change := range changes {
		about := []note.Subject{note.About("commit", change.ChangeID)}
		if change.PRNumber != nil {
			about[0] = note.About("pr", strconv.Itoa(*change.PRNumber))
		}
		for _, module := range change.Modules {
			about = append(about, note.About("module", module))
		}
		drafts = append(drafts, note.Draft{
			Kind: "change", Summary: "Change " + change.ChangeID + ": " + change.Title + ".", Subjects: about, Payload: change, ValidFrom: change.MergedAt,
		})
	}
	return drafts
}

var teamChanges = []kind.Change{
	{
		ChangeID: "pr:10", Title: "Let billing read open orders from the order service", PRNumber: new(10), MergedAt: "2025-04-07T10:00:00Z", Files: 1,
		Modules: []string{"billing"}, Intent: "Let billing read open orders from the order service. Invoices need the current order state.",
	},
	{
		ChangeID: "pr:20", Title: "Notify customers about invoices", PRNumber: new(20), MergedAt: "2026-08-03T10:00:00Z", Files: 1,
		Modules: []string{"notifications"}, Intent: "Notify customers about invoices. The notifier asks billing for the invoice state.",
	},
	{ // before the first snapshot
		ChangeID: "pr:5", Title: "Extend order pricing, step 4", PRNumber: new(5), MergedAt: "2024-10-14T10:00:00Z", Files: 1, Modules: []string{"orders"},
		Intent: "Extend order pricing, step 4.",
	},
	{
		ChangeID: "commit:0a1b2c3d4e5f", Title: "Rework order pricing, step 9", MergedAt: "2025-06-16T10:00:00Z", Files: 3,
		Modules: []string{"inventory", "orders"}, Commits: []string{"0a1b2c3d4e5f60718293a4b5c6d7e8f901234567"},
	},
}

// unrelated is a change in a module that no item is about.
var unrelated = kind.Change{
	ChangeID: "pr:22", Title: "Stock service no longer needs the string helper", PRNumber: new(22), MergedAt: "2026-10-05T10:00:00Z", Files: 1,
	Modules: []string{"shared"}, Intent: "Stock service no longer needs the string helper.",
}

func decided(id, title, date, decision string, modules ...string) note.Draft {
	about := []note.Subject{note.About("adr", id)}
	for _, module := range modules {
		about = append(about, note.About("module", module))
	}
	return note.Draft{
		Kind: "adr", Summary: "Decision " + id + ": " + title + ".", Subjects: about, ValidFrom: date + "T00:00:00Z",
		Payload: kind.ADR{
			ADRID: id, Title: title, Origin: "documented", ADRStatus: "accepted", Date: &date, Context: "The shop has several modules.", Decision: decision,
			Consequences: "Services stay private to their module.",
		},
	}
}

// changed returns a decision with another payload.
func changed(t *testing.T, draft note.Draft, edit func(*kind.ADR)) note.Draft {
	t.Helper()
	payload, ok := draft.Payload.(kind.ADR)
	if !ok {
		t.Fatalf("a %T is no decision", draft.Payload)
	}
	edit(&payload)
	draft.Payload = payload
	return draft
}

func throughTheAPI() note.Draft {
	return decided("0002", "Billing reads orders only through the orders api", "2024-09-01",
		"The module billing may read orders only through the api package of orders.", "billing", "orders")
}

type verdictNote = thinker.Note[kind.DriftVerdict]

// classifyScene has the drift items on the board and a gateway that counts.
func classifyScene(t *testing.T, items ...kind.DriftItem) (*scenetest.Scene, *gateway) {
	t.Helper()
	s, g := scenetest.New(t), &gateway{}
	s.Repo.QuarterlySince = ""
	s.Gateway = g
	if items == nil {
		items = driftItems()
	}
	s.Give("t0..head", itemNotes(items...)...)
	return s, g
}

func verdicts(t *testing.T, s *scenetest.Scene) map[string]verdictNote {
	t.Helper()
	titles := make(map[string]string)
	for _, item := range s.Notes[kind.DriftItem](t, "", "drift.item") {
		titles[item.ID] = item.Payload.Title
	}
	found := make(map[string]verdictNote)
	for _, n := range s.Notes[kind.DriftVerdict](t, "", "drift.verdict") {
		found[titles[n.Payload.DriftItem]] = n
	}
	return found
}

func idsOf(found map[string]verdictNote) map[string]string {
	ids := make(map[string]string)
	for title, n := range found {
		ids[title] = n.ID
	}
	return ids
}

// basisOf names the changes and decisions a verdict rests on.
func basisOf(t *testing.T, s *scenetest.Scene, n verdictNote) []string {
	t.Helper()
	names := make(map[string]string)
	for _, change := range s.Notes[kind.Change](t, "", "change") {
		names[change.ID] = change.Payload.ChangeID
	}
	for _, adr := range s.Notes[kind.ADR](t, "", "adr") {
		names[adr.ID] = adr.Payload.ADRID
	}
	var basis []string
	for _, id := range n.Payload.Basis {
		basis = append(basis, names[id])
	}
	return basis
}

// opposeCycle answers that the new cycle goes against the first decision.
func opposeCycle(state string, fake answers) (any, error) {
	if strings.Contains(state, newCycle) {
		fake["against_decision_0"] = llm.NoulAnswer{Noul: 0.7}
	}
	return fake, nil
}
