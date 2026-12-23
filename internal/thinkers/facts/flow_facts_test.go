package facts

import (
	"context"
	"fmt"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func released(number int, merged string, release *string) note.Draft {
	return moduleChange(number, merged, kind.Change{Release: release})
}

// deployed is an event with an address of its own, so two events with the same name are two notes.
func deployed(number int, typ, name, created string) note.Draft {
	url := fmt.Sprintf("https://example.org/%d", number)
	return note.Draft{
		Kind: "deploy.event", Summary: typ + " " + name, Subjects: aboutShop(), ValidFrom: created, Locator: &note.Locator{URL: &url},
		Payload: kind.DeployEvent{Type: typ, Name: name, CreatedAt: created},
	}
}

func flowOf(t *testing.T, drafts ...note.Draft) kind.FlowFacts {
	t.Helper()
	bench := newBench(t)
	bench.Give("repo", drafts...)
	runAll(t, bench, flowFacts{})
	return only[kind.FlowFacts](t, bench, "flow.facts").Payload
}

// The points are the pull requests of people in the twelve months up to the newest of them.
func TestFlowReviews(t *testing.T) {
	t.Parallel()
	const day = 60 * 24
	got := flowOf(t,
		released(1, "2026-10-01T10:00:00Z", nil),
		reviewNote(kind.ChangeReview{PRNumber: 1, MergedAt: "2025-10-05T10:00:00Z", ChangedLines: 999}), // too old
		// the start of the span is left out
		reviewNote(kind.ChangeReview{PRNumber: 2, MergedAt: "2025-11-10T10:00:00Z", ChangedLines: 50, MinutesToMerge: new(30), Thin: true}),
		reviewNote(kind.ChangeReview{PRNumber: 3, MergedAt: "2026-03-01T10:00:00Z", ChangedLines: 50, ReviewComments: 3}),
		reviewNote(kind.ChangeReview{
			PRNumber: 4, MergedAt: "2026-06-01T10:00:00Z", ChangedLines: 400, ReviewComments: 1, MinutesToMerge: new(60 * 30),
		}),
		reviewNote(kind.ChangeReview{PRNumber: 5, MergedAt: "2026-11-10T10:00:00Z", ChangedLines: 10, MinutesToMerge: new(8 * day), Thin: true}),
		reviewNote(kind.ChangeReview{PRNumber: 6, MergedAt: "2026-11-20T10:00:00Z", ChangedLines: 5000, Bot: true, Author: "dependabot[bot]"}),
	)
	want := &kind.ReviewFlow{
		Months: 12, From: new("2025-11-10T10:00:00Z"), To: new("2026-11-10T10:00:00Z"), PRs: 3, Thin: 1,
		Points: []kind.ReviewPoint{
			{Lines: 10, Thin: true, Minutes: new(8 * day)},
			{Lines: 50, Comments: 3},
			{Lines: 400, Comments: 1, Minutes: new(60 * 30)},
		},
		MergeTime: kind.MergeTime{
			MedianMinutes: new(6660), P90Minutes: new(10548),
			Buckets: []kind.MergeTimeBucket{
				{Label: "under 1 hour"}, {Label: "1 to 4 hours"}, {Label: "4 to 24 hours"}, {Label: "1 to 3 days", PRs: 1},
				{Label: "3 to 7 days"}, {Label: "over 7 days", PRs: 1},
			},
		},
	}
	if diff := gocmp.Diff(want, got.Reviews); diff != "" {
		t.Error(diff)
	}
	if got.Release != nil {
		t.Errorf("no release event on the board, got %+v", got.Release)
	}
}

func TestFlowNamesNoPerson(t *testing.T) {
	t.Parallel()
	got := flowOf(t,
		released(7, "2026-10-01T10:00:00Z", new("v1")),
		reviewNote(kind.ChangeReview{PRNumber: 7, MergedAt: "2026-10-01T10:00:00Z", Author: "secret-login"}),
		deployed(0, kind.DeployRelease, "v1", "2026-10-02T10:00:00Z"))
	if got.Reviews.PRs != 1 {
		t.Errorf("got %d pull requests, want 1", got.Reviews.PRs)
	}
	namesNobody(t, got, "secret-login", "pr:7")
}

// A lower limit belongs to its bucket.
func TestMergeTimeBucket(t *testing.T) {
	t.Parallel()
	for minutes, want := range map[int]string{
		0: "under 1 hour", 59: "under 1 hour", 60: "1 to 4 hours", 239: "1 to 4 hours", 240: "4 to 24 hours", 1439: "4 to 24 hours",
		1440: "1 to 3 days", 4319: "1 to 3 days", 4320: "3 to 7 days", 10079: "3 to 7 days", 10080: "over 7 days",
	} {
		if got := mergeTimes[mergeTimeBucket(minutes)].label; got != want {
			t.Errorf("%d minutes: got %q, want %q", minutes, got, want)
		}
	}
}

func TestFlowLeadTime(t *testing.T) {
	t.Parallel()
	got := flowOf(t,
		released(1, "2026-01-01T00:00:00Z", new("v0")),   // before the first release on the board: out of the lead time
		released(2, "2026-02-01T00:00:00Z", new("v1")),   // 2 days
		released(3, "2026-02-02T00:00:00Z", new("v1")),   // 1 day
		released(4, "2026-03-01T00:00:00Z", new("gone")), // a name without an event: out of the lead time
		released(5, "2026-07-01T00:00:00Z", new("v2")),   // 10 days
		released(6, "2026-07-05T00:00:00Z", nil),         // unreleased
		released(7, "2026-07-06T00:00:00Z", new("")),     // unreleased
		deployed(0, kind.DeployRelease, "v1", "2026-02-03T00:00:00Z"),
		deployed(1, kind.DeployRelease, "v1", "2026-02-04T00:00:00Z"), // the earliest counts
		deployed(2, kind.DeployRelease, "v2", "2026-07-11T00:00:00Z"),
		deployed(3, kind.DeployDeployment, "production", "2026-07-12T00:00:00Z"),
		deployed(4, kind.DeployRelease, "v0", "2026-01-15T00:00:00Z"),
	)
	want := kind.FlowFacts{
		WindowFrom: "2026-01-01T00:00:00Z", WindowTo: "2026-07-06T00:00:00Z", // no review record on the board
		Release: &kind.ReleaseFlow{
			Releases: 3, Last: kind.NamedRelease{Name: "v2", Date: "2026-07-11"}, Unreleased: 2,
			Rows: []kind.ReleaseQuarter{
				{Quarter: "2026-Q1", Changes: 2, MedianDays: new(1.5), P90Days: new(1.9), Releases: 2},
				{Quarter: "2026-Q3", Changes: 1, MedianDays: new(10.0), P90Days: new(10.0), Releases: 1, Partial: true},
			},
		},
	}
	if diff := gocmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}
}

