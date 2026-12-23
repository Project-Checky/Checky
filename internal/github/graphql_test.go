package github

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// 50 pull requests a page cost 1 point and about 5 s on Kafka; 100 came close to the time limit of GitHub.
func TestMeasuredPageSizes(t *testing.T) {
	t.Parallel()
	if got := measured(); got.reviews != 50 || got.discussions != 20 {
		t.Errorf("%+v", got)
	}
}

func TestReviewsWithoutALoginAreNotAvailable(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	c.write("reviews.jsonl", "{\"number\": 1}\n")
	server := shop()
	server.start(t)
	complete, lines := c.fetch(NewHTTPS(server.url, ""), "2024-01-01", "reviews")
	if !complete || c.text("reviews.jsonl") != "{\"number\": 1}\n" || len(server.texts) > 0 {
		t.Errorf("%v, %d queries were sent", complete, len(server.texts))
	}
	wantPrefix(t, last(lines), "reviews: not available (HTTP 401: the GraphQL API needs a login")
}

func TestFailuresOfTheReviews(t *testing.T) {
	t.Parallel()
	ok := func(body object) answer { return answer{status: http.StatusOK, body: body} }
	spent := object{"cost": 1, "remaining": 0, "resetAt": "2026-11-28T19:00:00Z"}
	for _, tt := range []struct {
		name     string
		reply    func(variables) answer
		complete bool
		line     string
		requests int // of all endpoints together: a limit stops the pulls behind the reviews
	}{
		{"no such repository", fixed(ok(object{"data": object{"repository": nil},
			"errors": []any{object{"type": "NOT_FOUND", "message": "Could not resolve"}}})),
			true, "reviews: not available (HTTP 404: Could not resolve)", 1},
		{"no repository in the answer", fixed(ok(object{"data": object{"repository": nil}})),
			true, "reviews: not available (HTTP 404: no repository example/shop)", 1},
		// a token GitHub rejects is a failure, unlike asking without a login at all
		{"a token that is refused", fixed(refuse(http.StatusUnauthorized, "Bad credentials")),
			false, "reviews: failed (HTTP 401: Bad credentials)", 1},
		{"a limit in the errors", fixed(ok(object{"errors": []any{object{"type": "RATE_LIMITED", "message": "API rate limit exceeded"}}})),
			false, "reviews: stopped, rate limit reached (API rate limit exceeded); reset at unknown", 0},
		{"any other error", fixed(ok(object{"errors": []any{object{"message": "Something went wrong"}}})),
			false, "reviews: failed (HTTP 200: Something went wrong)", 1},
		{"no data", fixed(ok(object{"message": "odd"})), false, "reviews: failed (HTTP 200: odd)", 1},
		{"a budget that ends after a page", reviewsWithRate(reviewedPulls(), spent),
			false, "reviews: stopped, rate limit of the GraphQL API reached; reset at 2026-11-28T19:00:00Z", 0},
		{"slow at every size", fixed(refuse(http.StatusBadGateway, "Something went wrong")),
			false, "reviews: failed (HTTP 502: Something went wrong)", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := newCache(t)
			c.sizes.reviews = 2
			server := shop()
			server.reviews = tt.reply
			complete, lines := c.fetch(server.start(t), "2020-01-01", "reviews", "runs")
			if c.has("reviews.jsonl") || len(server.paths("/runs")) != tt.requests || complete != tt.complete {
				t.Errorf("complete %v, %d requests for the runs, %q", complete, len(server.paths("/runs")), lines)
			}
			wantPrefix(t, lines[1], tt.line)
		})
	}
}

func fixed(a answer) func(variables) answer { return func(variables) answer { return a } }

func TestASlowReviewQueryIsAskedAgainWithASmallerPage(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	server := shop()
	var asked []int
	server.reviews = func(v variables) answer {
		asked = append(asked, v.number("first"))
		if v.number("first") > 12 {
			return refuse(http.StatusBadGateway, "Something went wrong while executing your query")
		}
		return reviewsFrom(reviewedPulls())(v)
	}
	if complete, lines := c.fetch(server.start(t), "2024-01-01", "reviews"); !complete {
		t.Error(lines)
	}
	if diff := cmp.Diff([]int{50, 25, 12}, asked); diff != "" {
		t.Error(diff)
	}
	if diff := cmp.Diff([]int{7, 8, 9}, c.numbers("reviews.jsonl")); diff != "" {
		t.Error(diff)
	}
}

func TestACutThreadMakesTheRowIncomplete(t *testing.T) {
	t.Parallel()
	thread := connection[textNode]{TotalCount: 1, Nodes: []textNode{{ID: "a", Body: "one"}}}
	pull := &discussedPull{Number: 1, ReviewThreads: connection[threadNode]{TotalCount: 1, Nodes: []threadNode{{Comments: thread}}}}
	if !newDiscussionRow(pull).Complete {
		t.Error("everything came back")
	}
	pull.ReviewThreads.Nodes[0].Comments.TotalCount = 6
	if newDiscussionRow(pull).Complete {
		t.Error("five comments did not come back")
	}
}

