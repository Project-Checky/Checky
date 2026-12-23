package github

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/config"
)

func TestParseEndpointsAndSince(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		list string
		want []string
		err  string
	}{
		{"pulls,releases", []string{"pulls", "releases"}, ""},
		{" issues , ,pulls,", []string{"issues", "pulls"}, ""},
		{"", nil, ""},
		{"pulls,nope, x", nil, "unknown: nope, x. Choose from pulls, issues, runs, releases, deployments, reviews, discussions"},
	} {
		got, err := ParseEndpoints(tt.list)
		if diff := cmp.Diff(tt.want, got); diff != "" || (err == nil) != (tt.err == "") || (err != nil && err.Error() != tt.err) {
			t.Errorf("%q: %v, %v", tt.list, got, err)
		}
	}
	for text, valid := range map[string]bool{"2025-01-15": true, "last week": false, "2025-1-5": false, "2025-01-15T00": false} {
		if err := CheckSince(text); (err == nil) != valid {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestRepositoryThatCannotBeFetched(t *testing.T) {
	t.Parallel()
	var lines []string
	say := func(line string) { lines = append(lines, line) }
	complete, err := New(shop().start(t), say, nil).Fetch(t.Context(), &config.Repo{Name: "shop"}, []string{"pulls"}, "2024-01-01")
	if complete || err != nil || len(lines) != 1 || !strings.Contains(lines[0], "no 'github' name") {
		t.Errorf("without a name on GitHub: %v, %v, %q", complete, err, lines)
	}

	c := newCache(t)
	server := shop()
	server.rest["repos/example/shop"] = refuse(http.StatusNotFound, "Not Found")
	complete, lines = c.fetch(server.start(t), "2024-01-01", "pulls")
	if diff := cmp.Diff([]string{"example/shop: cannot read the repository (HTTP 404: Not Found)"}, lines); diff != "" || complete {
		t.Error(diff)
	}
	server.rest["repos/example/shop"] = rateLimited()
	complete, lines = c.fetch(server.start(t), "2024-01-01", "pulls")
	want := []string{"stopped: rate limit reached (API rate limit exceeded); reset at 2026-11-28 03:00:02 UTC"}
	if diff := cmp.Diff(want, lines); diff != "" || complete {
		t.Error(diff)
	}
}

// approvals returns the answers of pulls.jsonl: "yes", "no", or "" for not known.
func (c *cache) approvals() map[int]string {
	c.t.Helper()
	out := make(map[int]string)
	for _, row := range readCache[struct {
		Number   int   `json:"number"`
		Approved *bool `json:"approved"`
	}](c, "pulls.jsonl") {
		switch {
		case row.Approved == nil:
			out[row.Number] = ""
		case *row.Approved:
			out[row.Number] = "yes"
		default:
			out[row.Number] = "no"
		}
	}
	return out
}

// mergedShop has its newest merge on 1 March at noon, so the 60 days start on 31 December at noon.
func mergedShop() *fakeGitHub {
	g := shop()
	g.rest["repos/example/shop/pulls"] = []any{
		rawPull(14, "2025-03-05T00:00:00Z", false),
		rawPull(13, "2025-03-01T12:00:00Z", true),
		rawPull(12, "2025-02-20T12:00:00Z", true),
		rawPull(11, "2024-12-31T12:00:00Z", true), // the first moment of the 60 days
		rawPull(10, "2024-12-31T11:59:59Z", true), // one second too old
	}
	g.rest["repos/example/shop/pulls/13/reviews"] = []any{rawReview("APPROVED", "2025-03-01T12:00:00Z")} // at the merge
	g.rest["repos/example/shop/pulls/12/reviews"] = []any{
		rawReview("COMMENTED", "2025-02-19T00:00:00Z"), rawReview("APPROVED", "2025-02-20T12:00:01Z"), // after the merge
	}
	g.rest["repos/example/shop/pulls/11/reviews"] = []any{}
	return g
}

func reviewPaths(numbers ...int) []string {
	var out []string
	for _, n := range numbers {
		out = append(out, fmt.Sprintf("repos/example/shop/pulls/%d/reviews", n))
	}
	return out
}

func TestApprovalsAreAskedOnce(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	check := func(server *fakeGitHub, asked []string, want map[int]string) {
		t.Helper()
		if complete, lines := c.fetch(server.start(t), "2024-01-01", "pulls"); !complete {
			t.Errorf("not complete: %q", lines)
		}
		if diff := cmp.Diff(want, c.approvals()); diff != "" {
			t.Errorf("approvals:\n%s", diff)
		}
		if diff := cmp.Diff(asked, server.paths("/reviews")); diff != "" {
			t.Errorf("asked:\n%s", diff)
		}
	}
	// 12 was approved after the merge and 11 never. 10 is too old and 14 is open: not asked. The newest merge is first
	first := map[int]string{10: "", 11: "no", 12: "no", 13: "yes", 14: ""}
	check(mergedShop(), reviewPaths(13, 12, 11), first)
	check(mergedShop(), nil, first) // yes and no both come from the old file

	// 14 is merged: one request, for 14 alone. 11 is now older than 60 days and keeps its answer
	later := mergedShop()
	pulls := slices.Clone(later.rest["repos/example/shop/pulls"].([]any)) //nolint:errcheck // built above
	pulls[0] = rawPull(14, "2025-03-05T00:00:00Z", true)
	later.rest["repos/example/shop/pulls"] = pulls
	later.rest["repos/example/shop/pulls/14/reviews"] = []any{rawReview("APPROVED", "2025-03-04T00:00:00Z")}
	check(later, reviewPaths(14), map[int]string{10: "", 11: "no", 12: "no", 13: "yes", 14: "yes"})
}

func TestRateLimitDuringTheApprovalsKeepsTheList(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	server := mergedShop()
	server.rest["repos/example/shop/pulls/12/reviews"] = rateLimited()
	complete, lines := c.fetch(server.start(t), "2024-01-01", Endpoints()...)
	if complete {
		t.Error("the fetch says it is complete")
	}
	wantPrefix(t, last(lines), "pulls: 5 rows, then stopped, rate limit reached")
	if diff := cmp.Diff(map[int]string{10: "", 11: "", 12: "", 13: "yes", 14: ""}, c.approvals()); diff != "" {
		t.Error(diff)
	}
	if diff := cmp.Diff(reviewPaths(13, 12), server.paths("/reviews")); diff != "" {
		t.Error(diff)
	}
	if c.has("issues.jsonl") || len(server.paths("/issues")) > 0 {
		t.Error("another endpoint was asked after the limit")
	}

	again := mergedShop()
	c.fetch(again.start(t), "2024-01-01", "pulls")
	if diff := cmp.Diff(reviewPaths(12, 11), again.paths("/reviews")); diff != "" {
		t.Errorf("the next fetch asks what is missing:\n%s", diff)
	}
	if diff := cmp.Diff(map[int]string{10: "", 11: "no", 12: "no", 13: "yes", 14: ""}, c.approvals()); diff != "" {
		t.Error(diff)
	}
}

func TestFailureDuringTheApprovalsKeepsTheOldFile(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	c.write("pulls.jsonl", "{\"number\": 1}\n")
	server := mergedShop()
	server.rest["repos/example/shop/pulls/12/reviews"] = refuse(http.StatusInternalServerError, "boom")
	complete, lines := c.fetch(server.start(t), "2024-01-01", "pulls")
	if complete || last(lines) != "pulls: failed (HTTP 500: boom), file not changed" || c.text("pulls.jsonl") != "{\"number\": 1}\n" {
		t.Errorf("%v, %q", complete, lines)
	}
}

func TestRateLimitStopsTheFetchAndKeepsOldFiles(t *testing.T) {
	t.Parallel()
	for name, reply := range map[string]answer{
		"403 without a rest":  rateLimited(),
		"403 with a wait":     {status: http.StatusForbidden, header: map[string]string{"Retry-After": "60"}, body: object{}},
		"403 that says so":    refuse(http.StatusForbidden, "You have exceeded a secondary Rate Limit"),
		"429 without a reset": refuse(http.StatusTooManyRequests, "slow down"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newCache(t)
			c.write("pulls.jsonl", "{\"number\": 1}\n")
			server := shop()
			server.rest["repos/example/shop/pulls"] = reply
			complete, lines := c.fetch(server.start(t), "2024-01-01", Endpoints()...)
			if complete || c.text("pulls.jsonl") != "{\"number\": 1}\n" || c.has("issues.jsonl") || len(server.calls) != 2 {
				t.Errorf("complete %v, %d requests, %q", complete, len(server.calls), lines)
			}
			wantPrefix(t, last(lines), "pulls: stopped, rate limit reached")
			if !strings.HasSuffix(last(lines), ". The file was not changed. Remaining endpoints were not tried.") {
				t.Error(last(lines))
			}
		})
	}
}

func TestLimitThatRunsOutDuringPaging(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	c.sizes.page = 2
	server := shop()
	server.header = map[string]string{"X-RateLimit-Remaining": "1", "X-RateLimit-Reset": "soon"}
	complete, lines := c.fetch(server.start(t), "2020-01-01", "pulls")
	if complete || c.has("pulls.jsonl") || len(server.paths("/pulls")) != 1 {
		t.Errorf("%v, %q", complete, lines)
	}
	wantPrefix(t, last(lines), "pulls: stopped, rate limit reached; reset at unknown.")
	// the last answer that was allowed is enough for a walk of one page
	if complete, lines := c.fetch(server.start(t), "2025-03-01", "pulls"); !complete {
		t.Errorf("one page: %q", lines)
	}
}

func TestAFailingEndpointDoesNotStopTheOthers(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	server := shop()
	runs := server.rest["repos/example/shop/actions/runs"]
	server.rest["repos/example/shop/issues"] = refuse(http.StatusGone, "Issues are disabled for this repo")
	server.rest["repos/example/shop/actions/runs"] = refuse(http.StatusInternalServerError, "boom")
	server.rest["repos/example/shop/deployments"] = object{"no": "list"}
	complete, lines := c.fetch(server.start(t), "2024-01-01", Endpoints()...)
	if complete {
		t.Error("a 500 has to count as a failure")
	}
	for name, want := range map[string]bool{"pulls": true, "issues": false, "runs": false, "releases": true, "deployments": false, "reviews": true} {
		if c.has(name+".jsonl") != want {
			t.Errorf("%s.jsonl is there: %v", name, !want)
		}
	}
	for _, line := range []string{
		"issues: not available (HTTP 410: Issues are disabled for this repo), file not changed",
		"runs: failed (HTTP 500: boom), file not changed",
		"deployments: failed (HTTP 200: unexpected answer), file not changed",
	} {
		if !slices.Contains(lines, line) {
			t.Errorf("no line %q in %q", line, lines)
		}
	}
	server.rest["repos/example/shop/actions/runs"] = runs
	if complete, lines := c.fetch(server.start(t), "2024-01-01", "issues", "runs"); !complete {
		t.Errorf("an endpoint that is not there is no failure: %q", lines)
	}
}

func TestARequestWithoutAnAnswerCountsAsAFailedEndpoint(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	server := shop()
	server.rest["repos/example/shop/pulls"] = answer{hangUp: true}
	complete, lines := c.fetch(server.start(t), "2024-01-01", Endpoints()...)
	if complete || c.has("pulls.jsonl") {
		t.Errorf("%v, %q", complete, lines)
	}
	wantPrefix(t, lines[1], "pulls: failed (HTTP 0: ")
	for _, name := range []string{"issues", "runs", "releases", "deployments"} {
		if !c.has(name + ".jsonl") {
			t.Errorf("%s was not fetched", name)
		}
	}

	offline := httptest.NewServer(http.NotFoundHandler())
	offline.Close()
	complete, lines = c.fetch(NewHTTPS(offline.URL, ""), "2024-01-01", "pulls")
	if complete || len(lines) != 1 || strings.Contains(lines[0], offline.URL+"/") {
		t.Errorf("%v, %q", complete, lines)
	}
	wantPrefix(t, lines[0], "example/shop: cannot read the repository (HTTP 0: ")
}

func TestIssuesAreSkippedWhenTheRepositoryHasNone(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	server := shop()
	server.rest["repos/example/shop"] = object{"default_branch": "trunk", "has_issues": false}
	if complete, lines := c.fetch(server.start(t), "2024-01-01", "issues", "runs"); !complete || c.text("issues.jsonl") != "" {
		t.Errorf("%v, %q", complete, lines)
	}
	if len(server.paths("/issues")) > 0 || server.paramsOf("/runs")[0].Get("branch") != "trunk" {
		t.Errorf("requests: %v", server.calls)
	}
}

func TestRunsAreCapped(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	c.sizes.runs = 3
	server := shop()
	var many []any
	for i := range 10 {
		many = append(many, object{"id": i, "name": "w", "conclusion": "success", "created_at": fmt.Sprintf("2025-03-%02dT00:00:00Z", 30-i)})
	}
	server.rest["repos/example/shop/actions/runs"] = object{"workflow_runs": many}
	c.fetch(server.start(t), "2024-01-01", "runs")
	var ids []int
	for _, row := range readCache[struct {
		ID int `json:"run_id"`
	}](c, "runs.jsonl") {
		ids = append(ids, row.ID)
	}
	if diff := cmp.Diff([]int{2, 1, 0}, ids); diff != "" { // the newest three, the oldest first
		t.Error(diff)
	}
}

func TestAnItemThatComesTwiceIsKeptOnce(t *testing.T) {
	t.Parallel()
	c := newCache(t)
	c.sizes.page = 2
	server := shop()
	first := with(rawPull(3, "2025-03-03T00:00:00Z", false), object{"id": 33})
	server.rest["repos/example/shop/pulls"] = []any{
		first, with(rawPull(2, "2025-03-02T00:00:00Z", false), object{"id": 22}),
		first, with(rawPull(1, "2025-03-01T00:00:00Z", false), object{"id": 11}),
	}
	c.fetch(server.start(t), "2024-01-01", "pulls")
	if diff := cmp.Diff([]int{1, 2, 3}, c.numbers("pulls.jsonl")); diff != "" {
		t.Error(diff)
	}
}

func TestOnlyTheNameGoesOut(t *testing.T) {
	t.Parallel()
	server := shop()
	newCache(t).fetch(server.start(t), "2024-01-01", Endpoints()...)
	// never the date filter of the API: it filters on updates
	known := []string{"state", "sort", "direction", "per_page", "page", "branch"}
	for _, sent := range server.calls {
		for name := range maps.Keys(sent.params) {
			if !slices.Contains(known, name) || !strings.HasPrefix(sent.path, "repos/example/shop") {
				t.Errorf("request %v", sent)
			}
		}
	}
}

// stopping ends the context while a request is open.
type stopping struct {
	Transport
	path string
	stop context.CancelCauseFunc
}

func (s stopping) Get(ctx context.Context, path string, params url.Values) (*Response, error) {
	if strings.HasSuffix(path, s.path) {
		s.stop(errStop)
	}
	return s.Transport.Get(ctx, path, params)
}

var errStop = errors.New("stopped by a signal")

func TestAStopEndsTheFetch(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancelCause(t.Context())
	defer stop(nil)
	c := newCache(t)
	c.write("issues.jsonl", "{\"number\": 1}\n")
	server := shop()
	f := New(stopping{server.start(t), "/issues", stop}, nil, nil)
	complete, err := f.Fetch(ctx, &config.Repo{Name: "shop", GitHub: "example/shop", GitHubCache: c.folder}, Endpoints(), "2024-01-01")
	if complete || !errors.Is(err, errStop) {
		t.Errorf("%v, %v", complete, err)
	}
	if !c.has("pulls.jsonl") || c.text("issues.jsonl") != "{\"number\": 1}\n" || c.has("runs.jsonl") {
		t.Error("the files before the stop are written, the others stay as they were")
	}
}
