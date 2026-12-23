package docscan

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// shopBench is a bench for the example shop with the snapshots t0 and head only, and without a report of a scanner.
func shopBench(t *testing.T) *thinkertest.Bench {
	t.Helper()
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	bench.Repo.QuarterlySince = ""
	bench.Repo.SARIF = []string{filepath.Join(t.TempDir(), "missing.sarif")}
	return bench
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// runOnce runs a thinker of the repo frame that must make one run which ends done.
func runOnce(t *testing.T, bench *thinkertest.Bench, th thinker.Thinker) runner.Line {
	t.Helper()
	report := bench.Run(t, th)
	if len(report.Lines) != 1 || report.Lines[0].Status != board.Done {
		t.Fatalf("got the runs %+v, want one that is done", report.Lines)
	}
	return report.Lines[0]
}

// logged collects the lines of the runs of a bench.
func logged(bench *thinkertest.Bench) *[]string {
	lines := new([]string)
	bench.Say = func(line string) { *lines = append(*lines, line) }
	return lines
}

func anyContains(lines []string, texts ...string) bool {
	return slices.ContainsFunc(lines, func(line string) bool {
		return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(line, text) })
	})
}

func hasSubjects(n *note.Note, want ...note.Subject) bool { return slices.Equal(n.Subjects, want) }

func git(t *testing.T, repo *config.Repo, args ...string) string {
	t.Helper()
	command := exec.CommandContext(t.Context(), "git", append([]string{"-C", repo.Path}, args...)...)
	command.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Ada", "GIT_AUTHOR_EMAIL=ada@example.org", "GIT_AUTHOR_DATE=2026-11-02T10:00:00+0000",
		"GIT_COMMITTER_NAME=Ada", "GIT_COMMITTER_EMAIL=ada@example.org", "GIT_COMMITTER_DATE=2026-11-02T10:00:00+0000")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

func commit(t *testing.T, repo *config.Repo, message string) {
	t.Helper()
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", message)
}
