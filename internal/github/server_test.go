package github

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Project-Checky/Checky/internal/config"
)

type object = map[string]any

// answer is what the fake GitHub says to one request.
type answer struct {
	status int
	header map[string]string
	body   any
	hangUp bool // close the connection without an answer
}

func refuse(status int, message string) answer {
	return answer{status: status, body: object{"message": message}}
}

func rateLimited() answer {
	a := refuse(http.StatusForbidden, "API rate limit exceeded")
	a.header = map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "1795834802"}
	return a
}

type variables map[string]jsontext.Value

func (v variables) number(name string) int {
	n, err := strconv.Atoi(string(v[name]))
	if err != nil {
		return -1
	}
	return n
}

// asked returns the pull requests a query for discussions names, in the order of their aliases.
func (v variables) asked() []int {
	var numbers []int
	for i := 0; v[fmt.Sprintf("n%d", i)] != nil; i++ {
		numbers = append(numbers, v.number(fmt.Sprintf("n%d", i)))
	}
	return numbers
}

type call struct {
	path   string
	params url.Values
}

// fakeGitHub answers from a table. A REST list is paged by page and per_page, and one inside an object under its key
// too. reviews and discussions answer the GraphQL queries.
type fakeGitHub struct {
	rest        map[string]any // path to a list, an object, or an answer
	reviews     func(variables) answer
	discussions func(variables) answer
	header      map[string]string // sent with every answer

	mu                               sync.Mutex
	calls                            []call
	reviewQueries, discussionQueries []variables
	texts                            []string // of the GraphQL queries
	url                              string
}

func (g *fakeGitHub) start(t *testing.T) *HTTPS {
	t.Helper()
	server := httptest.NewServer(g)
	t.Cleanup(server.Close)
	g.url = server.URL
	transport := NewHTTPS(server.URL, "test-token")
	transport.client.Transport = inTurn{g}
	return transport
}

// inTurn passes the lock of the fake to the test after every request, so a test may read and change the fake between
// two fetches.
type inTurn struct{ g *fakeGitHub }

func (r inTurn) RoundTrip(request *http.Request) (*http.Response, error) {
	r.pass()
	defer r.pass()
	return http.DefaultTransport.RoundTrip(request)
}

func (r inTurn) pass() {
	r.g.mu.Lock()
	r.g.mu.Unlock() //nolint:staticcheck,gocritic // the empty section orders the memory accesses
}

func (g *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	reply := g.reply(r)
	g.mu.Unlock()
	if reply.hangUp {
		panic(http.ErrAbortHandler)
	}
	for _, header := range []map[string]string{g.header, reply.header} {
		for name, value := range header {
			w.Header().Set(name, value)
		}
	}
	w.WriteHeader(reply.status)
	if err := json.MarshalWrite(w, reply.body); err != nil {
		panic(err)
	}
}

