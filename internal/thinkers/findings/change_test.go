package findings

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/evidence"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/thinkers/scenetest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

const (
	java           = "server/src/main/java/com/example/shop"
	tests          = "server/src/test/java/com/example/shop"
	orderService   = java + "/orders/service/OrderService.java"
	orderExport    = java + "/orders/service/OrderExport.java"
	orderResource  = java + "/orders/web/OrderResource.java"
	invoiceService = java + "/billing/service/InvoiceService.java"
	invoiceReport  = java + "/billing/service/InvoiceReport.java"
	billingAPI     = java + "/billing/api/BillingApi.java"
	taxCalculator  = java + "/billing/service/TaxCalculator.java"
	stockAudit     = java + "/inventory/service/StockAudit.java"
	stockReport    = java + "/inventory/service/StockReport.java"
)

// changeKinds are the kinds detector.change reads, the declared ones and the symbols.
var changeKinds = []string{
	"history.churn", "history.cochange", "history.ownership", "code.dependency_graph", "metric.value", "code.symbols",
}

func changeScene(t *testing.T, edit func(*scenetest.Scene)) *scenetest.Scene {
	t.Helper()
	s := scenetest.New(t)
	s.GiveRecorded(t, changeKinds...)
	if edit != nil {
		edit(s)
	}
	s.Run(t, detectorChange{})
	return s
}

// replace gives the head snapshot another version of a recorded note.
func replace(t *testing.T, s *scenetest.Scene, label, kindName string, edit func(*note.Draft)) {
	t.Helper()
	var drafts []note.Draft
	for _, k := range changeKinds {
		recorded := scenetest.Recorded(t, label, k)
		if k == kindName {
			for i := range recorded {
				edit(&recorded[i])
			}
		}
		drafts = append(drafts, recorded...)
	}
	s.Clear(label)
	s.Give(label, drafts...)
}

func keys[T any](m map[string]T) []string { return slices.Sorted(maps.Keys(m)) }

