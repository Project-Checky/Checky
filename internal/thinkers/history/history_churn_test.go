package history

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

var (
	exporter = strings.ReplaceAll(orderExport, "OrderExport", "OrderExporter")
	writer   = strings.ReplaceAll(orderExport, "OrderExport", "OrderWriter")
)

func sourcesOfNote(t *testing.T, b *board.Board, id string) []string {
	t.Helper()
	relations, err := b.Outgoing(t.Context(), id, board.RelationQuery{Type: note.DerivedFrom})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range relations {
		ids = append(ids, r.Dst)
	}
	return ids
}

func TestHistoryChurnOfTheExample(t *testing.T) {
	t.Parallel()
	c := shop(t)
	all, bench := c.histories()

	t.Run("three notes per snapshot with the window", func(t *testing.T) {
		for label, commits := range map[string]int{"t0": 8, "head": 21} {
			h := all[label]
			equal(t, "level", h.churn.Level, 1)
			equalLists(t, "subject", h.churn.Subjects, []note.Subject{note.About("repo", "shop")})
			equal(t, "from", h.churn.Payload.WindowFrom, "2024-01-01T00:00:00Z")
			equal(t, "to", h.churn.Payload.WindowTo, h.churn.ValidFrom)
			equal(t, "commits", h.churn.Payload.Commits, commits)
			if !strings.Contains(h.churn.Summary, fmt.Sprintf("%d commits", commits)) || !strings.Contains(h.churn.Summary, label) {
				t.Errorf("summary %q", h.churn.Summary)
			}
			equal(t, "window of cochange", h.cochange.Payload.WindowTo, h.churn.Payload.WindowTo)
			equal(t, "window of ownership", h.ownership.Payload.WindowTo, h.churn.Payload.WindowTo)
			equalLists(t, "sources of cochange", sourcesOfNote(t, bench.Board, h.cochange.ID), []string{h.churn.ID})
			equalLists(t, "sources of ownership", sourcesOfNote(t, bench.Board, h.ownership.ID), []string{h.churn.ID})
			// the churn note names every commit of its window as a source
			equal(t, "sources", len(sourcesOfNote(t, bench.Board, h.churn.ID)), commits)
		}
	})
	t.Run("the window and the last twelve months", func(t *testing.T) {
		before, row := all["t0"].table.Files[orderService], all["head"].table.Files[orderService]
		equalLists(t, "t0", []int{before.Commits, before.Commits12M, before.Authors}, []int{8, 8, 2})
		equal(t, "last change at t0", before.LastChange, "2025-02-10T10:00:00Z")
		equalLists(t, "head", []int{row.Commits, row.Commits12M, row.Authors, row.Deleted}, []int{16, 5, 3, 0})
		equal(t, "last change", row.LastChange, "2026-06-01T10:00:00Z")
		if row.Added <= 100 {
			t.Errorf("added %d", row.Added)
		}
		if _, early := all["t0"].table.Files[stockReport]; early {
			t.Error("a file that does not exist yet has a row")
		}
		equal(t, "a later file", all["head"].table.Files[stockReport].Commits, 1)
	})
	t.Run("modules count each commit once", func(t *testing.T) {
		// the first commit, 15 changes of OrderService and one change of OrderResource
		equal(t, "orders", all["head"].table.Modules["orders"], kind.ModuleChurn{Commits: 17, Commits12M: 6})
		equal(t, "notifications", all["head"].table.Modules["notifications"], kind.ModuleChurn{Commits: 2, Commits12M: 1})
	})
	t.Run("co-change pairs and share", func(t *testing.T) {
		for label, shared := range map[string]int{"t0": 5, "head": 13} {
			h := all[label]
			found, _ := h.pair(stockAudit, orderExport)
			equal(t, label, found, kind.CochangePair{A: stockAudit, B: orderExport, Shared: shared, Share: 1})
			if !slices.IsSortedFunc(h.pairs, comparePaths) || slices.ContainsFunc(h.pairs, func(p kind.CochangePair) bool {
				return p.A >= p.B || p.Shared < 4
			}) {
				t.Errorf("%s: pairs %v", label, h.pairs)
			}
			equal(t, "pairs", h.cochange.Payload.Pairs, len(h.pairs))
			equal(t, "min shared", h.cochange.Payload.MinShared, 4)
			equal(t, "capped", h.cochange.Payload.Capped, false)
		}
		// OrderService changed more often than the export: the share is taken from the smaller side
		found, _ := all["head"].pair(orderExport, orderService)
		equal(t, "share", found, kind.CochangePair{A: orderExport, B: orderService, Shared: 13, Share: 1})
	})
	t.Run("the top author", func(t *testing.T) {
		owner := all["head"].owners[orderService]
		equal(t, "owner", owner, kind.FileOwnership{
			Authors: 3, TopAuthor: "Ada Arslan", TopAuthorKey: owner.TopAuthorKey, TopCommits: 14, Commits: 16, TopShare: 0.875,
			FirstChange: owner.FirstChange,
		})
		if len(owner.TopAuthorKey) != 16 || strings.Contains(owner.TopAuthorKey, "@") {
			t.Errorf("key %q", owner.TopAuthorKey)
		}
		equal(t, "authors", all["head"].ownership.Payload.Authors, 3)
	})
}

