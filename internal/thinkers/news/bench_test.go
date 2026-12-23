package news

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

const (
	t0Date   = "2025-02-10T10:00:00Z" // the commits of the two snapshots of shop
	headDate = "2026-10-05T10:00:00Z"
	nextDate = "2026-10-06T10:00:00Z" // the commit oneDay adds
	java     = "server/src/main/java/com/example/shop"
	hotFile  = java + "/orders/service/OrderService.java"
)

// newBench returns a bench on the shop repository with the two snapshots t0 and head.
func newBench(t *testing.T) *thinkertest.Bench {
	t.Helper()
	repo := thinkertest.Repo(t, "shop")
	repo.QuarterlySince = "" // the snapshots in between are of no interest here and only cost time
	bench := thinkertest.NewBench(t, repo)
	bench.Give("repo", note.Draft{Kind: "module.map", Summary: "Module map", Subjects: aboutShop(), Payload: kind.ModuleMap{}})
	return bench
}

// oneDay adds a commit a day after the last one: prev is 2026-10-05 10:00, head 2026-10-06 10:00.
func oneDay(t *testing.T) *thinkertest.Bench {
	t.Helper()
	bench := newBench(t)
	commitFiles(t, bench.Repo, map[string]string{"notes.txt": "one more day\n"})
	bench.Repo.Snapshots = []config.Snapshot{{Label: "prev", DaysBeforeHead: new(0)}, {Label: "head", Ref: "main"}}
	bench.Repo.Compare = [][]string{{"prev", "head"}}
	return bench
}

