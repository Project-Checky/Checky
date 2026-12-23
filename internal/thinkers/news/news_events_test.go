package news

import (
	"fmt"
	"slices"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// The date of a signal is the merge date for a merged pull request, so it does not count.
func TestAnAIMarkerCountsOnTheDayThePullRequestWasOpened(t *testing.T) {
	t.Parallel()
	bench := oneDay(t)
	giveMerges(bench, merge{number: 1, at: "2026-10-05T11:00:00Z"})
	givePulls(bench, pull(301, "2026-10-05T12:00:00Z", ""), // opened in the window, marked
		pull(302, "2026-10-01T09:00:00Z", "2026-10-06T09:00:00Z"), // marked, but opened before it
		pull(303, "2026-10-06T08:00:00Z", ""))                     // opened in the window, no marker
	giveMarker(bench, 301, "claude", "2026-10-09T00:00:00Z")
	giveMarker(bench, 302, "copilot", "2026-10-06T09:00:00Z")
	p := newsOf(t, bench)
	if w := p.Window; w.EventsFrom != headDate || w.EventsTo != nextDate || w.Days != 1 {
		t.Errorf("got the window %+v", w)
	}
	figure := figureOf(t, p, "ai_marker_prs")
	if share(figure.Value, figure.Of) != [2]float64{1, 2} || figure.Usual != nil || figure.State != "none" {
		t.Errorf("got %+v", figure) // four days of pull requests are no history
	}
	if want := "1 of 2 pull requests opened since 5 Oct 2026 carries an AI marker"; figure.Hint != want {
		t.Errorf("got %q, want %q", figure.Hint, want)
	}
	marked := slices.DeleteFunc(slices.Clone(figure.Series), func(v kind.DayValue) bool { return v.Value == 0 })
	if want := []kind.DayValue{{Date: "2026-10-01", Value: 1}, {Date: "2026-10-05", Value: 1}}; !slices.Equal(marked, want) {
		t.Errorf("got the days %v, want %v", marked, want)
	}
	c := oneCandidate(t, p, kind.NewsAIMarker)
	if c.Tier != 3 || !slices.Equal(c.Roles, []string{"cto"}) || c.Unusual || c.Entries[0].Date != "2026-10-05T12:00:00Z" {
		t.Errorf("got %+v", c)
	}
	same(t, "entries", said(c.Entries), []string{"pr:301: AI marker: claude"})
	same(t, "facts", c.Facts, []string{figure.Hint, "1 author opened the marked pull request", "0 of the 1 marked pull request is merged"})
}

func TestACountOfOneTakesTheSingular(t *testing.T) {
	t.Parallel()
	bench := oneDay(t)
	giveMerges(bench, merge{number: 301, at: "2026-10-05T13:00:00Z"})
	givePulls(bench, judged(pull(301, "2026-10-05T12:00:00Z", "2026-10-05T13:00:00Z"), false))
	giveIssue(bench, 9, "2026-10-05T14:00:00Z")
	giveMarker(bench, 301, "claude", "2026-10-05T13:00:00Z")
	giveDraft(bench, "d-1", "Split billing", "2026-10-01", new(0.5))
	giveRule(bench, "prev", "api", kind.RuleCheck{}, [2]string{"inventory", "shared"})
	giveRule(bench, "head", "api", kind.RuleCheck{}, [2]string{"inventory", "shared"}, [2]string{"orders", "billing"})
	p := newsOf(t, bench)
	var figures, units []string
	for _, f := range p.Figures {
		figures = append(figures, fmt.Sprintf("%s %v %s: %s", f.ID, share(f.Value, f.Of), f.Unit, f.Hint))
	}
	same(t, "figures", figures, []string{
		"rule_breaks [1 -1] rule break: 1 rule checked",
		"merged_changes [1 -1] change: 1 change merged since 5 Oct 2026",
		"bug_reports [1 -1] issue: 1 issue with the label bug opened since 5 Oct 2026",
		"ai_marker_prs [1 1] pull request: 1 of 1 pull request opened since 5 Oct 2026 carries an AI marker",
		"unapproved_merges [1 1] pull request: 1 of 1 pull request merged since 5 Oct 2026 had no approval before the merge",
	})
	for _, c := range p.Candidates {
		units = append(units, c.Type+" "+c.Unit)
	}
	same(t, "units", units, []string{
		"rule-break rule break", "ai-marker pull request", "bug-reports issue", "review pull request", "decision draft",
	})
	broken := oneCandidate(t, p, kind.NewsRuleBreak)
	if broken.Title != "1 new rule break since 5 Oct 2026" {
		t.Errorf("got %q", broken.Title)
	}
	same(t, "rule breaks", said(broken.Entries), []string{"rule:api: orders uses billing against the rule api with 1 import"})
	same(t, "markers", oneCandidate(t, p, kind.NewsAIMarker).Facts[1:],
		[]string{"1 author opened the marked pull request", "1 of the 1 marked pull request is merged"})
	if title := oneCandidate(t, p, kind.NewsDecision).Title; title != "1 decision was derived from the changes and is not confirmed" {
		t.Errorf("got %q", title)
	}
	same(t, "known", p.Known, []string{"1 import breaks the rule api; it is not new"})
	same(t, "compared", p.Coverage.Compared, []string{"1 merged change", "1 rule"})
}

func TestAnUnusualShareOfMarkersNeedsThreeAuthors(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		marked []int // three of eight
		state  string
	}{
		{"by a, b and c", []int{400, 402, 404}, "watch"}, {"by a and b only", []int{400, 401, 402}, "same"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			bench := oneDay(t)
			giveMerges(bench, merge{number: 1, at: "2026-10-05T11:00:00Z"})
			for d := 1; d <= 30; d++ { // one a day, none marked
				givePulls(bench, pull(100+d, daysBefore(t, headDate, d), ""))
			}
			for i, author := range []string{"a", "a", "b", "b", "c", "c", "d", "d"} {
				givePulls(bench, by(pull(400+i, "2026-10-05T12:00:00Z", ""), author))
			}
			for _, number := range tt.marked {
				giveMarker(bench, number, "claude", nextDate)
			}
			p := newsOf(t, bench)
			figure, c := figureOf(t, p, "ai_marker_prs"), oneCandidate(t, p, kind.NewsAIMarker)
			if share(figure.Value, figure.Of) != [2]float64{3, 8} || figure.State != tt.state || c.Unusual != (tt.state == "watch") {
				t.Errorf("got %+v and unusual %v", figure, c.Unusual)
			}
			if diff := gocmp.Diff(&kind.Usual{Of: new(30), Basis: "the 30 days before"}, figure.Usual); diff != "" {
				t.Error(diff)
			}
			if !slices.Contains(c.Facts, "In the 30 days before, 0 of 30 pull requests carried a marker") {
				t.Errorf("got the facts %q", c.Facts)
			}
		})
	}
}

