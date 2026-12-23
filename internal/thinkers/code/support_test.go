package code

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

const (
	javaRoot       = "server/src/main/java/com/example/shop"
	testRoot       = "server/src/test/java/com/example/shop"
	orderService   = javaRoot + "/orders/service/OrderService.java"
	invoiceService = javaRoot + "/billing/service/InvoiceService.java"
	orderResource  = javaRoot + "/orders/web/OrderResource.java"
	orderTest      = testRoot + "/orders/OrderServiceTest.java"
	component      = "client/app/orders/order.component.ts"
	componentTest  = "client/app/orders/order.component.spec.ts"
)

// shop returns the example repository with its two key snapshots, t0 and head, and a clone that a test may change.
func shop(t *testing.T) *config.Repo {
	t.Helper()
	repo := thinkertest.Repo(t, "shop")
	repo.QuarterlySince, repo.DailyLight = "", 0
	return repo
}

// git runs a command in a clone, with a fixed author and time and without the configuration of the user.
func git(t *testing.T, folder, day string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", folder}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Dan Demir", "GIT_AUTHOR_EMAIL=dan@example.org", "GIT_AUTHOR_DATE="+day+"T10:00:00+0000",
		"GIT_COMMITTER_NAME=Dan Demir", "GIT_COMMITTER_EMAIL=dan@example.org", "GIT_COMMITTER_DATE="+day+"T10:00:00+0000")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// newClone returns an empty repository.
func newClone(t *testing.T) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "repo")
	if err := os.Mkdir(folder, 0o750); err != nil {
		t.Fatal(err)
	}
	git(t, folder, "2026-01-01", "init", "-q", "-b", "main")
	return folder
}

// commit writes files into a clone and commits everything that changed in it.
func commit(t *testing.T, folder, day string, files map[string]string) string {
	t.Helper()
	for name, text := range files {
		file := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git(t, folder, day, "add", "-A")
	git(t, folder, day, "commit", "-q", "-m", "Change for a test")
	return git(t, folder, day, "rev-parse", "HEAD")
}

func openGit(t *testing.T, folder string) *gitrepo.Repo {
	t.Helper()
	repo, err := gitrepo.Open(folder)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := repo.Close(); err != nil {
			t.Error(err)
		}
	})
	return repo
}

// feeder writes what the thinkers of this package read: the file trees and the module map.
func feeder() thinker.Thinker {
	return thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "stub.feeder", Type: thinker.Feeder, Frame: note.RepoFrame, Detail: thinker.AllFrames,
			Produces: []string{"repo.snapshot", "module.map"}, Sources: []string{"git clone"},
		},
		OnRun: func(ctx context.Context, rc *thinker.Run) error {
			about := note.About("repo", rc.Repo.Name)
			if _, err := rc.Emit(rc.Draft("module.map", "Module map", rc.Repo.Layout.ModuleMap(), about)); err != nil {
				return err
			}
			for _, frame := range rc.Snapshots() {
				tree, err := rc.Git.Tree(ctx, frame.Commit)
				if err != nil {
					return err
				}
				files := make([]kind.SnapshotFile, 0, len(tree))
				for _, entry := range tree {
					module, _ := rc.Repo.Layout.Module(entry.Path)
					files = append(files, kind.SnapshotFile{
						Path: entry.Path, Blob: entry.Blob, Size: entry.Size, Language: textOrNil(rc.Repo.Layout.Language(entry.Path)),
						Role: rc.Repo.Layout.Role(entry.Path), Module: textOrNil(module),
					})
				}
				draft := rc.Draft("repo.snapshot", "Tree at "+frame.Label,
					kind.RepoSnapshot{Label: frame.Label, Commit: frame.Commit, Date: frame.Date, Files: len(files)}, about)
				draft.ValidFrom = frame.Date
				draft.Locator = &note.Locator{Commit: frame.Commit}
				draft.Attachment = kind.SnapshotFiles{Files: files}
				if _, err := rc.Emit(draft); err != nil {
					return err
				}
			}
			return nil
		},
	}.Thinker()
}

func textOrNil(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// round is what some thinkers wrote about a repository.
type round struct {
	t      *testing.T
	board  *board.Board
	report runner.Report
	keys   map[string]string // label of a snapshot -> key of its frame
}

func play(t *testing.T, repo *config.Repo, thinkers ...thinker.Thinker) round {
	t.Helper()
	bench := thinkertest.NewBench(t, repo)
	r := round{t: t, board: bench.Board, keys: make(map[string]string)}
	r.report = bench.Run(t, append([]thinker.Thinker{feeder()}, thinkers...)...)
	for _, line := range r.report.Lines {
		if line.Status != board.Done {
			t.Fatalf("a run failed: %+v", line)
		}
	}
	for _, n := range thinkertest.Notes[kind.RepoSnapshot](t, bench.Board, "repo.snapshot") {
		r.keys[n.Payload.Label] = note.SnapshotKey(n.Payload.Commit)
	}
	return r
}

// at returns the only note of a kind in a snapshot.
func (r round) at[T any](kindName, label string) thinker.Note[T] {
	r.t.Helper()
	var found []thinker.Note[T]
	for _, n := range thinkertest.Notes[T](r.t, r.board, kindName) {
		if n.Frame == r.keys[label] {
			found = append(found, n)
		}
	}
	if len(found) != 1 {
		r.t.Fatalf("%d notes of %s at %s", len(found), kindName, label)
	}
	return found[0]
}

func (r round) attachment[T any](n *note.Note) T {
	r.t.Helper()
	return thinkertest.Attachment[T](r.t, r.board, n)
}

// findings returns the findings of a snapshot by their key.
func (r round) findings(label string) map[string]thinker.Note[kind.FindingCandidate] {
	r.t.Helper()
	found := make(map[string]thinker.Note[kind.FindingCandidate])
	for _, n := range thinkertest.Notes[kind.FindingCandidate](r.t, r.board, "finding.candidate") {
		if n.Frame == r.keys[label] {
			found[n.FindingKey] = n
		}
	}
	return found
}

// rejected returns the number of refused items of a run.
func (r round) rejected(id, label string) int {
	r.t.Helper()
	at := slices.IndexFunc(r.report.Lines, func(line runner.Line) bool { return line.Thinker == id && line.Frame == label })
	if at < 0 {
		r.t.Fatalf("%s did not run at %s", id, label)
	}
	return r.report.Lines[at].Rejected
}

func check(t *testing.T, what string, got, want any) {
	t.Helper()
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("%s (- want, + got):\n%s", what, diff)
	}
}
