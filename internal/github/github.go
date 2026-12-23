// Package github copies what GitHub knows about a public repository into the cache folder: pull requests, issues, CI
// runs, releases, deployments, the reviews of merged pull requests and the discussion on them. The feeders read the
// files, one JSON object per line.
//
// Only the public name of the repository goes to the API. A file is replaced as a whole, so a failed or interrupted
// fetch leaves the old one in place. One failing endpoint does not stop the others, a rate limit does.
//
// The reviews and discussions come from the GraphQL API, which needs a login: without gh and without a token these
// endpoints are not available and their files stay as they are (docs/adr/0280, 0315).
package github

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/config/logfile"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/jsonl"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// recentDays is how long after its merge a pull request is asked again: approvals are read, and discussions read once
// more, for the pull requests merged in this many days before the newest merge.
const recentDays = 60

// sizes are how much one request asks for and where a walk ends.
type sizes struct {
	page        int // items of a REST page
	reviews     int // pull requests per query, and the smallest number after queries that timed out
	reviewsMin  int
	discussions int
	discussMin  int
	runs        int // newest runs kept
	deployments int
	tagPages    int
}

// Measured on Kafka and Artemis: a page of 50 pull requests with their reviews costs 1 point and takes about 5 s. A page
// of 100 took 10 to 13 s, close to the time GitHub allows a query, and failed once. 10, 20 and 25 discussions by number
// cost 5, 11 and 13 points and took 1.2 to 3.1 s. 25 gave an answer of 1 MB on Artemis; 20 keeps it below 0.8 MB
// (docs/adr/0315).
func measured() sizes {
	return sizes{
		page: 100, reviews: 50, reviewsMin: 12, discussions: 20, discussMin: 5, runs: 1000, deployments: 300, tagPages: 30,
	}
}

// Fetcher fills the cache folder of a repository.
type Fetcher struct {
	transport Transport
	say       func(string)
	log       *slog.Logger
	sizes     sizes
}

