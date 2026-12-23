package drift

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

func TestWithoutChangesAndDecisionsNoModelRuns(t *testing.T) {
	t.Parallel()
	s, g := classifyScene(t)
	s.Run(t, classifyDrift{})
	found := verdicts(t, s)
	if len(g.calls) != 0 || len(found) != 4 {
		t.Fatalf("got %d calls and %v", len(g.calls), keys(found))
	}
	for title, n := range found {
		p := n.Payload
		if p.Verdict != kind.DriftGoalUnknown || len(p.Basis) != 0 || p.Confidence != nil || p.Model != "" || p.Probabilities != nil || n.Level != 3 {
			t.Errorf("%s: got %+v at level %d", title, p, n.Level)
		}
		if n.Summary != "Drift \""+title+"\" is of unknown intent." || n.Frame != s.Frame(t, "t0..head").Key {
			t.Errorf("got %q in %s", n.Summary, n.Frame)
		}
		if from := s.Related(t, n.ID, note.DerivedFrom); len(from) != 1 || from[0].ID != p.DriftItem || !slices.Equal(n.Subjects, from[0].Subjects) {
			t.Errorf("%s is derived from %v", title, from)
		}
	}

	// other models change nothing as long as no model wrote the verdicts
	before := idsOf(found)
	g.identity = "live:claude-haiku-5-5:low:jev-1.14"
	s.Run(t, classifyDrift{})
	equal(t, "verdicts", before, idsOf(verdicts(t, s)))
	if len(g.calls) != 0 {
		t.Errorf("the other models got %d calls", len(g.calls))
	}

	// with changes every item is asked. Other models are asked again, and their verdicts are other notes
	s.Give("repo", changeNotes(teamChanges...)...)
	s.Run(t, classifyDrift{})
	first := idsOf(verdicts(t, s))
	g.identity = "live:another"
	s.Run(t, classifyDrift{})
	second := idsOf(verdicts(t, s))
	if len(g.calls) != 8 {
		t.Errorf("got %d calls", len(g.calls))
	}
	for title, id := range first {
		if second[title] == id {
			t.Errorf("%s has the same note with other models", title)
		}
	}
	if rejected := s.LastRun(t, "classify.drift", "t0..head").Rejected; len(rejected) != 0 {
		t.Errorf("got %+v", rejected)
	}
}

