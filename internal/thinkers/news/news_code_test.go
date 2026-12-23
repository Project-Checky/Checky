package news

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// quiet returns a bench with one merged change, so there is a note.
func quiet(t *testing.T) *thinkertest.Bench {
	t.Helper()
	bench := newBench(t)
	giveMerges(bench, merge{number: 1, at: "2026-01-10T10:00:00Z"})
	return bench
}

// A break is found by its module pair while the total stays the same.
func TestANewRuleBreak(t *testing.T) {
	t.Parallel()
	bench := quiet(t)
	giveRule(bench, "t0", "api", kind.RuleCheck{}, [2]string{"billing", "orders"}, [2]string{"inventory", "shared"})
	giveRule(bench, "head", "api", kind.RuleCheck{}, [2]string{"inventory", "shared"}, [2]string{"orders", "billing"})
	p := newsOf(t, bench)
	if diff := gocmp.Diff(kind.NewsFigure{
		ID: "rule_breaks", Label: "New rule breaks", Value: new(1.0), Unit: "rule break", State: "watch", Series: []kind.DayValue{}, Hint: "1 rule checked",
	}, figureOf(t, p, "rule_breaks")); diff != "" {
		t.Error(diff)
	}
	found := candidatesOf(p, kind.NewsRuleBreak)
	if len(found) != 2 {
		t.Fatalf("got %d candidates, want a new break and one that is gone", len(found))
	}
	added, gone := found[0], found[1]
	if added.Tier != 1 || added.Direction != "worse" || added.Title != "1 new rule break since 10 Feb 2025" {
		t.Errorf("got %+v", added)
	}
	same(t, "new", said(added.Entries), []string{"rule:api: orders uses billing against the rule api with 1 import"})
	same(t, "modules of the new one", added.Entries[0].Modules, []string{"orders", "billing"})
	if gone.Tier != 2 || gone.Direction != "better" || !gone.Unusual || gone.Title != "1 rule break of 10 Feb 2025 is gone" {
		t.Errorf("got %+v", gone)
	}
	same(t, "modules of the old one", gone.Entries[0].Modules, []string{"billing", "orders"})
	same(t, "known", p.Known, []string{"1 import breaks the rule api; it is not new"})
	same(t, "compared", p.Coverage.Compared, []string{"1 merged change", "1 rule"})
}

func TestARuleCutByTheCapIsComparedByItsNumbers(t *testing.T) {
	t.Parallel()
	bench := quiet(t)
	giveRule(bench, "t0", "big", kind.RuleCheck{Violations: 1250, ModulePairs: 45, FindingsWritten: 40}, [2]string{"a", "b"})
	giveRule(bench, "head", "big", kind.RuleCheck{Violations: 1253, ModulePairs: 47, FindingsWritten: 40}, [2]string{"c", "d"})
	p := newsOf(t, bench)
	if value := *figureOf(t, p, "rule_breaks").Value; value != 3 { // not the pair c, d: the findings of both sides are cut
		t.Errorf("got %v new rule breaks, want 3", value)
	}
	same(t, "entries", said(oneCandidate(t, p, kind.NewsRuleBreak).Entries),
		[]string{"rule:big: 3 more imports break the rule big: 1,250 on 10 Feb 2025, 1,253 now"})
	same(t, "known", p.Known, []string{"1,253 imports break the rule big (1,250 on 10 Feb 2025)"})
}

func TestNewsWithoutRulesIssuesAndReviews(t *testing.T) {
	t.Parallel()
	bench := quiet(t)
	p := newsOf(t, bench)
	hints := make(map[string]string)
	for _, f := range p.Figures {
		if f.Value == nil {
			hints[f.ID] = f.State + ": " + f.Hint
		}
	}
	if diff := gocmp.Diff(map[string]string{
		"rule_breaks": "none: No written rules found", "bug_reports": "none: No issues on GitHub",
		"ai_marker_prs": "none: No pull requests on GitHub", "unapproved_merges": "none: Reviews are not fetched",
	}, hints); diff != "" {
		t.Error(diff)
	}
	if want := (kind.NewsCoverage{Compared: []string{"1 merged change"}, NotCovered: []string{"production", "CI results", "reviews"}}); !gocmp.Equal(want, p.Coverage) {
		t.Errorf("got %+v, want %+v", p.Coverage, want)
	}
	n := only[kind.NewsFacts](t, bench, "news.facts")
	if len(p.Candidates) != 0 || len(p.Known) != 0 || n.Summary != "Facts between t0 and head: 1 merged change, no written rules, 0 candidates." {
		t.Errorf("got %q with %d candidates and %d known", n.Summary, len(p.Candidates), len(p.Known))
	}
	// a note of this level names what it rests on: the last change
	if sources := related(t, bench, n.ID, note.DerivedFrom); len(sources) != 1 || sources[0].Kind != "change" {
		t.Errorf("got the sources %+v", sources)
	}
}

