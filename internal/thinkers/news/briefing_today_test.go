package news

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

const (
	breakTitle   = "1 new import breaks the rule module-api-access."
	compared     = "I compared 10 Feb 2025 with 27 Nov 2026."
	refusedAgain = "Your previous answer was refused"
	chartOnly    = java + "/chart/OnlyInTheChart.java"
)

// call is one request as the model got it.
type call struct {
	llm.ClaudeRequest

	role string
}

func (c call) again() bool { return strings.Contains(c.User, refusedAgain) }

// editor is the fake gateway. It keeps the requests, and edit changes the answers.
type editor struct {
	llm.Fake

	edit  func(call, *todayAnswer) // may be nil
	mu    sync.Mutex
	calls []call
}

func (e *editor) Claude(ctx context.Context, request llm.ClaudeRequest) (llm.Result, error) {
	result, err := e.Fake.Claude(ctx, request)
	if err != nil {
		return result, err
	}
	var sent struct {
		Role sentRole `json:"role"`
	}
	text, _, _ := strings.Cut(request.User, "\n\n"+refusedAgain)
	if err := json.Unmarshal([]byte(text), &sent); err != nil {
		return result, err
	}
	c := call{request, sent.Role.ID}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls = append(e.calls, c)
	if e.edit == nil {
		return result, nil
	}
	answer, err := readAnswer(result.Data)
	if err != nil {
		return result, err
	}
	e.edit(c, &answer)
	result.Data, err = json.Marshal(answer)
	return result, err
}

func (e *editor) roles() []string {
	roles := make([]string, len(e.calls))
	for i, c := range e.calls {
		roles[i] = c.role
	}
	return roles
}

// forCTO changes every answer for the CTO, and none for the engineer.
func forCTO(change func(*todayAnswer)) func(call, *todayAnswer) {
	return func(c call, answer *todayAnswer) {
		if c.role == roleCTO {
			change(answer)
		}
	}
}

// story is what the facts of the test hold.
type story struct {
	quiet     bool // no candidate
	revision  bool // another measured sentence
	structure bool // a second candidate of tier 1 that got worse
}

func newsCandidate(typ string, tier int, roles []string, title string, facts []string, entries ...kind.NewsEntry) kind.NewsCandidate {
	return kind.NewsCandidate{
		Type: typ, Tier: tier, Unusual: true, Direction: kind.Neutral, Roles: roles, Title: title, Value: new(1.0), Facts: facts, Entries: entries,
	}
}

func (s story) candidates(change, pull, issue, decision string) []kind.NewsCandidate {
	if s.quiet {
		return nil
	}
	entry := func(ref, id, title string) kind.NewsEntry { return kind.NewsEntry{Ref: ref, Note: &id, Title: title} }
	broken := newsCandidate(kind.NewsRuleBreak, 1, bothRoles, breakTitle,
		[]string{"The module billing uses the module orders outside its api package.", "2 rules checked."},
		kind.NewsEntry{Ref: "rule:module-api-access", Title: "billing uses orders"})
	broken.Direction = kind.Worse
	candidates := []kind.NewsCandidate{broken}
	if s.structure {
		usage := newsCandidate(kind.NewsStructure, 1, bothRoles, "Since 10 Feb 2025: 1 new dependency between modules.",
			[]string{"billing uses orders now; it did not on 10 Feb 2025."})
		usage.Direction = kind.Worse
		candidates = append(candidates, usage)
	}
	size := "Pull request #10 changed 42 files in 3 modules."
	if s.revision {
		size = "Pull request #10 changed 42 files in 3 modules!"
	}
	markers := newsCandidate(kind.NewsAIMarker, 3, []string{roleCTO}, "1 of 4 pull requests was opened with an AI marker.",
		[]string{"1 of 4 pull requests opened in the window has an AI marker."}, entry("pr:21", pull, "Add a stock report"))
	bugs := newsCandidate(kind.NewsBugReports, 3, bothRoles, "1 new bug report.", []string{"1 issue with the label bug was opened."},
		entry("issue:100", issue, "Invoices show the wrong total"))
	drafts := newsCandidate(kind.NewsDecision, 4, bothRoles, "1 decision was derived from the changes and is not confirmed.",
		[]string{"The draft is not confirmed."}, entry("adr:derived-1a2b3c4d", decision, "Keep billing and orders apart"))
	markers.Unusual, drafts.Unusual, bugs.Direction = false, false, kind.Worse
	return append(candidates,
		newsCandidate(kind.NewsLargeChange, 2, bothRoles, "1 merged change is larger than 99 of 100 changes of the last 90 days.",
			[]string{size}, entry("pr:10", change, "Let billing read open orders")),
		markers, bugs,
		newsCandidate(kind.NewsFindings, 3, []string{roleEngineer}, "2 findings are new and 1 finding is gone.",
			[]string{"2 findings are new at head.", "1 finding of 10 Feb 2025 is gone."}),
		drafts)
}

