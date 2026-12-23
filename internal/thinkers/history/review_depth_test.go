package history

import (
	"encoding/json/jsontext"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/reviewrule"
)

func TestTheRuleForThinlyReviewed(t *testing.T) {
	t.Parallel()
	rule := reviewrule.Rule{MinLines: 50, MaxApprovals: 1, MaxCommentsPer100: 0.25}
	for _, test := range []struct {
		name      string
		approvals int
		per100    *float64
		lines     int
		thin      bool
	}{
		{"one approval, no comment, at the size limit", 1, new(0.0), 50, true},
		{"no approval at all", 0, nil, 80, true},
		{"one comment on 400 lines is still next to none", 1, new(0.25), 400, true},
		{"two people approved", 2, new(0.0), 400, false},
		{"discussed", 1, new(0.3), 400, false},
		{"too small to need a discussion", 0, new(0.0), 49, false},
	} {
		equal(t, test.name, rule.Thin(test.approvals, test.per100, test.lines), test.thin)
	}
}

type reviewNote = thinker.Note[kind.ChangeReview]

// depths runs review.depth on the recorded notes of the example. change may alter a review record before.
func depths(t *testing.T, change func(*kind.PullReview)) (map[int]reviewNote, *thinkertest.Bench) {
	t.Helper()
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	notes := recordedNotes(t, "shop", "change", "github.review", "github.pull_request", "git.commit")
	for i, draft := range notes {
		if draft.Kind != "github.review" {
			continue
		}
		raw, ok := draft.Payload.(jsontext.Value)
		if !ok {
			t.Fatalf("payload %T", draft.Payload)
		}
		review, err := kind.Decode[kind.PullReview](raw)
		if err != nil {
			t.Fatal(err)
		}
		if change != nil {
			change(&review)
		}
		notes[i].Payload = review
	}
	bench.Give("repo", notes...)
	checkDone(t, bench.Run(t, reviewDepth{}))
	found := make(map[int]reviewNote)
	for _, n := range thinkertest.Notes[kind.ChangeReview](t, bench.Board, "change.review") {
		found[n.Payload.PRNumber] = n
	}
	return found, bench
}

func TestOneNotePerChangeWithAReviewRecord(t *testing.T) {
	t.Parallel()
	notes, bench := depths(t, nil)
	titles := make(map[int]string)
	var changed, reviewed, thin []int
	for _, change := range thinkertest.Notes[kind.Change](t, bench.Board, "change") {
		titles[*change.Payload.PRNumber] = change.Payload.Title
		if number := *change.Payload.PRNumber; number != 20 { // in the history, but not in the cache: no record
			changed = append(changed, number)
		}
	}
	for number, n := range notes {
		reviewed = append(reviewed, number)
		if n.Payload.Thin {
			thin = append(thin, number)
		}
	}
	slices.Sort(changed)
	slices.Sort(reviewed)
	slices.Sort(thin)
	equal(t, "changes", len(titles), 21)
	equalLists(t, "reviewed", reviewed, changed)
	equalLists(t, "thin", thin, []int{12, 14, 15, 16, 17})

	ten := notes[10].Payload
	equal(t, "change", ten.ChangeID, "pr:10")
	equalLists(t, "counts", []int{
		ten.Approvals, ten.ChangesRequested, ten.Reviewers, ten.ReviewComments, ten.ReviewThreads, ten.ConversationComments,
		ten.ChangedLines, *ten.MinutesToMerge,
	}, []int{1, 1, 2, 6, 3, 2, 8, 90})
	equal(t, "source of the lines", ten.LinesSource, "github")
	equal(t, "comments per 100 lines", *ten.CommentsPer100Lines, 75)
	equal(t, "opened", *ten.OpenedAt, "2025-04-07T08:30:00Z")
	equal(t, "merged", ten.MergedAt, "2025-04-07T10:00:00Z")
	equal(t, "flags", [3]bool{ten.SelfMerge, ten.Bot, ten.Thin}, [3]bool{})
	equalLists(t, "modules", ten.Modules, []string{"billing"})
	equal(t, "title", ten.Title, titles[10]) // the page names the pull request from this note
	if ten.Title == "" {
		t.Error("no title")
	}
	equalMaps(t, "production lines by module", ten.ModuleAdded, map[string]int{"billing": 6})

	fifteen := notes[15].Payload
	equal(t, "15", [2]bool{fifteen.SelfMerge, fifteen.Thin}, [2]bool{true, true})
	equal(t, "approvals of 15", fifteen.Approvals, 0)
	if fifteen.ModuleAdded["orders"] <= 0 {
		t.Errorf("modules of 15: %v", fifteen.ModuleAdded)
	}
	for path := range fifteen.FileAdded {
		if !strings.HasPrefix(path, "server/src/main/") {
			t.Errorf("15 counts %s", path)
		}
	}
	small := notes[21].Payload // 5 lines: below the size limit
	equal(t, "21", [2]bool{small.SelfMerge, small.Thin}, [2]bool{true, false})
	equal(t, "approvals of 21", small.Approvals, 0)

	n := notes[16]
	equal(t, "level", n.Level, 1)
	equal(t, "frame", n.Frame, "repo")
	equal(t, "valid from", n.ValidFrom, "2026-02-02T10:00:00Z")
	if n.Subjects[0] != note.About("pr", "16") || !slices.Contains(n.Subjects, note.About("module", "orders")) {
		t.Errorf("subject %v", n.Subjects)
	}
	equal(t, "summary", n.Summary, "Pull request #16 was merged with 1 approval and 0 review comments on 36 changed lines, 90 minutes "+
		"after it was opened; it counts as thinly reviewed.")
	var kinds []string
	for _, id := range sourcesOfNote(t, bench.Board, n.ID) {
		source, err := bench.Board.Get(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, source.Kind)
	}
	slices.Sort(kinds)
	equalLists(t, "sources", kinds, []string{"change", "github.pull_request", "github.review"}) // the trace leads to the pull request
}