func TestDetectorChangeOnTheExample(t *testing.T) {
	t.Parallel()
	s := changeScene(t, nil)
	hotspot := s.Findings(t, "head", "hotspot")["hotspot:"+orderService]
	island := s.Findings(t, "head", "knowledge_island")["knowledge_island:"+orderService]
	coupling := s.Findings(t, "head", "hidden_coupling")["hidden_coupling:"+stockAudit+"|"+orderExport]
	if hotspot.Note == nil || island.Note == nil || coupling.Note == nil {
		t.Fatalf("got the findings %v", keys(s.Findings(t, "head", "")))
	}

	t.Run("a hotspot names its size and its most complex functions", func(t *testing.T) {
		// the size is one a developer can check in the file, beside the keys that other code reads
		want := kind.HotspotMeasures{
			Commits12M: 5, SizeMeasures: kind.SizeMeasures{NonBlankLines: new(506), Functions: new(18), HighestComplexity: new(15)},
			Complexity: 202, ChurnPercentile: 0.8889, ComplexityPercentile: 1, Hotspot: 0.8889,
		}
		if diff := gocmp.Diff(want, scenetest.Decode[kind.HotspotMeasures](t, hotspot.Payload.Measures)); diff != "" {
			t.Errorf("measures (- want, + got):\n%s", diff)
		}
		title := "Hotspot OrderService.java: 5 commits in twelve months, 506 non-blank lines, 18 functions, the most complex has complexity 15"
		if hotspot.Payload.Title != title {
			t.Errorf("got the title %q", hotspot.Payload.Title)
		}
		// the second factor of the hotspot value is named for what it counts, and no file is above all files
		if want := title + ", with churn at percentile 88.8 and functions plus decision points (202) at percentile 99.9 among production files."; hotspot.Summary != want {
			t.Errorf("got  %q\nwant %q", hotspot.Summary, want)
		}
		if want := []note.Subject{note.About("file", orderService), note.About("module", "orders")}; !slices.Equal(hotspot.Subjects, want) {
			t.Errorf("got the subjects %v", hotspot.Subjects)
		}
		symbols := s.Notes[kind.CodeSymbols](t, "head", "code.symbols")[0]
		table := thinkertest.Attachment[kind.SymbolTable](t, s.Board, symbols.Note)
		functions := slices.SortedFunc(slices.Values(table.Files[orderService].Functions), func(a, b kind.Function) int {
			return cmp.Or(b.Complexity-a.Complexity, a.Start-b.Start)
		})
		if len(hotspot.Payload.Locations) != 3 {
			t.Fatalf("got %d locations", len(hotspot.Payload.Locations))
		}
		for i, place := range hotspot.Payload.Locations {
			if place.Start != functions[i].Start || place.End != functions[i].End || !strings.HasPrefix(place.Role, "function "+functions[i].Name+", complexity ") {
				t.Errorf("location %d is %+v, want %+v", i, place, functions[i])
			}
		}
		if _, found := s.Findings(t, "t0", "hotspot")["hotspot:"+orderService]; !found {
			t.Error("it was no hotspot at t0")
		}
	})

	t.Run("a text with the numbers of a hotspot passes the checks of model texts", func(t *testing.T) {
		said := "`OrderService.java` changed in 5 commits in twelve months. It has 506 non-blank lines and 18 functions, the most complex has " +
			"complexity 15, and 202 functions plus decision points in all."
		pack := []*note.Note{hotspot.Note}
		quote := []kind.EvidenceRef{{Note: hotspot.ID, Quote: new("506 non-blank lines, 18 functions")}}
		if problem := modelrun.GateProblem(pack, []string{said}, quote); problem != "" {
			t.Errorf("the gate would refuse it: %s", problem)
		}
		// a number that names a counted thing needs that thing in the note
		for text, problem := range map[string]string{
			said:            "",
			hotspot.Summary: "",
			"It has 506 lines of code in 18 functions.": "",
			"It has 506 functions.":                     "states 506 as function",
			"It has 18 lines.":                          "states 18 as line",
		} {
			got := evidence.CheckText(text, pack, nil)
			if (problem == "") != (got == "") || !strings.Contains(got, problem) {
				t.Errorf("%q: got the problem %q, want %q", text, got, problem)
			}
		}
	})

	t.Run("a knowledge island names the author", func(t *testing.T) {
		want := kind.KnowledgeIslandMeasures{TopAuthor: "Ada Arslan", TopShare: 0.875, TopCommits: 14, Commits: 16, Authors: 3, Hotspot: 0.8889}
		if diff := gocmp.Diff(want, scenetest.Decode[kind.KnowledgeIslandMeasures](t, island.Payload.Measures)); diff != "" {
			t.Errorf("measures (- want, + got):\n%s", diff)
		}
		if want := "Knowledge island OrderService.java: Ada Arslan made 14 of its 16 commits from 2024-06-03 through 2026-10-05 " +
			"(renames are followed), and the file is a hotspot."; island.Summary != want {
			t.Errorf("got  %q\nwant %q", island.Summary, want)
		}
		if island.Subjects[0] != note.About("file", orderService) || !slices.Contains(island.Subjects, note.About("person", "Ada Arslan")) {
			t.Errorf("got the subjects %v", island.Subjects)
		}
		if len(island.Payload.Locations) != 1 || len(s.Findings(t, "head", "knowledge_island")) != 1 || len(s.Findings(t, "t0", "knowledge_island")) != 0 {
			t.Error("one island with one location is wanted, and none at t0")
		}
	})

	t.Run("hidden coupling of two files in two modules", func(t *testing.T) {
		want := kind.HiddenCouplingMeasures{SharedCommits: 13, Share: 1, MaxFilesPerCommit: 50}
		if got := scenetest.Decode[kind.HiddenCouplingMeasures](t, coupling.Payload.Measures); got != want {
			t.Errorf("got the measures %+v", got)
		}
		wantPlaces := []kind.Location{
			{Path: stockAudit, Start: 1, End: 1, Role: "changes together with OrderExport.java"},
			{Path: orderExport, Start: 1, End: 1, Role: "changes together with StockAudit.java"},
		}
		if diff := gocmp.Diff(wantPlaces, coupling.Payload.Locations); diff != "" {
			t.Errorf("locations (- want, + got):\n%s", diff)
		}
		if !slices.Equal(coupling.Payload.Files, []string{stockAudit, orderExport}) || !slices.Equal(coupling.Payload.Modules, []string{"inventory", "orders"}) {
			t.Errorf("got the files %v and modules %v", coupling.Payload.Files, coupling.Payload.Modules)
		}
		if !strings.HasPrefix(coupling.Summary, "Hidden coupling: StockAudit.java and OrderExport.java changed together in 13 commits") ||
			!strings.HasSuffix(coupling.Summary, "counting only commits with at most 50 files.") {
			t.Errorf("got the summary %q", coupling.Summary)
		}
		// the export and the order service lie in one folder: not hidden
		for key := range s.Findings(t, "head", "hidden_coupling") {
			if strings.Contains(key, orderExport) && strings.Contains(key, orderService) {
				t.Errorf("got %s", key)
			}
		}
		if _, found := s.Findings(t, "t0", "hidden_coupling")[coupling.FindingKey]; !found {
			t.Error("it was not coupled at t0")
		}
	})

	t.Run("each finding names its own sources", func(t *testing.T) {
		for detector, want := range map[string][]string{
			"hotspot":          {"code.symbols", "history.churn", "metric.value"},
			"hidden_coupling":  {"code.dependency_graph", "history.cochange"},
			"knowledge_island": {"code.symbols", "history.ownership", "metric.value"},
		} {
			for key, n := range s.Findings(t, "head", detector) {
				if got := kindsOf(s.Targets(t, n.ID, note.DerivedFrom)); !slices.Equal(got, want) {
					t.Errorf("%s is derived from %v, want %v", key, got, want)
				}
			}
		}
		if targets := s.Targets(t, hotspot.ID, note.Evidence); !slices.Contains(targets, scenetest.Target{Kind: "history.churn", Selector: orderService}) {
			t.Errorf("got the evidence %v", targets)
		}
		if targets := s.Targets(t, coupling.ID, note.Evidence); !slices.Contains(targets, scenetest.Target{Kind: "history.cochange", Selector: stockAudit + "|" + orderExport}) {
			t.Errorf("got the evidence %v", targets)
		}
	})
}