// thinker writes the notes the entries name and one news.facts note, as news.facts would.
func (s story) thinker() thinker.Thinker {
	const site = "https://github.com/example/shop"
	return thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "test.news", Type: thinker.Deterministic, Level: 3, Frame: note.PairFrame, Consumes: thinker.Needs("module.map"),
			Produces: []string{"github.issue", "github.pull_request", "change", "adr", "news.facts"},
		},
		OnFingerprint: func() any { return fmt.Sprint(s) },
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			item := func(kindName, about, page string, p kind.GithubItem) note.Draft {
				p.URL, p.AuthorType = fmt.Sprintf("%s/%s/%d", site, page, p.Number), kind.AuthorUser
				draft := rc.Draft(kindName, p.Title, p, note.About(about, fmt.Sprint(p.Number)))
				draft.Locator = &note.Locator{URL: &p.URL}
				return draft
			}
			decision := rc.Draft("adr", "Keep billing and orders apart", kind.ADR{
				ADRID: "derived-1a2b3c4d", Title: "Keep billing and orders apart", Origin: kind.OriginDerived, ADRStatus: kind.ADRProposed,
				Date: new("2026-11-20"), Context: "Billing started to read orders.",
				Decision: "Billing reads orders only through the api package of orders.",
			}, note.About("adr", "derived-1a2b3c4d"))
			var ids []string
			for _, draft := range []note.Draft{
				rc.Draft("change", "Let billing read open orders", kind.Change{
					ChangeID: "pr:10", Title: "Let billing read open orders", PRNumber: new(10), IssueNumbers: []int{100}, MergedAt: "2026-11-27T11:00:00Z",
					Files: 42, Modules: []string{"billing", "inventory", "orders"},
					Intent: "Let billing read open orders. Invoices need the current order state.",
				}, note.About("pr", "10")),
				item("github.pull_request", "pr", "pull", kind.GithubItem{
					Number: 21, Title: "Add a stock report", Body: "Adds the report.\n\nGenerated with Claude Code", CreatedAt: "2026-11-27T10:00:00Z",
				}),
				item("github.issue", "issue", "issues", kind.GithubItem{
					Number: 100, Title: "Invoices show the wrong total", Body: strings.Repeat("The total is wrong. ", 200), Labels: []string{"bug"},
					CreatedAt: "2026-11-27T09:00:00Z",
				}),
				decision,
			} {
				n, err := rc.Emit(draft)
				if err != nil {
					return err
				}
				ids = append(ids, n.ID)
			}
			f := rc.Frame
			_, err := rc.Emit(rc.Draft("news.facts", "Facts", kind.NewsFacts{
				Compare: f.LabelFrom, Window: kind.NewsWindow{
					FromLabel: f.LabelFrom, ToLabel: f.LabelTo, FromDay: "10 Feb 2025", ToDay: "27 Nov 2026", FromCommit: f.CommitFrom, ToCommit: f.Commit,
					FromDate: f.DateFrom, ToDate: f.Date, EventsFrom: f.DateFrom, EventsTo: "2026-11-27T11:00:00Z", Days: 635, Changes: 4,
				},
				Figures:    []kind.NewsFigure{{ID: "rule_breaks", Label: "New rule breaks", Value: new(1.0), State: "watch", Hint: "2 rules checked"}},
				Candidates: s.candidates(ids[0], ids[1], ids[2], ids[3]), Known: []string{"2 of 5 modules sit in a dependency cycle."},
				Coverage: kind.NewsCoverage{Compared: []string{"4 merged changes", "2 rules"}, NotCovered: []string{"production", "CI results"}},
				// data for the charts and the lines: no request holds it
				Lines:  map[string][]kind.LinePoint{"repo.files": {{Date: "2026-11-27", Label: "head", Value: 6598}}},
				Landed: []kind.LandedModule{{Module: "billing", LOC: 7777, Changes: 3}},
				Files:  []kind.ChartFile{{Path: chartOnly, Commits: 8888, Complexity: 5}},
			}, aboutRepo(rc)))
			return err
		},
	}.Thinker()
}