func TestDecisionDraftsAreAStandingCandidate(t *testing.T) {
	t.Parallel()
	bench := quiet(t)
	giveDraft(bench, "d-old", "Split billing", "2025-06-01", new(0.4))
	giveDraft(bench, "d-new", "Split orders", "2026-06-01", new(0.4))
	giveDraft(bench, "d-sure", "Keep shared small", "2025-01-01", new(0.9))
	giveDraft(bench, "d-open", "Move the client", "2026-09-01", nil)
	c := oneCandidate(t, newsOf(t, bench), kind.NewsDecision)
	if c.Tier != 4 || c.Unusual || !slices.Equal(c.Roles, []string{"cto", "engineer"}) ||
		c.Title != "4 decisions were derived from the changes and are not confirmed" || c.Facts[0] != "Draft of 2025-01-01: Keep shared small" {
		t.Errorf("got %+v", c)
	}
	same(t, "by confidence, then date", said(c.Entries), []string{"adr:d-sure: ", "adr:d-new: ", "adr:d-old: ", "adr:d-open: "})
}

func TestFindingsAreNewOrGone(t *testing.T) {
	t.Parallel()
	bench := quiet(t)
	bench.Repo.Limits.MaxCandidatesPerDetector = 3
	const hotspot, duplicates, cycle = kind.DetectorHotspot, kind.DetectorDuplicates, kind.DetectorModuleCycle
	p := newsOf(t, bench,
		ranking("test.findings", map[string][]finding{
			"t0": {
				{duplicates, "a", "A.java", 1}, {duplicates, "old", "Old.java", 2}, {hotspot, "w", "W.java", 6}, {hotspot, "x", "X.java", 3},
				{hotspot, "y", "Y.java", 4}, {cycle, "m|n", "M.java", 5},
			},
			"head": {
				{duplicates, "a", "A.java", 2}, {kind.DetectorHub, "new", "New.java", 1}, {hotspot, "z", "Z.java", 3}, {cycle, "m|n|o", "M.java", 4},
			},
		}),
		// a writer without findings at t0, as the scanner import: its finding is not new
		ranking("test.head_only", map[string][]finding{"head": {{kind.DetectorScanner, "cve", "pom.xml", 9}}}))
	c := oneCandidate(t, p, kind.NewsFindings)
	if c.Tier != 3 || !slices.Equal(c.Roles, []string{"engineer"}) || !c.Unusual || *c.Value != 1 ||
		c.Title != "1 finding is new since 10 Feb 2025, 1 is gone" {
		t.Errorf("got %+v", c)
	}
	same(t, "entries", said(c.Entries), []string{"file:New.java: New; rank 1 now", "file:Old.java: Gone; it was rank 2 on 10 Feb 2025"})
	if e := c.Entries[0]; !slices.Equal(e.Labels, []string{"hub"}) || !slices.Equal(e.Modules, []string{"orders"}) {
		t.Errorf("got %+v", e)
	}
	same(t, "facts", c.Facts, []string{
		"2 detectors compared: duplicates, hub", "Not compared, at the limit of 3 findings per detector: hotspot",
	})
}

// detector.rules writes up to the cap per rule: three findings of two rules are below the cap of three.
func TestFindingsOfRulesAreHeldAgainstTheCapPerRule(t *testing.T) {
	t.Parallel()
	bench := quiet(t)
	bench.Repo.Limits.MaxCandidatesPerDetector = 3
	broken := func(rule, source, target string, rank int) finding {
		return finding{kind.DetectorRuleViolation, rule + "|" + source + "|" + target, source + ".java", rank}
	}
	head := []finding{broken("api", "a", "b", 1), broken("core", "e", "f", 2), broken("core", "g", "h", 3)}
	for i := range 3 { // big sits at its cap at head
		head = append(head, broken("big", fmt.Sprintf("x%d", i), "y", 4+i))
	}
	c := oneCandidate(t, newsOf(t, bench, ranking("test.findings", map[string][]finding{
		"t0": {broken("api", "a", "b", 1), broken("api", "c", "d", 2), broken("core", "e", "f", 3)}, "head": head,
	})), kind.NewsFindings)
	if c.Title != "1 finding is new since 10 Feb 2025, 1 is gone" {
		t.Errorf("got %q", c.Title)
	}
	same(t, "entries", said(c.Entries), []string{"file:g.java: New; rank 3 now", "file:c.java: Gone; it was rank 2 on 10 Feb 2025"})
	same(t, "facts", c.Facts, []string{
		"1 detector compared: rule_violation",
		"Not compared, at the limit of 3 findings per detector and rule: rule_violation for the rule big",
	})
}