// New returns a fetcher. It tells say one line per endpoint, and writes the same lines to log: a fetch of a long
// history takes minutes and can stop. Either may be nil.
func New(transport Transport, say func(string), log *slog.Logger) *Fetcher {
	if say == nil {
		say = func(string) {}
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Fetcher{transport: transport, say: say, log: logfile.Part(log, "fetch"), sizes: measured()}
}

// endpoint is one file of the cache. fetch returns its rows. Together with an error, a table that is not nil holds what
// was read before it and is still written.
type endpoint struct {
	name  string
	fetch func(*source, context.Context) (table, error)
}

func endpoints() []endpoint {
	return []endpoint{
		{"pulls", (*source).pulls},
		{"issues", (*source).issues},
		{"runs", (*source).runs},
		{"releases", (*source).releases},
		{"deployments", (*source).deployments},
		{"reviews", (*source).reviews},
		{"discussions", (*source).discussions}, // reads the file of the reviews
	}
}

// Endpoints lists what can be fetched, in the order of a complete fetch. Each name is that of a file in the cache.
func Endpoints() []string {
	var names []string
	for _, e := range endpoints() {
		names = append(names, e.name)
	}
	return names
}

// ParseEndpoints reads a list such as "pulls, issues". The names keep their order.
func ParseEndpoints(list string) ([]string, error) {
	var wanted, unknown []string
	known := Endpoints()
	for name := range strings.SplitSeq(list, ",") {
		name = textutil.TrimSpace(name)
		switch {
		case name == "":
		case slices.Contains(known, name):
			wanted = append(wanted, name)
		default:
			unknown = append(unknown, name)
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("unknown: %s. Choose from %s", strings.Join(unknown, ", "), strings.Join(known, ", "))
	}
	return wanted, nil
}

var day = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// CheckSince says whether a text has the form of the day a fetch starts at.
func CheckSince(text string) error {
	if !day.MatchString(text) {
		return errors.New("use the form YYYY-MM-DD")
	}
	return nil
}

// source is the repository of one fetch.
type source struct {
	transport Transport
	sizes     sizes
	repo      string // owner/name
	since     string // day the walk goes back to
	folder    string
	meta      repository
}

type repository struct {
	DefaultBranch string `json:"default_branch"`
	HasIssues     *bool  `json:"has_issues"`
}

// Fetch reads the named endpoints, back to the day since, into the cache folder of the repository. complete is false
// when an endpoint failed or the rate limit is reached; what happened was said. An endpoint that is not available, such
// as the issues of a repository without any, is no failure. An error is for anything else: ctx has ended, a file cannot
// be written, or GitHub sent something that is no answer to the question. It ends the fetch.
func (f *Fetcher) Fetch(ctx context.Context, repo *config.Repo, names []string, since string) (complete bool, err error) {
	if repo.GitHub == "" {
		f.tell("%s: the configuration has no 'github' name, nothing to fetch", repo.Name)
		return false, nil
	}
	wanted, err := byName(names)
	if err != nil {
		return false, err
	}
	src := &source{transport: f.transport, sizes: f.sizes, repo: repo.GitHub, since: since, folder: repo.GitHubCache}
	if src.meta, err = readRepository(ctx, f.transport, repo.GitHub); err != nil {
		if limit, ok := errors.AsType[*RateLimitError](err); ok {
			f.tell("stopped: %v", limit)
			return false, nil
		}
		if refusal, ok := errors.AsType[*APIError](err); ok {
			f.tell("%s: cannot read the repository (%v)", repo.GitHub, refusal)
			return false, nil
		}
		return false, err
	}
	f.tell("%s via %s, since %s, into %s", repo.GitHub, f.transport.Name(), since, src.folder)

	complete = true
	for _, e := range wanted {
		outcome, err := f.fetchOne(ctx, src, e)
		if err != nil {
			return false, fmt.Errorf("fetch %s: %w", e.name, err)
		}
		if outcome == limited {
			return false, nil
		}
		complete = complete && outcome == fine
	}
	return complete, nil
}

func byName(names []string) ([]endpoint, error) {
	all := endpoints()
	wanted := make([]endpoint, 0, len(names))
	for _, name := range names {
		at := slices.IndexFunc(all, func(e endpoint) bool { return e.name == name })
		if at < 0 {
			return nil, fmt.Errorf("unknown endpoint %q", name)
		}
		wanted = append(wanted, all[at])
	}
	return wanted, nil
}

func readRepository(ctx context.Context, t Transport, name string) (repository, error) {
	reply, err := get(ctx, t, "repos/"+name, nil)
	if err != nil {
		return repository{}, err
	}
	var meta repository
	if err := json.Unmarshal(reply.Body, &meta, lenient); err != nil {
		return repository{}, fmt.Errorf("read the repository %s: %w", name, err)
	}
	if meta.DefaultBranch == "" {
		meta.DefaultBranch = "HEAD"
	}
	return meta, nil
}

type outcome int

const (
	fine    outcome = iota // written, or not available
	failed                 // the next endpoint is still asked
	limited                // no further request makes sense
)

func (f *Fetcher) fetchOne(ctx context.Context, src *source, e endpoint) (outcome, error) {
	started := time.Now()
	rows, err := e.fetch(src, ctx)
	limit, isLimit := errors.AsType[*RateLimitError](err)
	refusal, isRefusal := errors.AsType[*APIError](err)
	if err != nil && !isLimit && !isRefusal {
		return failed, err
	}
	if rows != nil {
		if err := rows.write(filepath.Join(src.folder, e.name+".jsonl")); err != nil {
			return failed, err
		}
	}
	const later = "What was not read yet is asked by the next fetch."
	switch {
	case isLimit && rows == nil:
		f.tell("%s: stopped, %v. The file was not changed. Remaining endpoints were not tried.", e.name, limit)
		return limited, nil
	case isLimit:
		f.tell("%s: %d rows, then stopped, %v. %s Remaining endpoints were not tried.", e.name, rows.count(), limit, later)
		return limited, nil
	case isRefusal && rows != nil:
		f.tell("%s: %d rows, then failed (%v). %s", e.name, rows.count(), refusal, later)
		return failed, nil
	case isRefusal && refusal.unavailable():
		f.tell("%s: not available (%v), file not changed", e.name, refusal)
		return fine, nil
	case isRefusal:
		f.tell("%s: failed (%v), file not changed", e.name, refusal)
		return failed, nil
	}
	f.tell("%s: %d rows, %.1fs", e.name, rows.count(), time.Since(started).Seconds())
	return fine, nil
}

func (f *Fetcher) tell(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	f.log.Info("fetch: " + line)
	f.say(line)
}

// table is the content of a cache file.
type table interface {
	count() int
	write(path string) error
}

type rows[T any] []T

func (r rows[T]) count() int              { return len(r) }
func (r rows[T]) write(path string) error { return jsonl.Write(path, r) }

// kept is a row of an old cache file: the fields a fetch needs, and the row as it stands there.
type kept[T any] struct {
	row T
	raw jsontext.Value
}

// readRows reads an old cache file. A row that does not fit T is left out, so it is asked again.
func readRows[T any](path string) ([]kept[T], error) {
	lines, err := jsonl.Read[jsontext.Value](path)
	if err != nil {
		return nil, err
	}
	var out []kept[T]
	for _, raw := range lines {
		var row T
		if json.Unmarshal(raw, &row, lenient) == nil {
			out = append(out, kept[T]{row: row, raw: raw})
		}
	}
	return out, nil
}

// recentSince returns the time recentDays before the newest merge, in the form of the times of GitHub.
func recentSince(newestMerge string) (string, error) {
	newest, err := isotime.Parse(newestMerge)
	if err != nil {
		return "", fmt.Errorf("time of the newest merge: %w", err)
	}
	return isotime.Format(newest.AddDate(0, 0, -recentDays)), nil
}