func TestAnEventAfterTheLaterCommitCountsWithTheNextCommit(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveIssue(bench, 501, "2026-10-05T09:00:00Z", "Bug", "quiz") // an hour before the head commit
	giveIssue(bench, 502, "2026-10-04T08:00:00Z", "debugging")   // no bug label
	giveIssue(bench, 503, "2025-02-01T08:00:00Z")                // before the earlier commit
	giveIssue(bench, 504, "2026-10-07T08:00:00Z")                // two days after the head commit: not read
	giveMerges(bench, merge{number: 1, at: "2026-01-10T10:00:00Z"},
		// GitHub stamps the merge of the head commit a second after the date of that commit: it counts at the commit
		merge{number: 2, at: "2026-10-05T10:00:01Z", sha: git(t, bench.Repo, "rev-parse", "main")},
		merge{number: 3, at: "2026-10-06T10:00:00Z"}) // merged after the head commit: not read
	p := newsOf(t, bench)
	if w := p.Window; w.ToDate != headDate || w.EventsTo != headDate || w.Changes != 2 {
		t.Errorf("got the window %+v", w)
	}
	bugs, c := figureOf(t, p, "bug_reports"), oneCandidate(t, p, kind.NewsBugReports)
	today := kind.DayValue{Date: "2026-10-05", Value: 1}
	if *bugs.Value != 1 || bugs.Unit != "issue" || len(bugs.Series) != 14 || bugs.Series[13] != today {
		t.Errorf("got %+v", bugs)
	}
	if e := c.Entries; len(e) != 1 || e[0].Ref != "issue:501" || !slices.Equal(e[0].Labels, []string{"Bug", "quiz"}) || e[0].Date != "2026-10-05T09:00:00Z" {
		t.Errorf("got the entries %+v", e)
	}
	if !slices.Equal(c.Roles, []string{"cto", "engineer"}) || c.Title != "1 new bug report since 10 Feb 2025" {
		t.Errorf("got %q for %v", c.Title, c.Roles)
	}
	same(t, "facts", c.Facts, []string{"1 issue with the label bug opened since 10 Feb 2025"})
	if merged := figureOf(t, p, "merged_changes"); merged.Series[13] != today {
		t.Errorf("got the last day %+v", merged.Series[13])
	}

	// the hourly fetch brings one more issue, and no commit follows: the same note, so no briefing asks again
	first := only[kind.NewsFacts](t, bench, "news.facts").ID
	giveIssue(bench, 505, "2026-10-08T08:00:00Z")
	report := runAll(t, bench, newsFacts{})
	if len(report.Lines) != 1 {
		t.Errorf("news.facts ran %d times on the new input, want once", len(report.Lines))
	}
	if again := only[kind.NewsFacts](t, bench, "news.facts").ID; again != first {
		t.Errorf("got the note %s, want %s as before", again, first)
	}
}

