package facts

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	gocmp "github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// about accepts the last digits of a share, which depend on the order of the two divisions.
var about = cmpopts.EquateApprox(1e-12, 0)

// giveStructure puts the repo metrics of the shop repository on a snapshot.
func giveStructure(bench *thinkertest.Bench, labels ...string) {
	for _, label := range labels {
		values := map[string]float64{
			"repo.files": 17, "repo.loc": 413, "repo.modules": 8, "repo.module_edges": 7, "repo.cross_module_refs": 11, "repo.cycle_count": 0,
		}
		if label == "head" {
			values["repo.files"], values["repo.module_edges"], values["repo.cross_module_refs"], values["repo.cycle_count"] = 19, 8, 13, 1
		}
		for _, name := range cohortMetrics {
			bench.Give(label, repoMetric(name, values[name]))
		}
	}
}

// giveHotspots makes OrderService and InvoiceService the two hotspot files of head.
func giveHotspots(bench *thinkertest.Bench) {
	const java = "server/src/main/java/com/example/shop/"
	rows := map[string]float64{
		java + "orders/service/OrderService.java": 1, java + "billing/service/InvoiceService.java": 0.95, "tax": 0.8, "export": 0.8,
	}
	for i := range 15 {
		rows[fmt.Sprintf("other%d", i)] = 0.1
	}
	bench.Give("head", note.Draft{
		Kind: "metric.value", Summary: "Hotspots", Subjects: aboutShop(), Attachment: kind.MetricRows{Rows: rows},
		Payload: kind.MetricValue{Metric: "file.hotspot", Scope: "file_table", Value: new(19.0)},
	})
}

func reportOf(t *testing.T, bench *thinkertest.Bench, thinkers ...thinker.Thinker) thinker.Note[kind.CohortReport] {
	t.Helper()
	runAll(t, bench, append(thinkers, cohortAI{})...)
	return only[kind.CohortReport](t, bench, "cohort.report")
}

func TestCohortsOfTheShop(t *testing.T) {
	t.Parallel()
	scanner := kind.New[kind.FindingCandidate]()
	scanner.Detector, scanner.Category, scanner.Title = kind.DetectorScanner, kind.CategorySecurity, "No scan"
	scanner.AnalysisStatus = kind.NotAnalysed
	var ids []string
	for _, reversed := range []bool{false, true} {
		bench := newBench(t)
		giveStructure(bench, "t0", "head")
		giveHotspots(bench)
		bench.Give("repo", recorded(t, "git.commit", "change", "change.ai_signal")...)
		untested := []note.Draft{findingNote(kind.DetectorUntestedHotspot, 0, 1)}
		thinkers := []thinker.Thinker{
			finishes("detector.untested", note.SnapshotFrame, "finding.candidate", map[string][]note.Draft{"t0": untested, "head": untested}),
			finishes("import.scan", note.SnapshotFrame, "finding.candidate", map[string][]note.Draft{
				"head": {{Kind: "finding.candidate", Summary: "No scan", Subjects: aboutShop(), Payload: scanner, FindingKey: "scanner:none"}},
			}),
		}
		if reversed {
			slices.Reverse(thinkers)
		}
		n := reportOf(t, bench, thinkers...)
		ids = append(ids, n.ID)
		if !reversed {
			checkShopReport(t, bench, n)
		}
	}
	if ids[0] != ids[1] {
		t.Errorf("got the notes %v, want the same one twice", ids)
	}
}