func TestHistoryChurnLeavesLargeCommitsOutOfCochange(t *testing.T) {
	t.Parallel()
	c := shop(t)
	c.repo.Limits.CochangeMaxFiles = 10
	all, _ := c.histories()
	head := all["head"]
	// the first commit holds every file of the repository and is left out
	found, _ := head.pair(stockAudit, orderExport)
	equal(t, "pair", found, kind.CochangePair{A: stockAudit, B: orderExport, Shared: 12, Share: 1})
	equal(t, "max files", head.cochange.Payload.MaxFiles, 10)
	if !strings.Contains(head.cochange.Summary, "more than 10 files") {
		t.Errorf("summary %q", head.cochange.Summary)
	}
}

func TestOwnershipCountsOnlyAuthorsOfSnapshotFiles(t *testing.T) {
	t.Parallel()
	c := shop(t)
	c.repo.HistorySince = "2026-10-19"
	c.write("Ann.java", "class Ann {}\n")
	c.commit("Add Ann.java")
	c.name, c.email = "Bob", "bob@example.org"
	c.write("Bob.java", "class Bob {}\n")
	c.commit("Add Bob.java")
	c.git("rm", "--quiet", "Bob.java")
	c.commit("Delete Bob.java")
	all, _ := c.histories()
	head := all["head"]
	equalLists(t, "files", slices.Collect(maps.Keys(head.owners)), []string{"Ann.java"})
	equal(t, "owner", head.owners["Ann.java"].TopAuthor, "Dan Demir")
	equal(t, "authors", head.ownership.Payload.Authors, 1)
	if !strings.HasPrefix(head.ownership.Summary, "At head, 1 authors changed 1 files") {
		t.Errorf("summary %q", head.ownership.Summary)
	}
}

func TestChurnAndOwnershipFollowARenameAndCochangeKeepsTheCurrentPath(t *testing.T) {
	t.Parallel()
	c := shop(t)
	c.git("mv", orderExport, exporter)
	c.edit(exporter)
	c.commit("Change for a test")
	all, _ := c.histories()
	head := all["head"]
	files := head.table.Files
	if _, old := files[orderExport]; old {
		t.Error("the earlier path has a row")
	}
	// the 13 commits to the earlier path and the rename, which also changed the file, by Ada, Ben, Cem and Dan. Four of
	// them and the rename are in the twelve months before the new head
	row := files[exporter]
	equalLists(t, "row", []int{row.Commits, row.Commits12M, row.Authors, *row.Commits12MEarlier}, []int{14, 5, 4, 4})
	equal(t, "last change", row.LastChange, "2026-10-20T10:00:00Z")
	equalLists(t, "earlier paths", row.EarlierPaths, []string{orderExport})
	for what, other := range map[string]kind.FileChurn{"t0": all["t0"].table.Files[orderExport], "another file": files[orderService]} {
		if other.EarlierPaths != nil || other.Commits12MEarlier != nil {
			t.Errorf("%s: %+v", what, other)
		}
	}
	equal(t, "renamed files", head.churn.Payload.FilesWithEarlierPaths, 1)
	if !strings.Contains(head.churn.Summary, "(renames are followed: the commits of 1 file include commits at an earlier path)") {
		t.Errorf("summary %q", head.churn.Summary)
	}
	for _, p := range head.pairs {
		if slices.Contains([]string{p.A, p.B}, orderExport) || slices.Contains([]string{p.A, p.B}, exporter) {
			t.Errorf("pair %v", p)
		}
	}
	// ownership counts the same commits as churn: Ada made 11 of the 13 at the earlier path, Dan the rename
	if _, old := head.owners[orderExport]; old || !head.ownership.Payload.FollowsRenames ||
		!strings.Contains(head.ownership.Summary, "in the recorded history (renames are followed); ") {
		t.Errorf("ownership %+v", head.ownership)
	}
	owner := head.owners[exporter]
	equal(t, "top author", owner.TopAuthor, "Ada Arslan")
	equalLists(t, "owner", []int{owner.TopCommits, owner.Commits, owner.Authors}, []int{11, 14, 4})
	equal(t, "first change", owner.FirstChange, "2024-06-03T09:00:00Z")
}