func TestALargeChangeIsNamedWithItsSizeAndHotspots(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		small int
		large bool
	}{{"31 changes in 90 days", 30, true}, {"29 changes are no basis", 28, false}} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			bench := newBench(t)
			for i := range tt.small {
				giveMerges(bench, merge{number: 600 + i, at: daysBefore(t, headDate, 2+i)})
			}
			giveMerges(bench, merge{
				number: 900, at: "2026-10-01T10:00:00Z", files: 400, modules: []string{"billing", "orders"}, paths: []string{hotFile, "README.md"},
			})
			p := newsOf(t, bench, ranking("test.findings", map[string][]finding{"head": {{kind.DetectorHotspot, "OrderService", hotFile, 1}}}))
			if !tt.large {
				if found := candidatesOf(p, kind.NewsLargeChange); len(found) > 0 {
					t.Errorf("got %+v, want none", found)
				}
				return
			}
			c := oneCandidate(t, p, kind.NewsLargeChange)
			// one change is the unit of the Engineer: the CTO meets it through the merges without an approval (docs/adr/0333)
			if c.Tier != 2 || !c.Unusual || !slices.Equal(c.Roles, []string{"engineer"}) {
				t.Errorf("got %+v", c)
			}
			// the 99th percentile of 30 changes with 3 files and one with 400 lies between them
			if want := "1 merged change touched 281 file paths or more; 99 of 100 changes of the last 90 days touched fewer"; c.Title != want {
				t.Errorf("got %q, want %q", c.Title, want)
			}
			same(t, "facts", c.Facts, []string{
				"Pull request #900 changed 400 file paths in 2 modules; touched 1 of the 1 ranked hotspot file",
				"A renamed file counts as two file paths",
			})
			e := c.Entries[0]
			if len(c.Entries) != 1 || e.Ref != "pr:900" || *e.Files != 400 || !slices.Equal(e.Modules, []string{"billing", "orders"}) ||
				getMany(t, bench, *e.Note)[0].Kind != "change" {
				t.Errorf("got the entries %+v", c.Entries)
			}
			touched := oneCandidate(t, p, kind.NewsHotspotChange)
			if touched.Title != "1 of 31 merged changes touched a hotspot file" || share(touched.Value, touched.Of) != [2]float64{1, 31} {
				t.Errorf("got %+v", touched)
			}
			same(t, "hotspot entries", said(touched.Entries), []string{"pr:900: Touched 1 hotspot file: OrderService.java"})
			// the ranking is cut per detector: its size is named as what it is, never as the number of hotspots
			same(t, "hotspot facts", touched.Facts,
				[]string{"Hotspot files are the 1 file of a ranked hotspot finding", "1 change touched OrderService.java"})
			if found := candidatesOf(p, kind.NewsFindings); len(found) > 0 {
				t.Errorf("t0 has no ranking, so nothing is new, got %+v", found)
			}
		})
	}
}