// commitFiles commits files to the clone of a bench at nextDate.
func commitFiles(t *testing.T, repo *config.Repo, contents map[string]string) {
	t.Helper()
	for path, content := range contents {
		target := filepath.Join(repo.Path, path)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		git(t, repo, "add", "--", path)
	}
	git(t, repo, "-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "-qm", "Add test inputs")
}

func git(t *testing.T, repo *config.Repo, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", repo.Path}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+nextDate, "GIT_COMMITTER_DATE="+nextDate)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func aboutShop() []note.Subject { return []note.Subject{note.About("repo", "shop")} }

func at(t *testing.T, text string) time.Time {
	t.Helper()
	parsed, err := isotime.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func daysBefore(t *testing.T, date string, days int) string {
	t.Helper()
	return isotime.Format(at(t, date).AddDate(0, 0, -days))
}

// merge is a merged change with a commit of its own.
type merge struct {
	number  int
	at      string
	files   int      // 0: 3
	modules []string // nil: orders
	paths   []string
	sha     string // "": one of its own
	// rest are the files behind the first ones, which feed.git keeps in the attachment of the commit note. An empty list is a
	// commit that was stored without them.
	rest    []string
	authors []string
	direct  bool // no pull request
}

// giveMerges puts merged changes and their commits on the board.
func giveMerges(bench *thinkertest.Bench, merges ...merge) {
	for _, m := range merges {
		m.sha = cmp.Or(m.sha, fmt.Sprintf("%040x", m.number))
		modules := m.modules
		if modules == nil {
			modules = []string{"orders"}
		}
		change := kind.Change{
			ChangeID: fmt.Sprintf("pr:%d", m.number), Title: fmt.Sprintf("Change %d", m.number), PRNumber: &m.number, Commits: []string{m.sha},
			MergedAt: m.at, Files: cmp.Or(m.files, 3), Modules: modules, Authors: m.authors,
		}
		about := note.About("pr", fmt.Sprint(m.number))
		if m.direct {
			change.ChangeID, change.PRNumber, about = "commit:"+m.sha[:12], nil, note.About("commit", m.sha)
		}
		commit := kind.GitCommit{SHA: m.sha, AuthorName: "Ada", AuthorKey: "a", AuthorDate: m.at, Subject: "Commit", NFiles: len(m.paths)}
		for _, path := range m.paths {
			commit.Files = append(commit.Files, kind.ChangedFile{Path: path})
		}
		draft := note.Draft{
			Kind: "git.commit", Summary: "Commit " + m.sha[:8], Subjects: []note.Subject{note.About("commit", m.sha)}, ValidFrom: m.at,
			Locator: &note.Locator{Commit: m.sha},
		}
		if m.rest != nil {
			commit.NFiles += max(1, len(m.rest))
		}
		if len(m.rest) > 0 {
			var remaining kind.CommitFiles
			for _, path := range m.rest {
				remaining.Remaining = append(remaining.Remaining, kind.FileStat{Path: path, Added: 1})
			}
			draft.Attachment = remaining
		}
		draft.Payload = commit
		bench.Give("repo", draft,
			note.Draft{Kind: "change", Summary: change.Title, Subjects: []note.Subject{about}, Payload: change, ValidFrom: m.at})
	}
}

// pull returns a pull request. merged is "" for an open one.
func pull(number int, created, merged string) kind.GithubItem {
	p := kind.New[kind.GithubItem]()
	p.Number, p.Title, p.Author, p.State, p.CreatedAt = number, fmt.Sprintf("Pull request %d", number), "ada", "closed", created
	p.URL = fmt.Sprintf("https://github.com/example/shop/pull/%d", number)
	if merged != "" {
		p.MergedAt = &merged
	}
	return p
}

func judged(p kind.GithubItem, approved bool) kind.GithubItem {
	p.Approved = &approved
	return p
}

func by(p kind.GithubItem, author string) kind.GithubItem {
	p.Author = author
	return p
}

func givePulls(bench *thinkertest.Bench, pulls ...kind.GithubItem) {
	for _, p := range pulls {
		giveItem(bench, "github.pull_request", "pr", p)
	}
}

func giveItem(bench *thinkertest.Bench, kindName, about string, p kind.GithubItem) {
	number := fmt.Sprint(p.Number)
	bench.Give("repo", note.Draft{
		Kind: kindName, Summary: kindName + " " + number, Subjects: []note.Subject{note.About(about, number)}, Payload: p,
		ValidFrom: p.CreatedAt, Locator: &note.Locator{URL: &p.URL},
	})
}

func giveIssue(bench *thinkertest.Bench, number int, created string, labels ...string) {
	if labels == nil {
		labels = []string{"bug"}
	}
	issue := kind.New[kind.GithubItem]()
	issue.Number, issue.Title, issue.Author, issue.Labels = number, fmt.Sprintf("Issue %d", number), "ben", labels
	issue.State, issue.CreatedAt, issue.URL = "open", created, fmt.Sprintf("https://github.com/example/shop/issues/%d", number)
	giveItem(bench, "github.issue", "issue", issue)
}

func giveMarker(bench *thinkertest.Bench, number int, tool, date string) {
	reference := fmt.Sprintf("pr:%d", number)
	bench.Give("repo", note.Draft{
		Kind: "change.ai_signal", Summary: "Marker on " + reference, Subjects: []note.Subject{note.About("pr", fmt.Sprint(number))},
		Payload: kind.AISignal{ChangeRef: reference, Tool: tool, Source: "pr_body", Marker: tool, Date: date}, ValidFrom: date,
	})
}

func giveDraft(bench *thinkertest.Bench, id, title, date string, confidence *float64) {
	bench.Give("repo", note.Draft{
		Kind: "adr", Summary: "Draft " + id, Subjects: []note.Subject{note.About("adr", id)}, Status: note.Proposed, Confidence: confidence,
		Payload: kind.ADR{ADRID: id, Title: title, Origin: kind.OriginDerived, ADRStatus: kind.ADRProposed, Date: &date}, Level: new(3),
	})
}

// giveRule puts a checked rule on a snapshot: the module pairs that are findings, and the true numbers when a cap cut them.
func giveRule(bench *thinkertest.Bench, label, rule string, check kind.RuleCheck, pairs ...[2]string) {
	check.RuleID = rule
	check.Violations, check.ModulePairs = cmp.Or(check.Violations, len(pairs)), cmp.Or(check.ModulePairs, len(pairs))
	check.FindingsWritten = cmp.Or(check.FindingsWritten, len(pairs))
	bench.Give(label, note.Draft{
		Kind: "rule.check", Summary: "Rule " + rule, Subjects: []note.Subject{note.About("rule", rule)}, Payload: check,
	})
	for _, pair := range pairs {
		bench.Give(label, note.Draft{
			Kind: "finding.candidate", Summary: pair[0] + " uses " + pair[1],
			Subjects:   []note.Subject{note.About("module", pair[0]), note.About("module", pair[1]), note.About("rule", rule)},
			FindingKey: fmt.Sprintf("rule_violation:%s|%s|%s", rule, pair[0], pair[1]),
			Payload: kind.FindingCandidate{
				Detector: kind.DetectorRuleViolation, Category: kind.CategoryArchitecture, Title: pair[0] + " uses " + pair[1],
				Measures: kind.ObjectOf(map[string]int{"edges": 1}), AnalysisStatus: kind.Analysed,
			},
		})
	}
}

func giveRepoMetric(bench *thinkertest.Bench, label, name string, value float64, sizes ...int) {
	bench.Give(label, note.Draft{
		Kind: "metric.value", Summary: name, Subjects: aboutShop(),
		Payload: kind.MetricValue{Metric: name, Scope: "repo", Value: &value, Details: kind.MetricDetails{Sizes: sizes}},
	})
}

func giveLOC(bench *thinkertest.Bench, lines map[string]float64) {
	for _, module := range slices.Sorted(maps.Keys(lines)) {
		bench.Give("head", note.Draft{
			Kind: "metric.value", Summary: "Lines of " + module, Subjects: []note.Subject{note.About("module", module)},
			Payload: kind.MetricValue{Metric: "module.loc", Scope: "module", Value: new(lines[module])},
		})
	}
}

// giveFileTables puts the file tables on head: path -> hotspot value, commits, complexity.
func giveFileTables(bench *thinkertest.Bench, rows map[string][3]float64) {
	for i, metric := range []string{"file.hotspot", "file.churn_12m", "file.complexity"} {
		table := make(map[string]float64)
		for path, values := range rows {
			table[path] = values[i]
		}
		bench.Give("head", note.Draft{
			Kind: "metric.value", Summary: metric, Subjects: aboutShop(), Attachment: kind.MetricRows{Rows: table},
			Payload: kind.MetricValue{Metric: metric, Scope: "file_table", Value: new(float64(len(table)))},
		})
	}
}

// finding is a ranked finding about a file of the module orders. Its key starts with the detector.
type finding struct {
	detector, key, path string
	rank                int
}

// ranking writes findings with their ranks per snapshot label.
func ranking(id string, findings map[string][]finding) thinker.Thinker {
	return thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: id, Type: thinker.Deterministic, Level: 2, Frame: note.SnapshotFrame, Consumes: thinker.Needs("module.map"),
			Produces: []string{"finding.candidate", "finding.ranked"},
		},
		OnFingerprint: func() any { return fmt.Sprint(findings) },
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			for _, f := range findings[rc.Frame.Label] {
				about := []note.Subject{note.About("file", f.path), note.About("module", "orders")}
				key, title := f.detector+":"+f.key, f.detector+" in "+f.key
				candidate := rc.Draft("finding.candidate", title, kind.FindingCandidate{
					Detector: f.detector, Category: kind.CategoryChangeRisk, Title: title, Files: []string{f.path}, AnalysisStatus: kind.Analysed,
				}, about...)
				candidate.FindingKey = key
				n, err := rc.Emit(candidate)
				if err != nil {
					return err
				}
				if _, err := rc.Emit(rc.Draft("finding.ranked", fmt.Sprintf("Rank %d: %s", f.rank, title), kind.FindingRanked{
					Finding: n.ID, FindingKey: key, Detector: f.detector, Title: title, AnalysisStatus: kind.Analysed, Rank: f.rank, Score: 0.5,
				}, about...), thinker.From(n.ID)); err != nil {
					return err
				}
			}
			return nil
		},
	}.Thinker()
}