func TestARenameIsIndependentOfTheOrderOfMergeParents(t *testing.T) {
	t.Parallel()
	c := shop(t)
	c.git("mv", orderExport, exporter)
	rename := c.commit("Change for a test")
	c.name, c.email, c.date = "Else Engel", "else@example.org", "2026-10-21T10:00:00+0000"
	c.git("checkout", "--quiet", "--detach", rename+"^")
	c.edit(orderExport)
	edit := c.commit("Edit the old path")

	var walks [][]string
	var rows []kind.FileChurn
	var owners []kind.FileOwnership
	for _, parents := range [][2]string{{rename, edit}, {edit, rename}} {
		merge := c.git("commit-tree", rename+"^{tree}", "-p", parents[0], "-p", parents[1], "-m", "Merge the branches")
		c.git("update-ref", "refs/heads/main", merge)
		walks = append(walks, slices.DeleteFunc(strings.Fields(c.git("log", "--topo-order", "--no-merges", "--format=%H", merge)),
			func(sha string) bool { return sha != rename && sha != edit }))
		all, _ := c.histories()
		rows, owners = append(rows, all["head"].table.Files[exporter]), append(owners, all["head"].owners[exporter])
		equal(t, "log of the new path", c.git("log", "--no-renames", "--no-merges", "--format=%H", merge, "--", exporter), rename)
	}
	slices.Reverse(walks[1])
	equalLists(t, "walks", walks[0], walks[1])
	// Churn and ownership follow the rename by the dates of the commits, not by the order of the walk: the 13 commits
	// before the rename, which moved the file unchanged. The edit of the earlier path on the other branch is dated after
	// the rename and does not count.
	for i, row := range rows {
		equal(t, "commits", row.Commits, 13)
		equalLists(t, "earlier paths", row.EarlierPaths, []string{orderExport})
		equal(t, "owner", owners[i], kind.FileOwnership{
			Authors: 3, TopAuthor: "Ada Arslan", TopAuthorKey: owners[0].TopAuthorKey, TopCommits: 11, Commits: 13, TopShare: 0.8462,
			FirstChange: "2024-06-03T09:00:00Z",
		})
	}
}

func TestARenameAndAChangeOfTheSameSecondStayInOrder(t *testing.T) {
	t.Parallel()
	for variant := range 4 { // the hashes differ with the message, the order of the two commits must not
		t.Run(fmt.Sprint(variant), func(t *testing.T) {
			t.Parallel()
			c := shop(t)
			c.git("mv", orderExport, exporter)
			c.commit(fmt.Sprintf("Rename, variant %d", variant))
			c.edit(exporter)
			c.commit(fmt.Sprintf("Change, variant %d", variant))
			all, _ := c.histories()
			// the 13 commits at the earlier path and the change after the rename
			row := all["head"].table.Files[exporter]
			equal(t, "commits", row.Commits, 14)
			equal(t, "last change", row.LastChange, "2026-10-20T10:00:00Z")
		})
	}
}

func TestARenamedFileIsOneFileOfACommit(t *testing.T) {
	t.Parallel()
	c := shop(t)
	c.repo.Limits.CochangeMaxFiles = 3
	c.repo.Ranking.Thresholds.CochangeMinShared = 1
	var moved []string
	for _, path := range []string{order, stockAudit} {
		to := strings.Replace(path, ".java", "Moved.java", 1)
		c.git("mv", path, to)
		c.edit(to)
		moved = append(moved, to)
	}
	c.edit(orderService)
	c.commit("Change for a test")
	all, _ := c.histories()
	// Two renamed files and one more: five entries in the commit note, three files as git show lists them. So the
	// commit is within the limit, and the two moved files changed together once.
	found, _ := all["head"].pair(moved[0], moved[1])
	equal(t, "pair", found, kind.CochangePair{A: moved[1], B: moved[0], Shared: 1, Share: 1})
}

