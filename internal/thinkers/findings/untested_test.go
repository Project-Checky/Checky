package findings

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/scenetest"
)

const orderTest = tests + "/orders/OrderServiceTest.java"

// untestedScene has four hot files at both snapshots: a test refers to the order service, none to the others.
func untestedScene(t *testing.T, percentile float64, limit int, references kind.TestReferences, more ...thinker.Thinker) *scenetest.Scene {
	t.Helper()
	s := scenetest.New(t)
	s.Repo.QuarterlySince = ""
	s.Repo.Ranking.Thresholds.HotspotPercentile = percentile
	s.Repo.Limits.MaxCandidatesPerDetector = limit
	repo := []note.Subject{note.About("repo", "shop")}
	references.FileTests = map[string][]string{orderService: {orderTest}}
	symbols := kind.SymbolTable{Files: map[string]kind.FileSymbols{
		orderService:   {LOC: 500, Complexity: 200, Functions: []kind.Function{{Name: "price", Start: 5, End: 50, Complexity: 15}}},
		invoiceService: {LOC: 90, Complexity: 9, Functions: []kind.Function{{Name: "total", Start: 9, End: 12, Complexity: 1}, {Name: "discount", Start: 14, End: 44, Complexity: 7}}},
		orderResource:  {LOC: 19, Complexity: 3, Functions: []kind.Function{{Name: "get", Start: 10, End: 12, Complexity: 1}}},
		taxCalculator:  {LOC: 6, Complexity: 0},
		orderExport:    {LOC: 9, Complexity: 1, Functions: []kind.Function{{Name: "export", Start: 4, End: 6, Complexity: 1}}},
	}}
	hot, churn, complexity := make(map[string]float64), make(map[string]float64), make(map[string]float64)
	for path, file := range symbols.Files {
		hot[path], churn[path], complexity[path] = 0.1, 2, float64(max(1, file.Complexity))
	}
	hot[orderService], hot[invoiceService], hot[taxCalculator], hot[orderExport] = 1, 0.95, 0.8, 0.8
	for _, label := range []string{"t0", "head"} {
		s.Give(label, scenetest.Recorded(t, label, "repo.snapshot")...)
		s.Give(label,
			note.Draft{Kind: "code.symbols", Summary: "Symbols.", Subjects: repo, Payload: kind.CodeSymbols{Commit: label}, Attachment: symbols},
			note.Draft{Kind: "code.test_map", Summary: "Tests.", Subjects: repo, Payload: kind.TestMap{Tests: 1}, Attachment: references},
			tableNote("file.hotspot", hot), tableNote("file.churn_12m", churn), tableNote("file.complexity", complexity))
	}
	s.Run(t, append(more, detectorUntested{})...)
	return s
}

func untestedKeys(paths ...string) []string {
	var want []string
	for _, path := range paths {
		want = append(want, "untested_hotspot:"+path)
	}
	slices.Sort(want)
	return want
}

func TestAnUntestedHotspotShowsItsMostComplexFunction(t *testing.T) {
	t.Parallel()
	s := untestedScene(t, 0.75, 40, kind.TestReferences{ByName: map[string][]string{invoiceService: {tests + "/billing/InvoiceServiceTest.java"}}})
	found := s.Findings(t, "head", "")
	n := found["untested_hotspot:"+invoiceService]
	if len(found) != 1 || n.Note == nil {
		t.Fatalf("got %v", keys(found))
	}
	// a file without endpoints names the import only and has no measure about endpoints
	if want := "Hotspot without a direct test reference: InvoiceService.java; no test file imports it."; n.Summary != want {
		t.Errorf("got %q", n.Summary)
	}
	if want := []note.Subject{note.About("file", invoiceService), note.About("module", "billing")}; !slices.Equal(n.Subjects, want) {
		t.Errorf("got the subjects %v", n.Subjects)
	}
	want := kind.UntestedHotspotMeasures{
		Hotspot: 0.95, Churn12M: new(2), Complexity: new(9), ReferencedByName: true,
		SizeMeasures: kind.SizeMeasures{NonBlankLines: new(90), Functions: new(2), HighestComplexity: new(7)},
	}
	if diff := cmp.Diff(want, scenetest.Decode[kind.UntestedHotspotMeasures](t, n.Payload.Measures)); diff != "" {
		t.Errorf("measures (- want, + got):\n%s", diff)
	}
	if diff := cmp.Diff([]kind.Location{{Path: invoiceService, Start: 14, End: 44, Role: "most complex function"}}, n.Payload.Locations); diff != "" {
		t.Errorf("locations (- want, + got):\n%s", diff)
	}
	if got := s.Targets(t, n.ID, note.Evidence); !slices.Equal(got, []scenetest.Target{
		{Kind: "code.test_map", Selector: invoiceService}, {Kind: "metric.value", Selector: invoiceService},
	}) {
		t.Errorf("got the evidence %v", got)
	}
}

