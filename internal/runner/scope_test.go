package runner_test

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func TestAnIdleRoundDecodesNoNote(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.play(t, personas("cto"), counts("persona"))
	// a payload that cannot be read ends every run that asks for the note
	db, err := sql.Open("sqlite", b.board.Path())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), "UPDATE notes SET subject='broken'"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if report := b.play(t, personas("cto"), counts("persona")); len(report.Lines) != 0 {
		t.Errorf("got %+v", report)
	}
}

// commit adds an empty commit to the checked out branch.
func commit(t *testing.T, repo, message, authored, committed string) string {
	t.Helper()
	git := func(args ...string) string {
		t.Helper()
		command := exec.CommandContext(t.Context(), "git", append([]string{
			"-C", repo, "-c", "user.name=Dan", "-c", "user.email=dan@example.org", "-c", "commit.gpgsign=false",
		}, args...)...)
		command.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+authored, "GIT_COMMITTER_DATE="+committed)
		output, err := command.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(output))
	}
	git("commit", "--quiet", "--allow-empty", "-m", message)
	return git("rev-parse", "HEAD")
}

// gitFeeder writes a note per commit and per snapshot, in the repo frame, as feed.git does.
func gitFeeder() thinker.Thinker {
	run := func(ctx context.Context, rc *thinker.Run) error {
		commits, err := rc.Git.Log(ctx, "main", rc.Repo.HistorySince)
		if err != nil {
			return err
		}
		for _, c := range commits {
			payload := kind.GitCommit{SHA: c.SHA, AuthorName: "a", AuthorKey: "k", Subject: c.Subject}
			payload.AuthorDate = isotime.FromUnix(c.AuthorTime)
			draft := rc.Draft("git.commit", "Commit "+c.SHA, payload, note.About("commit", c.SHA))
			draft.ValidFrom, draft.Locator = payload.AuthorDate, &note.Locator{Commit: c.SHA}
			if _, err := rc.Emit(draft); err != nil {
				return err
			}
		}
		for _, f := range rc.Snapshots() {
			draft := rc.Draft("repo.snapshot", "Snapshot "+f.Label, kind.RepoSnapshot{Label: f.Label, Commit: f.Commit, Date: f.Date}, note.About("repo", "shop"))
			draft.ValidFrom, draft.Locator = f.Date, &note.Locator{Commit: f.Commit}
			if _, err := rc.Emit(draft); err != nil {
				return err
			}
		}
		return nil
	}
	return thinkertest.Fake{
		Manifest: thinker.Manifest{ID: "t.git", Type: thinker.Feeder, Frame: note.RepoFrame, Produces: []string{"git.commit", "repo.snapshot"}},
		OnRun:    run,
	}.Thinker()
}

func TestANarrowedRunSeesOnlyItsOwnSnapshotAndItsHistory(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	// authored ahead of its time: after the commit date of the head that follows it, and still its ancestor
	ahead := commit(t, b.repo.Path, "A clock that runs ahead", "2027-05-01T10:00:00+0000", "2026-10-20T10:00:00+0000")
	head := commit(t, b.repo.Path, "The head", "2026-10-21T10:00:00+0000", "2026-10-21T10:00:00+0000")

	type view struct{ snapshots, commits []string }
	seen := make(map[string]view)
	probe := func(id string, frame note.FrameType, commits thinker.Scope) thinker.Thinker {
		m := thinker.Manifest{ID: id, Type: thinker.Deterministic, Level: 1, Frame: frame, Consumes: thinker.Own("repo.snapshot")}
		m.Consumes = append(m.Consumes, thinker.Input{Kind: "git.commit", Optional: true, Scope: commits})
		return thinkertest.Fake{Manifest: m, OnRun: func(ctx context.Context, rc *thinker.Run) error {
			snapshots, err := rc.Inputs[kind.RepoSnapshot](ctx, "repo.snapshot")
			if err != nil {
				return err
			}
			all, err := rc.Inputs[kind.GitCommit](ctx, "git.commit")
			if err != nil {
				return err
			}
			var v view
			for _, n := range snapshots {
				v.snapshots = append(v.snapshots, n.Payload.Commit)
			}
			for _, n := range all {
				v.commits = append(v.commits, n.Payload.SHA)
			}
			slices.Sort(v.snapshots)
			seen[rc.Frame.Label] = v
			if frame == note.SnapshotFrame {
				one, err := rc.One[kind.RepoSnapshot](ctx, "repo.snapshot")
				if err != nil {
					return err
				}
				equal(t, "the one of "+rc.Frame.Label, []string{one.Payload.Commit}, []string{rc.Frame.Commit})
			}
			return nil
		}}.Thinker()
	}
	thinkers := []thinker.Thinker{
		gitFeeder(), probe("t.probe", note.SnapshotFrame, thinker.History), probe("t.pair_probe", note.PairFrame, thinker.All),
	}
	r := b.runner(t, thinkers...)
	frames := make(map[string]note.Frame)
	for _, f := range r.Frames() {
		frames[f.Label] = f
	}
	if _, err := r.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	t0 := frames["t0"]
	equal(t, "snapshots of t0", seen["t0"].snapshots, []string{t0.Commit})
	equal(t, "snapshots of the head", seen["head"].snapshots, []string{head})
	equal(t, "snapshots of the pair", seen["t0..head"].snapshots, slices.Sorted(slices.Values([]string{t0.Commit, head})))
	every := seen["t0..head"].commits
	if !slices.Contains(every, ahead) {
		t.Error("a pair does not see a kind it does not narrow in full")
	}
	equal(t, "commits of the head", seen["head"].commits, every)
	reachable, err := exec.CommandContext(t.Context(), "git", "-C", b.repo.Path, "rev-list", "--no-merges", t0.Commit).Output()
	if err != nil {
		t.Fatal(err)
	}
	got := slices.Sorted(slices.Values(seen["t0"].commits))
	equal(t, "commits of t0", got, slices.Sorted(strings.FieldsSeq(string(reachable))))

	// a new head commit is no input of t0
	commit(t, b.repo.Path, "One more", "2026-10-22T10:00:00+0000", "2026-10-22T10:00:00+0000")
	thinkers[0] = thinkertest.Fake{Manifest: thinkers[0].Manifest(), OnFingerprint: func() any { return "moved" }, OnRun: gitFeeder().Run}.Thinker()
	var labels []string
	for _, line := range b.play(t, thinkers...).Lines {
		labels = append(labels, line.Frame)
	}
	slices.Sort(labels)
	equal(t, "frames that ran", labels, []string{"head", "repo", "t0..head"})
}
