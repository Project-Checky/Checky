package history

import (
	"errors"
	"fmt"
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

type changeNote = thinker.Note[kind.Change]

// linkOn runs link.change on some notes and returns the changes by their id.
func linkOn(t *testing.T, repo *config.Repo, notes ...note.Draft) (map[string]changeNote, *thinkertest.Bench) {
	t.Helper()
	bench := thinkertest.NewBench(t, repo)
	bench.Give("repo", notes...)
	checkDone(t, bench.Run(t, linkChange{}))
	found := make(map[string]changeNote)
	for _, n := range thinkertest.Notes[kind.Change](t, bench.Board, "change") {
		found[n.Payload.ChangeID] = n
	}
	return found, bench
}

// relatedKinds returns the kinds of the notes a change relates to, sorted.
func relatedKinds(t *testing.T, b *board.Board, id string) []string {
	t.Helper()
	var kinds []string
	for _, n := range relatedNotes(t, b, id) {
		kinds = append(kinds, n.Kind)
	}
	slices.Sort(kinds)
	return kinds
}

func relatedNotes(t *testing.T, b *board.Board, id string) []*note.Note {
	t.Helper()
	relations, err := b.Outgoing(t.Context(), id, board.RelationQuery{Type: note.RelatesTo})
	if err != nil {
		t.Fatal(err)
	}
	var notes []*note.Note
	for _, r := range relations {
		n, err := b.Get(t.Context(), r.Dst)
		if err != nil {
			t.Fatal(err)
		}
		notes = append(notes, n)
	}
	return notes
}

func TestLinkChangeOfTheExample(t *testing.T) {
	t.Parallel()
	notes, bench := linkOn(t, thinkertest.Repo(t, "shop"),
		recordedNotes(t, "shop", "git.commit", "github.pull_request", "github.issue", "ci.run", "deploy.event")...)
	equal(t, "changes", len(notes), 21)
	for id := range notes { // every commit of the example names a pull request
		if !strings.HasPrefix(id, "pr:") {
			t.Errorf("change %s", id)
		}
	}

	t.Run("a pull request with its issue, commit and release", func(t *testing.T) {
		change := notes["pr:10"]
		commits := thinkertest.Notes[kind.GitCommit](t, bench.Board, "git.commit")
		commit := commits[slices.IndexFunc(commits, func(n commitNote) bool { return n.Payload.PRNumber != nil && *n.Payload.PRNumber == 10 })]
		p := change.Payload
		equal(t, "title", p.Title, "Let billing read open orders from the order service")
		equal(t, "number", *p.PRNumber, 10)
		equalLists(t, "issues", p.IssueNumbers, []int{100})
		equalLists(t, "external refs", p.ExternalRefs, []string{})
		equalLists(t, "commits", p.Commits, []string{commit.Payload.SHA})
		equalLists(t, "authors", p.Authors, []string{"Ben Berger"})
		equal(t, "merged", p.MergedAt, "2025-04-07T10:00:00Z")
		equalLists(t, "labels", p.Labels, []string{})
		equal(t, "intent", p.Intent, "Let billing read open orders from the order service. Invoices need the current order state.")
		equal(t, "files", p.Files, 1)
		equalLists(t, "modules", p.Modules, []string{"billing"})
		equal(t, "ci", p.CI, kind.CICounts{})
		equal(t, "release", *p.Release, "2.0.0")
		equalLists(t, "subject", change.Subjects, []note.Subject{note.About("pr", "10"), note.About("module", "billing")})
		equal(t, "level", change.Level, 1)
		equal(t, "valid from", change.ValidFrom, "2025-04-07T10:00:00Z")
		equal(t, "summary", change.Summary, `Pull request #10 "Let billing read open orders from the order service" by Ben Berger was `+
			`merged on 2025-04-07: 1 commit, 1 file in billing.`)
		// the issue is linked because its text names the pull request
		equalLists(t, "related", relatedKinds(t, bench.Board, change.ID), []string{"git.commit", "github.issue", "github.pull_request"})
		equalLists(t, "sources", sourcesOfNote(t, bench.Board, change.ID), []string{commit.ID})

		other := notes["pr:8"]
		equalLists(t, "related of 8", relatedKinds(t, bench.Board, other.ID), []string{"git.commit", "github.pull_request"})
		equal(t, "title of 8", other.Payload.Title, "Extend order pricing, step 7")
		equalLists(t, "issues of 8", other.Payload.IssueNumbers, []int{})
	})
	t.Run("CI runs and the first release after the merge", func(t *testing.T) {
		equal(t, "ci of 20", notes["pr:20"].Payload.CI, kind.CICounts{Runs: 1, Failed: 1}) // the one failed run of the example
		equal(t, "ci of 21", notes["pr:21"].Payload.CI, kind.CICounts{Runs: 1})
		equal(t, "release of 8", *notes["pr:8"].Payload.Release, "1.0.0") // published at the time of the merge
		equal(t, "release of 21", *notes["pr:21"].Payload.Release, "2.0.0")
		if release := notes["pr:22"].Payload.Release; release != nil { // merged after the last release
			t.Errorf("release of 22: %s", *release)
		}
	})
	t.Run("the subject names the five modules with the most changed files", func(t *testing.T) {
		first := notes["pr:1"]
		equalLists(t, "size", []int{first.Payload.Files, len(first.Payload.Modules)}, []int{23, 8})
		equalLists(t, "subject", first.Subjects, []note.Subject{
			note.About("pr", "1"), note.About("module", "orders"), note.About("module", "billing"), note.About("module", "client-orders"),
			note.About("module", "client-shared"), note.About("module", "inventory"),
		})
		if !strings.Contains(first.Summary, "and 3 more modules") {
			t.Errorf("summary %q", first.Summary)
		}
	})
}

// shaOf returns a hash made of one letter.
func shaOf(letter string) string { return strings.Repeat(letter, 40) }

// oneCommit is a commit note with the usual author. change may be nil.
func oneCommit(letter, subject, date string, paths []string, change func(*kind.GitCommit)) note.Draft {
	p := kind.GitCommit{
		SHA: shaOf(letter), AuthorName: "Ada Arslan", AuthorKey: "k", AuthorDate: date, Subject: subject, NFiles: len(paths),
	}
	for _, path := range paths {
		p.Files = append(p.Files, kind.ChangedFile{Path: path, Added: 1})
	}
	if change != nil {
		change(&p)
	}
	return commitDraft(p)
}

func named(number int) func(*kind.GitCommit) {
	return func(p *kind.GitCommit) { p.PRNumber = &number }
}

// item is a pull request or an issue.
func item(kindName string, p kind.GithubItem) note.Draft {
	if p.CreatedAt == "" {
		p.CreatedAt = "2025-01-01T00:00:00Z"
	}
	subject := "pr"
	if kindName == "github.issue" {
		subject = "issue"
	}
	return note.Draft{
		Kind: kindName, Summary: fmt.Sprintf("Item %d.", p.Number), Subjects: []note.Subject{note.About(subject, fmt.Sprint(p.Number))},
		Payload: p, ValidFrom: p.CreatedAt, Locator: &note.Locator{URL: new(fmt.Sprintf("https://example.org/%d", p.Number))},
	}
}

func merged(number int, title, sha, at string) note.Draft {
	return item("github.pull_request", kind.GithubItem{Number: number, Title: title, MergeCommitSHA: &sha, MergedAt: &at})
}

const body80 = `<!-- Thanks for the pull request. Describe it below. -->
### Checklist
- [x] I tested the change
- [ ] I updated the docs

### Motivation
The fetcher lost records. Fixes #5 and closes #81, see #6 and #7.
<!-- a second
comment -->
`

func TestCommitsGroupByMergeCommitAndByTheNumberInTheSubject(t *testing.T) {
	t.Parallel()
	api := java + "/orders/api/"
	notes, bench := linkOn(t, thinkertest.Repo(t, "shop"),
		oneCommit("a", "Part one of the fetcher fix (#80)", "2025-03-01T08:00:00Z", []string{api + "A.java"}, named(80)),
		oneCommit("b", "Merge the fetcher work", "2025-03-02T09:00:00Z",
			[]string{api + "A.java", api + "B.java", java + "/billing/api/C.java", "README.md"},
			func(p *kind.GitCommit) { p.AuthorName = "Ben Berger" }),
		oneCommit("c", "Tidy the build", "2025-03-03T10:00:00Z", []string{"pom.xml"},
			func(p *kind.GitCommit) { p.Body = "No change in behaviour.\n\nSigned-off-by: Ada" }),
		item("github.pull_request", kind.GithubItem{
			Number: 80, Title: "Fix the fetcher", Body: body80, MergedAt: new("2025-03-02T11:30:00+02:00"),
			MergeCommitSHA: new(shaOf("b")), Labels: []string{"server", "bugfix"},
		}),
		item("github.pull_request", kind.GithubItem{Number: 81, Title: "Another pull request"}),
		item("github.issue", kind.GithubItem{Number: 6, Title: "Fetcher loses records"}),
		item("github.issue", kind.GithubItem{Number: 9, Title: "Follow-up", Body: "Left over from #80."}))
	equal(t, "changes", len(notes), 2)

	change := notes["pr:80"]
	p := change.Payload
	equalLists(t, "commits", p.Commits, []string{shaOf("a"), shaOf("b")})
	equalLists(t, "authors", p.Authors, []string{"Ada Arslan", "Ben Berger"})
	equal(t, "title", p.Title, "Fix the fetcher")
	equalLists(t, "labels", p.Labels, []string{"bugfix", "server"})
	equal(t, "merged", p.MergedAt, "2025-03-02T09:30:00Z") // the merge date of the pull request, in UTC
	// 5 follows a closing keyword, 6 is an issue on the board, 9 is an issue that names the pull request. 7 is no issue
	// on the board, 81 is a pull request, 80 is the change itself.
	equalLists(t, "issues", p.IssueNumbers, []int{5, 6, 9})
	equal(t, "intent", p.Intent, "Fix the fetcher. Motivation: The fetcher lost records. Fixes #5 and closes #81, see #6 and #7.")
	equal(t, "files", p.Files, 4)
	equalLists(t, "modules", p.Modules, []string{"billing", "orders"})
	equalLists(t, "subject", change.Subjects, []note.Subject{
		note.About("pr", "80"), note.About("module", "orders"), note.About("module", "billing"),
	})
	equalLists(t, "related", relatedKinds(t, bench.Board, change.ID),
		[]string{"git.commit", "git.commit", "github.issue", "github.issue", "github.pull_request"})

	lone := notes["commit:cccccccccccc"]
	if lone.Payload.PRNumber != nil || lone.Payload.Release != nil {
		t.Errorf("lone commit %+v", lone.Payload)
	}
	equal(t, "merged", lone.Payload.MergedAt, "2025-03-03T10:00:00Z")
	equal(t, "intent", lone.Payload.Intent, "Tidy the build. No change in behaviour. Signed-off-by: Ada")
	equalLists(t, "modules", lone.Payload.Modules, []string{})
	equalLists(t, "subject", lone.Subjects, []note.Subject{note.About("commit", shaOf("c"))})
	equal(t, "summary", lone.Summary, `Commit cccccccccc "Tidy the build" by Ada Arslan on 2025-03-03: 1 file.`)
	equal(t, "ci", lone.Payload.CI, kind.CICounts{})
}

func TestACloneAloneGivesChangesWithExternalTickets(t *testing.T) {
	t.Parallel()
	notes, bench := linkOn(t, thinkertest.Repo(t, "shop"),
		oneCommit("d", "KAFKA-1234: Fix the fetcher (#77)", "2025-03-01T08:00:00Z", nil, func(p *kind.GitCommit) {
			p.PRNumber, p.Body = new(77), "Follows HDFS-1 and HADOOP-9. Reads UTF-8 and checks SHA-256.\n\nReviewers: Ben"
		}))
	change := notes["pr:77"]
	equal(t, "title", change.Payload.Title, "KAFKA-1234: Fix the fetcher")
	equalLists(t, "external refs", change.Payload.ExternalRefs, []string{"HADOOP-9", "HDFS-1", "KAFKA-1234"})
	equal(t, "number", *change.Payload.PRNumber, 77)
	equalLists(t, "issues", change.Payload.IssueNumbers, []int{})
	equalLists(t, "related", relatedKinds(t, bench.Board, change.ID), []string{"git.commit"})
}

func TestAnIssueAndAnUnmergedPullRequestKeepIndividualCommits(t *testing.T) {
	t.Parallel()
	const date = "2025-03-01T08:00:00Z"
	notes, bench := linkOn(t, thinkertest.Repo(t, "shop"),
		oneCommit("a", "Fix retry (#42)", date, nil, named(42)),
		oneCommit("b", "Try another fix (#43)", date, nil, named(43)),
		oneCommit("c", "Follow-up (#43)", date, nil, named(43)),
		item("github.pull_request", kind.GithubItem{Number: 43, Title: "Rejected fix", MergeCommitSHA: new(shaOf("b")), State: "closed"}),
		item("github.issue", kind.GithubItem{Number: 42, Title: "Retry issue"}))
	equal(t, "changes", len(notes), 3)
	issue := notes["commit:aaaaaaaaaaaa"]
	equalLists(t, "issues", issue.Payload.IssueNumbers, []int{42})
	equalLists(t, "related", relatedKinds(t, bench.Board, issue.ID), []string{"git.commit", "github.issue"})
	for _, id := range []string{"commit:bbbbbbbbbbbb", "commit:cccccccccccc"} {
		change := notes[id]
		if change.Payload.PRNumber != nil || !strings.HasPrefix(change.Summary, "Commit ") || strings.Contains(change.Summary, "was merged") {
			t.Errorf("%s: %+v", id, change)
		}
		equalLists(t, "related", relatedKinds(t, bench.Board, change.ID), []string{"git.commit", "github.pull_request"})
	}
}

func TestATwoParentMergeGroupsTheCommitsItBroughtIn(t *testing.T) {
	t.Parallel()
	c := shop(t)
	c.git("switch", "--quiet", "-c", "feature")
	incoming := c.commit("Fix retry without a pull request suffix")
	c.git("switch", "--quiet", "main")
	base := c.commit("Keep this main branch change separate")
	c.git("merge", "--quiet", "--no-ff", "-m", "Merge pull request #80", "feature")
	merge := c.git("rev-parse", "HEAD")
	run := func(id int, sha, conclusion string) note.Draft {
		return note.Draft{
			Kind: "ci.run", Summary: "A run", Subjects: []note.Subject{note.About("commit", sha)}, ValidFrom: "2026-10-20T10:00:00Z",
			Payload: kind.CIRun{RunID: id, Workflow: "CI", Conclusion: conclusion, HeadSHA: sha, CreatedAt: "2026-10-20T10:00:00Z"},
			Locator: &note.Locator{Commit: sha},
		}
	}
	notes, _ := linkOn(t, c.repo, append(c.commitNotes(), merged(80, "Preserve retry details", merge, "2026-10-20T10:00:00Z"),
		run(1, merge, "failure"), run(2, incoming, "success"))...)
	change := notes["pr:80"].Payload
	equalLists(t, "commits", change.Commits, []string{incoming})
	equal(t, "intent", change.Intent, "Preserve retry details")
	// the run on the merge and the one on the commit it brought in
	equal(t, "ci", change.CI, kind.CICounts{Runs: 2, Failed: 1})
	equalLists(t, "the commit on main", notes["commit:"+base[:12]].Payload.Commits, []string{base})
	if _, found := notes["commit:"+incoming[:12]]; found {
		t.Error("the incoming commit is a change of its own")
	}
}

func TestAllPathsOfALargeCommitCount(t *testing.T) {
	t.Parallel()
	c := shop(t)
	for i := range 301 {
		c.write(fmt.Sprintf("%s/billing/extra/F%03d.java", java, i), "")
	}
	c.write(java+"/orders/extra/F000.java", "")
	first := c.commit("Move the production files (#81)")
	c.write(java+"/orders/extra/F000.java", "class F000 {}\n")
	c.write(java+"/shared/extra/F000.java", "")
	c.commit("Finish the move (#81)")
	commits := c.commitNotes()
	for _, draft := range commits {
		if p, ok := draft.Payload.(kind.GitCommit); ok && p.SHA == first {
			equalLists(t, "files", []int{p.NFiles, len(p.Files)}, []int{302, 300})
		}
	}
	notes, _ := linkOn(t, c.repo, commits...)
	change := notes["pr:81"].Payload
	equal(t, "files", change.Files, 303)
	equalLists(t, "modules", change.Modules, []string{"billing", "orders", "shared"})
}

func TestAMergeIntoAFeatureBranchClaimsNoCommitOfTheDefaultBranch(t *testing.T) {
	t.Parallel()
	c := shop(t)
	c.git("branch", "feature")
	onMain := c.commit("Keep retry details (#81)")
	c.git("switch", "--quiet", "feature")
	c.commit("Make a separate feature change")
	c.git("merge", "--quiet", "--no-ff", "-m", "Merge main into feature", "main")
	merge := c.git("rev-parse", "HEAD")
	notes, _ := linkOn(t, c.repo, append(c.commitNotes(), merged(80, "Update feature", merge, "2026-10-20T10:00:00Z"))...)
	equalLists(t, "commits", notes["pr:81"].Payload.Commits, []string{onMain})
	if _, found := notes["pr:80"]; found {
		t.Error("the merge into the feature branch is a change")
	}
}

func TestNestedPullRequestsKeepTheirCommits(t *testing.T) {
	t.Parallel()
	c := shop(t)
	merge := func(message, branch string) string {
		c.git("merge", "--quiet", "--no-ff", "-m", message, branch)
		return c.git("rev-parse", "HEAD")
	}
	c.git("branch", "feature")
	onMain := c.commit("Keep retry details (#81)")
	c.git("switch", "--quiet", "feature")
	onFeature := c.commit("Make a separate feature change")
	sync := merge("Merge main into feature", "main")
	c.git("switch", "--quiet", "-c", "nested")
	onNested := c.commit("Add a test for the feature")
	c.git("switch", "--quiet", "feature")
	nested := merge("Merge the nested pull request", "nested")
	c.git("switch", "--quiet", "main")
	enclosing := merge("Merge the feature into main", "feature")

	const at = "2026-10-20T10:00:00Z"
	notes, _ := linkOn(t, c.repo, append(c.commitNotes(), merged(80, "Sync the feature", sync, at), merged(82, "Add a test", nested, at),
		merged(83, "Merge the feature", enclosing, at))...)
	for id, commit := range map[string]string{"pr:81": onMain, "pr:82": onNested, "pr:83": onFeature} {
		equalLists(t, id, notes[id].Payload.Commits, []string{commit})
	}
	if _, found := notes["pr:80"]; found {
		t.Error("the synchronisation of the feature branch is a change")
	}
}

func TestAMergeOutsideOfTheCloneBringsInNothing(t *testing.T) {
	t.Parallel()
	c := shop(t)
	notes, _ := linkOn(t, c.repo, append(c.commitNotes(), merged(80, "From another clone", shaOf("e"), "2026-10-20T10:00:00Z"))...)
	if _, found := notes["pr:80"]; found || len(notes) != 21 {
		t.Errorf("got %d changes", len(notes))
	}
}

func TestAnotherModulePatternWritesTheChangesAgain(t *testing.T) {
	t.Parallel()
	repo := thinkertest.Repo(t, "shop")
	bench := thinkertest.NewBench(t, repo)
	bench.Give("repo", oneCommit("a", "Touch billing", "2025-04-07T10:00:00Z", []string{java + "/billing/Invoice.java"}, nil))
	modules := func() []string {
		checkDone(t, bench.Run(t, linkChange{}))
		notes := thinkertest.Notes[kind.Change](t, bench.Board, "change")
		if len(notes) != 1 {
			t.Fatalf("got %d changes", len(notes))
		}
		return notes[0].Payload.Modules
	}
	equalLists(t, "before", modules(), []string{"billing"})
	layout := repo.Layout.ModuleMap()
	layout.Patterns = slices.Insert(slices.Clone(layout.Patterns), 0, kind.ModulePattern{Pattern: java + "/billing/**", Name: "payments"})
	var err error
	if repo.Layout, err = config.NewLayout(layout); err != nil {
		t.Fatal(err)
	}
	equalLists(t, "after", modules(), []string{"payments"})
}

func TestTextOfAChange(t *testing.T) {
	t.Parallel()
	t.Run("tickets", func(t *testing.T) {
		for in, want := range map[string][]string{
			"Fix KIP-12, KAFKA-9 and KAFKA-10 (not utf-8, v1-2 or A-1b)": {"KAFKA-9", "KAFKA-10", "KIP-12"},
			"KAFKA-9, KAFKA-9 and KAFKA-99999999999999999999":            {"KAFKA-9", "KAFKA-99999999999999999999"},
			"XY-1-AB-2, \u00e9AB-3, xAB-4, AB-5\u00e9":                   nil,
			"UTF-8 SHA-256 PR-3": nil,
		} {
			equalLists(t, in, externalRefs(in), want)
		}
	})
	t.Run("numbers", func(t *testing.T) {
		for in, want := range map[string][]int{
			"see #6, #7a, a#8, /#9, &#10; (#11) #6":      {6, 11, 6},
			"#\u0661\u0662 and #99999999999999999999999": {12},
			"": nil,
		} {
			equalLists(t, in, mentionedNumbers(in), want)
		}
		for in, want := range map[string][]int{
			"Fixes #1, closed: #2, RESOLVES\n#3": {1, 2, 3},
			"prefix #4, fixed#5, fix #6b, fix 7": nil,
			"fix\u00a0#8":                        {8},
		} {
			equalLists(t, in, closedNumbers(in), want)
		}
	})
	t.Run("times", func(t *testing.T) {
		for in, want := range map[string]string{
			"2025-03-01T01:00:00+02:00": "2025-02-28T23:00:00Z", "2025-03-01T01:00:00Z": "2025-03-01T01:00:00Z", "yesterday": "yesterday",
		} {
			equal(t, in, inUTC(in), want)
		}
	})
	t.Run("intent", func(t *testing.T) {
		long := intentOf("Title.", strings.Repeat("word ", 400))
		if !strings.HasPrefix(long, "Title. word word") || len(long) > len("Title. ")+intentBody {
			t.Errorf("got %d characters: %q", len(long), long)
		}
		equal(t, "without a text", intentOf("  Only  a title ", "## Empty heading\n- [ ] box\n"), "Only a title")
	})
}

func TestAPanicWhileMergesAreReadIsAnError(t *testing.T) {
	t.Parallel()
	broken := &mainline{} // no input does this, it stands for a mistake in the search
	_, err := broken.broughtIn(t.Context(), slices.Repeat([]merge{{sha: "a"}}, 3*gitProcesses))
	if _, ok := errors.AsType[*thinker.PanicError](err); !ok {
		t.Errorf("got %v", err)
	}
}
