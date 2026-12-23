// Package roundtest gives the tests of the commands (watch, rebuild, ask, review, demo) a repository of their own with
// the folders of a command.
package roundtest

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/catalog"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/recordedtest"
	"github.com/Project-Checky/Checky/internal/round"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// Shop is a command over the example repository shop. Its folders, its clone, its cache and its review log belong to one
// test. The models are the fake ones and no source is fetched.
type Shop struct {
	Setup round.Setup
	Repo  *config.Repo
	Board string

	mu       sync.Mutex
	said     []string
	warnings []string
}

// New returns a shop without a board.
func New(tb testing.TB) *Shop {
	tb.Helper()
	folder := tb.TempDir()
	repo := thinkertest.Repo(tb, "shop")
	cache := filepath.Join(folder, "cache")
	if err := os.CopyFS(cache, os.DirFS(repo.GitHubCache)); err != nil {
		tb.Fatal(err)
	}
	repo.GitHubCache, repo.ReviewLog = cache, filepath.Join(folder, "reviews.jsonl")
	shop := &Shop{Repo: repo}
	shop.Setup = round.Setup{
		Dirs: config.Dirs{
			Root: recordedtest.Root(), Config: recordedtest.ConfigDir(), Data: filepath.Join(folder, "data"),
			Boards: filepath.Join(folder, "data", "boards"), Results: filepath.Join(folder, "results"),
		},
		Thinkers: catalog.All, Env: thinkertest.NoEnv, Sources: Quiet(),
		Models: func(llm.Env) (llm.Gateway, error) { return llm.Fake{}, nil },
		Say:    shop.record(&shop.said), Warn: shop.record(&shop.warnings),
	}
	shop.Board = shop.Setup.Dirs.Board(repo.Name)
	return shop
}

func (s *Shop) record(to *[]string) func(string) {
	return func(line string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		*to = append(*to, line)
	}
}

// Said returns what the command said since the last call.
func (s *Shop) Said() []string { return s.take(&s.said) }

// Warnings returns what the command wrote to stderr since the last call.
func (s *Shop) Warnings() []string { return s.take(&s.warnings) }

func (s *Shop) take(from *[]string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	lines := *from
	*from = nil
	return lines
}

// Quiet returns sources that fetch nothing.
func Quiet() *round.Sources {
	source := func(name string) round.Source {
		return round.Source{Name: name, Phase: name, Fetch: func(context.Context, *config.Repo, func(string)) error { return nil }}
	}
	return &round.Sources{Clone: source("clone"), GitHub: source("github"), Reviews: source("reviews")}
}

// WithEnv sets variables of the environment of the command, given as "NAME=value".
func (s *Shop) WithEnv(pairs ...string) {
	before := s.Setup.Env
	s.Setup.Env = func(name string) string {
		for _, pair := range pairs {
			if key, value, _ := strings.Cut(pair, "="); key == name {
				return value
			}
		}
		return before(name)
	}
}

// Round runs one round with the fake models and reports whether it wrote the export.
func (s *Shop) Round(tb testing.TB) bool {
	tb.Helper()
	return s.RoundWith(tb, llm.Fake{}, nil)
}

// RoundWith is Round with other models and with the memory of a watcher.
func (s *Shop) RoundWith(tb testing.TB, gateway llm.Gateway, retries *runner.Retries) bool {
	tb.Helper()
	exported, err := s.Setup.Run(tb.Context(), round.Cycle{Repo: s.Repo, Board: s.Board, Gateway: gateway, Source: "watch", Retries: retries})
	if err != nil {
		tb.Fatal(err)
	}
	return exported
}

// Read opens the board for reading until the end of the test.
func (s *Shop) Read(tb testing.TB) *board.Board {
	tb.Helper()
	b, err := board.OpenReadOnly(tb.Context(), s.Board)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = b.Close() })
	return b
}

// Commit changes a file of the clone and commits it on the branch that is checked out.
func (s *Shop) Commit(tb testing.TB, day, message string) {
	tb.Helper()
	path := filepath.Join(s.Repo.Path, filepath.FromSlash("server/src/main/java/com/example/shop/orders/service/OrderService.java"))
	text, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(path, append(text, "\n// "+message+"\n"...), 0o600); err != nil {
		tb.Fatal(err)
	}
	date := day + "T10:00:00+0000"
	s.git(tb, []string{"GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date},
		"-c", "user.name=Ada", "-c", "user.email=ada@example.com", "commit", "--quiet", "--all", "--message", message)
}

// Git runs git in the clone and returns its output.
func (s *Shop) Git(tb testing.TB, args ...string) string {
	tb.Helper()
	return s.git(tb, nil, args...)
}

func (s *Shop) git(tb testing.TB, env []string, args ...string) string {
	tb.Helper()
	command := exec.CommandContext(tb.Context(), "git", append([]string{"-C", s.Repo.Path}, args...)...)
	command.Env = append(append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1"), env...)
	out, err := command.CombinedOutput()
	if err != nil {
		tb.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}