func TestClassifyAsksWithTheChangesAndDecisionsOfTheModules(t *testing.T) {
	t.Parallel()
	s, g := classifyScene(t)
	g.answer = opposeCycle
	s.Repo.Limits.ClassifyTopN = 3
	s.Give("repo", changeNotes(teamChanges...)...)
	s.Give("repo", throughTheAPI(), decided("0001", "Modules talk through their api package", "2024-06-03",
		"A module may use another module only through its packages api, domain and dto."))
	s.Run(t, classifyDrift{})
	found := verdicts(t, s)
	if len(g.calls) != 3 || found[lessFanOut].Note != nil { // the three largest items
		t.Fatalf("got %d calls and %v", len(g.calls), keys(found))
	}

	// The change the item names itself comes first, then the one of the time that touches orders. pr:5 was merged before the
	// first snapshot, pr:20 touches other modules, and 0001 names neither billing nor orders.
	usage := found[usesOrders]
	if got := basisOf(t, s, usage); !slices.Equal(got, []string{"pr:10", "commit:0a1b2c3d4e5f", "0002"}) {
		t.Errorf("got the basis %v", got)
	}
	if p := usage.Payload; p.Verdict != kind.DriftIntended || *p.Confidence != 0.7 || p.Model != "fake-jev" || usage.Confidence == nil || *usage.Confidence != 0.7 {
		t.Errorf("got %+v", p)
	}
	if from := s.Related(t, usage.ID, note.DerivedFrom); len(from) != 4 {
		t.Errorf("it is derived from %d notes", len(from))
	}

	// the basis names exactly what the difference contradicts, not every change read
	cycle := found[newCycle]
	if got := basisOf(t, s, cycle); !slices.Equal(got, []string{"0002"}) || cycle.Payload.Verdict != kind.DriftAgainstGoal || cycle.Payload.AgainstDerivedADR {
		t.Errorf("got %+v on %v", cycle.Payload, got)
	}
	if cycle.Summary != "Drift \""+newCycle+"\" is against a stated goal." {
		t.Errorf("got %q", cycle.Summary)
	}

	asked := g.calls[0]
	var state struct {
		Drift     struct{ Type string }
		Changes   []struct{ Intent string }
		Decisions []struct{ Decision string }
		Pair      struct{ From, To string }
	}
	if err := json.Unmarshal([]byte(asked.state), &state, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	if state.Drift.Type != kind.DriftNewUsage || !strings.HasPrefix(state.Changes[0].Intent, "Let billing read open orders") ||
		!strings.HasPrefix(state.Decisions[0].Decision, "The module billing may read orders") || state.Pair.From != "2025-02-10" || state.Pair.To != "2026-10-05" {
		t.Errorf("got the state %s", asked.state)
	}
	var names []string
	for _, question := range asked.questions {
		names = append(names, question.Name)
	}
	if !slices.Equal(names, []string{"intended", "against_change_0", "against_change_1", "against_decision_0"}) || !strings.Contains(asked.questions[1].Instructions, "pr:10") {
		t.Errorf("got the questions %+v", asked.questions)
	}
}

func TestDriftAgainstADraftDecisionIsMarked(t *testing.T) {
	t.Parallel()
	s, g := classifyScene(t)
	g.answer = opposeCycle
	draft := decided("derived-1a2b3c4d", "Keep billing and orders apart", "2024-12-01",
		"The changes suggest that the team decided to keep billing and orders apart.", "billing", "orders")
	s.Give("repo", changed(t, draft, func(p *kind.ADR) { p.Origin, p.ADRStatus = "derived", "proposed" }))
	s.Run(t, classifyDrift{})
	found := verdicts(t, s)
	if n := found[newCycle]; n.Payload.Verdict != kind.DriftAgainstGoal || !n.Payload.AgainstDerivedADR || !strings.HasSuffix(n.Summary, "is against a derived decision, not confirmed.") {
		t.Errorf("got %q with %+v", n.Summary, n.Payload)
	}
	// an item no decision names stays without a call
	if found[lessFanOut].Payload.Verdict != kind.DriftGoalUnknown || found[lessFanOut].Payload.Model != "" {
		t.Errorf("got %+v", found[lessFanOut].Payload)
	}
}

func TestClassifyKeepsAVerdictWhileItemAndBasisAreTheSame(t *testing.T) {
	t.Parallel()
	s, g := classifyScene(t)
	s.Give("repo", changeNotes(teamChanges...)...)
	s.Run(t, classifyDrift{})
	first := idsOf(verdicts(t, s))
	if len(g.calls) != 4 || len(first) != 4 { // every item has a change in its modules
		t.Fatalf("got %d calls and %d verdicts", len(g.calls), len(first))
	}
	// a new change in another module: the thinker runs again and asks nothing
	s.Give("repo", changeNotes(unrelated)...)
	s.Run(t, classifyDrift{})
	if len(g.calls) != 4 || !s.Said("0 drift items classified, 4 kept from an earlier run") {
		t.Errorf("got %d calls, and the log says %q", len(g.calls), s.Lines)
	}
	equal(t, "verdicts", first, idsOf(verdicts(t, s)))
	// a decision about billing and orders is new context for three items
	s.Give("repo", throughTheAPI())
	s.Run(t, classifyDrift{})
	if len(g.calls) != 7 {
		t.Errorf("got %d calls", len(g.calls))
	}
}

func TestAnAnswerThatCannotBeUsedIsRefusedAlone(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		answer func() (any, error)
		what   string
		reason string
	}{
		"no probability": {func() (any, error) { return map[string]any{"intended": map[string]any{"choice": "nice"}}, nil }, "note", "has no probability for against_change_0"},
		"refused":        {func() (any, error) { return nil, llm.Errorf(llm.ErrRefused, "not today") }, "answer", "not today"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, g := classifyScene(t)
			g.answer = func(state string, fake answers) (any, error) {
				if strings.Contains(state, usesBill) {
					return tt.answer()
				}
				return fake, nil
			}
			s.Give("repo", changeNotes(teamChanges...)...)
			s.Run(t, classifyDrift{})
			if found := verdicts(t, s); len(found) != 3 || found[usesBill].Note != nil {
				t.Errorf("got %v", keys(found))
			}
			run := s.LastRun(t, "classify.drift", "t0..head")
			if len(run.Rejected) != 1 || run.Rejected[0].What != tt.what || !strings.Contains(run.Rejected[0].Reason, tt.reason) || run.Rejected[0].Summary != usesBill {
				t.Errorf("got %+v", run.Rejected)
			}
			if run.Status != board.Partial {
				t.Errorf("the run is %s", run.Status)
			}
		})
	}
}