func TestFlowWithoutRecordsAndReleases(t *testing.T) {
	t.Parallel()
	got := flowOf(t, released(1, "2026-10-01T10:00:00Z", nil), released(2, "", nil),
		deployed(0, kind.DeployDeployment, "staging", "2026-10-02T10:00:00Z"))
	if diff := gocmp.Diff(kind.FlowFacts{WindowFrom: "2026-10-01T10:00:00Z", WindowTo: "2026-10-01T10:00:00Z"}, got); diff != "" {
		t.Error(diff)
	}
}

// With bots only there are records, but no pull request of a person.
func TestFlowOfBots(t *testing.T) {
	t.Parallel()
	got := flowOf(t, released(1, "2026-10-01T10:00:00Z", nil),
		reviewNote(kind.ChangeReview{PRNumber: 1, MergedAt: "2026-10-01T10:00:00Z", Bot: true}))
	if r := got.Reviews; r == nil || r.PRs != 0 || r.From != nil || r.MergeTime.MedianMinutes != nil || len(r.MergeTime.Buckets) != 6 {
		t.Errorf("got %+v", r)
	}
}

func TestFlowWithoutAMergedChange(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	bench.Give("repo", released(1, "", nil))
	runAll(t, bench, flowFacts{})
	if notes := thinkertest.Notes[kind.FlowFacts](t, bench.Board, "flow.facts"); len(notes) > 0 {
		t.Errorf("got %d notes, want none", len(notes))
	}
}

// place is a finding about one file with its rank.
type place struct {
	rank                   int
	detector, module, path string
}