func giveDrift(bench *thinkertest.Bench, typ, title string, measures kind.DriftMeasures, modules ...string) {
	bench.Give("t0..head", note.Draft{
		Kind: "drift.item", Summary: title, Subjects: []note.Subject{note.About("module", modules[0])},
		Payload: kind.DriftItem{Type: typ, Title: title, FromCommit: "a", ToCommit: "b", Direction: kind.Neutral, Measures: measures, Modules: modules},
	})
}

func TestStructureNamesCyclesAndDependencies(t *testing.T) {
	t.Parallel()
	bench := quiet(t)
	giveDrift(bench, kind.DriftNewUsage, "New usage: a uses b", kind.DriftMeasures{Src: "a", Dst: "b", WeightAfter: new(7)}, "a", "b")
	giveDrift(bench, kind.DriftCycleAdded, "Module cycle grew to 3 modules: c joined", kind.DriftMeasures{Joined: []string{"c"}}, "a", "b", "c")
	giveDrift(bench, kind.DriftCycleMerged, "2 module cycles merged into one of 4 modules",
		kind.DriftMeasures{ModulesBefore: [][]string{{"a", "b"}, {"c", "d"}}, Joined: []string{}}, "a", "b", "c", "d")
	giveDrift(bench, kind.DriftEdgeWeight, "a uses b more: 2 to 9 references",
		kind.DriftMeasures{Src: "a", Dst: "b", WeightBefore: new(2), WeightAfter: new(9)}, "a", "b")
	giveDrift(bench, kind.DriftEdgeRemoved, "x no longer uses y", kind.DriftMeasures{Src: "x", Dst: "y", WeightBefore: new(3)}, "x", "y")
	giveDrift(bench, kind.DriftCycleRemoved, "Module cycle of 3 modules lost z", kind.DriftMeasures{Left: []string{"z"}}, "x", "y", "z")
	giveDrift(bench, kind.DriftAPIRemoved, "Endpoint removed: GET /api/old",
		kind.DriftMeasures{Method: "GET", Path: "/api/old", Handler: new("old"), File: "Old.java", Line: kind.Some(3)}, "orders")
	giveDrift(bench, kind.DriftAPIChanged, "Endpoint moved: GET /api/moved",
		kind.DriftMeasures{Method: "GET", Path: "/api/moved", Handler: new(""), File: "New.java", Line: kind.Null[int]()}, "orders")
	p := newsOf(t, bench)

	var order []string
	for _, c := range p.Candidates {
		order = append(order, fmt.Sprintf("%d %s", c.Tier, c.Type))
		for _, text := range append(c.Facts, c.Title) {
			if strings.Contains(text, "reference") {
				t.Errorf("%q names references", text)
			}
		}
	}
	same(t, "candidates", order, []string{"1 structure", "3 endpoints", "4 structure"})
	worse, endpoints, better := p.Candidates[0], p.Candidates[1], p.Candidates[2]
	if worse.Direction != "worse" || !worse.Unusual || worse.Value != nil || worse.Title !=
		"Since 10 Feb 2025: 1 new dependency between modules, 1 module joined a dependency cycle and 1 merge of dependency cycles" {
		t.Errorf("got %+v", worse)
	}
	same(t, "worse", said(worse.Entries), []string{
		"module:a: 2 dependency cycles merged into one of 4 modules", "module:c: c joined a dependency cycle that now has 3 modules",
		"module:a: a uses b now; it did not on 10 Feb 2025",
	})
	if better.Direction != "better" || better.Unusual ||
		better.Title != "Since 10 Feb 2025: 1 dependency between modules is gone and 1 module left a dependency cycle" {
		t.Errorf("got %+v", better)
	}
	same(t, "better", better.Facts, []string{"z left a dependency cycle", "x no longer uses y"})
	if endpoints.Title != "0 endpoints added, 1 removed and 1 moved since 10 Feb 2025" {
		t.Errorf("got %q", endpoints.Title)
	}
	same(t, "endpoints", said(endpoints.Entries), []string{"endpoint:GET /api/old: Handler old in Old.java", "endpoint:GET /api/moved: "})
}