// GitHub stamps a squash merge one second after the date of its commit.
func TestTheChangeThatIsTheEarlierCommitIsNotNew(t *testing.T) {
	t.Parallel()
	const stamped = "2026-10-05T10:00:01Z"
	first := judged(pull(1, "2026-10-01T09:00:00Z", stamped), false)
	second := judged(pull(2, "2026-10-05T11:00:00Z", "2026-10-05T12:00:00Z"), false)
	t.Run("the change holds the commit", func(t *testing.T) {
		t.Parallel()
		bench := oneDay(t)
		giveMerges(bench, merge{number: 1, at: stamped, modules: []string{"billing"}, sha: git(t, bench.Repo, "rev-parse", "main~1")},
			merge{number: 2, at: "2026-10-05T12:00:00Z"})
		givePulls(bench, first, second)
		giveLOC(bench, map[string]float64{"billing": 5, "orders": 7})
		p := newsOf(t, bench)
		merged, reviews := figureOf(t, p, "merged_changes"), figureOf(t, p, "unapproved_merges")
		if p.Window.EventsFrom != headDate || p.Window.Changes != 1 || *merged.Value != 1 || merged.Hint != "1 change merged since 5 Oct 2026" {
			t.Errorf("got %+v and %+v", p.Window, merged)
		}
		same(t, "compared", p.Coverage.Compared, []string{"1 merged change"})
		if want := []kind.LandedModule{
			{Module: "billing", LOC: 5, News: []string{}}, {Module: "orders", LOC: 7, Changes: 1, News: []string{}},
		}; !gocmp.Equal(want, p.Landed) {
			t.Errorf("got %+v, want %+v", p.Landed, want)
		}
		// its pull request was merged with it, before the window
		if share(reviews.Value, reviews.Of) != [2]float64{1, 1} || oneCandidate(t, p, kind.NewsReview).Entries[0].Ref != "pr:2" {
			t.Errorf("got %+v", reviews)
		}
	})
	t.Run("the pull request names it as its merge commit", func(t *testing.T) {
		t.Parallel()
		bench := oneDay(t)
		giveMerges(bench, merge{number: 1, at: stamped}, merge{number: 2, at: "2026-10-05T12:00:00Z"})
		first.MergeCommitSHA = new(git(t, bench.Repo, "rev-parse", "main~1"))
		givePulls(bench, first, second)
		p := newsOf(t, bench)
		if reviews := figureOf(t, p, "unapproved_merges"); p.Window.Changes != 1 || *reviews.Of != 1 {
			t.Errorf("got %d changes and %+v", p.Window.Changes, reviews)
		}
	})
}

func TestACommitWithMoreFilesThanItsNoteHoldsIsReadToTheEnd(t *testing.T) {
	t.Parallel()
	const late = java + "/orders/Late.java"
	bench := newBench(t)
	for i := range 30 {
		giveMerges(bench, merge{number: 600 + i, at: daysBefore(t, headDate, 2+i)})
	}
	// the note of the commit holds README.md, its attachment the two hotspot files
	giveMerges(bench, merge{number: 900, at: "2026-10-01T10:00:00Z", files: 400, paths: []string{"README.md"}, rest: []string{hotFile, late}})
	giveFileTables(bench, map[string][3]float64{hotFile: {0.9, 5, 3}, late: {0.8, 4, 2}, "README.md": {0.1, 1, 1}})
	p := newsOf(t, bench, ranking("test.findings", map[string][]finding{
		"head": {{kind.DetectorHotspot, "OrderService", hotFile, 1}, {kind.DetectorHotspot, "Late", late, 2}},
	}))
	if want := "Pull request #900 changed 400 file paths in 1 module; touched 2 of the 2 ranked hotspot files"; oneCandidate(t, p, kind.NewsLargeChange).Facts[0] != want {
		t.Errorf("got %q", oneCandidate(t, p, kind.NewsLargeChange).Facts)
	}
	same(t, "hotspots", said(oneCandidate(t, p, kind.NewsHotspotChange).Entries),
		[]string{"pr:900: Touched 2 hotspot files: Late.java and OrderService.java"})
	for _, f := range p.Files {
		if !f.Touched {
			t.Errorf("%s is not marked as touched", f.Path)
		}
	}
	if len(p.Files) != 3 {
		t.Errorf("got %d files, want 3", len(p.Files))
	}
}