func TestAnIslandSaysWhenRenamesAreNotFollowed(t *testing.T) {
	t.Parallel()
	s := changeScene(t, func(s *scenetest.Scene) {
		replace(t, s, "head", "history.ownership", func(d *note.Draft) {
			scenetest.EditPayload(t, d, func(p *kind.HistoryOwnership) { p.FollowsRenames = false })
		})
	})
	island := s.Findings(t, "head", "knowledge_island")["knowledge_island:"+orderService]
	if island.Note == nil || !strings.HasSuffix(island.Summary, "at this path (renames are not followed), and the file is a hotspot.") {
		t.Errorf("got %+v", island.Note)
	}
}

func TestAReferenceBetweenTwoFilesIsNotHidden(t *testing.T) {
	t.Parallel()
	s := changeScene(t, func(s *scenetest.Scene) {
		replace(t, s, "t0", "history.cochange", func(d *note.Draft) {
			scenetest.EditAttachment(t, d, func(table *kind.CochangeTable) {
				table.Pairs = []kind.CochangePair{
					{A: billingAPI, B: stockAudit, Shared: 1, Share: 1},
					{A: billingAPI, B: orderService, Shared: 1, Share: 1},          // OrderService imports BillingApi
					{A: billingAPI, B: "server/Unknown.java", Shared: 1, Share: 1}, // not in the graph: nothing is known
				}
			})
		})
	})
	if got := keys(s.Findings(t, "t0", "hidden_coupling")); !slices.Equal(got, []string{"hidden_coupling:" + billingAPI + "|" + stockAudit}) {
		t.Errorf("got %v", got)
	}
}

func TestDetectorChangeReadsTheThresholds(t *testing.T) {
	t.Parallel()
	s := changeScene(t, func(s *scenetest.Scene) {
		s.Repo.Ranking.Thresholds.KnowledgeIslandTopShare = 0.9
		s.Repo.Ranking.Thresholds.CochangeMinShare = 1.1
	})
	if len(s.Findings(t, "head", "knowledge_island")) != 0 || len(s.Findings(t, "head", "hidden_coupling")) != 0 || len(s.Findings(t, "head", "hotspot")) == 0 {
		t.Errorf("got %v", keys(s.Findings(t, "head", "")))
	}
}

func TestAHotspotSaysWhichCommitsWereMadeAtAnEarlierPath(t *testing.T) {
	t.Parallel()
	const said = "; 4 of the commits were made at an earlier path of the file (renames are followed)."
	for name, tt := range map[string]struct {
		earlier *int
		want    int
	}{
		"four":                          {new(4), 4},
		"none in the twelve months":     {new(0), 0},
		"a file that was never renamed": {nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := changeScene(t, func(s *scenetest.Scene) {
				replace(t, s, "head", "history.churn", func(d *note.Draft) {
					scenetest.EditAttachment(t, d, func(table *kind.ChurnTable) {
						row := table.Files[orderService]
						row.EarlierPaths, row.Commits12MEarlier = []string{"server/Old.java"}, tt.earlier
						table.Files[orderService] = row
					})
				})
			})
			n := s.Findings(t, "head", "hotspot")["hotspot:"+orderService]
			raw, err := n.Payload.Measures.JSON()
			if err != nil {
				t.Fatal(err)
			}
			if got := scenetest.Decode[kind.HotspotMeasures](t, n.Payload.Measures).Commits12MEarlier; got != tt.want {
				t.Errorf("got %d earlier commits, want %d", got, tt.want)
			}
			if strings.Contains(string(raw), "commits_12m_earlier") != (tt.want > 0) || strings.HasSuffix(n.Summary, said) != (tt.want > 0) ||
				strings.Contains(n.Summary, "renames") != (tt.want > 0) {
				t.Errorf("got %q with %s", n.Summary, raw)
			}
		})
	}
}

