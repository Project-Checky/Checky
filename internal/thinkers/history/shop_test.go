package history

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/recordedtest"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

const (
	java         = "server/src/main/java/com/example/shop"
	orderService = java + "/orders/service/OrderService.java"
	orderExport  = java + "/orders/service/OrderExport.java"
	orderWeb     = java + "/orders/web/OrderResource.java"
	order        = java + "/orders/domain/Order.java"
	stockAudit   = java + "/inventory/service/StockAudit.java"
	stockReport  = java + "/inventory/service/StockReport.java"
)

// clone is the working copy of the example repository shop.
type clone struct {
	t    *testing.T
	repo *config.Repo
	// who and when of the next commit
	name, email, date string
}

func shop(t *testing.T) *clone {
	t.Helper()
	return &clone{t: t, repo: thinkertest.Repo(t, "shop"), name: "Dan Demir", email: "dan@example.org", date: "2026-10-20T10:00:00+0000"}
}

func (c *clone) git(args ...string) string {
	c.t.Helper()
	settings := []string{"-C", c.repo.Path, "-c", "user.name=" + c.name, "-c", "user.email=" + c.email, "-c", "commit.gpgsign=false"}
	command := exec.CommandContext(c.t.Context(), "git", append(settings, args...)...)
	command.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+c.date, "GIT_COMMITTER_DATE="+c.date, "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1")
	out, err := command.CombinedOutput()
	if err != nil {
		c.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit records what is staged and returns the hash.
func (c *clone) commit(message string, more ...string) string {
	c.t.Helper()
	c.git(append([]string{"commit", "--quiet", "--allow-empty", "-m", message}, more...)...)
	return c.git("rev-parse", "HEAD")
}

func (c *clone) write(path, text string) {
	c.t.Helper()
	full := filepath.Join(c.repo.Path, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
		c.t.Fatal(err)
	}
	c.git("add", "--", path)
}

// edit adds a line to a file.
func (c *clone) edit(path string) {
	c.t.Helper()
	text, err := os.ReadFile(filepath.Join(c.repo.Path, path))
	if err != nil {
		c.t.Fatal(err)
	}
	c.write(path, string(text)+"// a line more\n")
}

func (c *clone) open() *gitrepo.Repo {
	c.t.Helper()
	git, err := gitrepo.Open(c.repo.Path)
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() {
		if err := git.Close(); err != nil {
			c.t.Error(err)
		}
	})
	return git
}

const filesPerNote = 300

// commitNotes returns the commits of the clone as feed.git writes them, without the attachment of a large one.
func (c *clone) commitNotes() []note.Draft {
	c.t.Helper()
	log, err := c.open().Log(c.t.Context(), c.repo.DefaultRef, c.repo.HistorySince)
	if err != nil {
		c.t.Fatal(err)
	}
	var drafts []note.Draft
	for _, commit := range log {
		key, err := canon.Hash(commit.AuthorEmail, 16)
		if err != nil {
			c.t.Fatal(err)
		}
		p := kind.GitCommit{
			SHA: commit.SHA, AuthorName: commit.AuthorName, AuthorKey: key, AuthorDate: isotime.FromUnix(commit.AuthorTime),
			Subject: commit.Subject, Body: commit.Body, NFiles: len(commit.Files),
		}
		if numbers := mentionedNumbers(commit.Subject); prSuffix.MatchString(commit.Subject) {
			p.PRNumber = &numbers[len(numbers)-1]
		}
		for _, file := range commit.Files[:min(filesPerNote, len(commit.Files))] {
			p.Files = append(p.Files, kind.ChangedFile(file))
		}
		drafts = append(drafts, commitDraft(p))
	}
	return drafts
}

func commitDraft(p kind.GitCommit) note.Draft {
	return note.Draft{
		Kind: "git.commit", Summary: "Commit " + p.SHA[:10] + ".", Subjects: []note.Subject{note.About("commit", p.SHA)}, Payload: p,
		ValidFrom: p.AuthorDate, Locator: &note.Locator{Commit: p.SHA},
	}
}

// snapshots returns the snapshot notes of the clone.
func (c *clone) snapshots() []note.Draft {
	c.t.Helper()
	git := c.open()
	var drafts []note.Draft
	for _, s := range c.repo.Snapshots {
		commit, err := git.ResolveCommit(c.t.Context(), "main")
		if s.Before != "" {
			commit, err = git.CommitBefore(c.t.Context(), s.Before, "main")
		}
		if err != nil {
			c.t.Fatal(err)
		}
		drafts = append(drafts, note.Draft{
			Kind: "repo.snapshot", Summary: "Snapshot " + s.Label, Subjects: []note.Subject{note.About("repo", "shop")},
			Payload: kind.RepoSnapshot{Label: s.Label, Commit: commit, Date: "2026-01-01T00:00:00Z"},
			Locator: &note.Locator{Commit: commit},
		})
	}
	return drafts
}