func TestBotsAndMissingCounts(t *testing.T) {
	t.Parallel()
	notes, _ := depths(t, func(p *kind.PullReview) {
		switch p.Number {
		case 15:
			p.ReviewsComplete = false
		case 16:
			p.Author, p.AuthorType = "renovate", kind.AuthorBot
		case 17:
			p.Additions, p.Deletions, p.CreatedAt = 0, 0, ""
		}
	})
	equal(t, "a bot is never thin", [2]bool{notes[16].Payload.Bot, notes[16].Payload.Thin}, [2]bool{true, false})
	// more reviews than the cache holds: the number of comments is a lower bound, so the change is not called thin
	equal(t, "a cut list", [2]bool{notes[15].Payload.ReviewsComplete, notes[15].Payload.Thin}, [2]bool{})
	p := notes[17].Payload
	equal(t, "source of the lines", p.LinesSource, "git")
	equal(t, "lines", p.ChangedLines, 41)
	equal(t, "opened", *p.OpenedAt, "2026-04-06T10:00:00Z") // from the pull request note
	equal(t, "minutes", *p.MinutesToMerge, 0)
}

func TestWithoutReviewsThereIsNoNote(t *testing.T) {
	t.Parallel()
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	bench.Give("repo", recordedNotes(t, "shop", "change", "github.pull_request", "git.commit")...)
	if report := bench.Run(t, reviewDepth{}); len(report.Lines) > 0 { // its required input is missing
		t.Errorf("runs %+v", report.Lines)
	}
}

func TestMinutesBetween(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		start, end string
		want       int // -1: not known
	}{
		{"2026-01-01T10:00:00Z", "2026-01-01T10:01:59Z", 1},
		{"2026-01-01T10:00:00+01:00", "2026-01-01T09:30:00", 30},
		{"2026-01-01T10:00:00Z", "2026-01-01T09:59:00Z", -1},
		{"soon", "2026-01-01T10:00:00Z", -1},
		{"2026-01-01T10:00:00Z", "", -1},
	} {
		got := -1
		if minutes := minutesBetween(test.start, test.end); minutes != nil {
			got = *minutes
		}
		equal(t, test.start+" to "+test.end, got, test.want)
	}
}
