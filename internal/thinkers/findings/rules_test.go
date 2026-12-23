package findings

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/scenetest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
)

const (
	accessRule    = "module-api-access"
	forbiddenRule = "notifications-not-billing"
	access        = "rule_violation:" + accessRule
	forbidden     = "rule_violation:" + forbiddenRule + "|notifications|billing"
)

// rulesScene checks the graphs of the example. edit changes the rules of its configuration.
func rulesScene(t *testing.T, limit int, edit func(*kind.Rule), decisions ...note.Draft) *scenetest.Scene {
	t.Helper()
	s := scenetest.New(t)
	s.GiveRecorded(t, "code.dependency_graph")
	rules := scenetest.Recorded(t, "repo", "rule")
	if edit != nil {
		for i := range rules {
			scenetest.EditPayload(t, &rules[i], edit)
		}
	}
	s.Give("repo", rules...)
	s.Give("repo", decisions...)
	if limit > 0 {
		s.Repo.Limits.MaxCandidatesPerDetector = limit
	}
	s.Run(t, detectorRules{})
	return s
}

func decisionNote(id, origin, status string) note.Draft {
	return note.Draft{
		Kind: "adr", Summary: "Decision " + id + ".", Subjects: []note.Subject{note.About("adr", id)}, ValidFrom: "2024-01-01T00:00:00Z",
		Payload: kind.ADR{ADRID: id, Title: "Notifications stay apart from billing", Origin: origin, ADRStatus: status, Date: new("2024-01-01"),
			Decision: "Notifications must not use billing."},
	}
}

// checksAt returns the rule.check notes of a snapshot by the id of the rule.
func checksAt(t *testing.T, s *scenetest.Scene, label string) map[string]thinker.Note[kind.RuleCheck] {
	t.Helper()
	checks := make(map[string]thinker.Note[kind.RuleCheck])
	for _, n := range s.Notes[kind.RuleCheck](t, label, "rule.check") {
		checks[n.Payload.RuleID] = n
	}
	return checks
}