func TestModuleNamesMatchWholeWordsOnly(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		text, module string
		want         bool
	}{
		{"Billing reads orders through the api.", "billing", true},
		{"The rebilling job is slow.", "billing", false},
		{"client-orders shows a list.", "orders", false},
		{"client-orders and orders", "orders", true},
		{"The überorders", "orders", false},
		{"a+b", "a+b", true},
		{"", "orders", false},
	} {
		if got := make(moduleNames).in(tt.text, []string{tt.module}); got != tt.want {
			t.Errorf("%s in %q: got %t", tt.module, tt.text, got)
		}
	}
}

func TestADecisionWithoutAGoalOrNotInForceIsNotRead(t *testing.T) {
	t.Parallel()
	s, g := classifyScene(t)
	never := func(id, date string) note.Draft {
		return decided(id, "Billing never reads orders", date, "Billing must not use orders.", "billing", "orders")
	}
	s.Give("repo",
		changed(t, decided("0005", "billing", "2024-06-01", "", "billing", "orders"), func(p *kind.ADR) { p.Context = "" }),
		changed(t, never("0006", "2024-06-01"), func(p *kind.ADR) { p.ADRStatus = "rejected" }),
		changed(t, never("0008", "2024-06-01"), func(p *kind.ADR) { p.ADRStatus = "superseded" }),
		never("0007", "2099-01-01"))
	s.Run(t, classifyDrift{})
	for title, n := range verdicts(t, s) {
		if n.Payload.Verdict != kind.DriftGoalUnknown {
			t.Errorf("%s is %s", title, n.Payload.Verdict)
		}
	}
	if len(g.calls) != 0 {
		t.Errorf("got %d calls", len(g.calls))
	}
}

func TestTheModelsSwitchedOff(t *testing.T) {
	t.Parallel()
	s, g := classifyScene(t)
	g.mode, g.identity = llm.ModeOff, "off"
	s.Give("repo", throughTheAPI())
	s.Run(t, classifyDrift{})
	found := verdicts(t, s)
	if len(g.calls) != 0 || found[lessFanOut].Payload.Verdict != kind.DriftGoalUnknown || found[newCycle].Note != nil { // the cycle needs the model
		t.Errorf("got %d calls and %v", len(g.calls), keys(found))
	}
	run := s.LastRun(t, "classify.drift", "t0..head")
	if run.Status != board.Partial || len(run.Rejected) != 1 ||
		run.Rejected[0].Reason != "models are switched off: 3 drift items with changes or decisions were not classified" {
		t.Errorf("the run is %s with %+v", run.Status, run.Rejected)
	}
}