func checkShopReport(t *testing.T, bench *thinkertest.Bench, n thinker.Note[kind.CohortReport]) {
	t.Helper()
	const month = 365.2425 / 12
	got := n.Payload
	if got.Cutoff != "2025-03-01" || got.WindowFrom != "2024-01-01" || got.WindowTo != headDate {
		t.Errorf("got the window %s, %s, %s", got.WindowFrom, got.Cutoff, got.WindowTo)
	}
	for _, tt := range []struct {
		name   string
		period *kind.CohortPeriod
		want   kind.CohortPeriod
	}{
		{"before", got.Periods.Before, kind.CohortPeriod{
			Changes: 8, ChangesPerMonth: new(8 * month / 425), ShareMultiModule: new(5.0 / 8),
			Metrics: map[string]*float64{
				"repo.files": new(17.0), "repo.loc": new(413.0), "repo.modules": new(8.0), "repo.module_edges": new(7.0),
				"repo.cross_module_refs": new(11.0), "repo.cycle_count": new(0.0),
			},
			DetectorsNotAnalysed: []string{},
		}},
		{"after", got.Periods.After, kind.CohortPeriod{
			Changes: 13, ChangesPerMonth: new(13 * month / (583 + 10.0/24)), ShareMultiModule: new(9.0 / 13),
			Metrics: map[string]*float64{
				"repo.files": new(19.0), "repo.loc": new(413.0), "repo.modules": new(8.0), "repo.module_edges": new(8.0),
				"repo.cross_module_refs": new(13.0), "repo.cycle_count": new(1.0),
			},
			DetectorsNotAnalysed: []string{"scanner"},
		}},
	} {
		tt.want.MedianFilesPerChange, tt.want.DetectorsAnalysed = new(3.0), []string{"untested_hotspot"}
		tt.want.FindingsByDetector = map[string]*int{"untested_hotspot": new(1), "scanner": nil}
		tt.want.Per1000Files = make(map[string]*float64)
		for name, value := range tt.want.Metrics {
			tt.want.Per1000Files[name] = new(*value * 1000 / *tt.want.Metrics["repo.files"])
		}
		if diff := gocmp.Diff(&tt.want, tt.period, about); diff != "" {
			t.Errorf("%s:\n%s", tt.name, diff)
		}
	}
	want := kind.Cohorts{ // no review notes: no review groups
		Marked: &kind.Cohort{
			N: 4, Share: new(4.0 / 13), MedianFilesPerChange: new(3.0), ShareMultiModule: new(1.0), ShareHotspot: new(3.0 / 4),
			ReworkShare: new(0.0), ReworkEligible: 4, FirstChange: new("2025-06-16T10:00:00Z"), LastChange: new("2026-07-06T10:00:00Z"),
		},
		Unmarked: &kind.Cohort{
			N: 9, Share: new(9.0 / 13), MedianFilesPerChange: new(3.0), ShareMultiModule: new(5.0 / 9), ShareHotspot: new(6.0 / 9),
			ReworkShare: new(0.0), ReworkEligible: 8, FirstChange: new("2025-04-07T10:00:00Z"), LastChange: new("2026-10-05T10:00:00Z"),
		},
		UnmarkedSamePeriod: &kind.Cohort{
			N: 4, Share: new(4.0 / 13), MedianFilesPerChange: new(3.0), ShareMultiModule: new(1.0), ShareHotspot: new(1.0),
			ReworkShare: new(0.0), ReworkEligible: 4, FirstChange: new("2025-08-04T10:00:00Z"), LastChange: new("2026-06-01T10:00:00Z"),
		},
	}
	if diff := gocmp.Diff(want, got.Cohorts, about); diff != "" {
		t.Error(diff)
	}
	if want := "After the cutoff, 4 changes had a visible AI marker and 9 had no visible marker."; n.Summary != want || got.Review != nil {
		t.Errorf("got %q and the review part %v", n.Summary, got.Review)
	}
	if text := strings.Join(got.Caveats, "\n"); len(got.Caveats) != 8 || !strings.Contains(text, "not adjusted for time") ||
		!strings.Contains(text, "fewer than 30") {
		t.Errorf("got the caveats\n%s", text)
	}
	sources := sourcesOf(t, bench, n.ID)
	for _, source := range sources {
		if source.Kind != "metric.value" || !strings.HasPrefix(source.Summary, "Shop repo.") {
			t.Errorf("got the source %s %q", source.Kind, source.Summary)
		}
	}
	if len(sources) != 12 {
		t.Errorf("got %d sources, want the 6 metrics of both snapshots", len(sources))
	}
}