func TestAnOldDiscussionIsKeptAndARecentOneIsAskedAgain(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	// the newest merge is on 1 March, so the 60 days start on 31 December
	merged := map[int]string{1: "2024-10-01T00:00:00Z", 2: "2024-12-30T23:59:59Z", 3: "2024-12-31T00:00:00Z", 4: "2025-03-01T00:00:00Z"}
	c.mergedPulls(merged)
	fetch := func(body string) [][]int {
		t.Helper()
		server := shop()
		nodes := make(map[int]any)
		for number, at := range merged {
			nodes[number] = rawDiscussed(number, at, rawText(fmt.Sprintf("c%d", number), "ben", body))
		}
		server.discussions = discussionsFrom(nodes)
		if complete, lines := c.fetch(server.start(t), "2024-01-01", "discussions"); !complete {
			t.Error(lines)
		}
		return server.askedNumbers()
	}
	if diff := cmp.Diff([][]int{{4, 3, 2, 1}}, fetch("first")); diff != "" {
		t.Error(diff)
	}
	if diff := cmp.Diff([][]int{{4, 3}}, fetch("edited")); diff != "" { // 1 and 2 come from the old file
		t.Error(diff)
	}
	bodies := make(map[int]string)
	for _, row := range readCache[discussionRow](c, "discussions.jsonl") {
		bodies[int(row.Number)] = row.Comments[0].Body
	}
	if diff := cmp.Diff(map[int]string{1: "first", 2: "first", 3: "edited", 4: "edited"}, bodies); diff != "" {
		t.Error(diff)
	}

	delete(merged, 1) // a pull request that is no longer in reviews.jsonl leaves the file
	c.mergedPulls(merged)
	fetch("edited")
	if diff := cmp.Diff([]int{2, 3, 4}, c.numbers("discussions.jsonl")); diff != "" {
		t.Error(diff)
	}
}

// january returns pull requests merged on the first days of a month.
func january(year, count int) map[int]string {
	merged := make(map[int]string)
	for n := 1; n <= count; n++ {
		merged[n] = fmt.Sprintf("%d-01-%02dT00:00:00Z", year, n)
	}
	return merged
}

func TestASlowPageOfDiscussionsIsHalved(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	merged := january(2025, 25)
	c.mergedPulls(merged)
	server := shop()
	server.discussions = func(v variables) answer {
		if len(v.asked()) > 10 {
			return refuse(http.StatusGatewayTimeout, "timeout")
		}
		return discussionsFrom(discussedPulls(merged))(v)
	}
	if complete, lines := c.fetch(server.start(t), "2024-01-01", "discussions"); !complete {
		t.Error(lines)
	}
	var sizes []int
	for _, asked := range server.askedNumbers() {
		sizes = append(sizes, len(asked))
	}
	if diff := cmp.Diff([]int{20, 10, 10, 5}, sizes); diff != "" {
		t.Error(diff)
	}
	if diff := cmp.Diff(span(1, 25), c.numbers("discussions.jsonl")); diff != "" {
		t.Error(diff)
	}
}

func TestARateLimitDuringTheDiscussionsKeepsWhatWasRead(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	merged := january(2024, 24)
	merged[25] = "2025-06-01T00:00:00Z" // the only one merged in the last 60 days
	c.mergedPulls(merged)
	c.write("discussions.jsonl", "{\"number\": 1, \"merged_at\": \"2024-01-01T00:00:00Z\", \"comments\": [], \"old\": true}\n")
	server := shop()
	server.discussions = func(v variables) answer {
		if v.number("n0") != 25 { // the second page
			return answer{status: http.StatusOK, body: object{"errors": []any{
				object{"type": "RATE_LIMITED", "message": "API rate limit exceeded"}}}}
		}
		return discussionsFrom(discussedPulls(merged))(v)
	}
	complete, lines := c.fetch(server.start(t), "2024-01-01", "discussions")
	if complete {
		t.Error("the fetch says it is complete")
	}
	wantPrefix(t, last(lines), "discussions: 21 rows, then stopped, rate limit reached")
	if diff := cmp.Diff(append([]int{1}, span(6, 25)...), c.numbers("discussions.jsonl")); diff != "" {
		t.Error(diff)
	}

	again := shop()
	again.discussions = discussionsFrom(discussedPulls(merged))
	if complete, lines := c.fetch(again.start(t), "2024-01-01", "discussions"); !complete {
		t.Error(lines)
	}
	// the recent one and what is missing. 1 is old and kept, with everything its row holds
	if diff := cmp.Diff([][]int{{25, 5, 4, 3, 2}}, again.askedNumbers()); diff != "" {
		t.Error(diff)
	}
	rows := readCache[numberRow](c, "discussions.jsonl")
	if diff := cmp.Diff(span(1, 25), c.numbers("discussions.jsonl")); diff != "" || !rows[0].Old {
		t.Errorf("first row %v\n%s", rows[0], diff)
	}
}