var ctoQuestion = "Is the project better than before? Did we break anything?"

// todayBench returns a bench with the two roles, and one more that briefing.today must leave alone.
func todayBench(t *testing.T, edit func(call, *todayAnswer)) (*thinkertest.Bench, *editor) {
	t.Helper()
	bench, gateway := newBench(t), &editor{edit: edit}
	bench.Gateway = gateway
	bench.Give("repo", personaNote(kind.Persona{PersonaID: "cto", Title: "CTO", ImplicitQuestion: ctoQuestion}),
		personaNote(kind.Persona{PersonaID: "engineer", Title: "Engineer", ImplicitQuestion: "What changed in my area?"}),
		personaNote(kind.Persona{PersonaID: "operator", Title: "Operator", ImplicitQuestion: "Is the platform up?"}))
	return bench, gateway
}

func briefingsOf(t *testing.T, bench *thinkertest.Bench) map[string]thinker.Note[kind.BriefingToday] {
	t.Helper()
	notes := make(map[string]thinker.Note[kind.BriefingToday])
	for _, n := range thinkertest.Notes[kind.BriefingToday](t, bench.Board, "briefing.today") {
		notes[n.Payload.Role] = n
	}
	return notes
}

// lastRun returns the status of the last run of briefing.today, its error and the reasons of what it refused.
func lastRun(t *testing.T, bench *thinkertest.Bench) (status board.RunStatus, failure string, refused []string) {
	t.Helper()
	runs, err := bench.Board.Runs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	seq := -1
	for _, run := range runs {
		if run.Thinker != "briefing.today" || run.Seq < seq {
			continue
		}
		seq, status, failure, refused = run.Seq, run.Status, run.Error, nil
		for _, r := range run.Rejected {
			refused = append(refused, r.Reason)
		}
	}
	return status, failure, refused
}

func tileTypes(tiles []kind.BriefingTile) []string {
	types := make([]string, len(tiles))
	for i, tile := range tiles {
		types[i] = tile.Type
	}
	return types
}