func TestReviewCohortsAndQuarters(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveStructure(bench, "t0", "head")
	giveHotspots(bench)
	bench.Give("repo", recorded(t, "git.commit", "change", "change.review")...)
	n := reportOf(t, bench)
	groups, review := n.Payload.Cohorts, n.Payload.Review
	thin := &kind.Cohort{
		N: 5, Base: new(12), Share: new(5.0 / 12), MedianFilesPerChange: new(3.0), ShareMultiModule: new(1.0), ShareHotspot: new(1.0),
		ReworkShare: new(0.0), ReworkEligible: 5, FirstChange: new("2025-06-16T10:00:00Z"), LastChange: new("2026-04-06T10:00:00Z"),
	}
	if diff := gocmp.Diff(thin, groups.ThinReview, about); diff != "" {
		t.Error(diff)
	}
	if r := groups.Reviewed; r.N != 7 || *r.Base != 12 || *r.FirstChange != "2025-04-07T10:00:00Z" || *r.LastChange != headDate {
		t.Errorf("got %+v", r)
	}
	if groups.Marked.N+groups.Unmarked.N != 13 {
		t.Errorf("the marker groups hold %d and %d changes, want 13", groups.Marked.N, groups.Unmarked.N)
	}
	// #20 is not in the cache: it has no record and is in neither review group
	if diff := gocmp.Diff(kind.CohortReviewCoverage{
		Changes: 13, PullRequestChanges: 13, WithRecord: 12, Base: 12, ShareWithRecord: new(12.0 / 13),
	}, review.Coverage, about); diff != "" {
		t.Error(diff)
	}
	if want := (kind.ThinReviewRule{MinLines: 20, MaxApprovals: 1, MaxCommentsPer100Lines: 0.25}); review.Rule != want {
		t.Errorf("got %+v, want %+v", review.Rule, want)
	}
	quarters := make(map[string]kind.ReviewQuarter)
	for _, q := range review.Quarters {
		quarters[q.Quarter] = q
	}
	if first, last := review.Quarters[0].Quarter, review.Quarters[len(review.Quarters)-1].Quarter; first != "2024-Q1" || last != "2026-Q4" ||
		len(quarters) != 12 {
		t.Errorf("got %d quarters from %s to %s", len(quarters), first, last)
	}
	if diff := gocmp.Diff(kind.ReviewQuarter{
		Quarter: "2025-Q2", From: "2025-04-01T00:00:00Z", To: "2025-07-01T00:00:00Z", Changes: 3, WithRecord: 3, MergedPullRequests: 3,
		ChangedLines: 75, ReviewComments: 9, ReviewCommentsPer100Lines: new(12.0), MedianMinutesToMerge: new(90.0), ShareThin: new(1.0 / 3),
		ShareSelfMerged: new(0.0), ShareWithoutApproval: new(0.0),
	}, quarters["2025-Q2"], about); diff != "" {
		t.Error(diff)
	}
	if q := quarters["2026-Q3"]; q.Changes != 3 || q.WithRecord != 2 || q.ChangedLines != 211 || *q.ShareSelfMerged != 0.5 {
		t.Errorf("got %+v", q)
	}
	if q := quarters["2026-Q4"]; !q.Partial || q.To != headDate || q.MergedPullRequests != 1 {
		t.Errorf("got %+v", q)
	}
	if q := quarters["2024-Q1"]; q.MergedPullRequests != 0 || q.ShareThin != nil {
		t.Errorf("got %+v", q)
	}
	text := strings.Join(n.Payload.Caveats, "\n")
	for _, want := range []string{
		"Review measures describe the review activity GitHub recorded, not what caused it and not its quality.",
		"Inline review comments are not the only form of review",
		"at least 20 changed lines, at most 1 approval and at most 0.25 inline review comments",
		"12 of the 13 changes after the cutoff have a review record.",
		"The last quarter ends at the later snapshot and is partial.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the caveats lack %q", want)
		}
	}
	if !strings.HasSuffix(n.Summary, " 5 of the 12 changes with a review record were thinly reviewed.") {
		t.Errorf("got %q", n.Summary)
	}
}

