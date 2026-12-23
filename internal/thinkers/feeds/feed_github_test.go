package feeds

import (
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func itemsByNumber(t *testing.T, bench *thinkertest.Bench, kindName string) map[int]thinker.Note[kind.GithubItem] {
	t.Helper()
	items := make(map[int]thinker.Note[kind.GithubItem])
	for _, n := range thinkertest.Notes[kind.GithubItem](t, bench.Board, kindName) {
		items[n.Payload.Number] = n
	}
	return items
}

func TestPullRequestsAndIssuesBecomeNotes(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	report := bench.Run(t, feedGithub{}, feedGit{})
	if report.NotDone() != 0 {
		t.Fatalf("got %+v", report.Lines)
	}
	pulls, issues := itemsByNumber(t, bench, "github.pull_request"), itemsByNumber(t, bench, "github.issue")
	if len(pulls) != 21 || len(issues) != 1 { // every commit of the example is one pull request
		t.Fatalf("got %d pull requests and %d issues", len(pulls), len(issues))
	}
	// the change that makes billing use orders
	if got, want := pulls[10].Payload.MergeCommitSHA, commitsByPullRequest(t, bench)[10].Payload.SHA; got == nil || *got != want {
		t.Errorf("got the merge commit %v, want %s", got, want)
	}

	four := pulls[4]
	if !hasSubjects(four.Note, note.About("pr", "4"), note.About("person", "ben")) || four.Level != 0 || four.Frame != "repo" ||
		four.Thinker != "feed.github" || four.ValidFrom != "2024-09-02T10:00:00Z" ||
		*four.Locator.URL != "https://github.com/example/shop/pull/4" || four.Payload.State != "closed" {
		t.Errorf("got %+v", four.Note)
	}
	if !strings.HasPrefix(four.Summary, "Pull request #4 ") || !strings.Contains(four.Summary, "merged on 2024-09-02") {
		t.Errorf("got %q", four.Summary)
	}

	issue := issues[100]
	if !hasSubjects(issue.Note, note.About("issue", "100"), note.About("person", "ben")) || issue.ValidFrom != "2025-03-20T08:00:00Z" ||
		len(issue.Payload.Labels) != 1 || issue.Payload.Labels[0] != "bug" {
		t.Errorf("got %+v", issue.Note)
	}
	if !strings.HasPrefix(issue.Summary, "Issue #100") || !strings.Contains(issue.Summary, "closed on 2025-04-07") {
		t.Errorf("got %q", issue.Summary)
	}

	// the example has every third pull request merged without an approval
	for number, pull := range pulls {
		if approved := pull.Payload.Approved; approved == nil || *approved != (number%3 != 0) {
			t.Errorf("#%d: got the approval %v", number, approved)
		}
	}
	if issue.Payload.Approved != nil {
		t.Error("an issue has no approval")
	}
}

func TestAnApprovalNobodyReadIsUnknown(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	const rest = `"title": "t", "author": "a", "created_at": "2025-01-01T00:00:00Z", "merged_at": "2025-01-02T00:00:00Z"}`
	useCache(t, bench, map[string]string{"pulls.jsonl": `{"number": 1, "approved": true, ` + rest + "\n" +
		`{"number": 2, "approved": false, ` + rest + "\n" + `{"number": 3, "approved": null, ` + rest + "\n" +
		`{"number": 4, ` + rest + "\n"}) // 4: a cache from before the field
	runOnce(t, bench, feedGithub{})
	pulls := itemsByNumber(t, bench, "github.pull_request")
	if len(pulls) != 4 || !*pulls[1].Payload.Approved || *pulls[2].Payload.Approved || pulls[3].Payload.Approved != nil ||
		pulls[4].Payload.Approved != nil {
		t.Errorf("got %+v", pulls)
	}
}

func TestOddRowsOfPullRequests(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	useCache(t, bench, map[string]string{"pulls.jsonl": strings.Join([]string{
		`{"number": 1, "title": "Ghost PR", "author": "", "created_at": "2025-01-01T00:00:00Z", "body": null}`,
		`{"number": 2, "title": "No date"}`,
		`{"number": 3, "title": "first", "created_at": "2025-01-02T00:00:00Z"}`,
		`{"number": 3, "title": "Long", "author": "a", "body": "` + strings.Repeat("x", 5000) +
			`", "body_rest": "Generated with a tool", "created_at": "2025-01-02T00:00:00Z", "state": "open"}`,
		// U+0085 and U+2028 are line breaks for some readers but sit inside a JSON string
		"{\"number\": 4, \"title\": \"Odd title\u0085 a\u2028b\", \"author\": \"a\", \"created_at\": \"2025-01-03T00:00:00Z\"}",
		`{"number": 5.0, "title": "no whole number", "created_at": "2025-01-03T00:00:00Z"}`,
		`{"title": "no number", "created_at": "2025-01-03T00:00:00Z"}`,
		`{"number": 6, "title": ["no text"], "created_at": "2025-01-03T00:00:00Z"}`,
		"not json", "",
	}, "\n")})
	if line := runOnce(t, bench, feedGithub{}); line.Rejected != 2 { // the row without a date, and the one without a title
		t.Errorf("got %+v", line)
	}
	pulls := itemsByNumber(t, bench, "github.pull_request")
	if len(pulls) != 3 || pulls[4].Payload.Title != "Odd title\u0085 a\u2028b" {
		t.Fatalf("got %+v", pulls)
	}
	if !hasSubjects(pulls[1].Note, note.About("pr", "1")) || pulls[1].Payload.BodyRest != "" ||
		*pulls[1].Locator.URL != "https://github.com/example/shop/pull/1" {
		t.Errorf("got %+v", pulls[1].Note) // no person without an author
	}
	// the text after the limit is kept apart, so a credit at the end of a long text is not lost
	if long := pulls[3]; len(long.Payload.Body) != 4000 || long.Payload.BodyRest != "Generated with a tool" ||
		!strings.Contains(long.Summary, "\"Long\" by a, opened on 2025-01-02") {
		t.Errorf("got %q", long.Summary)
	}
}
