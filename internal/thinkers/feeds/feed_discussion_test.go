package feeds

import (
	"encoding/json/v2"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/jsonl"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// testRow and testComment are the rows of the example cache as a test changes them.
type testRow struct {
	Number     int            `json:"number"`
	MergedAt   string         `json:"merged_at"`
	Author     string         `json:"author"`
	AuthorType string         `json:"author_type"`
	Reactions  map[string]int `json:"reactions"`
	Complete   bool           `json:"complete"`
	Missing    bool           `json:"missing,omitzero"`
	Comments   []testComment  `json:"comments"`
}

type testComment struct {
	ID         string         `json:"id"`
	Type       string         `json:"type"`
	Author     string         `json:"author"`
	AuthorType string         `json:"author_type"`
	CreatedAt  string         `json:"created_at"`
	Body       string         `json:"body"`
	Reactions  map[string]int `json:"reactions"`
}

func exampleRows(t *testing.T, folder string) []testRow {
	t.Helper()
	rows, err := jsonl.Read[testRow](filepath.Join(folder, discussionsFile))
	if err != nil || len(rows) == 0 {
		t.Fatalf("got %d rows, %v", len(rows), err)
	}
	return rows
}

func useRows(t *testing.T, bench *thinkertest.Bench, rows []testRow) {
	t.Helper()
	bench.Repo.GitHubCache = t.TempDir()
	if err := jsonl.Write(filepath.Join(bench.Repo.GitHubCache, discussionsFile), rows); err != nil {
		t.Fatal(err)
	}
}

func discussionsOf(t *testing.T, bench *thinkertest.Bench) map[int]thinker.Note[kind.PullDiscussion] {
	t.Helper()
	notes := make(map[int]thinker.Note[kind.PullDiscussion])
	for _, n := range thinkertest.Notes[kind.PullDiscussion](t, bench.Board, "github.discussion") {
		notes[n.Payload.Number] = n
	}
	return notes
}

func commentsOf(t *testing.T, bench *thinkertest.Bench) map[string]thinker.Note[kind.PullComment] {
	t.Helper()
	notes := make(map[string]thinker.Note[kind.PullComment])
	for _, n := range thinkertest.Notes[kind.PullComment](t, bench.Board, "github.comment") {
		notes[n.Payload.CommentID] = n
	}
	return notes
}

func TestEveryRowBecomesADiscussionWithCounts(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	runOnce(t, bench, feedDiscussion{})
	notes := discussionsOf(t, bench)
	if rows := exampleRows(t, bench.Repo.GitHubCache); len(notes) != len(rows) {
		t.Errorf("got %d notes of %d rows", len(notes), len(rows))
	}
	ten := notes[10]
	if ten.Level != 0 || ten.Frame != "repo" || !hasSubjects(ten.Note, note.About("pr", "10")) ||
		*ten.Locator.URL != "https://github.com/example/shop/pull/10" {
		t.Errorf("got %+v", ten.Note)
	}
	want := kind.PullDiscussion{
		Number: 10, MergedAt: "2025-04-07T10:00:00Z", AuthorType: kind.AuthorUser, Complete: true,
		// people: the thanks, the harsh comment, the emoji, the quote and the review text; the bot apart
		CommentsPeople: 5, CommentsBots: 1, Participants: 3,
		// 3 thumbs up, a heart and a confused face on the pull request, a thumbs up and a thumbs down on comments of
		// people; the four thumbs down on the bot comment do not count, the eyes are other
		ReactionsPositive: 5, ReactionsNegative: 2, ReactionsOther: 2,
		EmojiPositive: 2, EmojiNegative: 0, // the party popper and :+1:, not the thumbs down of the bot
		CommentsEligible: 4, CommentsSampled: 4, // an emoji alone is no text to judge
		URL: "https://github.com/example/shop/pull/10",
	}
	if ten.Payload != want {
		t.Errorf("got %+v, want %+v", ten.Payload, want)
	}
	if notes[17].Payload.Complete {
		t.Error("#17 has more comments than were read")
	}
	if want := "Pull request #10, merged on 2025-04-07, drew 5 comments of people and 1 bot comment, with 7 positive and 2 negative signs."; ten.Summary != want {
		t.Errorf("got %q, want %q", ten.Summary, want)
	}
}

func TestASampledCommentHoldsCleanedTextAndNoLogin(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	runOnce(t, bench, feedDiscussion{})
	comments := commentsOf(t, bench)
	var ten []string
	for id, n := range comments {
		if n.Payload.Number == 10 {
			ten = append(ten, id)
		}
	}
	slices.Sort(ten)
	if !slices.Equal(ten, []string{"c10-harsh", "c10-quote", "c10-review", "c10-thanks"}) { // no bot, no emoji alone
		t.Errorf("got %q", ten)
	}
	review := comments["c10-review"]
	if p := review.Payload; p.Number != 10 || p.Type != "review" || p.CreatedAt != "2025-04-07T10:00:00Z" ||
		p.MergedAt != "2025-04-07T10:00:00Z" || p.URL != "https://github.com/example/shop/pull/10" ||
		!strings.HasPrefix(p.Text, "Please read the current order state, ") || !strings.HasSuffix(p.Text, ". See") {
		t.Errorf("got %+v", p)
	}
	if review.Summary != "A sampled review text on pull request #10." {
		t.Errorf("got %q", review.Summary)
	}
	if got := comments["c10-quote"].Payload.Text; got != "I agree with @someone and @someone." { // no quote, no code
		t.Errorf("got %q", got)
	}
	if got := comments["c10-thanks"].Payload.Text; got != "Thanks @someone, this is a great fix \U0001f389" {
		t.Errorf("got %q", got)
	}

	logins := make(map[string]bool)
	for _, row := range exampleRows(t, bench.Repo.GitHubCache) {
		logins[row.Author] = true
		for _, comment := range row.Comments {
			logins[comment.Author] = true
		}
	}
	delete(logins, "")
	var texts []string
	for _, n := range comments {
		texts = append(texts, noteText(t, n.Note))
	}
	for _, n := range discussionsOf(t, bench) {
		texts = append(texts, noteText(t, n.Note))
	}
	for _, text := range texts {
		for login := range logins {
			if strings.Contains(text, `"`+login+`"`) || strings.Contains(text, "@"+login) {
				t.Errorf("the login %s stands in %s", login, text)
			}
		}
		if strings.Contains(text, "secretCode") {
			t.Errorf("code stands in %s", text)
		}
	}
	if want := len(discussionsOf(t, bench)) - 1 + 4; len(comments) != want { // one LGTM per other pull request
		t.Errorf("got %d comments, want %d", len(comments), want)
	}
}

func noteText(t *testing.T, n *note.Note) string {
	t.Helper()
	text, err := json.Marshal([]any{n.Summary, n.Payload, n.Subjects})
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestTheSampleTakesTheSmallestHashesOfEachQuarter(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	rows := exampleRows(t, bench.Repo.GitHubCache)
	bench.Repo.Ranking.Harmony.ToneSamplePerQuarter = 1
	runOnce(t, bench, feedDiscussion{})
	smallest := make(map[string]string) // quarter -> id
	for _, row := range rows {
		quarter, err := quarterOf(row.MergedAt)
		if err != nil {
			t.Fatal(err)
		}
		for _, comment := range row.Comments {
			if comment.ID == "c10-emoji" || comment.ID == "c10-bot" {
				continue
			}
			if best, ok := smallest[quarter]; !ok || sampleRank(comment.ID) < sampleRank(best) {
				smallest[quarter] = comment.ID
			}
		}
	}
	sampled := commentsOf(t, bench)
	if got, want := slices.Sorted(maps.Keys(sampled)), slices.Sorted(maps.Values(smallest)); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	past := sampled[smallest["2025-Q2"]].ID

	// a new comment in the last quarter, and new reactions everywhere: the past quarter keeps its comment note
	for i := range rows {
		rows[i].Reactions = map[string]int{"HOORAY": 9}
		for j := range rows[i].Comments {
			rows[i].Comments[j].Reactions = map[string]int{"ROCKET": 2}
		}
	}
	last := &rows[len(rows)-1]
	last.Comments = append(last.Comments, testComment{
		ID: "a-new-one", Type: "conversation", Author: "ada", AuthorType: "User", CreatedAt: last.MergedAt, Body: "One more thought.",
	})
	useRows(t, bench, rows)
	runOnce(t, bench, feedDiscussion{})
	if got := commentsOf(t, bench)[smallest["2025-Q2"]].Note; got == nil || got.ID != past {
		t.Errorf("the sample of the past quarter changed: %+v", got)
	}
	for number, n := range discussionsOf(t, bench) {
		if n.Payload.ReactionsPositive < 9 { // counted here
			t.Errorf("#%d: got %+v", number, n.Payload)
		}
	}

	// another sample size is another input
	runsNothing(t, bench, feedDiscussion{})
	bench.Repo.Ranking.Harmony.ToneSamplePerQuarter = 2
	runOnce(t, bench, feedDiscussion{})
}

func TestCommentsOnAPullRequestOfABotAreCountedAndNotSampled(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	rows := exampleRows(t, bench.Repo.GitHubCache)
	for i := range rows {
		if rows[i].Number == 10 {
			rows[i].AuthorType = kind.AuthorBot
		}
	}
	useRows(t, bench, rows)
	runOnce(t, bench, feedDiscussion{})
	if p := discussionsOf(t, bench)[10].Payload; p.AuthorType != kind.AuthorBot || p.CommentsPeople != 5 || p.CommentsEligible != 0 || p.CommentsSampled != 0 {
		t.Errorf("got %+v", p)
	}
	for id, n := range commentsOf(t, bench) {
		if n.Payload.Number == 10 {
			t.Errorf("%s was sampled", id)
		}
	}
}

func TestAPlaceholderIsSkippedAndALongQuoteLeavesTheWords(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	rows := append(exampleRows(t, bench.Repo.GitHubCache), testRow{Number: 900, MergedAt: "2026-01-01T00:00:00Z", Missing: true})
	rows[0].Comments = append(rows[0].Comments, testComment{
		ID: "long-quote", Type: "conversation", Author: "ada", AuthorType: "User", CreatedAt: rows[0].MergedAt,
		Body: "> " + strings.Repeat("q", 5000) + "\nI see the point, let us keep it.",
	})
	useRows(t, bench, rows)
	lines := logged(bench)
	if line := runOnce(t, bench, feedDiscussion{}); line.Rejected != 0 || countContaining(*lines, "1 pull requests GitHub no longer has") != 1 {
		t.Errorf("got %+v and %q", line, *lines)
	}
	if _, ok := discussionsOf(t, bench)[900]; ok {
		t.Error("the placeholder became a note")
	}
	if got := commentsOf(t, bench)["long-quote"].Payload.Text; got != "I see the point, let us keep it." {
		t.Errorf("got %q", got)
	}
}

func TestCleaningAndSigns(t *testing.T) {
	t.Parallel()
	words := withoutCode("<!-- template -->Thanks @ben-k and @org/team!\n> old words\n```\ncode here\n```\n" +
		"Use `x()` see https://a.b/c www.d.e ok \u2764\ufe0f :heart: :-1: \U0001f44e email me@example.org")
	text := anonymous(words)
	if want := "Thanks @someone and @someone! Use see ok \u2764\ufe0f :heart: :-1: \U0001f44e email me@example.org"; text != want {
		t.Errorf("got %q, want %q", text, want)
	}
	if positive, negative := countSigns(text); positive != 2 || negative != 2 {
		t.Errorf("got %d positive and %d negative signs", positive, negative)
	}
	if positive, negative := countSigns(":tada::rocket: \U0001f642"); positive != 3 || negative != 0 {
		t.Errorf("got %d positive and %d negative signs", positive, negative)
	}
	if got := anonymous(withoutCode("> only a quote")); got != "" {
		t.Errorf("got %q", got)
	}
	if got := anonymous(withoutCode(strings.Repeat("word ", 1000))); len(got) != maxCommentText {
		t.Errorf("got %d characters", len(got))
	}
}