func TestOneCallAndOneNotePerRole(t *testing.T) {
	t.Parallel()
	bench, gateway := todayBench(t, nil)
	runAll(t, bench, story{}.thinker(), briefingToday{})
	same(t, "calls", gateway.roles(), []string{"cto", "engineer"}) // none for the operator
	facts, notes := only[kind.NewsFacts](t, bench, "news.facts"), briefingsOf(t, bench)
	cto := notes["cto"]
	if cto.Level != 4 || cto.Frame != facts.Frame || cto.Summary != "Briefing of the day for CTO against t0: "+breakTitle ||
		!slices.Equal(cto.Subjects, []note.Subject{note.About("persona", "cto"), note.About("repo", "shop")}) {
		t.Errorf("got %+v", cto.Note)
	}
	var sources []string
	for _, source := range related(t, bench, cto.ID, note.DerivedFrom) {
		sources = append(sources, source.Kind)
	}
	slices.Sort(sources)
	same(t, "sources", sources, []string{"news.facts", "persona"})
	p := cto.Payload
	if p.InputKey == "" {
		t.Error("the note has no input key")
	}
	p.InputKey = ""
	tile := func(typ, title, tag string, rows ...string) kind.BriefingTile {
		tile := kind.BriefingTile{Type: typ, Candidates: []string{typ}, Title: title, Statement: title, Why: "The facts list it for this reader."}
		for _, row := range rows {
			tile.Rows = append(tile.Rows, kind.TileRow{Text: row, Tag: tag})
		}
		return tile
	}
	if diff := gocmp.Diff(kind.BriefingToday{
		Role: "cto", Compare: "t0", Facts: facts.ID, Mood: "alarmed", MoodReason: breakTitle, Headline: breakTitle, Detail: compared, Model: "fake-claude",
		Tiles: []kind.BriefingTile{
			tile("rule-break", breakTitle, "watch", "The module billing uses the module orders outside its api package.", "2 rules checked."),
			tile("large-change", "1 merged change is larger than 99 of 100 changes of the last 90 days.", "same", "Pull request #10 changed 42 files in 3 modules."),
			tile("ai-marker", "1 of 4 pull requests was opened with an AI marker.", "same", "1 of 4 pull requests opened in the window has an AI marker."),
		},
		// in no tile: the decision draft is inside the usual range, the bug report is not, so it is not called usual
		Usual: []string{"decision"}, LeftOut: []string{"bug-reports"},
	}, p); diff != "" {
		t.Error(diff)
	}
	// the engineer gets its own candidates, in the order of the facts
	engineer := notes["engineer"].Payload
	same(t, "tiles of the engineer", tileTypes(engineer.Tiles), []string{"rule-break", "large-change", "bug-reports"})
	same(t, "usual", engineer.Usual, []string{"decision"})
	same(t, "left out", engineer.LeftOut, []string{"findings"})
}