func (g *fakeGitHub) reply(r *http.Request) answer {
	if r.URL.Path == "/graphql" {
		var query struct {
			Query     string    `json:"query"`
			Variables variables `json:"variables"`
		}
		if err := json.UnmarshalRead(r.Body, &query); err != nil {
			return refuse(http.StatusBadRequest, err.Error())
		}
		g.texts = append(g.texts, query.Query)
		if query.Variables["n0"] != nil {
			g.discussionQueries = append(g.discussionQueries, query.Variables)
			return g.discussions(query.Variables)
		}
		g.reviewQueries = append(g.reviewQueries, query.Variables)
		return g.reviews(query.Variables)
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	g.calls = append(g.calls, call{path, r.URL.Query()})
	route, found := g.rest[path]
	if !found {
		return refuse(http.StatusTeapot, "no answer for "+path)
	}
	switch route := route.(type) {
	case answer:
		return route
	case []any:
		return answer{status: http.StatusOK, body: pageOf(route, r.URL.Query())}
	case object:
		if list, ok := route["workflow_runs"].([]any); ok {
			return answer{status: http.StatusOK, body: object{"workflow_runs": pageOf(list, r.URL.Query())}}
		}
	}
	return answer{status: http.StatusOK, body: route}
}

func pageOf(list []any, params url.Values) []any {
	page, _ := strconv.Atoi(params.Get("page"))
	size, _ := strconv.Atoi(params.Get("per_page"))
	return cutOut(list, (page-1)*size, size)
}

func cutOut(list []any, start, size int) []any {
	start = min(max(start, 0), len(list))
	return list[start:min(start+size, len(list))]
}

func (g *fakeGitHub) paths(suffix string) []string {
	var out []string
	for _, c := range g.calls {
		if strings.HasSuffix(c.path, suffix) {
			out = append(out, c.path)
		}
	}
	return out
}

func (g *fakeGitHub) paramsOf(suffix string) []url.Values {
	var out []url.Values
	for _, c := range g.calls {
		if strings.HasSuffix(c.path, suffix) {
			out = append(out, c.params)
		}
	}
	return out
}

func (g *fakeGitHub) askedNumbers() [][]int {
	var out [][]int
	for _, query := range g.discussionQueries {
		out = append(out, query.asked())
	}
	return out
}

func graphData(repository any, rate object) answer {
	return answer{status: http.StatusOK, body: object{"data": object{"rateLimit": rate, "repository": repository}}}
}

func plenty() object { return object{"cost": 1, "remaining": 4000, "resetAt": "x"} }

func reviewsFrom(nodes []any) func(variables) answer { return reviewsWithRate(nodes, plenty()) }

func reviewsWithRate(nodes []any, rate object) func(variables) answer {
	return func(v variables) answer {
		start, _ := strconv.Atoi(strings.Trim(string(v["cursor"]), `"`)) // null is 0
		end := start + v.number("first")
		return graphData(object{"pullRequests": object{
			"pageInfo": object{"hasNextPage": end < len(nodes), "endCursor": strconv.Itoa(end)},
			"nodes":    cutOut(nodes, start, end-start),
		}}, rate)
	}
}

func discussionsFrom(nodes map[int]any) func(variables) answer {
	return discussionsWithRate(nodes, plenty())
}

func discussionsWithRate(nodes map[int]any, rate object) func(variables) answer {
	return func(v variables) answer {
		found := object{}
		for i, number := range v.asked() {
			found[fmt.Sprintf("p%d", i)] = nodes[number]
		}
		return graphData(found, rate)
	}
}

// ---- what GitHub holds ----

const sha = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func rawPull(number int, created string, merged bool) object {
	pull := object{
		"number": number, "title": fmt.Sprintf("PR %d", number), "body": nil, "user": object{"login": "ada", "type": "User"},
		"labels": []any{object{"name": "b"}, object{"name": "a"}}, "state": "open", "created_at": created, "closed_at": nil,
		"merged_at": nil, "merge_commit_sha": sha, "updated_at": "2030-01-01T00:00:00Z",
		"html_url": fmt.Sprintf("https://github.com/example/shop/pull/%d", number), "comments": 4,
	}
	if merged {
		pull["state"], pull["closed_at"], pull["merged_at"] = "closed", created, created
	}
	return pull
}

func with(o, changes object) object {
	o = maps.Clone(o)
	maps.Copy(o, changes)
	return o
}

func rawReview(state, at string) object {
	return object{"state": state, "submitted_at": at, "user": object{"login": "rita"}, "body": ""}
}

func rawActor(login string) any {
	kind := "User"
	switch login {
	case "":
		return nil
	case "coderabbitai", "renovate", "dependabot":
		kind = "Bot"
	}
	return object{"__typename": kind, "login": login}
}

func rawReviewed(number int, created string) object {
	return object{
		"number": number, "createdAt": created, "mergedAt": strings.Replace(created, "T00", "T05", 1), "additions": 120,
		"deletions": 30, "changedFiles": 4, "author": rawActor("ada"), "mergedBy": rawActor("ben"),
		"comments": object{"totalCount": 0}, "reviewThreads": object{"totalCount": 0},
		"latestOpinionatedReviews": object{"nodes": []any{}}, "reviews": object{"totalCount": 0, "nodes": []any{}},
	}
}

func reviewedPulls() []any {
	return []any{
		rawReviewed(9, "2025-03-05T00:00:00Z"), rawReviewed(8, "2025-03-04T00:00:00Z"), rawReviewed(7, "2025-03-03T00:00:00Z"),
		rawReviewed(6, "2023-12-31T00:00:00Z"), // older than the walk wants: it ends here
		rawReviewed(5, "2023-11-01T00:00:00Z"),
	}
}

func rawText(id, login, body string) object {
	return object{"id": id, "createdAt": "2025-03-05T06:00:00Z", "body": body, "author": rawActor(login), "reactionGroups": []any{}}
}

func rawDiscussed(number int, merged string, comments ...any) object {
	return object{
		"number": number, "createdAt": strings.Replace(merged, "T05", "T00", 1), "mergedAt": merged, "author": rawActor("ada"),
		"reactionGroups": []any{}, "comments": object{"totalCount": len(comments), "nodes": comments},
		"reviews": object{"totalCount": 0, "nodes": []any{}}, "reviewThreads": object{"totalCount": 0, "nodes": []any{}},
	}
}

func discussedPulls(merged map[int]string) map[int]any {
	nodes := make(map[int]any)
	for number, at := range merged {
		nodes[number] = rawDiscussed(number, at)
	}
	return nodes
}

// shop is a repository with something for every endpoint.
func shop() *fakeGitHub {
	run := func(id int, conclusion any, created string) object {
		return object{"id": id, "name": "build", "status": "in_progress", "conclusion": conclusion, "head_sha": sha, "event": "push",
			"created_at": created, "html_url": fmt.Sprintf("https://github.com/example/shop/actions/runs/%d", id)}
	}
	return &fakeGitHub{
		rest: map[string]any{
			"repos/example/shop": object{"default_branch": "main", "has_issues": true},
			"repos/example/shop/pulls": []any{
				rawPull(6, "2025-03-01T00:00:00Z", false), rawPull(5, "2025-02-01T00:00:00Z", true),
				rawPull(4, "2025-01-01T00:00:00Z", false), rawPull(3, "2023-12-31T23:00:00Z", false),
				rawPull(2, "2023-01-01T00:00:00Z", false),
			},
			"repos/example/shop/pulls/5/reviews": []any{rawReview("APPROVED", "2025-01-31T00:00:00Z")},
			"repos/example/shop/issues": []any{
				with(rawPull(7, "2025-03-02T00:00:00Z", false), object{"pull_request": object{"url": "u"}}),
				rawPull(1, "2025-01-05T00:00:00Z", false),
			},
			"repos/example/shop/actions/runs": object{"workflow_runs": []any{
				run(2, nil, "2025-03-03T00:00:00Z"), run(1, "success", "2025-03-02T00:00:00Z"),
			}},
			"repos/example/shop/releases": []any{object{"tag_name": "v2", "target_commitish": "main", "created_at": "2025-02-01T00:00:00Z"}},
			"repos/example/shop/tags":     []any{object{"name": "v2", "commit": object{"sha": strings.Repeat("b", 40)}}},
			"repos/example/shop/deployments": []any{
				object{"id": 9, "sha": sha, "environment": "test", "created_at": "2025-03-01T00:00:00Z", "url": "u"},
			},
		},
		reviews: reviewsFrom(reviewedPulls()),
		discussions: discussionsFrom(discussedPulls(map[int]string{
			9: "2025-03-05T05:00:00Z", 8: "2025-03-04T05:00:00Z", 7: "2025-03-03T05:00:00Z",
		})),
	}
}

// ---- one fetch ----

// cache is the cache folder of the example repository.
type cache struct {
	t      *testing.T
	folder string
	sizes  sizes
}

func newCache(t *testing.T) *cache {
	t.Helper()
	return &cache{t: t, folder: filepath.Join(t.TempDir(), "cache"), sizes: measured()}
}

// fetch runs one fetch and returns the lines it said.
func (c *cache) fetch(transport Transport, since string, names ...string) (complete bool, lines []string) {
	c.t.Helper()
	f := New(transport, func(line string) { lines = append(lines, line) }, nil)
	f.sizes = c.sizes
	complete, err := f.Fetch(c.t.Context(), &config.Repo{Name: "shop", GitHub: "example/shop", GitHubCache: c.folder}, names, since)
	if err != nil {
		c.t.Fatal(err)
	}
	return complete, lines
}

func (c *cache) write(name, content string) {
	c.t.Helper()
	if err := os.MkdirAll(c.folder, 0o750); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.folder, name), []byte(content), 0o600); err != nil {
		c.t.Fatal(err)
	}
}