func TestLinesOfTheLastDays(t *testing.T) {
	t.Parallel()
	bench := oneDay(t)
	giveMerges(bench, merge{number: 1, at: "2026-10-05T11:00:00Z"})
	for _, s := range []struct {
		label  string
		edges  float64
		inside int
		rate   float64
	}{{"prev", 10, 2, 0.97}, {"head", 11, 3, 0.987}} {
		giveRepoMetric(bench, s.label, "repo.module_edges", s.edges)
		giveRepoMetric(bench, s.label, "repo.file_cycle_count", 1)
		giveRepoMetric(bench, s.label, "repo.files", 19)
		giveRepoMetric(bench, s.label, "repo.cycle_count", 1, s.inside)
		giveRepoMetric(bench, s.label, "repo.modules", 8)
		giveRepoMetric(bench, s.label, "repo.resolution_rate", s.rate)
	}
	p := newsOf(t, bench)
	line := func(prev, head float64) []kind.LinePoint {
		return []kind.LinePoint{{Date: "2026-10-05", Label: "prev", Value: prev}, {Date: "2026-10-06", Label: "head", Value: head}}
	}
	if diff := gocmp.Diff(map[string][]kind.LinePoint{
		"repo.module_edges": line(10, 11), "repo.file_cycle_count": line(1, 1), "modules_in_cycle": line(2, 3), "repo.files": line(19, 19),
	}, p.Lines); diff != "" {
		t.Error(diff)
	}
	same(t, "known", p.Known, []string{"3 of 8 modules sit in a dependency cycle (2 of 8 on 5 Oct 2026)"})
	same(t, "compared", p.Coverage.Compared, []string{"1 merged change", "98% of imports resolved"})
	// no rule break is new, so the first key figure is the modules in a cycle, with the line of the last days
	if diff := gocmp.Diff(kind.NewsFigure{
		ID: "modules_in_cycle", Label: "Modules in a dependency cycle", Value: new(3.0), Of: new(8), Unit: "modules", State: "watch",
		Hint: "2 of 8 modules on 5 Oct 2026", Series: []kind.DayValue{{Date: "2026-10-05", Value: 2}, {Date: "2026-10-06", Value: 3}},
	}, p.Figures[0]); diff != "" {
		t.Error(diff)
	}
}

