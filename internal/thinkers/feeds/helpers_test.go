package feeds

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// shopBench is a bench for the example shop with the snapshots t0 and head only.
func shopBench(t *testing.T) *thinkertest.Bench {
	t.Helper()
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	bench.Repo.QuarterlySince = ""
	return bench
}

// useCache gives the bench a cache folder of its own with these files.
func useCache(t *testing.T, bench *thinkertest.Bench, files map[string]string) string {
	t.Helper()
	folder := t.TempDir()
	for name, text := range files {
		write(t, filepath.Join(folder, name), text)
	}
	bench.Repo.GitHubCache = folder
	return folder
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// runOnce runs a thinker that must make one run which ends done.
func runOnce(t *testing.T, bench *thinkertest.Bench, th thinker.Thinker) runner.Line {
	t.Helper()
	report := bench.Run(t, th)
	if len(report.Lines) != 1 || report.Lines[0].Status != board.Done {
		t.Fatalf("got the runs %+v, want one that is done", report.Lines)
	}
	return report.Lines[0]
}

func runsNothing(t *testing.T, bench *thinkertest.Bench, th thinker.Thinker) {
	t.Helper()
	if report := bench.Run(t, th); len(report.Lines) != 0 {
		t.Fatalf("got the runs %+v, want none", report.Lines)
	}
}

// logged collects the lines of the runs of a bench.
func logged(bench *thinkertest.Bench) *[]string {
	lines := new([]string)
	bench.Say = func(line string) { *lines = append(*lines, line) }
	return lines
}

func countContaining(lines []string, text string) int {
	count := 0
	for _, line := range lines {
		if strings.Contains(line, text) {
			count++
		}
	}
	return count
}

func hasSubjects(n *note.Note, want ...note.Subject) bool { return slices.Equal(n.Subjects, want) }

func git(t *testing.T, repo string, args ...string) {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", append([]string{"-C", repo}, args...)...)
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.org", "GIT_AUTHOR_DATE=2026-11-02T10:00:00+0000",
		"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.org", "GIT_COMMITTER_DATE=2026-11-02T10:00:00+0000")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
}

// A feeder whose file is missing writes nothing, is done, and says once how to get the file.
func TestNoCacheEmitsNothing(t *testing.T) {
	t.Parallel()
	for _, th := range []thinker.Thinker{feedGithub{}, feedCI{}, feedPullReview{}, feedDiscussion{}} {
		t.Run(th.Manifest().ID, func(t *testing.T) {
			t.Parallel()
			bench := shopBench(t)
			bench.Repo.GitHubCache = filepath.Join(t.TempDir(), "missing")
			lines := logged(bench)
			if line := runOnce(t, bench, th); line.Notes != 0 || line.Rejected != 0 {
				t.Errorf("got %+v", line)
			}
			if got := countContaining(*lines, "nothing to feed"); got != 1 {
				t.Errorf("%d lines say that there is nothing to feed: %q", got, *lines)
			}
		})
	}
}

// Every feeder reads its own files only, so new data for one of them does not run the others again: the notes of
// feed.github feed model thinkers (docs/adr/0280).
func TestAFeederRunsAgainOnlyForItsOwnFiles(t *testing.T) {
	t.Parallel()
	readers := map[string][]thinker.Thinker{
		"pulls.jsonl": {feedGithub{}}, "issues.jsonl": {feedGithub{}}, "reviews.jsonl": {feedPullReview{}},
		"discussions.jsonl": {feedDiscussion{}}, "runs.jsonl": {feedCI{}}, "releases.jsonl": {feedCI{}}, "deployments.jsonl": {feedCI{}},
	}
	bench := shopBench(t)
	files := make(map[string]string)
	for name := range readers {
		files[name] = readFile(t, filepath.Join(bench.Repo.GitHubCache, name))
	}
	folder := useCache(t, bench, files)
	all := []thinker.Thinker{feedGithub{}, feedCI{}, feedPullReview{}, feedDiscussion{}}
	bench.Run(t, all...)
	for name, want := range readers {
		text := files[name]
		write(t, filepath.Join(folder, name), text) // a new modification time changes nothing
		if report := bench.Run(t, all...); len(report.Lines) != 0 {
			t.Errorf("%s with the same content: got the runs %+v", name, report.Lines)
		}
		write(t, filepath.Join(folder, name), text+"\n{}\n")
		report := bench.Run(t, all...)
		if len(report.Lines) != 1 || report.Lines[0].Thinker != want[0].Manifest().ID {
			t.Errorf("%s changed: got the runs %+v", name, report.Lines)
		}
	}
}