func TestDetectorCoverageChangesWhenTheWriterFinishes(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveStructure(bench, "t0", "head")
	fail := true
	detector := thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "test.detector", Type: thinker.Deterministic, Level: 2, Frame: note.SnapshotFrame, Consumes: thinker.Needs("persona"),
			Produces: []string{"finding.candidate"},
		},
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			if rc.Frame.Label == "head" {
				if fail {
					return errors.New("missing ownership")
				}
				return nil
			}
			draft := findingNote(kind.DetectorKnowledgeIsland, 0, 0)
			draft.ValidFrom = rc.Frame.Date
			_, err := rc.Emit(draft)
			return err
		},
	}.Thinker()

	report := bench.Run(t, detector, cohortAI{})
	failed := slices.DeleteFunc(report.Lines, func(line runner.Line) bool { return line.Status == board.Done })
	if len(failed) != 1 || failed[0].Thinker != "test.detector" || failed[0].Frame != "head" {
		t.Fatalf("got the failed runs %+v", failed)
	}
	periods := only[kind.CohortReport](t, bench, "cohort.report").Payload.Periods
	if diff := gocmp.Diff(map[string]*int{"knowledge_island": new(1)}, periods.Before.FindingsByDetector); diff != "" {
		t.Error(diff)
	}
	if diff := gocmp.Diff(map[string]*int{"knowledge_island": nil}, periods.After.FindingsByDetector); diff != "" {
		t.Error(diff)
	}
	if len(periods.After.DetectorsAnalysed) != 0 || len(periods.After.DetectorsNotAnalysed) != 0 {
		t.Errorf("got %+v", periods.After)
	}

	fail = false
	after := reportOf(t, bench, detector).Payload.Periods.After
	if diff := gocmp.Diff(map[string]*int{"knowledge_island": new(0)}, after.FindingsByDetector); diff != "" {
		t.Error(diff)
	}
	if !slices.Equal(after.DetectorsAnalysed, []string{"knowledge_island"}) || len(after.DetectorsNotAnalysed) != 0 {
		t.Errorf("got %+v", after)
	}
}

// scheduled gives commits of the shop repository new pull requests at some dates.
func scheduled(t *testing.T, first int, commits []int, dates ...string) []note.Draft {
	t.Helper()
	notes := recorded(t, "git.commit")
	slices.SortFunc(notes, func(a, b note.Draft) int { return strings.Compare(a.ValidFrom, b.ValidFrom) })
	drafts := slices.Clone(notes)
	for i, date := range dates {
		drafts = append(drafts, moduleChange(first+i, date, kind.Change{Commits: []string{notes[commits[i]].Locator.Commit}}))
	}
	return drafts
}

func TestPullLinkAndReworkAtTheCutoffAndFourteenDays(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveStructure(bench, "t0", "head")
	bench.Give("repo", scheduled(t, 500, []int{1, 2, 3, 4, 5, 6, 1}, "2025-02-28", "2025-03-01T00:00:00Z", "2025-02-28T19:00:00-05:00",
		"2025-03-15", "2025-03-30", "2025-03-30", "2026-11-01")...)
	bench.Give("repo", marker("pr:501", "copilot", "2025-03-01T00:00:00Z"))
	got := reportOf(t, bench).Payload
	if got.Periods.Before.Changes != 1 || got.Periods.After.Changes != 5 {
		t.Errorf("got %d changes before and %d after, want 1 and 5", got.Periods.Before.Changes, got.Periods.After.Changes)
	}
	marked, unmarked := got.Cohorts.Marked, got.Cohorts.Unmarked
	if marked.N != 1 || *marked.ReworkShare != 1 || marked.ShareHotspot != nil {
		t.Errorf("got %+v", marked)
	}
	if unmarked.N != 4 || *unmarked.ReworkShare != 0.25 {
		t.Errorf("got %+v with rework %v", unmarked, *unmarked.ReworkShare)
	}
}