func TestThePercentileIncludesTiesAndTheCapKeepsTheHottest(t *testing.T) {
	t.Parallel()
	s := untestedScene(t, 0.5, 40, kind.TestReferences{})
	if got := keys(s.Findings(t, "head", "")); !slices.Equal(got, untestedKeys(invoiceService, taxCalculator, orderExport)) {
		t.Errorf("got %v", got)
	}

	s = untestedScene(t, 0.5, 2, kind.TestReferences{}, evidenceSpans{})
	found := s.Findings(t, "head", "")
	if got := keys(found); !slices.Equal(got, untestedKeys(invoiceService, taxCalculator)) {
		t.Fatalf("got %v", got)
	}
	if !s.Said("detector.untested: Dropped 1 candidates beyond the limit of 2.") {
		t.Errorf("the log says %q", s.Lines)
	}
	// a file without a function shows its first lines and has no most complex one
	n := found["untested_hotspot:"+taxCalculator]
	if diff := cmp.Diff([]kind.Location{{Path: taxCalculator, Start: 1, End: 8}}, n.Payload.Locations); diff != "" {
		t.Errorf("locations (- want, + got):\n%s", diff)
	}
	size := scenetest.Decode[kind.UntestedHotspotMeasures](t, n.Payload.Measures).SizeMeasures
	if size.Functions == nil || *size.Functions != 0 || size.HighestComplexity != nil {
		t.Errorf("got the size %+v", size)
	}
	for _, span := range s.Related(t, n.ID, note.Evidence) {
		if span.Kind == "code.span" && (span.Locator.Commit != s.Frame(t, "head").Commit || span.Locator.Start != 1 || span.Locator.End != 8) {
			t.Errorf("got the span %+v", span.Locator)
		}
	}
}

// The highest file is the only one at the highest percentile, and a test refers to it.
func TestThePercentileIsTakenBeforeTheReferences(t *testing.T) {
	t.Parallel()
	if got := untestedScene(t, 1, 40, kind.TestReferences{}).Findings(t, "head", ""); len(got) != 0 {
		t.Errorf("got %v", keys(got))
	}
}

func TestAHotspotWithAnEndpointThatATestCallsIsNotReported(t *testing.T) {
	t.Parallel()
	calls := func(called int) map[string]kind.EndpointCalls {
		return map[string]kind.EndpointCalls{orderResource: {Total: 2, Compared: 2, Called: called}}
	}
	n := untestedScene(t, 0, 40, kind.TestReferences{Endpoints: calls(0)}).Findings(t, "head", "")["untested_hotspot:"+orderResource]
	if n.Note == nil {
		t.Fatal("the controller is not reported")
	}
	if want := "Hotspot without a direct test reference: OrderResource.java; no test file imports it, and its 2 endpoints could not be checked, " +
		"because no call over HTTP was read in any test file."; n.Summary != want {
		t.Errorf("got %q", n.Summary)
	}
	if got := scenetest.Decode[kind.UntestedHotspotMeasures](t, n.Payload.Measures).Endpoints; got == nil || *got != 2 {
		t.Errorf("got the endpoints %v", got)
	}
	// one call is a reference, like one import
	called := kind.TestReferences{Endpoints: calls(1), HTTPTests: map[string][]string{orderResource: {tests + "/orders/web/OrderApiTest.java"}}}
	found := untestedScene(t, 0, 40, called).Findings(t, "head", "")
	if got := keys(found); !slices.Equal(got, untestedKeys(invoiceService, taxCalculator, orderExport)) {
		t.Errorf("got %v", got)
	}
	for key, n := range found {
		if strings.Contains(n.Summary, "endpoint") {
			t.Errorf("%s says %q", key, n.Summary)
		}
	}
}

func TestOverHTTP(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		total, compared int
		read            bool
		want            string
	}{
		{2, 2, true, ", and no call of one of its 2 endpoints over HTTP was found in a test file"},
		{1, 1, true, ", and no call of its endpoint over HTTP was found in a test file"},
		{7, 3, true, ", and no call over HTTP was found in a test file for the 3 of its 7 endpoints whose path could be compared"},
		{7, 0, true, ", and its 7 endpoints could not be checked, because their paths could not be compared"},
		{1, 0, true, ", and its endpoint could not be checked, because its path could not be compared"},
		{7, 7, false, ", and its 7 endpoints could not be checked, because no call over HTTP was read in any test file"},
	} {
		if got := overHTTP(kind.EndpointCalls{Total: tt.total, Compared: tt.compared}, tt.read); got != tt.want {
			t.Errorf("got  %q\nwant %q", got, tt.want)
		}
	}
}
