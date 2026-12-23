package findings

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinkers/scenetest"
)

// reviewed returns the review note of a pull request that one approver read, unless edit says otherwise. Of the lines added
// to orders ten are in the export.
func reviewed(number int, merged string, added map[string]int, edit func(*kind.ChangeReview)) note.Draft {
	review := kind.ChangeReview{
		ChangeID: "pr:" + strconv.Itoa(number), PRNumber: number, MergedAt: merged, Thin: true, Approvals: 1, ModuleAdded: added,
		FileAdded: make(map[string]int),
	}
	for module, lines := range added {
		review.ChangedLines += lines
		switch module {
		case "orders":
			review.FileAdded[orderService], review.FileAdded[orderExport] = lines-10, 10
		case "billing":
			review.FileAdded[invoiceService] = lines
		default:
			review.FileAdded[java+"/"+module+"/X.java"] = lines
		}
	}
	if edit != nil {
		edit(&review)
	}
	return note.Draft{
		Kind: "change.review", Summary: "Review of " + review.ChangeID + ".", Subjects: []note.Subject{note.About("pr", strconv.Itoa(number))},
		Payload: review, ValidFrom: merged,
	}
}

func reviewScene(t *testing.T, reviews ...note.Draft) *scenetest.Scene {
	t.Helper()
	s := scenetest.New(t)
	s.Repo.QuarterlySince = ""
	// the numbers of config/ranking.yaml, the example states smaller ones
	th := &s.Repo.Ranking.Thresholds
	th.ReviewThinMinLines, th.ReviewThinMinModuleLines, th.ReviewThinReachPercentile = 20, 60, 0.5
	s.Give("repo", reviews...)
	for _, label := range []string{"t0", "head"} {
		for module, fanIn := range map[string]float64{"shared": 4, "orders": 3, "billing": 0, "inventory": 0, "notifications": 0} {
			s.Give(label, note.Draft{
				Kind: "metric.value", Summary: "Fan-in of " + module + ".", Subjects: []note.Subject{note.About("module", module)},
				Payload: kind.MetricValue{Metric: "module.fan_in", Scope: "module", Value: &fanIn},
			})
		}
	}
	s.Run(t, detectorReview{})
	return s
}

func TestThinLinesInAModuleWithReach(t *testing.T) {
	t.Parallel()
	s := reviewScene(t,
		reviewed(1, "2026-01-10T00:00:00Z", map[string]int{"orders": 400}, func(r *kind.ChangeReview) { r.Approvals, r.SelfMerge = 0, true }),
		reviewed(2, "2026-03-10T00:00:00Z", map[string]int{"orders": 300, "billing": 700}, nil),
		reviewed(3, "2026-05-10T00:00:00Z", map[string]int{"orders": 100}, func(r *kind.ChangeReview) { r.Thin, r.Approvals, r.ReviewComments = false, 2, 9 }),
		reviewed(4, "2026-06-10T00:00:00Z", map[string]int{"orders": 5000}, func(r *kind.ChangeReview) { r.Thin, r.Bot = false, true }), // neither way
		reviewed(5, "2024-12-10T00:00:00Z", map[string]int{"orders": 900}, nil),                                                         // before t0 and more than a year before head
		reviewed(6, "2026-06-10T00:00:00Z", map[string]int{"inventory": 900}, nil),                                                      // thin, but nothing depends on inventory
	)
	// billing has 700 thin lines too, but is below the reach cut, like inventory
	found := s.Findings(t, "head", "")
	n := found["thin_review:orders"]
	if len(found) != 1 || n.Note == nil {
		t.Fatalf("got %v", keys(found))
	}
	p := n.Payload
	want := kind.ThinReviewMeasures{
		ThinLines: 700, AddedLines: 800, ThinShare: 0.875, ThinPullRequests: 2, WithoutApproval: 1, SelfMerged: 1, FanIn: 3, FanInRank: 2,
		Modules: 5, ReachPercentile: 0.75, WindowFrom: "2025-10-05T10:00:00Z", WindowTo: "2026-10-05T10:00:00Z",
	}
	if got := scenetest.Decode[kind.ThinReviewMeasures](t, p.Measures); got != want {
		t.Errorf("got the measures %+v", got)
	}
	for _, text := range []struct{ name, got, want string }{
		{"title", p.Title, "orders took 700 lines through 2 thinly reviewed pull requests"},
		{"impact", p.Impact, "700 lines that at most one person approved and that drew no inline review comment landed in orders, which 3 of the 4 " +
			"other modules depend on. A mistake in them can reach those 3 modules, and the review record shows next to no discussion of them."},
		{"action", p.Action, "Read the largest of these pull requests after the fact, starting with #1 (400 lines added to orders), or require a " +
			"second approval for changes to orders."},
	} {
		if text.got != text.want {
			t.Errorf("%s: got  %q\nwant %q", text.name, text.got, text.want)
		}
	}
	for _, part := range []string{
		p.Title + " in the 365 days up to 2026-10-05. That is 88% of the 800 lines added", "ranks 2 of 5 modules by fan-in", "1 was merged by the author",
	} {
		if !strings.Contains(n.Summary, part) {
			t.Errorf("%q is not in %q", part, n.Summary)
		}
	}
	if diff := cmp.Diff([]kind.Location{
		{Path: orderService, Start: 1, End: 30, Role: "took 680 of these lines"}, {Path: orderExport, Start: 1, End: 30, Role: "took 20 of these lines"},
	}, p.Locations); diff != "" {
		t.Errorf("locations (- want, + got):\n%s", diff)
	}
	if n.Subjects[0] != note.About("module", "orders") { // rank.score reads module reach and activity
		t.Errorf("got the subjects %v", n.Subjects)
	}
	wantEvidence := []scenetest.Target{{Kind: "change.review", Selector: "pr:1"}, {Kind: "change.review", Selector: "pr:2"}, {Kind: "metric.value", Selector: "orders"}}
	if got := s.Targets(t, n.ID, note.Evidence); !slices.Equal(got, wantEvidence) {
		t.Errorf("got the evidence %v", got)
	}
	if got := scenetest.Decode[kind.ThinReviewDetails](t, p.Details).PullRequests; !slices.Equal(got, []int{1, 2}) {
		t.Errorf("got the pull requests %v", got)
	}

	// each snapshot counts its own window: only #5 lies in the year before t0
	early := s.Findings(t, "t0", "")["thin_review:orders"]
	if early.Note == nil {
		t.Fatal("nothing is found at t0")
	}
	if got := scenetest.Decode[kind.ThinReviewMeasures](t, early.Payload.Measures); got.ThinLines != 900 || got.WindowTo != "2025-02-10T10:00:00Z" {
		t.Errorf("got the measures %+v at t0", got)
	}
}