func TestChurnFollowsTheFilesThroughRenames(t *testing.T) {
	t.Parallel()
	move := func(from, to string) func(*clone) { return func(c *clone) { c.git("mv", from, to) } }
	edit := func(path string) func(*clone) { return func(c *clone) { c.edit(path) } }
	create := func(path string) func(*clone) {
		return func(c *clone) { c.write(path, "package com.example.shop.orders.service;\n\nclass OrderExport {}\n") }
	}
	type row struct {
		commits int
		last    string // checked when it is stated
		earlier []string
	}
	for _, test := range []struct {
		name    string
		changes []func(*clone) // a commit each, a day apart
		want    map[string]row
		gone    []string
	}{
		// the 13 commits at the earlier path by Ada, Ben and Cem: Dan moved the file and changed nothing in it
		{"a rename without a change is no commit of the file", []func(*clone){move(orderExport, exporter)},
			map[string]row{exporter: {13, "2026-06-01T10:00:00Z", []string{orderExport}}}, []string{orderExport}},
		// 13 commits at the first path and one at the second
		{"a chain of renames", []func(*clone){move(orderExport, exporter), edit(exporter), move(exporter, writer)},
			map[string]row{writer: {14, "", []string{orderExport, exporter}}}, []string{orderExport, exporter}},
		// every commit once: 13 before the rename and one while the file had the other name
		{"a rename that was undone", []func(*clone){move(orderExport, exporter), edit(exporter), move(exporter, orderExport)},
			map[string]row{orderExport: {14, "", []string{exporter}}}, []string{exporter}},
		// The file that moved away keeps what happened at the path before the rename. The new file has its own commit
		// only: not the 13 before, and not the rename that freed the path.
		{"a new file at the earlier path", []func(*clone){move(orderExport, exporter), create(orderExport)},
			map[string]row{exporter: {13, "", []string{orderExport}}, orderExport: {1, "2026-10-21T10:00:00Z", nil}}, nil},
		// the moved file was deleted later, and its 13 commits at the path are still not those of the new file
		{"a new file at the earlier path of a moved file that is gone",
			[]func(*clone){move(orderExport, exporter), create(orderExport), func(c *clone) { c.git("rm", "--quiet", exporter) }},
			map[string]row{orderExport: {1, "", nil}}, []string{exporter}},
		// The clock of the author ran ahead: the rename is an ancestor of head and outside the window. The 13 commits at
		// the earlier path stay with the file.
		{"a rename dated after the snapshot", []func(*clone){func(c *clone) {
			c.git("mv", orderExport, exporter)
			c.commit("Rename", "--date", "2026-10-25T10:00:00+0000")
			c.edit(orderService)
		}}, map[string]row{exporter: {13, "", []string{orderExport}}}, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			c := shop(t)
			for i, change := range test.changes {
				c.date = fmt.Sprintf("2026-10-%dT10:00:00+0000", 20+i)
				change(c)
				c.commit("Change for a test")
			}
			all, _ := c.histories()
			files := all["head"].table.Files
			for path, want := range test.want {
				got := files[path]
				equal(t, "commits of "+path, got.Commits, want.commits)
				equalLists(t, "earlier paths of "+path, got.EarlierPaths, want.earlier)
				if want.last != "" {
					equal(t, "last change of "+path, got.LastChange, want.last)
				}
			}
			for _, path := range test.gone {
				if _, found := files[path]; found {
					t.Errorf("%s has a row", path)
				}
			}
			if len(test.changes) == 1 && test.gone != nil {
				equal(t, "authors", files[exporter].Authors, 3)
			}
		})
	}
}

func TestTheCommitsOfAModuleFollowItsRenamedFiles(t *testing.T) {
	t.Parallel()
	c := shop(t)
	c.git("mv", orderWeb, strings.Replace(orderWeb, "OrderResource", "OrderEndpoint", 1))
	c.commit("Change for a test")
	all, _ := c.histories()
	// The 17 commits from before the rename. One of them changed nothing of the module but the resource at its earlier
	// path, on 2026-09-07: without it the numbers would be 16 and 4.
	equal(t, "orders", all["head"].table.Modules["orders"], kind.ModuleChurn{Commits: 17, Commits12M: 5})
}

// watchedChurn is history.churn, and remembers which logs its runs used.
type watchedChurn struct {
	*historyChurn

	logs *[]*commitLog
	held *[]int
}

func (w watchedChurn) Run(ctx context.Context, rc *thinker.Run) error {
	err := w.historyChurn.Run(ctx, rc)
	*w.logs, *w.held = append(*w.logs, w.log), append(*w.held, len(w.log.commits))
	return err
}