// recordedNotes returns notes of the recorded round over an example repository.
func recordedNotes(t *testing.T, example string, kinds ...string) []note.Draft {
	t.Helper()
	recorded, err := recordedtest.ReadGolden(example, recordedtest.Fake)
	if err != nil {
		t.Fatal(err)
	}
	var drafts []note.Draft
	for _, run := range recorded.Runs {
		for _, id := range run.OutputIDs {
			n := recorded.Notes[id]
			if !slices.Contains(kinds, n.Kind) {
				continue
			}
			draft := note.Draft{
				Kind: n.Kind, Summary: n.Summary, Subjects: n.Subjects, Payload: n.Payload, ValidFrom: n.ValidFrom, Locator: n.Locator,
				FindingKey: n.FindingKey,
			}
			if n.Attachment != "" {
				draft.Attachment = recorded.Attachments[n.Attachment]
			}
			drafts = append(drafts, draft)
		}
	}
	return drafts
}

// checkDone fails the test when a run did not end well or refused something.
func checkDone(t *testing.T, report runner.Report) {
	t.Helper()
	if len(report.Lines) == 0 {
		t.Error("no thinker ran")
	}
	for _, line := range report.Lines {
		if line.Status != "done" || line.Rejected > 0 {
			t.Errorf("run %+v", line)
		}
	}
}

// history is what history.churn wrote for one snapshot.
type history struct {
	churn     thinker.Note[kind.HistoryChurn]
	table     kind.ChurnTable
	cochange  thinker.Note[kind.HistoryCochange]
	pairs     []kind.CochangePair
	ownership thinker.Note[kind.HistoryOwnership]
	owners    map[string]kind.FileOwnership
}

// histories runs history.churn on the clone and returns its notes by the label of the snapshot.
func (c *clone) histories(more ...thinker.Thinker) (map[string]history, *thinkertest.Bench) {
	c.t.Helper()
	bench := thinkertest.NewBench(c.t, c.repo)
	bench.Give("repo", slices.Concat(c.commitNotes(), c.snapshots())...)
	return c.historiesOn(bench, more...), bench
}

func (c *clone) historiesOn(bench *thinkertest.Bench, more ...thinker.Thinker) map[string]history {
	c.t.Helper()
	checkDone(c.t, bench.Run(c.t, append(more, &historyChurn{})...))
	found := make(map[string]history)
	for _, s := range c.snapshots() {
		snapshot, ok := s.Payload.(kind.RepoSnapshot)
		if !ok {
			c.t.Fatalf("payload %T", s.Payload)
		}
		var h history
		for _, n := range thinkertest.Notes[kind.HistoryChurn](c.t, bench.Board, "history.churn") {
			if n.Payload.Commit == snapshot.Commit {
				h.churn, h.table = n, thinkertest.Attachment[kind.ChurnTable](c.t, bench.Board, n.Note)
			}
		}
		for _, n := range thinkertest.Notes[kind.HistoryCochange](c.t, bench.Board, "history.cochange") {
			if n.Payload.Commit == snapshot.Commit {
				h.cochange, h.pairs = n, thinkertest.Attachment[kind.CochangeTable](c.t, bench.Board, n.Note).Pairs
			}
		}
		for _, n := range thinkertest.Notes[kind.HistoryOwnership](c.t, bench.Board, "history.ownership") {
			if n.Payload.Commit == snapshot.Commit {
				h.ownership, h.owners = n, thinkertest.Attachment[kind.OwnershipTable](c.t, bench.Board, n.Note).Files
			}
		}
		if h.churn.Note == nil || h.cochange.Note == nil || h.ownership.Note == nil {
			c.t.Fatalf("%s: a note is missing", snapshot.Label)
		}
		found[snapshot.Label] = h
	}
	return found
}

func (h history) pair(a, b string) (kind.CochangePair, bool) {
	i := slices.IndexFunc(h.pairs, func(p kind.CochangePair) bool { return p.A == min(a, b) && p.B == max(a, b) })
	if i < 0 {
		return kind.CochangePair{}, false
	}
	return h.pairs[i], true
}

// equal reports a difference between two values.
func equal[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func equalLists[T comparable](t *testing.T, what string, got, want []T) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func equalMaps[K, V comparable](t *testing.T, what string, got, want map[K]V) {
	t.Helper()
	if !maps.Equal(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}