func TestAnIslandNeedsAYearOfHistory(t *testing.T) {
	t.Parallel()
	s := changeScene(t, func(s *scenetest.Scene) {
		th := &s.Repo.Ranking.Thresholds
		th.HotspotPercentile, th.KnowledgeIslandMinCommits, th.KnowledgeIslandTopShare = 0, 1, 0.8
	})
	// one author made the only commit of the report, but it is three months old
	if _, hot := s.Findings(t, "head", "hotspot")["hotspot:"+stockReport]; !hot {
		t.Error("the report is no hotspot")
	}
	islands := s.Findings(t, "head", "knowledge_island")
	if _, found := islands["knowledge_island:"+stockReport]; found {
		t.Error("a file with three months of history is an island")
	}
	if _, found := islands["knowledge_island:"+orderService]; !found {
		t.Errorf("got the islands %v", keys(islands))
	}
}

func TestAHotspotWithSyntaxErrorsIsAnEstimate(t *testing.T) {
	t.Parallel()
	s := changeScene(t, func(s *scenetest.Scene) {
		replace(t, s, "head", "code.symbols", func(d *note.Draft) {
			scenetest.EditPayload(t, d, func(p *kind.CodeSymbols) { p.SyntaxErrorFiles = []string{orderService} })
		})
	})
	n := s.Findings(t, "head", "hotspot")["hotspot:"+orderService]
	if !scenetest.Decode[kind.HotspotMeasures](t, n.Payload.Measures).SyntaxErrors ||
		!strings.HasSuffix(n.Summary, "; the parser reported syntax errors in this file, so its functions and decision points are an estimate.") {
		t.Errorf("got %q", n.Summary)
	}
}

// The check of an answer types a number by the last counted noun in the key of its field. A key such as
// highest_function_complexity would make the complexity of one function pass as a number of functions.
func TestNoSizeMeasureReadsAsACountOfSomethingElse(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		size             kind.SizeMeasures
		functions, lines string // the problem of a text that states 15 of them
	}{
		{kind.SizeMeasures{NonBlankLines: new(15)}, "states 15 as function", ""},
		{kind.SizeMeasures{Functions: new(15)}, "", "states 15 as line"},
		{kind.SizeMeasures{HighestComplexity: new(15)}, "", ""}, // counts nothing, so it is of no type
	} {
		payload, err := canon.Marshal(kind.FindingCandidate{Title: "Hot", Measures: kind.ObjectOf(tt.size)})
		if err != nil {
			t.Fatal(err)
		}
		pack := []*note.Note{{Kind: "finding.candidate", Summary: "Hot.", Payload: payload}}
		for text, want := range map[string]string{"It has 15 functions.": tt.functions, "It has 15 lines.": tt.lines} {
			if got := evidence.CheckText(text, pack, nil); (want == "") != (got == "") || !strings.Contains(got, want) {
				t.Errorf("%q with %s: got the problem %q, want %q", text, payload, got, want)
			}
		}
	}
}

func TestPairNames(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ a, b, nameA, nameB string }{
		{"a/X.java", "b/Y.java", "X.java", "Y.java"},
		{"src/a/index.ts", "src/b/index.ts", "a/index.ts", "b/index.ts"},
		{"index.ts", "b/index.ts", "/index.ts", "b/index.ts"},
	} {
		if a, b := pairNames(tt.a, tt.b); a != tt.nameA || b != tt.nameB {
			t.Errorf("got %q and %q, want %q and %q", a, b, tt.nameA, tt.nameB)
		}
	}
}

// kindsOf returns the kinds of the targets, each once.
func kindsOf(targets []scenetest.Target) []string {
	var kinds []string
	for _, target := range targets {
		kinds = append(kinds, target.Kind)
	}
	return slices.Compact(kinds)
}
