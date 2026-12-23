package feeds

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func commitsByPullRequest(t *testing.T, bench *thinkertest.Bench) map[int]thinker.Note[kind.GitCommit] {
	t.Helper()
	commits := make(map[int]thinker.Note[kind.GitCommit])
	for _, n := range thinkertest.Notes[kind.GitCommit](t, bench.Board, "git.commit") {
		if n.Payload.PRNumber == nil {
			t.Fatalf("no number in %q", n.Payload.Subject)
		}
		commits[*n.Payload.PRNumber] = n
	}
	return commits
}

func TestFeedGitWritesCommits(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	runOnce(t, bench, feedGit{})
	commits := commitsByPullRequest(t, bench)
	if len(commits) != 21 {
		t.Fatalf("got %d commits", len(commits))
	}

	first := commits[1]
	p := first.Payload
	if p.Subject != "Initial structure of the shop (#1)" || p.AuthorName != "Ada Arslan" || p.AuthorKey != "cfe00dde46ef9426" {
		t.Errorf("got %+v", p)
	}
	if strings.Contains(string(first.Note.Payload), "example.org") {
		t.Error("the note holds the e-mail of the author")
	}
	if first.ValidFrom != "2024-06-03T09:00:00Z" || p.AuthorDate != first.ValidFrom || first.Level != 0 || first.Frame != "repo" {
		t.Errorf("got %+v", first.Note)
	}
	if !hasSubjects(first.Note, note.About("commit", p.SHA), note.About("pr", "1")) {
		t.Errorf("got the subjects %v", first.Subjects)
	}
	if first.Locator.Commit != p.SHA || *first.Locator.URL != "https://github.com/example/shop/commit/"+p.SHA {
		t.Errorf("got the locator %+v", first.Locator)
	}
	if p.NFiles != 23 || len(p.Files) != 23 {
		t.Errorf("got %d files, %d in the payload", p.NFiles, len(p.Files))
	}

	billing := commits[10].Payload
	want := []kind.ChangedFile{{Path: "server/src/main/java/com/example/shop/billing/service/InvoiceService.java", Added: 6, Deleted: 2}}
	if !slices.Equal(billing.Files, want) || billing.Body != "Invoices need the current order state." {
		t.Errorf("got %+v", billing)
	}
	var withTrailer []int
	for number, commit := range commits {
		if len(commit.Payload.Trailers) > 0 {
			withTrailer = append(withTrailer, number)
		}
		if commit.Payload.IsMerge {
			t.Errorf("#%d is no merge", number)
		}
	}
	slices.Sort(withTrailer)
	if !slices.Equal(withTrailer, []int{12, 14, 17, 19}) {
		t.Errorf("got trailers in %v", withTrailer)
	}
	if got := commits[19].Payload.Trailers; len(got) != 1 || got[0] != "Co-authored-by: Claude <noreply@anthropic.com>" {
		t.Errorf("got the trailers %q", got)
	}
}

func TestPullRequestOf(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		subject string
		want    int // 0: none
	}{
		{"Initial structure of the shop (#1)", 1},
		// Hadoop: the subject goes on after the number
		{"HDFS-18039. Fix misleading reconfigure success log (#9002). Contributed by Zhaohui Wang.", 9002},
		{"YARN-1 (#11). Follow-up of HADOOP-2 (#12). Contributed by A B.", 12},
		// a quoted revert names the pull request of the commit it reverts
		{`Revert "KAFKA-123: Add the thing (#456)"`, 0},
		{`Revert "KAFKA-123: Add the thing (#456)" (#789)`, 789},
		{"See #12 and issue (12)", 0},
	} {
		got := 0
		if number := pullRequestOf(tt.subject); number != nil {
			got = *number
		}
		if got != tt.want {
			t.Errorf("%s: got %d, want %d", tt.subject, got, tt.want)
		}
	}
}

func TestTrailers(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		body string
		want []string
	}{
		{
			"Fix the thing.\n\nCo-authored-by: A <a@x>\n\nMore text here.\n\nReviewers: B <b@x>, C <c@x>\nSigned-off-by: D <d@x>",
			[]string{"Reviewers: B <b@x>, C <c@x>", "Signed-off-by: D <d@x>", "Co-authored-by: A <a@x>"},
		},
		{"Just text: with a colon in a sentence.\nSecond line.", nil},
		{"", nil},
	} {
		if got := trailers(tt.body); !slices.Equal(got, tt.want) {
			t.Errorf("%q: got %q, want %q", tt.body, got, tt.want)
		}
	}
}

func snapshotsByLabel(t *testing.T, bench *thinkertest.Bench) map[string]thinker.Note[kind.RepoSnapshot] {
	t.Helper()
	snapshots := make(map[string]thinker.Note[kind.RepoSnapshot])
	for _, n := range thinkertest.Notes[kind.RepoSnapshot](t, bench.Board, "repo.snapshot") {
		snapshots[n.Payload.Label] = n
	}
	return snapshots
}