func TestVerdictOf(t *testing.T) {
	t.Parallel()
	change := func(id string) thinker.Note[kind.Change] { return thinker.Note[kind.Change]{Note: &note.Note{ID: id}} }
	decision := func(id, origin string) thinker.Note[kind.ADR] {
		return thinker.Note[kind.ADR]{Note: &note.Note{ID: id}, Payload: kind.ADR{Origin: origin}}
	}
	changes := []thinker.Note[kind.Change]{change("c0"), change("c1")}
	for name, tt := range map[string]struct {
		probabilities map[string]float64
		changes       []thinker.Note[kind.Change]
		decisions     []thinker.Note[kind.ADR]
		want          verdict
	}{
		"against the goal of one change, which it names": {
			map[string]float64{"intended": 0.1, "against_change_0": 0.1, "against_change_1": 0.9}, changes, nil,
			verdict{name: kind.DriftAgainstGoal, confidence: 0.9, basis: []string{"c1"}},
		},
		"against needs an answer above intended": {
			map[string]float64{"intended": 0.75, "against_change_0": 0.1, "against_change_1": 0.72}, changes, nil,
			verdict{name: kind.DriftIntended, confidence: 0.75, basis: []string{"c0", "c1"}},
		},
		"against needs a clear answer": {
			map[string]float64{"intended": 0.1, "against_change_0": 0.65, "against_change_1": 0.1}, changes, nil,
			verdict{name: kind.DriftIncidental, confidence: 1 - 0.65, basis: []string{"c0", "c1"}},
		},
		"against drafts only": {
			map[string]float64{"against_decision_0": 0.8, "against_decision_1": 0.75}, nil, []thinker.Note[kind.ADR]{decision("d0", "derived"), decision("d1", "derived")},
			verdict{name: kind.DriftAgainstGoal, confidence: 0.8, basis: []string{"d0", "d1"}, onlyDrafts: true},
		},
		"against a draft and a confirmed decision": {
			map[string]float64{"against_decision_0": 0.8, "against_decision_1": 0.75}, nil, []thinker.Note[kind.ADR]{decision("d0", "derived"), decision("d1", "confirmed")},
			verdict{name: kind.DriftAgainstGoal, confidence: 0.8, basis: []string{"d0", "d1"}},
		},
		"against no decision, and no change to ask about": {
			map[string]float64{"against_decision_0": 0.2}, nil, []thinker.Note[kind.ADR]{decision("d0", "documented")},
			verdict{name: kind.DriftGoalUnknown, confidence: 0.8, basis: []string{"d0"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := verdictOf(tt.probabilities, tt.changes, tt.decisions)
			if got.name != tt.want.name || got.confidence != tt.want.confidence || got.onlyDrafts != tt.want.onlyDrafts || !slices.Equal(got.basis, tt.want.basis) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDecisionsRespectTheTimeOnTheLastDay(t *testing.T) {
	t.Parallel()
	at := func(date, origin string) thinker.Note[kind.ADR] {
		return thinker.Note[kind.ADR]{
			Note:    &note.Note{ID: date, Subjects: []note.Subject{note.About("module", "billing")}, ValidFrom: date},
			Payload: kind.ADR{Title: "Billing", Origin: origin, ADRStatus: "accepted", Date: &date, Decision: "Keep billing independent."},
		}
	}
	documented, past, future := at("2026-10-05", "documented"), at("2026-10-05T08:00:00Z", "derived"), at("2026-10-05T18:00:00Z", "derived")
	wanted := &intentions{end: "2026-10-05T09:00:00Z", names: make(moduleNames), decisions: []thinker.Note[kind.ADR]{future, documented, past}}
	got, err := wanted.decisionsFor(kind.DriftItem{Type: kind.DriftCycleAdded, Modules: []string{"billing"}})
	if err != nil || !slices.Equal(thinker.IDs(got), []string{documented.ID, past.ID}) {
		t.Errorf("got %v and the error %v", thinker.IDs(got), err)
	}
}

func TestALowerRankedVerdictIsKeptWhenTheFirstCallStops(t *testing.T) {
	t.Parallel()
	all := driftItems()
	unknown := all[3]
	unknown.Modules = []string{"unrelated"}
	s, g := classifyScene(t, all[1])
	s.Give("repo", changeNotes(teamChanges...)...)
	s.Run(t, classifyDrift{})
	before := verdicts(t, s)[newCycle].ID

	g.calls = nil
	g.answer = func(string, answers) (any, error) { return nil, llm.Errorf(llm.ErrUnavailable, "service stopped") }
	s.Give("t0..head", itemNotes(all[0], unknown)...)
	s.Give("repo", changeNotes(unrelated)...)
	s.Run(t, classifyDrift{})
	if len(g.calls) != 1 || !strings.Contains(g.calls[0].state, usesOrders) {
		t.Errorf("got %d calls", len(g.calls))
	}
	if status := s.LastRun(t, "classify.drift", "t0..head").Status; status != board.Partial {
		t.Errorf("the run is %s", status)
	}
	found := verdicts(t, s)
	if found[newCycle].Note == nil || found[newCycle].ID != before || found[unknown.Title].Note == nil || found[unknown.Title].Payload.Verdict != kind.DriftGoalUnknown {
		t.Errorf("got %v", keys(found))
	}
}

func TestARenamedModuleUsesTheOldAndTheNewNameForContext(t *testing.T) {
	t.Parallel()
	s, g := classifyScene(t, kind.DriftItem{
		Type: kind.DriftMetricDelta, Title: "Modules renamed", Magnitude: 1, Direction: kind.Neutral,
		Measures: kind.DriftMeasures{Metric: "repo.modules", AddedModules: []string{"payments"}, RemovedModules: []string{"billing"}},
	})
	rename := teamChanges[0]
	rename.Title, rename.Modules = "Rename billing to payments", []string{"billing", "payments"}
	s.Give("repo", changeNotes(rename)...)
	s.Run(t, classifyDrift{})
	if len(g.calls) != 1 || !strings.Contains(g.calls[0].state, `"modules":["billing","payments"],"series"`) || !strings.Contains(g.calls[0].state, rename.Title) {
		t.Errorf("got the calls %+v", g.calls)
	}
	if got := verdicts(t, s)["Modules renamed"].Payload.Verdict; got != kind.DriftIntended {
		t.Errorf("got %s", got)
	}
}

func TestAnUnresolvedPathIsNotClassified(t *testing.T) {
	t.Parallel()
	const title = "Endpoint path not resolved"
	s, g := classifyScene(t, append(driftItems(), kind.DriftItem{
		Type: kind.DriftAPIPathUnresolved, Title: title, Direction: kind.Neutral, Modules: []string{"orders"},
		Measures: kind.DriftMeasures{CountBefore: new(2), CountAfter: new(2)},
	})...)
	s.Give("repo", changeNotes(teamChanges...)...)
	s.Run(t, classifyDrift{})
	if found := verdicts(t, s); len(g.calls) != 4 || found[title].Note != nil {
		t.Errorf("got %d calls and %v", len(g.calls), keys(found))
	}
}

func TestTheFakeDoesNotClaimThatACycleBreaksAnUnrelatedDecision(t *testing.T) {
	t.Parallel()
	s, _ := classifyScene(t)
	s.Give("repo", decided("0008", "Billing time zone", "2024-09-01", "Billing timestamps must be UTC.", "billing"))
	s.Run(t, classifyDrift{})
	if p := verdicts(t, s)[newCycle].Payload; p.Verdict != kind.DriftGoalUnknown || p.Probabilities["against_decision_0"] >= againstFrom {
		t.Errorf("got %+v", p)
	}
}

func TestTheStateOfAMetricShowsWhenItMoved(t *testing.T) {
	t.Parallel()
	s, g := classifyScene(t)
	s.Repo.QuarterlySince = "2025-01-01"
	measured := func(label string, fanOut float64) {
		for _, m := range []struct {
			metric, module string
			value          float64
		}{{"module.fan_out", "inventory", fanOut}, {"module.fan_in", "inventory", 50}, {"module.fan_out", "orders", 60}} {
			s.GiveAs("t.metrics", label, note.Draft{
				Kind: "metric.value", Summary: m.metric + " of " + m.module + ".", Subjects: []note.Subject{note.About("module", m.module)},
				Payload: kind.MetricValue{Metric: m.metric, Scope: "module", Value: &m.value, Commit: label},
			})
		}
	}
	measured("t0", 2)
	measured("2025-07", 5)
	measured("head", 1)
	s.Give("repo", changeNotes(teamChanges...)...)
	s.Run(t, classifyDrift{})

	i := slices.IndexFunc(g.calls, func(c call) bool { return strings.Contains(c.state, lessFanOut) })
	if i < 0 {
		t.Fatal("the metric is not asked about")
	}
	var state struct {
		Drift struct {
			Series []seriesPoint `json:"series"`
		} `json:"drift"`
		Changes []struct {
			Merged string `json:"merged"`
		} `json:"changes"`
	}
	if err := json.Unmarshal([]byte(g.calls[i].state), &state); err != nil {
		t.Fatal(err)
	}
	var want []seriesPoint // the snapshots of the pair, also the light ones and those without a value
	values := map[string]*float64{"t0": new(2.0), "2025-07": new(5.0), "head": new(1.0)}
	for _, label := range []string{"t0", "2025-07", "2025-10", "2026-01", "2026-04", "2026-07", "2026-10", "head"} {
		want = append(want, seriesPoint{label, s.Frame(t, label).Date, values[label]})
	}
	equal(t, "series", want, state.Drift.Series)
	if len(state.Changes) != 1 || state.Changes[0].Merged != "2025-06-16" || !strings.Contains(g.calls[i].questions[0].Instructions, "shows when the metric moved") {
		t.Errorf("got the changes %+v and the questions %+v", state.Changes, g.calls[i].questions)
	}

	// another value in between is another input for this item alone
	before := idsOf(verdicts(t, s))
	g.calls = nil
	s.Clear("2025-07")
	measured("2025-07", 8)
	s.Run(t, classifyDrift{})
	if len(g.calls) != 1 || !strings.Contains(g.calls[0].state, lessFanOut) {
		t.Errorf("got %d calls", len(g.calls))
	}
	after := idsOf(verdicts(t, s))
	for title, id := range before {
		if (after[title] == id) == (title == lessFanOut) {
			t.Errorf("%s: got the note %s after %s", title, after[title], id)
		}
	}
}

// Two snapshots can have the same date, and even the same commit: the label says which ones the pair is about.
func TestTheSnapshotsOfAPair(t *testing.T) {
	t.Parallel()
	snapshot := func(commit, label string) note.Frame {
		return note.Frame{Type: note.SnapshotFrame, Key: "snap:" + commit, Commit: commit, Label: label, Date: "2026-10-05T10:00:00Z"}
	}
	frames := []note.Frame{snapshot("a", "old"), snapshot("b", "t0"), snapshot("c", "between"), snapshot("d", "head"), snapshot("d", "again"), snapshot("e", "after")}
	run := func(from, to string) *thinker.Run {
		return thinker.NewRun(thinker.Setup{
			Thinker: classifyDrift{}, Manifest: classifyDrift{}.Manifest(), Frames: frames,
			Frame: note.Frame{Type: note.PairFrame, Label: from + "..x", CommitFrom: "b", LabelFrom: from, Commit: "d", LabelTo: to},
		})
	}
	got, err := snapshotsOfPair(run("t0", "head"))
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, f := range got {
		labels = append(labels, f.Label)
	}
	if !slices.Equal(labels, []string{"t0", "between", "head"}) {
		t.Errorf("got %v", labels)
	}
	if _, err := snapshotsOfPair(run("elsewhere", "head")); err == nil {
		t.Error("a pair of an unknown snapshot is no error")
	}
}