func TestTheRequestOfARole(t *testing.T) {
	t.Parallel()
	bench, gateway := todayBench(t, nil)
	runAll(t, bench, story{}.thinker(), briefingToday{})
	facts := only[kind.NewsFacts](t, bench, "news.facts")
	first := gateway.calls[0]
	var sent struct {
		Role       sentRole          `json:"role"`
		Compare    string            `json:"compare"`
		Window     kind.NewsWindow   `json:"window"`
		Figures    []kind.NewsFigure `json:"figures"`
		Candidates []sentCandidate   `json:"candidates"`
		Known      []string          `json:"known"`
		Coverage   kind.NewsCoverage `json:"coverage"`
	}
	if err := json.Unmarshal([]byte(first.User), &sent, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	if want := (sentRole{ID: "cto", Title: "CTO", Questions: ctoQuestion}); sent.Role != want || sent.Compare != "t0" || sent.Window != facts.Payload.Window {
		t.Errorf("got %+v against %s in %+v", sent.Role, sent.Compare, sent.Window)
	}
	same(t, "known", sent.Known, facts.Payload.Known)
	for _, words := range []string{
		"Your reader is: CTO.", ctoQuestion, "You are Checky", "a pull request with an AI marker",
		// the two ends as a reader names them; the labels are internal names
		"\"from_label\", \"to_label\" and \"compare\" are internal\n  names: never write them",
		`"1,092"`, `"since Thursday 26 Nov"`, "who reported an issue", "You write for this reader alone.",
		`"statement": one sentence that states the whole topic for this reader`,
	} {
		if !strings.Contains(first.System, words) {
			t.Errorf("the system prompt lacks %q", words)
		}
	}
	types := []string{"rule-break", "large-change", "ai-marker", "bug-reports", "decision"}
	entries := make(map[string]sentEntry)
	var sentTypes []string
	for _, c := range sent.Candidates {
		sentTypes = append(sentTypes, c.Type)
		entries[c.Type] = c.Entries[0]
	}
	same(t, "candidates", sentTypes, types)
	if entries["rule-break"].Text != nil { // no note behind this entry
		t.Errorf("got the text %q", *entries["rule-break"].Text)
	}
	for typ, want := range map[string]string{
		"large-change": "Let billing read open orders. Invoices need the current order state.",
		"ai-marker":    "Add a stock report\nAdds the report.\n\nGenerated with Claude Code",
		"bug-reports":  ("Invoices show the wrong total\n" + strings.Repeat("The total is wrong. ", 200))[:entryText],
		"decision":     "Billing started to read orders.\nBilling reads orders only through the api package of orders.",
	} {
		if got := textOf(entries[typ].Text); got != want {
			t.Errorf("%s: got the text %q, want %q", typ, got, want)
		}
	}
	if issues := entries["large-change"].LinkedIssues; !slices.Equal(issues, []int{100}) {
		t.Errorf("got the linked issues %v", issues)
	}

	// the schema allows the candidate types of this role and the notes of this pack, and nothing else
	pack := []string{facts.ID}
	for _, typ := range types[1:] {
		pack = append(pack, *entries[typ].Note)
	}
	notes := make([]*note.Note, len(pack))
	for i, id := range pack {
		notes[i] = &note.Note{ID: id}
	}
	if diff := gocmp.Diff(answerSchema(types, notes), first.Schema); diff != "" {
		t.Error(diff)
	}
	if tiles, _ := first.Schema.Properties.Get("tiles"); *tiles.MaxItems != 3 {
		t.Errorf("got at most %d tiles, want 3", *tiles.MaxItems)
	}
	// the engineer does not get the candidate that is for the CTO alone
	if engineer := gateway.calls[1].User; strings.Contains(engineer, "ai-marker") || !strings.Contains(engineer, `"type": "findings"`) {
		t.Errorf("got the request %s", engineer)
	}
}

func TestASecondRoundAsksNothing(t *testing.T) {
	t.Parallel()
	bench, gateway := todayBench(t, nil)
	runAll(t, bench, story{}.thinker(), briefingToday{})
	first := briefingsOf(t, bench)
	if again := runAll(t, bench, story{}.thinker(), briefingToday{}); len(again.Lines) > 0 || len(gateway.calls) != 2 {
		t.Errorf("an idle round ran %+v and made %d calls", again.Lines, len(gateway.calls))
	}
	// other facts: both roles are asked again
	runAll(t, bench, story{revision: true}.thinker(), briefingToday{})
	for role, n := range briefingsOf(t, bench) {
		if n.ID == first[role].ID {
			t.Errorf("the briefing for %s is the old one", role)
		}
	}
	if len(gateway.calls) != 4 {
		t.Errorf("got %d calls, want 4", len(gateway.calls))
	}
	// a second board gives the same notes
	other, _ := todayBench(t, nil)
	runAll(t, other, story{}.thinker(), briefingToday{})
	for role, n := range briefingsOf(t, other) {
		if n.ID != first[role].ID {
			t.Errorf("the briefing for %s is another one on a second board", role)
		}
	}
}

func TestTheBriefingOfOneRoleIsKept(t *testing.T) {
	t.Parallel()
	bench, gateway := todayBench(t, func(c call, answer *todayAnswer) {
		if c.role == roleEngineer {
			answer.Headline = "Pull request #999 is new."
		}
	})
	bench.Run(t, story{}.thinker(), briefingToday{})
	first := briefingsOf(t, bench)
	if status, _, _ := lastRun(t, bench); len(first) != 1 || len(gateway.calls) != 3 || status != board.Partial { // the engineer was asked twice
		t.Fatalf("got %d briefings, %d calls and the status %s", len(first), len(gateway.calls), status)
	}
	again := &editor{}
	bench.Gateway = again
	runAll(t, bench, story{}.thinker(), briefingToday{})
	same(t, "asked again", again.roles(), []string{"engineer"})
	if both := briefingsOf(t, bench); len(both) != 2 || both["cto"].ID != first["cto"].ID {
		t.Errorf("got %d briefings, and that of the CTO is %s, was %s", len(both), both["cto"].ID, first["cto"].ID)
	}
}

const labelReason = "names the snapshot label t0, an internal name: name the day as \"from_day\" or \"to_day\" of the window names it"

// An answer that breaks a rule twice gives no note for that role, and the other role keeps its briefing.
func TestRefusedAnswers(t *testing.T) {
	t.Parallel()
	ghost := "names the file src/ghost/Ghost.java, which is not in the evidence pack"
	headline := func(text string) func(*todayAnswer) { return func(a *todayAnswer) { a.Headline = text } }
	for _, tt := range []struct {
		name   string
		change func(*todayAnswer)
		reason string
	}{
		{"a pull request outside the pack", func(a *todayAnswer) { a.Tiles[0].Rows[0].Text = "Pull request #999 broke the rule." },
			"cites pull request #999, which is not a pull request of the evidence pack"},
		{"a file in a statement", func(a *todayAnswer) { a.Tiles[1].Statement = "The file src/ghost/Ghost.java changed." }, ghost},
		{"a file in a reason", func(a *todayAnswer) { a.Tiles[1].Why = "The file src/ghost/Ghost.java changed." }, ghost},
		{"a number", headline("4,321 files changed since 10 Feb 2025."), "states the number 4321, which is not in the request"},
		// the notes hold 2026-11-27T11:00:00Z and 2026-11-20: 27, 11 and 20 are parts of dates, no counts
		{"the day of a stored time", headline("27 new bug reports came in."), "states the number 27, which is not in the request"},
		{"the hour of a stored time", headline("11% of the pull requests carry an AI marker."), "states the number 11%, which is not in the request"},
		{"a date", headline("The large change was merged on 19 Nov 2026."), "states the date 19 Nov 2026, which is not in the request"},
		{"a number of the chart data", headline("The repository has 6598 files."), "states the number 6598, which is not in the request"},
		{"a cause", func(a *todayAnswer) { a.Detail = "The rule broke because of the large change." },
			"states a cause (\"because\") that no change of the request names: say that both things happened"},
		{"a label", headline("1 new rule break since t0."), labelReason},
		{"a type in two tiles", func(a *todayAnswer) { a.Tiles[2].Candidates = []string{"ai-marker", "large-change"} },
			"the candidate type large-change is named twice in the tiles"},
		{"a note outside the pack", func(a *todayAnswer) { a.Tiles[0].Rows[0].Note = new("n_0000000000000000") },
			"the answer does not fit the schema: $.tiles[0].rows[0].note matches none of the allowed forms"},
		{"a type of another role", func(a *todayAnswer) { a.Tiles[2].Candidates = []string{"findings"} },
			"the answer does not fit the schema: $.tiles[2].candidates[0] must be one of"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			bench, gateway := todayBench(t, forCTO(tt.change))
			bench.Run(t, story{}.thinker(), briefingToday{})
			_, _, refused := lastRun(t, bench)
			if len(refused) != 1 || !strings.HasPrefix(refused[0], "refused after one more request: "+tt.reason) {
				t.Errorf("got %q, want %q", refused, tt.reason)
			}
			if notes := briefingsOf(t, bench); len(notes) != 1 || notes["engineer"].Note == nil {
				t.Errorf("got %d briefings, want the one of the engineer", len(notes))
			}
			same(t, "calls", gateway.roles(), []string{"cto", "cto", "engineer"})
			if !strings.Contains(gateway.calls[1].User, refusedAgain+": "+tt.reason) {
				t.Errorf("the second request does not state the reason: %s", gateway.calls[1].User)
			}
		})
	}
}

