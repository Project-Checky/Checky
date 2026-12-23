package github

import (
	"compress/gzip"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func readGolden(t *testing.T, name string, into any) {
	t.Helper()
	file, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // only read
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.UnmarshalRead(unzipped, into); err != nil {
		t.Fatal(err)
	}
}

// The recorded files are what the feeders were built for: every row, every request and every line of a complete fetch
// has to stay as it is. The answers hold deleted accounts, texts beyond every limit, bots, drafts, missing fields, a
// pull request that comes twice and one that is gone.
func TestCompleteFetchAsRecorded(t *testing.T) {
	t.Parallel()
	var answers struct {
		Rest        map[string]any `json:"rest"`
		Reviews     []any          `json:"reviews"`
		Discussions map[string]any `json:"discussions"`
	}
	readGolden(t, "answers.json.gz", &answers)
	var want struct {
		Lines []string `json:"lines"`
		Calls []struct {
			Path   string            `json:"path"`
			Params map[string]string `json:"params"`
		} `json:"calls"`
		ReviewQueries     []map[string]any `json:"reviewQueries"`
		DiscussionQueries []map[string]any `json:"discussionQueries"`
		Files             map[string][]any `json:"files"`
		ReviewsQuery      string           `json:"reviewsQuery"`
		DiscussionsQuery  string           `json:"discussionsQuery"`
	}
	readGolden(t, "expected.json.gz", &want)

	nodes := make(map[int]any)
	for number, node := range answers.Discussions {
		n, err := strconv.Atoi(number)
		if err != nil {
			t.Fatal(err)
		}
		nodes[n] = node
	}
	server := &fakeGitHub{rest: answers.Rest, reviews: reviewsFrom(answers.Reviews), discussions: discussionsFrom(nodes)}
	c := newCache(t)
	c.sizes.page, c.sizes.reviews = 2, 2
	complete, lines := c.fetch(server.start(t), "2024-01-01", Endpoints()...)
	if !complete {
		t.Errorf("the fetch is not complete: %q", lines)
	}

	seconds := regexp.MustCompile(`[\d.]+s$`)
	for i, line := range lines {
		lines[i] = strings.Replace(seconds.ReplaceAllString(line, "<time>"), c.folder, "<cache>", 1)
	}
	if diff := cmp.Diff(want.Lines, lines); diff != "" {
		t.Errorf("lines (-recorded +new):\n%s", diff)
	}
	if len(want.Files) != len(Endpoints()) {
		t.Errorf("%d files are recorded", len(want.Files))
	}
	for name, rows := range want.Files {
		if diff := cmp.Diff(rows, readCache[any](c, name+".jsonl")); diff != "" {
			t.Errorf("%s (-recorded +new):\n%s", name, diff)
		}
	}
	if left, err := filepath.Glob(filepath.Join(c.folder, "*tmp*")); err != nil || len(left) > 0 {
		t.Errorf("temporary files are left: %v, %v", left, err)
	}

	if len(server.calls) != len(want.Calls) {
		t.Fatalf("%d requests, recorded are %d", len(server.calls), len(want.Calls))
	}
	for i, got := range server.calls {
		params := make(map[string]string)
		for name := range got.params {
			params[name] = got.params.Get(name)
		}
		if diff := cmp.Diff(want.Calls[i].Params, params); diff != "" || got.path != want.Calls[i].Path {
			t.Errorf("request %d: %s, recorded is %s\n%s", i, got.path, want.Calls[i].Path, diff)
		}
	}
	for _, queries := range []struct {
		recorded []map[string]any
		sent     []variables
	}{{want.ReviewQueries, server.reviewQueries}, {want.DiscussionQueries, server.discussionQueries}} {
		if diff := cmp.Diff(plain(t, queries.recorded), plain(t, queries.sent)); diff != "" {
			t.Errorf("variables (-recorded +new):\n%s", diff)
		}
	}
	if diff := cmp.Diff(want.ReviewsQuery, server.texts[0]); diff != "" {
		t.Errorf("query for reviews:\n%s", diff)
	}
	if diff := cmp.Diff(want.DiscussionsQuery, discussionsQuery(3)); diff != "" {
		t.Errorf("query for discussions:\n%s", diff)
	}
}

func plain(t *testing.T, value any) (out any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