// runAll runs the thinkers and fails the test when one of them does not end done.
func runAll(t *testing.T, bench *thinkertest.Bench, thinkers ...thinker.Thinker) runner.Report {
	t.Helper()
	report := bench.Run(t, thinkers...)
	for _, line := range report.Lines {
		if line.Status != board.Done || line.Rejected > 0 {
			t.Fatalf("%s in %s: %s %s, %d refused", line.Thinker, line.Frame, line.Status, line.Error, line.Rejected)
		}
	}
	return report
}

// only returns the single note of a kind.
func only[T any](t *testing.T, bench *thinkertest.Bench, kindName string) thinker.Note[T] {
	t.Helper()
	notes := thinkertest.Notes[T](t, bench.Board, kindName)
	if len(notes) != 1 {
		t.Fatalf("got %d notes of %s, want 1", len(notes), kindName)
	}
	return notes[0]
}

// newsOf runs news.facts behind the thinkers and returns the payload of its one note.
func newsOf(t *testing.T, bench *thinkertest.Bench, thinkers ...thinker.Thinker) kind.NewsFacts {
	t.Helper()
	runAll(t, bench, append(thinkers, newsFacts{})...)
	return only[kind.NewsFacts](t, bench, "news.facts").Payload
}

// related returns the notes a note has a relation of one type to.
func related(t *testing.T, bench *thinkertest.Bench, id string, as note.RelationType) []*note.Note {
	t.Helper()
	relations, err := bench.Board.Outgoing(t.Context(), id, board.RelationQuery{Type: as})
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(relations))
	for i, r := range relations {
		ids[i] = r.Dst
	}
	return getMany(t, bench, ids...)
}