func TestThePlantedViolationsAreFoundAtHeadAndNotBefore(t *testing.T) {
	t.Parallel()
	documented := scenetest.Recorded(t, "repo", "adr")
	documented = slices.DeleteFunc(documented, func(d note.Draft) bool {
		var adr kind.ADR
		scenetest.EditPayload(t, &d, func(p *kind.ADR) { adr = *p })
		return adr.Origin != "documented"
	})
	s := rulesScene(t, 0, nil, documented...)
	if early := s.Findings(t, "t0", ""); len(early) != 0 {
		t.Errorf("got %v at t0", keys(early))
	}
	head := s.Findings(t, "head", "")
	if got := keys(head); !slices.Equal(got, []string{access + "|billing|orders", access + "|orders|billing", forbidden}) {
		t.Fatalf("got %v", got)
	}

	// billing imports orders.domain.Order (allowed) and orders.service.OrderService (not allowed)
	n := head[access+"|billing|orders"]
	if diff := cmp.Diff(kind.RuleViolationMeasures{Edges: 1, Files: 1, TargetFiles: 1, FileEdges: 1},
		scenetest.Decode[kind.RuleViolationMeasures](t, n.Payload.Measures)); diff != "" {
		t.Errorf("measures (- want, + got):\n%s", diff)
	}
	if diff := cmp.Diff([]kind.Location{{Path: invoiceService, Start: 4, End: 4, Role: "import of OrderService.java"}}, n.Payload.Locations); diff != "" {
		t.Errorf("locations (- want, + got):\n%s", diff)
	}
	if want := "At head billing uses orders outside the packages api, domain and dto with 1 import in 1 file, against the rule module-api-access; " +
		"the check works on imports (checked on imports, not on bytecode)."; n.Summary != want {
		t.Errorf("got  %q\nwant %q", n.Summary, want)
	}
	if n.Payload.Title != "billing uses orders outside its api: 1 import in 1 file" || n.Level != 2 {
		t.Errorf("got %q at level %d", n.Payload.Title, n.Level)
	}
	// the source module first: rank.score reads reach and activity from the type of the first subject
	if want := []note.Subject{note.About("module", "billing"), note.About("module", "orders"), note.About("rule", accessRule)}; !slices.Equal(n.Subjects, want) {
		t.Errorf("got the subjects %v", n.Subjects)
	}
	details := scenetest.Decode[kind.RuleViolationDetails](t, n.Payload.Details)
	if want := []kind.RuleTarget{{Path: orderService, Edges: 1}}; !slices.Equal(details.Targets, want) || details.Decision == nil {
		t.Errorf("got the details %+v", details)
	}

	// the finding points to its rule, its decision and the graph. The second rule names no decision
	if got := kindsOf(s.Targets(t, n.ID, note.Violates)); !slices.Equal(got, []string{"adr", "rule"}) {
		t.Errorf("it violates %v", got)
	}
	if got := s.Targets(t, n.ID, note.Evidence); !slices.Equal(got, []scenetest.Target{{Kind: "code.dependency_graph", Selector: "billing->orders"}}) {
		t.Errorf("got the evidence %v", got)
	}
	if got := kindsOf(s.Targets(t, n.ID, note.DerivedFrom)); !slices.Equal(got, []string{"adr", "code.dependency_graph", "rule"}) {
		t.Errorf("it is derived from %v", got)
	}
	if got := kindsOf(s.Targets(t, head[forbidden].ID, note.Violates)); !slices.Equal(got, []string{"rule"}) {
		t.Errorf("the second finding violates %v", got)
	}

	if got := head[access+"|orders|billing"].Payload.Locations[0].Role; got != "import of InvoiceService.java" {
		t.Errorf("got the role %q", got)
	}
	// notifications imports billing.api: fine for the access rule, forbidden by the second rule
	if want := "At head notifications depends on billing with 1 import in 1 file, which the rule notifications-not-billing forbids; the check works " +
		"on imports."; head[forbidden].Summary != want {
		t.Errorf("got  %q\nwant %q", head[forbidden].Summary, want)
	}
	if got := head[forbidden].Payload; got.Title != "notifications depends on billing, which the rule forbids" || got.Locations[0].Role != "import of BillingApi.java" {
		t.Errorf("got %+v", got)
	}

	// a rule.check states the true numbers, also without a violation
	before, now := checksAt(t, s, "t0"), checksAt(t, s, "head")
	if len(before) != 2 || len(now) != 2 {
		t.Fatalf("got %d and %d checks", len(before), len(now))
	}
	if c := before[accessRule]; c.Payload.Violations != 0 || c.Summary != "At t0 no import breaks the rule module-api-access." {
		t.Errorf("got %q with %+v", c.Summary, c.Payload)
	}
	if c := now[accessRule]; c.Payload.Violations != 2 || c.Payload.ModulePairs != 2 || c.Summary != "At head 2 imports in 2 module pairs break the rule module-api-access." {
		t.Errorf("got %q with %+v", c.Summary, c.Payload)
	}
	if c := now[forbiddenRule]; !slices.Equal(c.Subjects, []note.Subject{note.About("rule", forbiddenRule), note.About("repo", "shop")}) ||
		c.Summary != "At head 1 import in 1 module pair breaks the rule notifications-not-billing." {
		t.Errorf("got %q about %v", c.Summary, c.Subjects)
	}
}