// Answers the program takes, some after one more request or a repair.
func TestAcceptedAnswers(t *testing.T) {
	t.Parallel()
	reverse := func(a *todayAnswer) { slices.Reverse(a.Tiles) }
	once := func(change func(*todayAnswer)) func(call, *todayAnswer) {
		return func(c call, a *todayAnswer) {
			if c.role == roleCTO && !c.again() {
				change(a)
			}
		}
	}
	for _, tt := range []struct {
		name   string
		story  story
		edit   func(call, *todayAnswer)
		calls  int
		reason string // in the second request
		tiles  []string
	}{
		{"a date of the request as a date", story{}, forCTO(func(a *todayAnswer) {
			a.Detail = compared + " The newest event is of 27 November, and a draft is of 2026-11-20."
		}), 2, "", []string{"rule-break", "large-change", "ai-marker"}},
		{"a link that a change states", story{}, forCTO(func(a *todayAnswer) {
			a.Tiles[1].Rows[0].Text = "Pull request #10 names issue #100 because it fixes it."
		}), 2, "", []string{"rule-break", "large-change", "ai-marker"}},
		{"a label only in the first answer", story{}, once(func(a *todayAnswer) { a.Tiles[0].Why = "A rule broke since T0." }), 3,
			"names the snapshot label T0", []string{"rule-break", "large-change", "ai-marker"}},
		{"the rule break first after one more request", story{}, once(reverse), 3,
			"the candidate rule-break has tier 1 and the direction \"worse\", and it is not in the first tile.",
			[]string{"rule-break", "large-change", "ai-marker"}},
		{"the rule break moved by the program", story{}, forCTO(reverse), 3, "not in the first tile", []string{"rule-break", "ai-marker", "large-change"}},
		{"a tile of the program, and the fourth one is dropped", story{}, forCTO(func(a *todayAnswer) {
			a.Tiles = append(slices.Delete(a.Tiles, 0, 1), answerTile{
				Candidates: []string{"bug-reports"}, Title: "1 new bug report.", Statement: "1 issue was opened.",
				Rows: []kind.TileRow{{Text: "1 issue was opened.", Tag: "watch"}}, Why: "A bug report is new.",
			})
			a.Usual = []string{"decision", "rule-break"}
		}), 3, "not in the first tile", []string{"rule-break", "large-change", "ai-marker"}},
		{"a second candidate of tier 1 gets a tile too", story{structure: true}, forCTO(func(a *todayAnswer) {
			a.Tiles = slices.DeleteFunc(a.Tiles, func(tile answerTile) bool { return slices.Contains(tile.Candidates, "structure") })
			a.Usual = []string{"structure", "decision"}
		}), 3, "the candidate structure has tier 1 and the direction \"worse\", and it is in no tile.",
			[]string{"rule-break", "structure", "large-change"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			bench, gateway := todayBench(t, tt.edit)
			runAll(t, bench, tt.story.thinker(), briefingToday{})
			notes := briefingsOf(t, bench)
			p := notes["cto"].Payload
			same(t, "tiles", tileTypes(p.Tiles), tt.tiles)
			if len(gateway.calls) != tt.calls || p.Mood != "alarmed" || len(notes) != 2 {
				t.Errorf("got %d calls, the mood %s and %d briefings", len(gateway.calls), p.Mood, len(notes))
			}
			if tt.reason != "" && !strings.Contains(gateway.calls[1].User, refusedAgain+": ") || !strings.Contains(gateway.calls[1].User, tt.reason) {
				t.Errorf("the second request does not state %q", tt.reason)
			}
			for _, tile := range p.Tiles {
				if strings.Contains(tile.Why, "T0") {
					t.Errorf("a refused text is in the note: %q", tile.Why)
				}
			}
			var built []kind.BriefingTile
			for _, tile := range p.Tiles {
				if tile.Measured {
					built = append(built, tile)
				}
			}
			var want []kind.BriefingTile
			switch {
			case tt.story.structure:
				want = []kind.BriefingTile{{
					Type: "structure", Candidates: []string{"structure"}, Title: "Since 10 Feb 2025: 1 new dependency between modules.",
					Rows: []kind.TileRow{{Text: "billing uses orders now; it did not on 10 Feb 2025.", Tag: "watch"}},
					Why:  "The structure of the modules got worse.", Measured: true,
				}}
				same(t, "usual and left out", slices.Concat(p.Usual, p.LeftOut), []string{"decision", "ai-marker", "bug-reports"})
				// the engineer got the answer as it was: both candidates of tier 1 lead it
				same(t, "engineer", tileTypes(notes["engineer"].Payload.Tiles), []string{"rule-break", "structure", "large-change"})
			case strings.HasPrefix(tt.name, "a tile of the program"):
				want = []kind.BriefingTile{{
					Type: "rule-break", Candidates: []string{"rule-break"}, Title: breakTitle, Rows: []kind.TileRow{
						{Text: "The module billing uses the module orders outside its api package.", Tag: "watch"}, {Text: "2 rules checked.", Tag: "watch"},
					}, Why: "A written rule is broken.", Measured: true,
				}}
				same(t, "usual", p.Usual, []string{"decision"})
				same(t, "left out", p.LeftOut, []string{"bug-reports"})
			}
			if diff := gocmp.Diff(want, built); diff != "" {
				t.Errorf("tiles of the program:\n%s", diff)
			}
		})
	}
}