func TestCommitNotesArePreparedOnceForAllSnapshots(t *testing.T) {
	t.Parallel()
	c := shop(t)
	bench := thinkertest.NewBench(t, c.repo)
	bench.Give("repo", slices.Concat(c.commitNotes(), c.snapshots())...)
	watched := watchedChurn{historyChurn: &historyChurn{}, logs: new([]*commitLog), held: new([]int)}
	checkDone(t, bench.Run(t, watched))
	// t0 sees the commits of its own history and comes first, head adds the later ones to the same log
	equalLists(t, "commits held", *watched.held, []int{8, 21})
	if logs := *watched.logs; len(logs) != 2 || logs[0] != logs[1] {
		t.Errorf("logs %v", logs)
	}
	if watched.log != nil {
		t.Error("the log is still held after the round")
	}
}

// symbols is a table with one file, for metric.change.
func symbols(label string) note.Draft {
	return note.Draft{
		Kind: "code.symbols", Summary: "Symbols at " + label, Subjects: []note.Subject{note.About("repo", "shop")},
		Payload:    kind.CodeSymbols{Files: 1},
		Attachment: kind.SymbolTable{Files: map[string]kind.FileSymbols{orderService: {Complexity: 7, LOC: 70}}},
	}
}

func TestSnapshotsWithoutCommitsHaveAnEmptyHistoryAndMetrics(t *testing.T) {
	t.Parallel()
	for since, empty := range map[string][]string{
		"2026-01-01": {"t0"},         // a snapshot before the window
		"2027-01-01": {"t0", "head"}, // no commit note at all
	} {
		t.Run(since, func(t *testing.T) {
			t.Parallel()
			c := shop(t)
			c.repo.HistorySince = since
			bench := thinkertest.NewBench(t, c.repo)
			bench.Give("repo", slices.Concat(c.commitNotes(), c.snapshots())...)
			bench.Give("t0", symbols("t0"))
			bench.Give("head", symbols("head"))
			all := c.historiesOn(bench, metricChange{})
			for _, label := range empty {
				h := all[label]
				equalLists(t, "counts", []int{h.churn.Payload.Commits, h.churn.Payload.Files}, []int{0, 0})
				equalLists(t, "rows", []int{len(h.table.Files), len(h.table.Modules), len(h.pairs), len(h.owners)}, []int{0, 0, 0, 0})
				sources := sourcesOfNote(t, bench.Board, h.churn.ID)
				if len(sources) != 1 {
					t.Fatalf("sources %v", sources)
				}
				source, err := bench.Board.Get(t.Context(), sources[0])
				if err != nil {
					t.Fatal(err)
				}
				snapshot, err := thinker.As[kind.RepoSnapshot](source)
				if err != nil || source.Kind != "repo.snapshot" || snapshot.Payload.Commit != h.churn.Payload.Commit {
					t.Errorf("source %+v, %v", source, err)
				}
				for _, n := range thinkertest.Notes[kind.MetricValue](t, bench.Board, "metric.value") {
					want, checked := map[string]float64{"file.loc": 70, "file.complexity": 7, "file.churn_12m": 0}[n.Payload.Metric]
					if checked && n.Payload.Commit == h.churn.Payload.Commit {
						equal(t, n.Payload.Metric, thinkertest.Attachment[kind.MetricRows](t, bench.Board, n.Note).Rows[orderService], want)
					}
				}
			}
		})
	}
}

func TestALargeCommitCountsAllItsFiles(t *testing.T) {
	t.Parallel()
	for name, attached := range map[string]bool{"from the attachment": true, "from the clone": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := shop(t)
			var paths []string
			for i := range 305 {
				paths = append(paths, fmt.Sprintf("first-%03d.txt", i))
			}
			for _, path := range paths {
				c.write(path, "one line\n")
			}
			c.edit(orderService)
			sha := c.commit("Change for a test")
			commits := c.commitNotes()
			for i, draft := range commits {
				p, ok := draft.Payload.(kind.GitCommit)
				if !ok || p.SHA != sha {
					continue
				}
				equalLists(t, "files", []int{p.NFiles, len(p.Files)}, []int{306, 300})
				if attached {
					rest := kind.CommitFiles{Remaining: []kind.FileStat{{Path: orderService, Added: 1}}}
					for _, path := range paths[300:] {
						rest.Remaining = append(rest.Remaining, kind.FileStat{Path: path, Added: 1})
					}
					commits[i].Attachment = rest
				}
			}
			bench := thinkertest.NewBench(t, c.repo)
			bench.Give("repo", slices.Concat(commits, c.snapshots())...)
			head := c.historiesOn(bench)["head"]
			equal(t, "cut commits", head.churn.Payload.CutCommits, 1)
			equal(t, "commits", head.table.Files[orderService].Commits, 17)
			equal(t, "last change", head.table.Files[orderService].LastChange, head.churn.Payload.WindowTo)
			equal(t, "the last file", head.table.Files[paths[304]].Added, 1)
		})
	}
}