func TestALowShareOrASmallAmountDoesNotFire(t *testing.T) {
	t.Parallel()
	s := reviewScene(t,
		reviewed(1, "2026-01-10T00:00:00Z", map[string]int{"orders": 600}, nil),
		reviewed(2, "2026-02-10T00:00:00Z", map[string]int{"orders": 900}, func(r *kind.ChangeReview) { r.Thin, r.Approvals, r.ReviewComments = false, 2, 20 }),
		reviewed(3, "2026-03-10T00:00:00Z", map[string]int{"shared": 50}, nil), // every line is thin, but there are 50 only
	)
	if got := s.Notes[kind.FindingCandidate](t, "", "finding.candidate"); len(got) != 0 {
		t.Errorf("got %v", got)
	}
	if !s.Said("head: 3 pull requests with a review record in the window, no findings") {
		t.Errorf("the log says %q", s.Lines)
	}
}

func TestTheExampleFindsTheOrdersModule(t *testing.T) {
	t.Parallel()
	s := scenetest.New(t)
	s.GiveRecorded(t, "change.review", "metric.value", "repo.snapshot")
	s.Run(t, detectorReview{}, rankScore{}, evidenceSpans{})
	found := s.Notes[kind.FindingCandidate](t, "", "finding.candidate")
	if len(found) != 1 || found[0].FindingKey != "thin_review:orders" || found[0].Frame != s.Frame(t, "head").Key {
		t.Fatalf("got %v", found)
	}
	if got := scenetest.Decode[kind.ThinReviewDetails](t, found[0].Payload.Details).PullRequests; !slices.Equal(got, []int{17, 16, 15, 14}) {
		t.Errorf("got the pull requests %v", got)
	}
	ranked := s.Notes[kind.FindingRanked](t, "head", "finding.ranked")[0].Payload
	if want := (kind.RankBasis{Reach: "module.fan_in", Activity: "module.churn_12m"}); ranked.Basis != want || len(ranked.Missing) != 0 {
		t.Errorf("got the basis %+v, missing %v", ranked.Basis, ranked.Missing)
	}
	var paths []string
	for _, span := range s.Related(t, found[0].ID, note.Evidence) {
		if span.Kind == "code.span" {
			paths = append(paths, span.Refs("file")...)
		}
	}
	slices.Sort(paths)
	if !slices.Equal(paths, []string{orderExport, orderService}) {
		t.Errorf("got the spans of %v", paths)
	}
}

func TestTheTextsOfAThinReview(t *testing.T) {
	t.Parallel()
	pull := func(number, lines int) thinReview {
		review := thinReview{lines: lines}
		review.note.Payload.PRNumber = number
		return review
	}
	for name, tt := range map[string]struct {
		pile           thinPile
		impact, action string
	}{
		"nobody depends on it": {
			thinPile{module: "shop", lines: 1200, comments: 1, modules: 3, reviews: []thinReview{pull(7, 1200)}},
			"1,200 lines that nobody approved and that drew 1 inline review comment in all landed in shop, which no other module depends on yet. " +
				"A mistake in them stays in that module for now, and the review record shows next to no discussion of them.",
			"Read pull request #7 after the fact (1,200 lines added to shop), or require an approval for changes to shop.",
		},
		"the only other module": {
			thinPile{module: "shop", lines: 90, modules: 2, fanIn: 1, maxApprovals: 2, reviews: []thinReview{pull(7, 60), pull(8, 30)}},
			"90 lines that at most 2 people approved and that drew no inline review comment landed in shop, which the only other module depends on. " +
				"A mistake in them can reach that module, and the review record shows next to no discussion of them.",
			"Read the largest of these pull requests after the fact, starting with #7 (60 lines added to shop), or require at least 3 approvals for " +
				"changes to shop.",
		},
		"one of several": {
			thinPile{module: "shop", lines: 90, modules: 4, fanIn: 1, maxApprovals: 1, reviews: []thinReview{pull(7, 90)}},
			"90 lines that at most one person approved and that drew no inline review comment landed in shop, which 1 of the 3 other modules depends " +
				"on. A mistake in them can reach that module, and the review record shows next to no discussion of them.",
			"Read pull request #7 after the fact (90 lines added to shop), or require a second approval for changes to shop.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := tt.pile.impact(); got != tt.impact {
				t.Errorf("got  %q\nwant %q", got, tt.impact)
			}
			if got := tt.pile.action(); got != tt.action {
				t.Errorf("got  %q\nwant %q", got, tt.action)
			}
		})
	}
}