func (c *cache) text(name string) string {
	c.t.Helper()
	data, err := os.ReadFile(filepath.Join(c.folder, name))
	if err != nil {
		c.t.Fatal(err)
	}
	return string(data)
}

func (c *cache) has(name string) bool {
	_, err := os.Stat(filepath.Join(c.folder, name))
	return err == nil
}

// mergedPulls writes reviews.jsonl with only the fields the discussions read.
func (c *cache) mergedPulls(merged map[int]string) {
	c.t.Helper()
	var text strings.Builder
	for _, number := range slices.Sorted(maps.Keys(merged)) {
		fmt.Fprintf(&text, "{\"merged_at\":%q,\"number\":%d}\n", merged[number], number)
	}
	c.write("reviews.jsonl", text.String())
}

func readCache[T any](c *cache, name string) []T {
	c.t.Helper()
	var out []T
	dec := jsontext.NewDecoder(strings.NewReader(c.text(name)))
	for {
		var row T
		err := json.UnmarshalDecode(dec, &row)
		if err == io.EOF { //nolint:errorlint // the decoder returns it as it is
			return out
		}
		if err != nil {
			c.t.Fatal(err)
		}
		out = append(out, row)
	}
}

type numberRow struct {
	Number int  `json:"number"`
	Old    bool `json:"old"`
}

func (c *cache) numbers(name string) []int {
	c.t.Helper()
	var out []int
	for _, row := range readCache[numberRow](c, name) {
		out = append(out, row.Number)
	}
	return out
}

func last(lines []string) string { return lines[len(lines)-1] }

func wantPrefix(t *testing.T, line, prefix string) {
	t.Helper()
	if !strings.HasPrefix(line, prefix) {
		t.Errorf("line %q does not start with %q", line, prefix)
	}
}

func span(from, to int) []int {
	var out []int
	for n := from; n <= to; n++ {
		out = append(out, n)
	}
	return out
}
