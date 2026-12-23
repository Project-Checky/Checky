package changes_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
)

func TestUpTo(t *testing.T) {
	t.Parallel()
	day := func(d int) time.Time { return time.Date(2026, 1, d, 0, 0, 0, 0, time.UTC) }
	var notes []thinker.Note[kind.Change]
	for id, merged := range map[string]string{
		"n_late": "2026-01-09", "n_b": "2026-01-03", "n_a": "2026-01-03T01:00:00+01:00", "n_none": "", "n_bad": "soon",
		"n_moved": "2026-01-05T00:00:01Z", "n_kept": "2026-01-01",
	} {
		notes = append(notes, thinker.Note[kind.Change]{Note: &note.Note{ID: id}, Payload: kind.Change{MergedAt: merged}})
	}
	show := func(dated []changes.Dated[kind.Change]) []string {
		var out []string
		for _, n := range dated {
			out = append(out, fmt.Sprintf("%s %d", n.ID, n.Time.Day()))
		}
		return out
	}
	merged := func(c kind.Change) string { return c.MergedAt }
	if diff := cmp.Diff([]string{"n_kept 1", "n_a 3", "n_b 3", "n_moved 5", "n_late 9"}, show(changes.ByTime(notes, merged))); diff != "" {
		t.Errorf("by time (- want, + got):\n%s", diff)
	}
	// a commit of the pair counts at that commit when its own time is later, and never later than its own time
	moved := map[string]time.Time{"n_moved": day(5), "n_kept": day(4)}
	if diff := cmp.Diff([]string{"n_kept 1", "n_a 3", "n_b 3", "n_moved 5"}, show(changes.UpTo(notes, merged, day(5), moved))); diff != "" {
		t.Errorf("up to the fifth (- want, + got):\n%s", diff)
	}
}

func TestPaths(t *testing.T) {
	t.Parallel()
	repo := thinkertest.Repo(t, "shop")
	bench := thinkertest.NewBench(t, repo)
	commit := func(sha string, all int, rest []kind.FileStat, paths ...string) note.Draft {
		payload := kind.GitCommit{SHA: sha, AuthorName: "Ann", AuthorKey: "k", AuthorDate: "2026-01-01T00:00:00Z", Subject: sha, NFiles: all}
		for _, path := range paths {
			payload.Files = append(payload.Files, kind.ChangedFile{Path: path, Added: 1})
		}
		draft := note.Draft{Kind: "git.commit", Summary: sha, Subjects: []note.Subject{note.About("commit", sha)}, Payload: payload}
		draft.Locator = &note.Locator{Commit: sha}
		if rest != nil {
			draft.Attachment = kind.CommitFiles{Remaining: rest}
		}
		return draft
	}
	var head string // a real commit whose note lists no file and has no attachment
	bench.Give("repo", commit("whole", 2, nil, "b", "a"), commit("cut", 3, []kind.FileStat{{Path: "c", Added: 4, Deleted: 5}, {Path: "a"}}, "d"))
	reader := func(run func(ctx context.Context, rc *thinker.Run) error) thinker.Thinker {
		return thinkertest.Fake{
			Manifest: thinker.Manifest{ID: "t.reader", Type: thinker.Deterministic, Level: 1, Frame: note.RepoFrame, Consumes: thinker.Needs("git.commit")},
			OnRun:    run,
		}.Thinker()
	}
	ran := false
	report := bench.Run(t, reader(func(ctx context.Context, rc *thinker.Run) error {
		ran = true
		paths, err := changes.NewPaths(ctx, rc)
		if err != nil {
			return err
		}
		for range 2 { // the second time from what was read before
			got, err := paths.Of(ctx, kind.Change{Commits: []string{"cut", "unknown", "whole"}})
			if err != nil {
				return err
			}
			if want := []string{"a", "b", "c", "d"}; !slices.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		}
		if head, err = rc.Git.ResolveCommit(ctx, repo.DefaultRef); err != nil {
			return err
		}
		want, err := rc.Git.CommitFiles(ctx, head)
		if err != nil {
			return err
		}
		got, err := changes.CommitFiles(ctx, rc, thinker.Note[kind.GitCommit]{Note: &note.Note{}, Payload: kind.GitCommit{SHA: head, NFiles: len(want)}})
		if err != nil {
			return err
		}
		if len(want) == 0 || len(got) != len(want) || got[0].Path != want[0].Path || got[0].Added != want[0].Added {
			t.Errorf("from the clone: got %v, want %v", got, want)
		}
		return nil
	}))
	if !ran || report.Lines[0].Status != board.Done {
		t.Errorf("ran: %v, %+v", ran, report.Lines)
	}
}