func TestASnapshotWithoutMetrics(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	var log []string
	bench.Say = func(line string) { log = append(log, line) }
	giveStructure(bench, "head")
	bench.Give("repo", recorded(t, "git.commit", "change")...)
	n := reportOf(t, bench)
	before, after := n.Payload.Periods.Before, n.Payload.Periods.After
	for name, value := range before.Metrics {
		if value != nil || before.Per1000Files[name] != nil {
			t.Errorf("%s: got %v", name, value)
		}
	}
	if before.Changes != 8 || len(before.Metrics) != 6 || *after.Metrics["repo.files"] != 19 {
		t.Errorf("got %+v and %+v", before, after)
	}
	if !slices.Contains(n.Payload.Caveats, "The snapshot t0 has no repo metrics, so its period states none.") {
		t.Errorf("got the caveats %v", n.Payload.Caveats)
	}
	if !slices.ContainsFunc(log, func(line string) bool {
		return strings.Contains(line, "cohort.ai:") && strings.Contains(line, "the snapshot t0 has no repo metrics")
	}) {
		t.Errorf("the log does not name the snapshot: %v", log)
	}
	if got := len(sourcesOf(t, bench, n.ID)); got != 6 {
		t.Errorf("got %d sources, want the metrics of head only", got)
	}
}

func TestEmptyGroupsStillReport(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveStructure(bench, "t0", "head")
	got := reportOf(t, bench).Payload
	if rate := got.Periods.After.ChangesPerMonth; rate == nil || *rate != 0 {
		t.Errorf("got %v changes per month, want 0", rate)
	}
	if diff := gocmp.Diff(kind.Cohorts{Marked: &kind.Cohort{}, Unmarked: &kind.Cohort{}}, got.Cohorts); diff != "" {
		t.Error(diff)
	}
}

func TestARecentChangeCanReworkAnEligibleOne(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveStructure(bench, "t0", "head")
	bench.Give("repo", scheduled(t, 700, []int{0, 0}, "2026-09-21T10:00:00Z", headDate)...)
	if got := reportOf(t, bench).Payload.Cohorts.Unmarked; got.N != 2 || got.ReworkEligible != 1 || *got.ReworkShare != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestOnlyThePairThatSpansTheCutoffReports(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	var log []string
	bench.Say = func(line string) { log = append(log, line) }
	bench.Repo.Snapshots = append(slices.Clone(bench.Repo.Snapshots), config.Snapshot{Label: "recent", Before: "2026-10-01"})
	bench.Repo.Compare = [][]string{{"t0", "head"}, {"recent", "head"}}
	giveStructure(bench, "t0", "recent", "head")
	n := reportOf(t, bench)
	frames := thinkertest.Frames(t, "shop")
	if pair := frames[slices.IndexFunc(frames, func(f note.Frame) bool { return f.Label == "t0..head" })]; n.Frame != pair.Key {
		t.Errorf("got the frame %s, want %s", n.Frame, pair.Key)
	}
	if !slices.ContainsFunc(log, func(line string) bool {
		return strings.Contains(line, "recent..head: snapshots do not span the cutoff, no report")
	}) {
		t.Errorf("the log does not name the other pair: %v", log)
	}
}

func TestADetectorWithoutAnyFindingCountsAsChecked(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveStructure(bench, "t0", "head")
	periods := reportOf(t, bench, finishes("detector.duplicates", note.SnapshotFrame, "finding.candidate", nil)).Payload.Periods
	for _, period := range []*kind.CohortPeriod{periods.Before, periods.After} {
		if diff := gocmp.Diff(map[string]*int{"duplicates": new(0)}, period.FindingsByDetector); diff != "" {
			t.Error(diff)
		}
		if !slices.Equal(period.DetectorsAnalysed, []string{"duplicates"}) {
			t.Errorf("got %v", period.DetectorsAnalysed)
		}
	}
}

// Changes merged at the same moment do not rework each other, a later one within 14 days does.
func TestReworkedChanges(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	change := func(id string, days int) datedChange {
		return datedChange{Change: kind.Change{ChangeID: id}, at: start.AddDate(0, 0, days)}
	}
	got := reworkedChanges(
		[]datedChange{change("a", 0), change("b", 0), change("c", 14), change("d", 29)},
		map[string][]string{"a": {"x", "y"}, "b": {"x"}, "c": {"y"}, "d": {"y"}})
	if want := map[string]bool{"a": true, "b": false, "c": false, "d": false}; !gocmp.Equal(want, got) {
		t.Errorf("got %v, want %v", got, want)
	}
}