// ranking writes findings with their ranks per snapshot label.
func ranking(places map[string][]place) thinker.Thinker {
	return thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "test.ranking", Type: thinker.Deterministic, Level: 2, Frame: note.SnapshotFrame, Consumes: thinker.Needs("persona"),
			Produces: []string{"finding.candidate", "finding.ranked"},
		},
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			for _, p := range places[rc.Frame.Label] {
				key, about := p.detector+":"+p.path, []note.Subject{note.About("file", p.path), note.About("module", p.module)}
				candidate := rc.Draft("finding.candidate", "Finding in "+p.path, kind.FindingCandidate{
					Detector: p.detector, Category: kind.CategoryChangeRisk, Title: p.path, AnalysisStatus: kind.Analysed,
				}, about...)
				candidate.FindingKey = key
				found, err := rc.Emit(candidate)
				if err != nil {
					return err
				}
				if _, err := rc.Emit(rc.Draft("finding.ranked", "Rank of "+p.path, kind.FindingRanked{
					Finding: found.ID, FindingKey: key, Detector: p.detector, Title: p.path, AnalysisStatus: kind.Analysed,
					Rank: p.rank, Score: 1 / float64(p.rank),
				}, about...)); err != nil {
					return err
				}
			}
			return nil
		},
	}.Thinker()
}

func TestChangeHotspots(t *testing.T) {
	t.Parallel()
	commit := func(sha, date string, stated []string, remaining ...kind.FileStat) note.Draft {
		draft := note.Draft{
			Kind: "git.commit", Summary: "Commit " + sha, Subjects: []note.Subject{note.About("commit", sha)}, ValidFrom: date,
			Locator: &note.Locator{Commit: sha},
		}
		payload := kind.GitCommit{SHA: sha, AuthorName: "Ada", AuthorKey: "a", AuthorDate: date, Subject: sha, NFiles: len(stated) + len(remaining)}
		for _, path := range stated {
			payload.Files = append(payload.Files, kind.ChangedFile{Path: path})
		}
		if len(remaining) > 0 {
			draft.Attachment = kind.CommitFiles{Remaining: remaining}
		}
		draft.Payload = payload
		return draft
	}
	bench := newBench(t)
	bench.Give("repo",
		commit("c1", "2026-09-01T10:00:00Z", []string{"billing/Tax.java", "README.md"}, kind.FileStat{Path: "orders/Order.java"}),
		commit("c2", "2026-09-02T10:00:00Z", []string{"orders/Hub.java", "old/Hot.java"}),
		commit("c3", "2025-09-02T10:00:00Z", []string{"orders/Order.java"}),
		moduleChange(1, "2026-09-01T10:00:00Z", kind.Change{Title: "Both", Commits: []string{"c1", "missing"}}),
		moduleChange(2, "2026-09-02T10:00:00Z", kind.Change{Commits: []string{"c2"}}),
		moduleChange(3, "2025-09-02T10:00:00Z", kind.Change{Commits: []string{"c3"}})) // twelve months before: the edge is out
	runAll(t, bench, changeHotspots{}, ranking(map[string][]place{
		"t0": {{1, kind.DetectorHotspot, "old", "old/Hot.java"}}, // of an older snapshot
		"head": {
			{1, kind.DetectorHotspot, "orders", "orders/Order.java"}, {3, kind.DetectorHotspot, "billing", "billing/Tax.java"},
			{2, kind.DetectorHub, "orders", "orders/Hub.java"},
		},
	}))
	n := only[kind.ChangeHotspots](t, bench, "change.hotspots")
	if want := "Pull request #1 touched 2 of the 2 ranked hotspot files at head: Order.java, Tax.java."; n.Summary != want {
		t.Errorf("got %q, want %q", n.Summary, want)
	}
	for i := range n.Payload.Files {
		if n.Payload.Files[i].Finding == "" {
			t.Errorf("%s names no finding", n.Payload.Files[i].Path)
		}
		n.Payload.Files[i].Finding = ""
	}
	want := kind.ChangeHotspots{
		ChangeID: "pr:1", PRNumber: new(1), Title: "Both", MergedAt: "2026-09-01T10:00:00Z", Snapshot: "head", Ranked: 2, Touched: 2,
		Files: []kind.HotspotFile{
			{Name: "Order.java", Module: "orders", Rank: 1, Score: 1, Path: "orders/Order.java"},
			{Name: "Tax.java", Module: "billing", Rank: 3, Score: 1.0 / 3, Path: "billing/Tax.java"},
		},
	}
	if diff := gocmp.Diff(want, n.Payload); diff != "" {
		t.Error(diff)
	}
	if got := len(sourcesOf(t, bench, n.ID)); got != 3 {
		t.Errorf("got %d sources, want the change and two findings", got)
	}
}