// The commit of the newer snapshot is stored with no file: its files come from git, as in history.churn.
func TestACutCommitWithoutTheRestIsReadFromTheClone(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	head := git(t, bench.Repo, "rev-parse", "main")
	changed := git(t, bench.Repo, "show", "--format=", "--name-only", head)
	giveMerges(bench, merge{number: 1, at: headDate, sha: head, rest: []string{}})
	p := newsOf(t, bench, ranking("test.findings", map[string][]finding{"head": {{kind.DetectorHotspot, "first", changed, 1}}}))
	if got := oneCandidate(t, p, kind.NewsHotspotChange).Title; got != "1 of 1 merged change touched a hotspot file" {
		t.Errorf("got %q", got)
	}
}

func TestUsualNeedsHistory(t *testing.T) {
	t.Parallel()
	inside := func(t *testing.T) *thinkertest.Bench {
		t.Helper()
		bench := oneDay(t)
		for i := range 4 {
			giveMerges(bench, merge{number: 700 + i, at: "2026-10-05T12:00:00Z"})
		}
		for i := range 3 {
			giveIssue(bench, 800+i, "2026-10-06T09:00:00Z")
		}
		return bench
	}
	t.Run("short", func(t *testing.T) {
		t.Parallel()
		bench := inside(t)
		giveMerges(bench, merge{number: 1, at: daysBefore(t, headDate, 10)})
		giveIssue(bench, 2, daysBefore(t, headDate, 10))
		p := newsOf(t, bench)
		if merged := figureOf(t, p, "merged_changes"); *merged.Value != 4 || merged.Usual != nil || merged.State != "none" {
			t.Errorf("got %+v", merged)
		}
		if bugs := figureOf(t, p, "bug_reports"); bugs.Usual != nil || oneCandidate(t, p, kind.NewsBugReports).Unusual {
			t.Errorf("got %+v", bugs)
		}
	})
	t.Run("enough", func(t *testing.T) {
		t.Parallel()
		bench := inside(t)
		for d := 1; d <= 20; d++ { // one a day for 20 days
			giveMerges(bench, merge{number: 100 + d, at: daysBefore(t, headDate, d)})
		}
		for d := 2; d <= 30; d += 2 { // a bug every second day
			giveIssue(bench, 100+d, daysBefore(t, headDate, d))
		}
		p := newsOf(t, bench)
		// four on a usual day of one, and still never marked
		if merged := figureOf(t, p, "merged_changes"); merged.State != "same" || *merged.Usual != (kind.Usual{Value: 1, Basis: "median per day, 20 days before"}) {
			t.Errorf("got %+v", merged)
		}
		usual := kind.Usual{Value: 0.5, Basis: "median per day, 30 days before"}
		// three in the window, at most one on each of the 30 days before
		if bugs := figureOf(t, p, "bug_reports"); bugs.State != "watch" || *bugs.Usual != usual {
			t.Errorf("got %+v", bugs)
		}
		c := oneCandidate(t, p, kind.NewsBugReports)
		if !c.Unusual || *c.Usual != usual || c.Facts[1] != "0.5 issues a day is usual (median per day, 30 days before)" {
			t.Errorf("got %+v", c)
		}
	})
}