func TestOneAuthorWithTwoAddresses(t *testing.T) {
	t.Parallel()
	t.Run("by the mailmap", func(t *testing.T) {
		t.Parallel()
		c := shop(t)
		c.write(".mailmap", "Ada Arslan <ada@example.org> <dan@example.org>\n")
		c.edit(orderService)
		c.commit("Change for a test")
		all, _ := c.histories()
		owner := all["head"].owners[orderService]
		equal(t, "top author", owner.TopAuthor, "Ada Arslan")
		equalLists(t, "owner", []int{owner.TopCommits, owner.Authors}, []int{15, 3})
	})
	t.Run("by the name", func(t *testing.T) {
		t.Parallel()
		c := shop(t)
		c.name, c.email = "Ada Arslan", "ada-alias@example.org"
		c.edit(orderService)
		c.commit("Change for a test")
		all, bench := c.histories()
		keys := make(map[string]bool)
		for _, n := range thinkertest.Notes[kind.GitCommit](t, bench.Board, "git.commit") {
			if n.Payload.AuthorName == "Ada Arslan" {
				keys[n.Payload.AuthorKey] = true
			}
		}
		equal(t, "keys", len(keys), 2)
		owner := all["head"].owners[orderService]
		equalLists(t, "authors", []int{all["head"].table.Files[orderService].Authors, owner.Authors, all["head"].ownership.Payload.Authors},
			[]int{3, 3, 3})
		equal(t, "top author", owner.TopAuthor, "Ada Arslan")
		equalLists(t, "commits", []int{owner.TopCommits, owner.Commits}, []int{15, 17})
		equal(t, "key", owner.TopAuthorKey, slices.Min(slices.Collect(maps.Keys(keys))))
	})
}

func TestAuthorsWithABlankNameStayApart(t *testing.T) {
	t.Parallel()
	who := authorsOf(map[string]map[string]int{
		"k1": {"Ada": 1, "Ada Arslan": 2}, "k2": {"Ada Arslan": 1}, "k3": {" ": 1}, "k4": {" ": 4}, "k5": {"Zoe": 2, "Ben": 2},
	})
	equalMaps(t, "keys", who.key, map[string]string{"k1": "k1", "k2": "k1", "k3": "k3", "k4": "k4", "k5": "k5"})
	equal(t, "name of equal use", who.shown["k5"], "Ben")
}

func TestCochangeStoresTheStrongestPairs(t *testing.T) {
	t.Parallel()
	log := &commitLog{}
	for i := range 102 {
		log.paths = append(log.paths, pathInfo{name: fmt.Sprintf("f%03d", i), source: true})
	}
	all := make([]int, 102)
	for i := range all {
		all[i] = i
	}
	walk := &churnWalk{log: log, together: [][]int{{0}, {1}, {0, 1}, slices.Clone(all), slices.Clone(all)}}
	pairs := walk.cochange(2)
	equal(t, "found", len(pairs), 102*101/2)
	equal(t, "first", pairs[0], kind.CochangePair{A: "f000", B: "f001", Shared: 3, Share: 0.75})
	equal(t, "second", pairs[1], kind.CochangePair{A: "f000", B: "f002", Shared: 2, Share: 1})
	equal(t, "last", pairs[len(pairs)-1], kind.CochangePair{A: "f100", B: "f101", Shared: 2, Share: 1})
}

func TestHistoryChurnFingerprintCoversTheLayout(t *testing.T) {
	t.Parallel()
	first, err := (&historyChurn{}).Fingerprint(t.Context(), &thinker.Run{Repo: &config.Repo{Layout: &config.Layout{}}})
	if err != nil {
		t.Fatal(err)
	}
	layout, err := config.NewLayout(kind.ModuleMap{Languages: []string{"java"}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := (&historyChurn{}).Fingerprint(t.Context(), &thinker.Run{Repo: &config.Repo{Layout: layout}})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(first) == fmt.Sprint(second) {
		t.Error("another layout gives the same fingerprint")
	}
}