func TestExemptModulesTheIgnoreListAndTheCap(t *testing.T) {
	t.Parallel()
	exempting := func(r *kind.Rule) { r.Params.ExemptModules = nil }

	t.Run("without the exemption every use of the string helper is outside the api of shared", func(t *testing.T) {
		t.Parallel()
		s := rulesScene(t, 0, exempting)
		for _, module := range []string{"billing", "inventory", "notifications", "orders"} {
			if _, found := s.Findings(t, "head", "")[access+"|"+module+"|shared"]; !found {
				t.Errorf("%s uses shared, and no finding says so", module)
			}
		}
		if _, found := s.Findings(t, "t0", "")[access+"|inventory|shared"]; !found {
			t.Error("inventory used shared at t0, and no finding says so")
		}
	})

	t.Run("a class on the ignore list of its module may be used from outside", func(t *testing.T) {
		t.Parallel()
		s := rulesScene(t, 0, func(r *kind.Rule) {
			r.Params.Ignored = map[string][]string{"orders": {"com.example.shop.orders.service.OrderService"}}
		})
		if got := keys(s.Findings(t, "head", "")); !slices.Equal(got, []string{access + "|orders|billing", forbidden}) {
			t.Errorf("got %v", got)
		}
	})

	t.Run("the cap keeps the pairs with the most imports and the check the true numbers", func(t *testing.T) {
		t.Parallel()
		s := rulesScene(t, 1, exempting)
		if got := keys(s.Findings(t, "t0", "")); !slices.Equal(got, []string{access + "|inventory|shared"}) { // two imports, the others have one
			t.Errorf("got %v", got)
		}
		if !s.Said("detector.rules: rule module-api-access at t0: 4 module pairs with 5 imports, the 1 largest are written") {
			t.Errorf("the log says %q", s.Lines)
		}
		c := checksAt(t, s, "t0")[accessRule]
		if want := (kind.RuleCheck{RuleID: accessRule, Violations: 5, ModulePairs: 4, FindingsWritten: 1, Commit: s.Frame(t, "t0").Commit}); c.Payload != want {
			t.Errorf("got %+v", c.Payload)
		}
		if want := "At t0 5 imports in 4 module pairs break the rule module-api-access; the 1 largest pairs are findings."; c.Summary != want {
			t.Errorf("got %q", c.Summary)
		}
	})
}

func TestOnlyABindingDecisionCausesAViolation(t *testing.T) {
	t.Parallel()
	const id = "0009"
	naming := func(r *kind.Rule) {
		if r.RuleID == forbiddenRule {
			r.ADR = new(id)
		}
	}
	for name, tt := range map[string]struct {
		decisions []note.Draft
		checked   bool
	}{
		"a derived decision is a draft":           {[]note.Draft{decisionNote(id, "derived", "proposed")}, false},
		"the same decision, confirmed by a human": {[]note.Draft{decisionNote(id, "confirmed", "accepted")}, true},
		"a decision that is not on the board":     {nil, false},
		"a rejected decision":                     {[]note.Draft{decisionNote(id, "documented", "rejected")}, false},
		"the same decision, accepted":             {[]note.Draft{decisionNote(id, "documented", "accepted")}, true},
		"a superseded decision":                   {[]note.Draft{decisionNote(id, "documented", "superseded")}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := rulesScene(t, 0, naming, tt.decisions...)
			n, found := s.Findings(t, "head", "")[forbidden]
			_, checked := checksAt(t, s, "head")[forbiddenRule]
			if found != tt.checked || checked != tt.checked {
				t.Fatalf("found %t and checked %t, want %t", found, checked, tt.checked)
			}
			if said := s.Said("rule notifications-not-billing is not checked: no documented or confirmed decision stands behind it"); said == tt.checked {
				t.Errorf("the log says %q", s.Lines)
			}
			if tt.checked {
				if got := kindsOf(s.Targets(t, n.ID, note.Violates)); !slices.Equal(got, []string{"adr", "rule"}) {
					t.Errorf("it violates %v", got)
				}
			}
		})
	}
}

func TestAnUnknownTypeOfRuleIsRefused(t *testing.T) {
	t.Parallel()
	s := rulesScene(t, 0, func(r *kind.Rule) {
		if r.RuleID == forbiddenRule {
			r.Type = "layers"
		}
	})
	rejected := s.LastRun(t, "detector.rules", "head").Rejected
	if len(rejected) != 1 || rejected[0].Reason != "rule notifications-not-billing has the unknown type layers" || rejected[0].What != "rule" {
		t.Errorf("got %+v", rejected)
	}
}