func TestMergesWithoutAnApproval(t *testing.T) {
	t.Parallel()
	t.Run("among the judged ones, the largest change first", func(t *testing.T) {
		t.Parallel()
		bench := newBench(t)
		const opened = "2026-01-01T10:00:00Z"
		givePulls(bench, judged(pull(41, opened, "2026-01-10T10:00:00Z"), false), judged(pull(42, opened, "2026-01-11T10:00:00Z"), false),
			judged(pull(43, opened, "2026-01-12T10:00:00Z"), true), pull(44, opened, "2026-01-13T10:00:00Z"), // not fetched for 44
			judged(pull(45, "2025-01-01T10:00:00Z", "2025-01-10T10:00:00Z"), false)) // before the window
		giveMerges(bench, merge{number: 41, at: "2026-01-10T10:00:00Z", files: 2}, merge{number: 42, at: "2026-01-11T10:00:00Z", files: 9})
		p := newsOf(t, bench)
		if f := figureOf(t, p, "unapproved_merges"); share(f.Value, f.Of) != [2]float64{2, 3} || f.Label != "Merged without an approval" {
			t.Errorf("got %+v", f)
		}
		c := oneCandidate(t, p, kind.NewsReview)
		if c.Tier != 3 || !slices.Equal(c.Roles, []string{"cto"}) || *c.Entries[0].Files != 9 {
			t.Errorf("got %+v", c)
		}
		same(t, "entries", said(c.Entries), []string{
			"pr:42: Merged without an approval; 9 file paths changed", "pr:41: Merged without an approval; 2 file paths changed",
		})
		same(t, "not covered", p.Coverage.NotCovered, []string{"production", "CI results"})
	})
	t.Run("the sentence names the days that were judged", func(t *testing.T) {
		t.Parallel()
		// the fetch reads approvals for the pull requests of the last 60 days only: the older ones have none
		bench := newBench(t)
		for i := range 5 {
			givePulls(bench, pull(50+i, "2025-06-01T10:00:00Z", fmt.Sprintf("2025-06-%dT10:00:00Z", 10+i)))
		}
		const opened = "2026-09-01T10:00:00Z"
		givePulls(bench, judged(pull(71, opened, "2026-09-12T10:00:00Z"), false), judged(pull(72, opened, "2026-09-20T10:00:00Z"), true),
			judged(pull(73, opened, "2026-10-01T10:00:00Z"), true))
		giveMerges(bench, merge{number: 1, at: "2026-01-10T10:00:00Z"})
		p := newsOf(t, bench)
		same(t, "facts", oneCandidate(t, p, kind.NewsReview).Facts,
			[]string{"1 of 3 pull requests merged since 12 Sep 2026 had no approval before the merge"})
	})
}

// The same input gives the same note on a second board, and a second round does nothing.
func TestNewsOfTheSameInput(t *testing.T) {
	t.Parallel()
	var ids []string
	var sources [][]*note.Note
	for range 2 {
		bench := newBench(t)
		giveMerges(bench, merge{number: 1, at: "2026-01-10T10:00:00Z"}, merge{number: 2, at: "2026-02-10T10:00:00Z"})
		givePulls(bench, judged(pull(2, "2026-02-01T10:00:00Z", "2026-02-10T10:00:00Z"), false))
		giveIssue(bench, 9, "2026-03-01T10:00:00Z")
		giveMarker(bench, 2, "claude", "2026-02-10T10:00:00Z")
		giveRule(bench, "t0", "api", kind.RuleCheck{}, [2]string{"billing", "orders"})
		giveRule(bench, "head", "api", kind.RuleCheck{}, [2]string{"orders", "billing"})
		runAll(t, bench, newsFacts{})
		n := only[kind.NewsFacts](t, bench, "news.facts")
		ids, sources = append(ids, n.ID), append(sources, related(t, bench, n.ID, note.DerivedFrom))
		if again := runAll(t, bench, newsFacts{}); len(again.Lines) > 0 {
			t.Errorf("a second round ran %+v", again.Lines)
		}
	}
	same := func(a, b *note.Note) bool { return a.ID == b.ID }
	if ids[0] != ids[1] || !slices.EqualFunc(sources[0], sources[1], same) {
		t.Errorf("got the notes %v with %d and %d sources", ids, len(sources[0]), len(sources[1]))
	}
}

func TestOnlyAKeyPairThatEndsAtTheNewestSnapshotGetsNews(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	bench.Repo.Snapshots = slices.Insert(slices.Clone(bench.Repo.Snapshots), 1, bench.Repo.Snapshots[0])
	bench.Repo.Snapshots[1].Label, bench.Repo.Snapshots[1].Before = "mid", "2026-01-01"
	bench.Repo.Compare = [][]string{{"t0", "head"}, {"t0", "mid"}, {"mid", "head"}}
	giveMerges(bench, merge{number: 1, at: "2026-01-10T10:00:00Z"})
	report := runAll(t, bench, newsFacts{})
	slices.SortFunc(report.Lines, func(a, b runner.Line) int { return slices.Compare([]string{a.Frame}, []string{b.Frame}) })
	var lines []string
	for _, line := range report.Lines {
		lines = append(lines, fmt.Sprintf("%s %d", line.Frame, line.Notes))
	}
	same(t, "runs", lines, []string{"mid..head 1", "t0..head 1", "t0..mid 0"})
}