func TestTheFirstKeyFigure(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		added bool
		want  string
	}{
		{"a new rule break keeps it", true, "rule_breaks [1 -1] watch: 1 rule checked"},
		{"fewer modules in a cycle are better", false, "modules_in_cycle [2 8] better: 3 of 8 modules on 5 Oct 2026"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			bench := oneDay(t)
			giveMerges(bench, merge{number: 1, at: "2026-10-05T11:00:00Z"})
			old, now := [][2]string{{"inventory", "shared"}}, [][2]string{{"inventory", "shared"}}
			if tt.added {
				now = append(now, [2]string{"orders", "billing"})
			}
			giveRule(bench, "prev", "api", kind.RuleCheck{}, old...)
			giveRule(bench, "head", "api", kind.RuleCheck{}, now...)
			for label, inside := range map[string]int{"prev": 3, "head": 2} {
				giveRepoMetric(bench, label, "repo.cycle_count", 1, inside)
				giveRepoMetric(bench, label, "repo.modules", 8)
			}
			f := newsOf(t, bench).Figures[0]
			if got := fmt.Sprintf("%s %v %s: %s", f.ID, share(f.Value, f.Of), f.State, f.Hint); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTheMapOfChangesMarksOnlyNewsThatIsNotBetter(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveRule(bench, "t0", "api", kind.RuleCheck{}, [2]string{"billing", "orders"})
	giveRule(bench, "head", "api", kind.RuleCheck{}, [2]string{"inventory", "shared"})
	giveDrift(bench, kind.DriftNewUsage, "New usage: orders uses shared", kind.DriftMeasures{Src: "orders", Dst: "shared"}, "orders", "shared")
	giveDrift(bench, kind.DriftCycleAdded, "Module cycle grew to 3 modules: inventory joined",
		kind.DriftMeasures{Joined: []string{"inventory"}}, "billing", "inventory", "notifications")
	giveDrift(bench, kind.DriftEdgeRemoved, "notifications no longer uses billing",
		kind.DriftMeasures{Src: "notifications", Dst: "billing"}, "notifications", "billing")
	giveMerges(bench,
		merge{number: 1, at: "2026-01-10T10:00:00Z", modules: []string{"orders", "billing", "removed"}}, // removed is no module at head
		merge{number: 2, at: "2026-02-10T10:00:00Z", modules: []string{"orders", "orders"}},             // counts once per module
		merge{number: 3, at: "2025-01-10T10:00:00Z", modules: []string{"shared"}})                       // before the window
	giveLOC(bench, map[string]float64{"shared": 6, "orders": 545, "notifications": 9, "inventory": 118, "billing": 155})
	p := newsOf(t, bench)
	var found []string
	for _, c := range p.Candidates {
		found = append(found, c.Type+" "+c.Direction)
	}
	same(t, "candidates", found, []string{"rule-break worse", "structure worse", "rule-break better", "structure better"})
	// of the structure the map marks the module that joined the cycle and the module that uses another one newly, not the two
	// modules that were in the cycle before and not the module that is used
	if diff := gocmp.Diff([]kind.LandedModule{
		{Module: "billing", LOC: 155, Changes: 1, News: []string{}}, // its rule break and a dependency are gone
		{Module: "inventory", LOC: 118, News: []string{"rule-break", "structure"}},
		{Module: "notifications", LOC: 9, News: []string{}},
		{Module: "orders", LOC: 545, Changes: 2, News: []string{"structure"}},
		{Module: "shared", LOC: 6, News: []string{"rule-break"}},
	}, p.Landed); diff != "" {
		t.Error(diff)
	}
	// the entries still name every module, so the page of a module finds what is about it
	same(t, "modules", candidatesOf(p, kind.NewsStructure)[0].Modules, []string{"billing", "inventory", "notifications", "orders", "shared"})
	if len(p.Files) != 0 {
		t.Errorf("got %d files without file tables", len(p.Files))
	}
}

func TestTheFileChart(t *testing.T) {
	t.Parallel()
	path := func(number int) string { return fmt.Sprintf("%s/orders/F%03d.java", java, number) }
	files := map[string][3]float64{"build.gradle": {0.9995, 12, 1}} // the second highest value, and a file of no module
	for i := range 301 {                                            // the value falls with the number, the last three share one
		files[path(i)] = [3]float64{1 - float64(min(i, 298))/1000, float64(400 - i), float64(2 * i)}
	}
	bench := newBench(t)
	giveFileTables(bench, files)
	giveMerges(bench, merge{number: 1, at: "2026-01-10T10:00:00Z", paths: []string{path(0), path(299), "build.gradle"}},
		merge{number: 2, at: "2025-01-10T10:00:00Z", paths: []string{path(1)}}) // merged before the window
	p := newsOf(t, bench, ranking("test.findings", map[string][]finding{"head": {
		{kind.DetectorHotspot, "F000", path(0), 1}, {kind.DetectorHotspot, "F300", path(300), 7}, {kind.DetectorDuplicates, "F299", path(299), 2},
	}}))
	chart := make(map[string]kind.ChartFile)
	for _, f := range p.Files {
		chart[f.Path] = f
	}
	// 300 by value: build.gradle, F000 to F297, and of the three equal ones the first by path. F300 is a ranked hotspot
	_, dropped := chart[path(299)]
	sorted := slices.IsSortedFunc(p.Files, func(a, b kind.ChartFile) int { return strings.Compare(a.Path, b.Path) })
	if len(p.Files) != 301 || dropped || !sorted {
		t.Errorf("got %d files, F299 among them: %v, sorted: %v", len(p.Files), dropped, sorted)
	}
	for _, want := range []kind.ChartFile{
		{Path: path(0), Module: new("orders"), Commits: 400, Hotspot: new(1), Touched: true},
		{Path: path(1), Module: new("orders"), Commits: 399, Complexity: 2},
		{Path: path(300), Module: new("orders"), Commits: 100, Complexity: 600, Hotspot: new(7)},
		{Path: "build.gradle", Commits: 12, Complexity: 1, Touched: true},
	} {
		if diff := gocmp.Diff(want, chart[want.Path]); diff != "" {
			t.Error(diff)
		}
	}
	if len(p.Landed) != 0 {
		t.Errorf("got %+v without module metrics", p.Landed)
	}
}

var (
	shallower = kind.HarmonyTheme{
		ID: "depth", Label: "Review depth", Reading: "Getting shallower", Flag: kind.FlagLook,
		Sentence: "Merges without an approval rose from 12% to 31%, and review threads fell from 2.4 to 1.1.",
		Question: "Is a review still expected before a merge?",
	}
	warmer = kind.HarmonyTheme{
		ID: "tone", Label: "Tone", Reading: "Warmer", Flag: kind.FlagGood, Sentence: "The share of warm comments rose from 20% to 34%.",
	}
	steady = kind.HarmonyTheme{
		ID: "spread", Label: "Review spread", Reading: "Steady", Flag: kind.FlagNone, Sentence: "The three signals stayed level.",
	}
)

// harmony is a team.harmony note. pullRequests stands for what moves with every merged pull request.
func harmony(pullRequests int, quarter *string, themes ...kind.HarmonyTheme) note.Draft {
	return note.Draft{
		Kind: "team.harmony", Summary: "Team harmony", Subjects: aboutShop(), Payload: kind.TeamHarmony{
			WindowFrom: "2023-01-01", WindowTo: headDate, Coverage: kind.HarmonyCoverage{PullRequests: pullRequests}, Themes: themes,
			Headline: "One thing is going well, one to look at.",
			Signals: []kind.HarmonySignal{{
				ID: "share_without_approval", Label: "Merged without an approval", Group: "collaboration", Unit: "share",
				Latest: kind.HarmonyLatest{Quarter: quarter, Value: new(0.31), N: 40}, Movement: kind.MovementUp,
			}},
		},
	}
}

func TestTheFlaggedThemesOfTheTeam(t *testing.T) {
	t.Parallel()
	bench := quiet(t)
	bench.Give("repo", harmony(40, new("2026-Q3"), steady, shallower, warmer))
	p := newsOf(t, bench)
	c := oneCandidate(t, p, kind.NewsTeam)
	if c.Tier != 4 || c.Unusual || c.Direction != "neutral" || !slices.Equal(c.Roles, []string{"cto"}) ||
		c.Title != "How the team worked together in 2026-Q3: One thing is going well, one to look at." {
		t.Errorf("got %+v", c)
	}
	// the words of the note, and no theme without a flag
	same(t, "facts", c.Facts, []string{shallower.Sentence, warmer.Sentence})
	for i, want := range []kind.NewsEntry{
		{Ref: "team:depth", Title: "Review depth: Getting shallower", Flag: "look", Question: &shallower.Question},
		{Ref: "team:tone", Title: "Tone: Warmer", Flag: "good", Question: new("")},
	} {
		want.Detail, want.Labels, want.Modules = c.Facts[i], []string{}, []string{}
		if diff := gocmp.Diff(want, c.Entries[i]); diff != "" {
			t.Error(diff)
		}
	}
	if len(candidatesFor(p, roleEngineer)) != len(p.Candidates)-1 {
		t.Error("the engineer gets the candidate about the team")
	}
}

func TestTheTeamIsNoCandidateWithoutAFlagOrAFullQuarter(t *testing.T) {
	t.Parallel()
	for name, draft := range map[string]note.Draft{
		"no flag": harmony(40, new("2026-Q3"), steady), "no full quarter": harmony(40, nil, shallower),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bench := quiet(t)
			bench.Give("repo", draft)
			if found := candidatesOf(newsOf(t, bench), kind.NewsTeam); len(found) > 0 {
				t.Errorf("got %+v", found)
			}
		})
	}
}

// The note of the team counts the running quarter too. When only that moves, briefing.today has nothing new to ask about.
func TestAHarmonyNoteThatOnlyCountsMoreLeavesTheNews(t *testing.T) {
	t.Parallel()
	var news, team []string
	for _, pullRequests := range []int{40, 41} {
		bench := quiet(t)
		bench.Give("repo", harmony(pullRequests, new("2026-Q3"), shallower))
		runAll(t, bench, newsFacts{})
		news = append(news, only[kind.NewsFacts](t, bench, "news.facts").ID)
		team = append(team, only[kind.TeamHarmony](t, bench, "team.harmony").ID)
	}
	if team[0] == team[1] || news[0] != news[1] {
		t.Errorf("got the harmony notes %v and the news %v", team, news)
	}
}