func TestASpentBudgetStopsAfterThePageAndKeepsTheRows(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	merged := january(2025, 25)
	c.mergedPulls(merged)
	server := shop()
	server.discussions = discussionsWithRate(discussedPulls(merged),
		object{"cost": 11, "remaining": 3, "resetAt": "2026-11-28T19:00:00Z"})
	complete, lines := c.fetch(server.start(t), "2024-01-01", "discussions")
	if complete || len(c.numbers("discussions.jsonl")) != 20 || !strings.Contains(last(lines), "reset at 2026-11-28T19:00:00Z") {
		t.Errorf("%v, %q", complete, lines)
	}
}

func TestDiscussionsWithoutReviewsAreNotAvailable(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	server := shop()
	complete, lines := c.fetch(server.start(t), "2024-01-01", "discussions")
	if !complete || len(server.discussionQueries) > 0 || c.has("discussions.jsonl") {
		t.Errorf("%v, %q", complete, lines)
	}
	wantPrefix(t, last(lines), "discussions: not available")
}

func TestAPullRequestThatIsGoneIsNotAskedAgain(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	merged := map[int]string{1: "2024-01-01T00:00:00Z", 2: "2024-01-02T00:00:00Z", 3: "2025-06-01T00:00:00Z"}
	c.mergedPulls(merged)
	nodes := discussedPulls(merged)
	delete(nodes, 2)
	gone := func(v variables) answer {
		reply := discussionsFrom(nodes)(v)
		if at := slices.Index(v.asked(), 2); at >= 0 {
			reply.body = with(reply.body.(object), object{"errors": []any{object{ //nolint:errcheck // built by graphData
				"type": "NOT_FOUND", "path": []any{"repository", fmt.Sprintf("p%d", at)},
				"message": "Could not resolve to a PullRequest with the number of 2.",
			}}})
		}
		return reply
	}
	server := shop()
	server.discussions = gone
	if complete, lines := c.fetch(server.start(t), "2024-01-01", "discussions"); !complete {
		t.Error(lines)
	}
	rows := readCache[map[string]any](c, "discussions.jsonl")
	if diff := cmp.Diff(map[string]any{"number": 2.0, "merged_at": merged[2], "missing": true}, rows[1]); diff != "" || len(rows) != 3 {
		t.Error(diff)
	}
	again := shop()
	again.discussions = gone
	c.fetch(again.start(t), "2024-01-01", "discussions")
	if diff := cmp.Diff([][]int{{3}}, again.askedNumbers()); diff != "" { // the placeholder of 2 stands like a row
		t.Error(diff)
	}

	// a NOT_FOUND of the repository itself is still "not available"
	c.mergedPulls(map[int]string{4: "2025-07-01T00:00:00Z"})
	again.discussions = fixed(answer{status: http.StatusOK, body: object{"data": object{"repository": nil}, "errors": []any{
		object{"type": "NOT_FOUND", "path": []any{"repository"}, "message": "gone"}}}})
	complete, lines := c.fetch(again.start(t), "2024-01-01", "discussions")
	if !complete {
		t.Error("an endpoint that is not available is no failure")
	}
	wantPrefix(t, last(lines), "discussions: not available")
}

func TestAFailureInTheMiddleOfTheDiscussionsKeepsWhatWasRead(t *testing.T) {
	t.Parallel()
	for name, failure := range map[string]answer{
		"an error of the service":        refuse(http.StatusInternalServerError, "boom"),
		"slow also at the smallest page": refuse(http.StatusBadGateway, "Something went wrong"),
		"no answer":                      {hangUp: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newCache(t)
			merged := january(2025, 25)
			c.mergedPulls(merged)
			server := shop()
			server.discussions = func(v variables) answer {
				if v.number("n0") == 25 { // the first page
					return discussionsFrom(discussedPulls(merged))(v)
				}
				return failure
			}
			complete, lines := c.fetch(server.start(t), "2024-01-01", "discussions")
			if diff := cmp.Diff(span(6, 25), c.numbers("discussions.jsonl")); diff != "" || complete {
				t.Errorf("%v\n%s", complete, diff)
			}
			wantPrefix(t, last(lines), "discussions: 20 rows, then failed (HTTP ")

			// the same failure on the first page: nothing new, the file stays
			first := newCache(t)
			first.mergedPulls(merged)
			server.discussions = fixed(failure)
			complete, lines = first.fetch(server.start(t), "2024-01-01", "discussions")
			if complete || first.has("discussions.jsonl") {
				t.Errorf("%v, %q", complete, lines)
			}
			wantPrefix(t, last(lines), "discussions: failed")
		})
	}
}