func TestSnapshotNotesSitInTheRepoFrame(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	runOnce(t, bench, feedGit{})
	snapshots := snapshotsByLabel(t, bench)
	if len(snapshots) != 2 || snapshots["t0"].Payload.Files != 23 {
		t.Fatalf("got %+v", snapshots)
	}
	for _, frame := range thinkertest.Frames(t, "shop") {
		n, ok := snapshots[frame.Label]
		if !ok {
			continue
		}
		if n.Frame != "repo" || !hasSubjects(n.Note, note.About("repo", "shop")) || n.Payload.Commit != frame.Commit ||
			n.ValidFrom != frame.Date || !strings.HasSuffix(*n.Locator.URL, "/tree/"+frame.Commit) {
			t.Errorf("%s: got %+v", frame.Label, n.Note)
		}
	}

	head := snapshots["head"]
	files := make(map[string]kind.SnapshotFile)
	javaBytes := 0
	for _, file := range thinkertest.Attachment[kind.SnapshotFiles](t, bench.Board, head.Note).Files {
		files[file.Path] = file
		if file.Language != nil && *file.Language == "java" {
			javaBytes += int(file.Size)
		}
	}
	if head.Payload.Files != 25 || len(files) != 25 {
		t.Errorf("got %d files, %d in the attachment", head.Payload.Files, len(files))
	}
	for path, want := range map[string][3]string{
		"server/src/main/java/com/example/shop/orders/service/OrderService.java": {"java", "production", "orders"},
		"server/src/test/java/com/example/shop/orders/OrderServiceTest.java":     {"java", "test", "none"},
		"client/app/orders/order.component.spec.ts":                              {"typescript", "test", "client-orders"},
		"client/app/orders/order.component.ts":                                   {"typescript", "production", "client-orders"},
		"README.md":                                                              {"none", "other", "none"},
	} {
		file := files[path]
		if got := [3]string{orNone(file.Language), file.Role, orNone(file.Module)}; got != want {
			t.Errorf("%s: got %v, want %v", path, got, want)
		}
		if len(file.Blob) != 40 || file.Size == 0 {
			t.Errorf("%s: got %+v", path, file)
		}
	}
	if got := head.Payload.ByRole; len(got) != 3 || got["other"] != 4 || got["production"] != 19 || got["test"] != 2 {
		t.Errorf("got the roles %v", got)
	}
	if got := head.Payload.ByLanguage["java"]; len(got) != 4 || got["files"] != 15 || got["bytes"] != javaBytes ||
		got["production"] != 14 || got["test"] != 1 {
		t.Errorf("got for Java %v", got)
	}
}

func orNone(text *string) string {
	if text == nil {
		return "none"
	}
	return *text
}

func TestANewHeadCausesANewRun(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	runOnce(t, bench, feedGit{})
	before := snapshotsByLabel(t, bench)
	runsNothing(t, bench, feedGit{}) // same head, same configuration

	write(t, filepath.Join(bench.Repo.Path, "NOTES.md"), "one more file\n")
	git(t, bench.Repo.Path, "add", "--", "NOTES.md")
	git(t, bench.Repo.Path, "commit", "-q", "-m", "Add notes (#23)")
	runOnce(t, bench, feedGit{})
	after := snapshotsByLabel(t, bench)
	if after["t0"].ID != before["t0"].ID || after["head"].ID == before["head"].ID {
		t.Errorf("got %v and %v", before, after)
	}
	if got := len(commitsByPullRequest(t, bench)); got != 22 {
		t.Errorf("got %d commits", got)
	}
}

// The body stays at its limit, and the credit after it is not lost.
func TestALongCommitMessageKeepsWhatFollowsTheBody(t *testing.T) {
	t.Parallel()
	const credit = "Generated with [Claude Code]"
	commit := gitrepo.Commit{
		SHA: strings.Repeat("a", 40), Parents: []string{strings.Repeat("b", 40)}, AuthorName: "Ann", AuthorEmail: "ann@example.org",
		AuthorTime: 1767225600, Subject: "Explain the change at length", Body: strings.Repeat("\u00fc", 3300) + "\n\n" + credit,
	}
	payload, ok := commitNote(commit, thinkertest.Repo(t, "shop")).Payload.(kind.GitCommit)
	if !ok || len([]rune(payload.Body)) != maxBody || payload.Body+payload.BodyRest != commit.Body {
		t.Errorf("got %d and %d bytes", len(payload.Body), len(payload.BodyRest))
	}
	if !strings.Contains(payload.BodyRest, credit) || strings.Contains(payload.Body, credit) {
		t.Errorf("the credit is not in the rest: %q", payload.BodyRest)
	}
}

func TestALargeCommitKeepsItsOtherFilesInTheAttachment(t *testing.T) {
	t.Parallel()
	commit := gitrepo.Commit{SHA: strings.Repeat("a", 40), Parents: []string{"b", "c"}}
	for i := 304; i >= 0; i-- {
		commit.Files = append(commit.Files, gitrepo.FileStat{Path: "f" + strconv.Itoa(1000+i), Added: i, Deleted: 1})
	}
	draft := commitNote(commit, thinkertest.Repo(t, "shop"))
	payload, ok := draft.Payload.(kind.GitCommit)
	if !ok || !payload.IsMerge || payload.NFiles != 305 || len(payload.Files) != maxFilesPerCommit || payload.Files[0].Path != "f1000" {
		t.Errorf("got %d files, %d in the payload", payload.NFiles, len(payload.Files))
	}
	rest, ok := draft.Attachment.(kind.CommitFiles)
	if !ok || len(rest.Remaining) != 5 || rest.Remaining[0] != (kind.FileStat{Path: "f1300", Added: 300, Deleted: 1}) {
		t.Errorf("got the attachment %+v", draft.Attachment)
	}
}