func TestARowMayCiteANoteOfThePack(t *testing.T) {
	t.Parallel()
	bench, _ := todayBench(t, func(c call, answer *todayAnswer) {
		var sent struct {
			Candidates []sentCandidate `json:"candidates"`
		}
		if err := json.Unmarshal([]byte(c.User), &sent); err != nil {
			t.Error(err)
			return
		}
		at := slices.IndexFunc(sent.Candidates, func(c sentCandidate) bool { return c.Type == "large-change" })
		answer.Tiles[1].Rows[0].Note = sent.Candidates[at].Entries[0].Note
	})
	runAll(t, bench, story{}.thinker(), briefingToday{})
	for role, n := range briefingsOf(t, bench) {
		cited := related(t, bench, n.ID, note.Evidence)
		if len(cited) != 1 || cited[0].Kind != "change" || cited[0].ID != textOf(n.Payload.Tiles[1].Rows[0].Note) {
			t.Errorf("%s: got the evidence %+v", role, cited)
		}
	}
}

func TestAQuietDay(t *testing.T) {
	t.Parallel()
	bench, gateway := todayBench(t, nil)
	runAll(t, bench, story{quiet: true}.thinker(), briefingToday{})
	if tiles, _ := gateway.calls[0].Schema.Properties.Get("tiles"); len(gateway.calls) != 2 || *tiles.MaxItems != 0 {
		t.Errorf("got %d calls with at most %d tiles", len(gateway.calls), *tiles.MaxItems)
	}
	for _, n := range briefingsOf(t, bench) {
		p := n.Payload
		if p.Headline != "Nothing new since 10 Feb 2025." || p.Mood != "calm" || p.Detail != compared || len(p.Tiles)+len(p.Usual)+len(p.LeftOut) != 0 {
			t.Errorf("got %+v", p)
		}
	}
}

func TestNoBriefingWithoutAModelOrItsSnapshot(t *testing.T) {
	t.Parallel()
	t.Run("models are off", func(t *testing.T) {
		t.Parallel()
		bench, _ := todayBench(t, nil)
		bench.Gateway = llm.Off{}
		bench.Run(t, story{}.thinker(), briefingToday{})
		if status, failure, _ := lastRun(t, bench); status != board.Skipped || !strings.Contains(failure, "models are switched off") {
			t.Errorf("got %s: %s", status, failure)
		}
		if notes := briefingsOf(t, bench); len(notes) > 0 {
			t.Errorf("got %d briefings", len(notes))
		}
	})
	t.Run("the pair ends at another snapshot", func(t *testing.T) {
		t.Parallel()
		bench, gateway := todayBench(t, nil)
		bench.Repo.Limits.ModelSnapshots = []string{"t0"}
		runAll(t, bench, story{}.thinker(), briefingToday{})
		if notes := briefingsOf(t, bench); len(notes)+len(gateway.calls) > 0 {
			t.Errorf("got %d briefings and %d calls", len(notes), len(gateway.calls))
		}
	})
}