func getMany(t *testing.T, bench *thinkertest.Bench, ids ...string) []*note.Note {
	t.Helper()
	notes, err := bench.Board.GetMany(t.Context(), ids)
	if err != nil {
		t.Fatal(err)
	}
	return notes
}

func figureOf(t *testing.T, facts kind.NewsFacts, id string) kind.NewsFigure {
	t.Helper()
	at := slices.IndexFunc(facts.Figures, func(f kind.NewsFigure) bool { return f.ID == id })
	if at < 0 {
		t.Fatalf("no figure %s in %+v", id, facts.Figures)
	}
	return facts.Figures[at]
}

// share returns the value and the base of a figure or a candidate, -1 for none.
func share(value *float64, of *int) [2]float64 {
	pair := [2]float64{-1, -1}
	if value != nil {
		pair[0] = *value
	}
	if of != nil {
		pair[1] = float64(*of)
	}
	return pair
}

func candidatesOf(facts kind.NewsFacts, typ string) []kind.NewsCandidate {
	return slices.DeleteFunc(slices.Clone(facts.Candidates), func(c kind.NewsCandidate) bool { return c.Type != typ })
}

func oneCandidate(t *testing.T, facts kind.NewsFacts, typ string) kind.NewsCandidate {
	t.Helper()
	found := candidatesOf(facts, typ)
	if len(found) != 1 {
		t.Fatalf("got %d candidates of the type %s, want 1", len(found), typ)
	}
	return found[0]
}

// said returns the ref and the sentence of every entry.
func said(entries []kind.NewsEntry) []string {
	lines := make([]string, len(entries))
	for i, e := range entries {
		lines[i] = e.Ref + ": " + e.Detail
	}
	return lines
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\ngot  %q\nwant %q", what, got, want)
	}
}

// namesNobody fails when the JSON of a value holds one of the words, in any case.
func namesNobody(t *testing.T, value any, words ...string) {
	t.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range words {
		if strings.Contains(strings.ToLower(string(text)), strings.ToLower(word)) {
			t.Errorf("the note holds %q", word)
		}
	}
}
