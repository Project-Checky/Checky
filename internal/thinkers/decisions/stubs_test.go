package decisions

import (
	"context"
	"encoding/json/v2"
	"slices"
	"sync"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/note"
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

// repository returns the example with two snapshots and one pair, and without a review log.
func repository(t *testing.T) *config.Repo {
	t.Helper()
	repo := thinkertest.Repo(t, "shop")
	repo.QuarterlySince, repo.DailyLight, repo.ReviewLog = "", 0, ""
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

// lastRun returns the last run of a thinker.
func lastRun(t *testing.T, b *board.Board, id string) board.Run {
	t.Helper()
	runs, err := b.Runs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range slices.Backward(runs) {
		if run.Thinker == id {
			return run
		}
	}
	t.Fatalf("%s did not run", id)
	return board.Run{}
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

func exampleChanges() []kind.Change {
	return []kind.Change{
		{
			ChangeID: "pr:10", Title: "Let billing read open orders from the order service", PRNumber: new(10), IssueNumbers: []int{100},
			MergedAt: "2025-04-07T10:00:00Z", Files: 1, Modules: []string{"billing"},
			Intent: "Let billing read open orders from the order service. Invoices need the current order state.",
		},
		{
			ChangeID: "pr:20", Title: "Notify customers about invoices", PRNumber: new(20), MergedAt: "2026-08-03T10:00:00Z", Files: 1,
			Modules: []string{"notifications"},
			Intent:  "Notify customers about invoices. The notifier asks billing for the invoice state.",
		},
		{ // before the first snapshot
			ChangeID: "pr:5", Title: "Extend order pricing, step 4", PRNumber: new(5), MergedAt: "2024-10-14T10:00:00Z", Files: 1,
			Modules: []string{"orders"}, Intent: "Extend order pricing, step 4.",
		},
		{
			ChangeID: "commit:0a1b2c3d4e5f", Title: "Rework order pricing, step 9", MergedAt: "2025-06-16T10:00:00Z", Files: 3,
			Modules: []string{"inventory", "orders"}, Commits: []string{"0a1b2c3d4e5f60718293a4b5c6d7e8f901234567"},
		},
	}
}

func extraChange() kind.Change {
	return kind.Change{
		ChangeID: "pr:22", Title: "Stock service no longer needs the string helper", PRNumber: new(22), MergedAt: "2026-10-05T10:00:00Z",
		Files: 1, Modules: []string{"shared"}, Intent: "Stock service no longer needs the string helper.",
	}
}

// decisionChange reads like a decision and lies outside every window. Its pull request is decisionPull.
func decisionChange() kind.Change {
	return kind.Change{
		ChangeID: "pr:30", Title: "Migrate the shop to the event bus", PRNumber: new(30), MergedAt: "2026-01-12T10:00:00Z", Files: 40,
		Modules: []string{"billing", "inventory", "orders"},
		Intent:  "Migrate the shop to the event bus. Direct calls between services made releases slow.",
	}
}

const decisionBody = "Direct calls between services made releases slow. We looked at a shared database and chose the event bus, " +
	"because the modules stay apart."

func withDecision() []kind.Change { return append(exampleChanges(), decisionChange()) }

func withExtra() []kind.Change { return append(exampleChanges(), extraChange()) }

// changesStub writes changes, and for the one of pull request 30 the pull request with this text.
func changesStub(body string, changes ...kind.Change) thinker.Thinker {
	return stub("t.changes", note.RepoFrame, []any{body, changes}, []string{"change", "github.pull_request"}, func(rc *thinker.Run, root string) error {
		for _, change := range changes {
			about := note.About("commit", "")
			if change.PRNumber != nil {
				about = note.About("pr", change.ChangeID[len("pr:"):])
			} else {
				about.Ref = change.Commits[0]
			}
			draft := rc.Draft("change", "Change "+change.ChangeID+": "+change.Title+".", change,
				append([]note.Subject{about}, modulesAsSubjects(change.Modules)...)...)
			draft.ValidFrom = change.MergedAt
			n, err := rc.Emit(draft, thinker.From(root))
			if err != nil {
				return err
			}
			if change.ChangeID != "pr:30" {
				continue
			}
			const url = "https://example.org/shop/pull/30"
			payload := kind.New[kind.GithubItem]()
			payload.Number, payload.Title, payload.Body, payload.State, payload.URL = 30, change.Title, body, "closed", url
			payload.CreatedAt = "2026-01-05T10:00:00Z"
			pull, err := rc.Emit(note.Draft{
				Kind: "github.pull_request", Summary: "Pull request #30 by a developer.", Subjects: []note.Subject{note.About("pr", "30")},
				Payload: payload, ValidFrom: payload.CreatedAt, Locator: &note.Locator{URL: new(url)},
			})
			if err != nil {
				return err
			}
			rc.Relate(note.Relation{Src: n.ID, Dst: pull.ID, Type: note.RelatesTo})
		}
		return nil
	}).Thinker()
}

func driftItems() []kind.DriftItem {
	return []kind.DriftItem{
		{
			Type: kind.DriftNewUsage, Title: "New usage: billing uses orders", Direction: kind.Neutral, Magnitude: 0.9,
			Measures: kind.DriftMeasures{Src: "billing", Dst: "orders", WeightAfter: new(2)}, Modules: []string{"billing", "orders"},
			GraphSelectors: []string{"billing->orders"}, Changes: []string{"pr:10"},
		},
		{
			Type: kind.DriftCycleAdded, Title: "New module cycle between billing and orders", Direction: kind.Worse, Magnitude: 0.8,
			Measures: kind.DriftMeasures{Modules: []string{"billing", "orders"}}, Modules: []string{"billing", "orders"},
		},
		{
			Type: kind.DriftNewUsage, Title: "New usage: notifications uses billing", Direction: kind.Neutral, Magnitude: 0.6,
			Measures: kind.DriftMeasures{Src: "notifications", Dst: "billing", WeightAfter: new(1)},
			Modules:  []string{"notifications", "billing"}, GraphSelectors: []string{"notifications->billing"},
		},
		{
			Type: kind.DriftMetricDelta, Title: "Fan-out of inventory fell from 2 to 1", Direction: kind.Better, Magnitude: 0.2,
			Measures: kind.DriftMeasures{
				Metric: "module.fan_out", Before: kind.Some(2.0), After: kind.Some(1.0), Delta: kind.Some(-1.0), Relative: kind.Some(-0.5),
			},
			Modules: []string{"inventory"},
		},
	}
}

// driftStub writes four drift items per pair of snapshots and, on request, a changepoint.
func driftStub(changepoint bool, detail thinker.Detail) thinker.Thinker {
	s := stub("t.drift", note.PairFrame, changepoint, []string{"drift.item", "drift.changepoint"}, func(rc *thinker.Run, root string) error {
		var ids []string
		for _, item := range driftItems() {
			item.FromCommit, item.ToCommit = rc.Frame.CommitFrom, rc.Frame.Commit
			n, err := rc.Emit(rc.Draft("drift.item", item.Title+".", item, modulesAsSubjects(item.Modules)...), thinker.From(root))
			if err != nil {
				return err
			}
			ids = append(ids, n.ID)
		}
		if !changepoint {
			return nil
		}
		point := kind.DriftChangepoint{
			WindowFrom: "2025-04-01", WindowTo: "2025-06-30", Score: 0.9, Modules: []string{"billing", "orders"}, Items: ids[:2],
			Title: "Billing and orders grow together", FromCommit: rc.Frame.CommitFrom, ToCommit: rc.Frame.Commit,
		}
		_, err := rc.Emit(rc.Draft("drift.changepoint", "Changepoint: "+point.Title+".", point, modulesAsSubjects(point.Modules)...),
			thinker.From(ids[:2]...))
		return err
	})
	s.Detail = detail
	return s.Thinker()
}

// reviewsStub writes the lines of a review log as feed.reviews reads them. The last line per decision is in force.
func reviewsStub(lines ...kind.ADRReview) thinker.Thinker {
	return stub("t.reviews", note.RepoFrame, lines, []string{"adr.review"}, func(rc *thinker.Run, _ string) error {
		last := make(map[string]int)
		for i, line := range lines {
			last[line.ADRID] = i
		}
		for i, line := range lines {
			line.Line, line.InForce = i+1, last[line.ADRID] == i && line.Verdict != kind.ReviewWithdrawn
			if _, err := rc.Emit(note.Draft{
				Kind: "adr.review", Summary: line.Reviewer + " " + line.Verdict + " " + line.ADRID + ".", Payload: line, ValidFrom: line.At,
				Subjects: []note.Subject{note.About("adr", line.ADRID), note.About("pr", "10")},
			}); err != nil {
				return err
			}
		}
		return nil
	}).Thinker()
}

// record is a decision as feed.docs would read it from a file.
type record struct {
	kind.ADR

	modules []string
}

func written(id, title, date, decision string, modules ...string) record {
	return record{kind.ADR{
		ADRID: id, Title: title, Origin: kind.OriginDocumented, ADRStatus: kind.ADRAccepted, Date: &date, Decision: decision,
		Context: "The shop has several modules.", Consequences: "Services stay private to their module.",
	}, modules}
}

func derived(id, title, date, decision string, modules ...string) record {
	r := written(id, title, date, decision, modules...)
	r.Origin, r.ADRStatus = kind.OriginDerived, kind.ADRProposed
	return r
}

func adrAPI() record {
	return written("0001", "Modules talk through their api package", "2024-06-03",
		"A module may use another module only through its packages api, domain and dto.")
}

func adrBilling() record {
	return written("0002", "Billing reads orders only through the orders api", "2024-09-01",
		"The module billing may read orders only through the api package of orders.", "billing", "orders")
}

func adrInvoices() record {
	return written("0003", "Billing owns invoices", "2025-01-10", "Only billing writes invoices.", "billing")
}

func adrPackage() record {
	return written("0004", "Every package has one owner", "2025-02-01", "One team owns each package.")
}

func adrDraft() record {
	return derived("derived-1a2b3c4d", "Keep billing and orders apart", "2024-12-01",
		"The changes suggest that the team decided to keep billing and orders apart.", "billing", "orders")
}

func decisionsStub(records ...record) thinker.Thinker {
	var ids []string
	for _, r := range records {
		ids = append(ids, r.ADRID)
	}
	return stub("t.decisions", note.RepoFrame, ids, []string{"adr"}, func(rc *thinker.Run, _ string) error {
		for _, r := range records {
			if _, err := rc.Emit(note.Draft{
				Kind: "adr", Summary: "Decision " + r.ADRID + ": " + r.Title + ".", Payload: r.ADR, ValidFrom: *r.Date + "T00:00:00Z",
				Subjects: append([]note.Subject{note.About("adr", r.ADRID)}, modulesAsSubjects(r.modules)...), Level: new(0),
			}); err != nil {
				return err
			}
		}
		return nil
	}).Thinker()
}

func mustDecode[T any](t *testing.T, text string) T {
	t.Helper()
	var value T
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("%v in %s", err, text)
	}
	return value
}