// testGraph holds the modules a and b below src, and c outside of it.
var testGraph = kind.FileGraph{
	Files: []string{
		"src/a/service/A.java", "src/a/api/AApi.java", "src/b/service/B.java", "src/b/api/BApi.java", "src/b/B0.java", "src/b/service/Inner.java",
		"lib/c/C.java", "src/a/service/A2.java",
	},
	FileModule: []int{0, 0, 1, 1, 1, 1, 2, 0},
	Modules:    []string{"a", "b", "c"},
	Edges: []kind.FileEdge{
		{0, 2, 5, 0}, {0, 3, 6, 0}, {0, 4, 7, 1}, {7, 5, 3, 0}, {0, 1, 8, 0}, {0, 6, 9, 0}, {6, 2, 4, 0}, {2, 0, 2, 0},
	},
}

func TestAccessViolations(t *testing.T) {
	t.Parallel()
	aToB, bToA := depgraph.Pair{Src: "a", Dst: "b"}, depgraph.Pair{Src: "b", Dst: "a"}
	backwards := []depgraph.Edge{{Src: "src/b/service/B.java", Dst: "src/a/service/A.java", Line: 2}}
	direct := depgraph.Edge{Src: "src/a/service/A.java", Dst: "src/b/B0.java", Line: 7, Heuristic: true}
	for name, tt := range map[string]struct {
		exempt  []string
		ignored map[string][]string
		want    map[depgraph.Pair][]depgraph.Edge
	}{
		// not counted: b.api, the edge inside a, the edge to c and the edge from c, which lies outside of modules_under
		"the service, the file directly in the module and the second service": {want: map[depgraph.Pair][]depgraph.Edge{
			aToB: {
				{Src: "src/a/service/A.java", Dst: "src/b/service/B.java", Line: 5}, direct,
				{Src: "src/a/service/A2.java", Dst: "src/b/service/Inner.java", Line: 3},
			},
			bToA: backwards,
		}},
		"a module without the rule": {exempt: []string{"b"}, want: map[depgraph.Pair][]depgraph.Edge{bToA: backwards}},
		"class names end like the paths, a nested class lives in its outer file": {
			ignored: map[string][]string{"b": {"b.service.B", "b.service.Inner.Deep"}},
			want:    map[depgraph.Pair][]depgraph.Edge{aToB: {direct}, bToA: backwards},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := accessViolations(testGraph, kind.RuleParams{
				ModulesUnder: "src", AllowedSubpackages: []string{"api"}, ExemptModules: tt.exempt, Ignored: tt.ignored,
			})
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("(- want, + got):\n%s", diff)
			}
		})
	}
	if got := ignoredPaths([]string{"x.y.Outer.Inner"}); !slices.Equal(got, []string{"x/y/Outer.java", "x/y/Outer/Inner.java"}) {
		t.Errorf("got %v", got)
	}
}

func TestForbiddenEdges(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		from, to string
		want     map[depgraph.Pair][]depgraph.Edge
	}{
		{"c", "b", map[depgraph.Pair][]depgraph.Edge{{Src: "c", Dst: "b"}: {{Src: "lib/c/C.java", Dst: "src/b/service/B.java", Line: 4}}}},
		{"b", "c", map[depgraph.Pair][]depgraph.Edge{}},
		{"x", "b", map[depgraph.Pair][]depgraph.Edge{}},
	} {
		if diff := cmp.Diff(tt.want, forbiddenEdges(testGraph, kind.RuleParams{From: tt.from, To: tt.to})); diff != "" {
			t.Errorf("%s to %s (- want, + got):\n%s", tt.from, tt.to, diff)
		}
	}
}
