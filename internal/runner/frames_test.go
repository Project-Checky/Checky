package runner_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

type dated struct{ sha, date string }

// history is one line of commits, oldest first. The head is half an hour after midnight UTC: its day is the 27th.
var history = []dated{
	{"c00", "2025-02-20T10:00:00Z"},
	{"c01", "2026-09-20T12:00:00Z"},
	{"c02", "2026-10-27T23:59:59Z"}, // the last commit before 2026-10-28, which is 30 days before the 27th
	{"c03", "2026-10-28T00:00:01Z"},
	{"c04", "2026-11-13T10:00:00Z"},
	{"c05", "2026-11-20T10:00:00Z"}, // a Friday, and nothing on the weekend after it
	{"c06", "2026-11-24T09:00:00Z"},
	{"c07", "2026-11-25T15:00:00Z"},
	{"c08", "2026-11-26T23:30:00Z"}, // the 27th in Munich, and the day before the head in UTC
	{"c09", "2026-11-27T00:30:00Z"},
}

// clone stands in for a clone. "origin/main" is the newest commit, "HEAD" is a checkout that was never moved.
type clone struct {
	commits []dated
	stale   string
	asked   []string
}

func (c *clone) ResolveCommit(_ context.Context, ref string) (string, error) {
	switch ref {
	case "origin/main":
		return c.commits[len(c.commits)-1].sha, nil
	case "HEAD":
		return c.stale, nil
	}
	return ref, nil
}

func (c *clone) CommitDate(_ context.Context, sha string) (string, error) {
	for _, commit := range c.commits {
		if commit.sha == sha {
			return commit.date, nil
		}
	}
	return "", gitrepo.ErrNotFound
}

func (c *clone) CommitBefore(ctx context.Context, day, ref string) (string, error) {
	c.asked = append(c.asked, day+" "+ref)
	tip, err := c.ResolveCommit(ctx, ref)
	if err != nil {
		return "", err
	}
	last, err := c.CommitDate(ctx, tip)
	if err != nil {
		return "", err
	}
	found := ""
	for _, commit := range c.commits {
		if commit.date <= day+"T00:00:00Z" && commit.date <= last {
			found = commit.sha
		}
	}
	if found == "" {
		return "", fmt.Errorf("%w before %s on %s", gitrepo.ErrNoCommit, day, ref)
	}
	return found, nil
}

var (
	atT0   = config.Snapshot{Label: "t0", Commit: "c00"}
	atD30  = config.Snapshot{Label: "d30", DaysBeforeHead: new(30)}
	atPrev = config.Snapshot{Label: "prev", DaysBeforeHead: new(0)}
	atHead = config.Snapshot{Label: "head", Ref: "origin/main"}
)

func resolve(t *testing.T, repo config.Repo, git *clone) []note.Frame {
	t.Helper()
	if repo.DefaultRef == "" {
		repo.DefaultRef = "HEAD"
	}
	if git.stale == "" {
		git.stale = "c01"
	}
	frames, err := runner.ResolveFrames(t.Context(), &repo, git)
	if err != nil {
		t.Fatal(err)
	}
	if frames[0] != note.WholeRepo() {
		t.Errorf("the first frame is %+v", frames[0])
	}
	return frames
}

// named returns "label commit" of the snapshots, with a mark for each flag.
func named(frames []note.Frame) []string {
	var out []string
	for _, f := range frames {
		if f.Type != note.SnapshotFrame {
			continue
		}
		text := f.Label + " " + f.Commit
		if f.Relative {
			text += " relative"
		}
		if f.Light {
			text += " light"
		}
		out = append(out, text)
	}
	return out
}

func pairsOf(frames []note.Frame) []string {
	var out []string
	for _, f := range frames {
		if f.Type != note.PairFrame {
			continue
		}
		text := f.Label + " " + f.Key
		if f.Light {
			text += " light"
		}
		out = append(out, text)
	}
	return out
}

func TestRelativeSnapshotsAreCountedBackFromTheHeadCommit(t *testing.T) {
	t.Parallel()
	git := &clone{commits: history}
	frames := resolve(t, config.Repo{Snapshots: []config.Snapshot{atT0, atD30, atPrev, atHead}}, git)
	equal(t, "snapshots", named(frames), []string{"t0 c00", "d30 c02 relative", "prev c08 relative", "head c09"})
	// on the commit of the head snapshot, not on the default ref: that one stands at c01 here
	equal(t, "asked", git.asked, []string{"2026-10-28 c09", "2026-11-27 c09"})

	data, err := json.Marshal(frames)
	if err != nil {
		t.Fatal(err)
	}
	var again []note.Frame
	if err := json.Unmarshal(data, &again); err != nil {
		t.Fatal(err)
	}
	equal(t, "the frames of the board", again, frames)
}

func TestEachDayBeforePrevIsALightSnapshotNamedByItsDate(t *testing.T) {
	t.Parallel()
	// 13 days, from the end of the 13th to the end of the 25th. A day without a commit of its own shows the commit of an
	// earlier day again and is skipped: 9 days are
	frames := resolve(t, config.Repo{Snapshots: []config.Snapshot{atT0, atD30, atPrev, atHead}, DailyLight: 13}, &clone{commits: history})
	equal(t, "13 days", named(frames), []string{
		"t0 c00", "d30 c02 relative", "2026-11-13 c04 relative light", "2026-11-20 c05 relative light", "2026-11-24 c06 relative light",
		"2026-11-25 c07 relative light", "prev c08 relative", "head c09",
	})
	// nothing was committed on the 26th: "prev" and the day before it show the same commit
	quiet := slices.DeleteFunc(slices.Clone(history), func(d dated) bool { return d.sha == "c08" })
	frames = resolve(t, config.Repo{Snapshots: []config.Snapshot{atHead, atD30, atPrev}, DailyLight: 2}, &clone{commits: quiet})
	equal(t, "a day that prev holds", named(frames), []string{"d30 c02 relative", "2026-11-24 c06 relative light", "prev c07 relative", "head c09"})
	pinned := config.Snapshot{Label: "pinned", Commit: "c06"}
	frames = resolve(t, config.Repo{Snapshots: []config.Snapshot{pinned, atHead}, DailyLight: 2}, &clone{commits: quiet})
	equal(t, "a day that a named one holds", named(frames), []string{"pinned c06", "2026-11-25 c07 relative light", "head c09"})
}

func TestAHistoryThatIsTooShortSkipsTheRelativeSnapshot(t *testing.T) {
	t.Parallel()
	repo := config.Repo{
		Snapshots: []config.Snapshot{atHead, atD30, atPrev}, DailyLight: 13, Compare: [][]string{{"d30", "head"}, {"prev", "head"}},
	}
	frames := resolve(t, repo, &clone{commits: history[8:], stale: "c08"})
	equal(t, "two commits", named(frames), []string{"prev c08 relative", "head c09"})
	equal(t, "pairs", pairsOf(frames), []string{"prev..head pair:c08..c09"})
	equal(t, "one commit", named(resolve(t, repo, &clone{commits: history[9:], stale: "c09"})), []string{"head c09"})
}

func TestRelativeSnapshotsAreNoSteps(t *testing.T) {
	t.Parallel()
	repo := config.Repo{
		DefaultRef: "origin/main", QuarterlySince: "2026-07-01", Snapshots: []config.Snapshot{atT0, atHead}, Compare: [][]string{{"t0", "head"}},
	}
	before := resolve(t, repo, &clone{commits: history})
	// before 2026-07-01 the last commit is that of t0, which is a snapshot already
	equal(t, "snapshots", named(before), []string{"t0 c00", "2026-10 c01 light", "head c09"})
	want := []string{"t0..head pair:c00..c09", "t0..2026-10 pair:c00..c01 light", "2026-10..head pair:c01..c09 light"}
	equal(t, "pairs", pairsOf(before), want)

	repo.Snapshots, repo.DailyLight = []config.Snapshot{atT0, atHead, atD30, atPrev}, 13
	repo.Compare = [][]string{{"t0", "head"}, {"d30", "head"}, {"prev", "head"}}
	after := resolve(t, repo, &clone{commits: history})
	equal(t, "pairs", pairsOf(after), slices.Insert(slices.Clone(want), 1, "d30..head pair:c02..c09", "prev..head pair:c08..c09"))
}

func TestOnlyTheMonthOfQuarterlySinceCounts(t *testing.T) {
	t.Parallel()
	repo := config.Repo{DefaultRef: "origin/main", Snapshots: []config.Snapshot{atT0, atHead}}
	for _, since := range []string{"2026-07-01", "2026-07", "2026-08-31T23:00:00-05:00"} {
		repo.QuarterlySince = since
		equal(t, since, named(resolve(t, repo, &clone{commits: history})), []string{"t0 c00", "2026-10 c01 light", "head c09"})
	}
	repo.QuarterlySince = "summer"
	_, err := runner.ResolveFrames(t.Context(), &repo, &clone{commits: history})
	if err == nil || err.Error() != `quarterly_since "summer" is no day (YYYY-MM-DD) or month (YYYY-MM)` {
		t.Errorf("got %v", err)
	}
}

func TestSnapshotsOfTheSameMomentKeepTheOrderOfTheRepoFile(t *testing.T) {
	t.Parallel()
	const moment = "2026-06-28T10:00:00Z"
	frames := resolve(t, config.Repo{
		Snapshots: []config.Snapshot{{Label: "pre-x", Commit: "bbb"}, {Label: "post-x", Commit: "aaa"}}, Compare: [][]string{{"pre-x", "post-x"}},
	}, &clone{commits: []dated{{"aaa", moment}, {"bbb", moment}}})
	// "post-x" sorts before "pre-x" by its label, and it is the later snapshot all the same
	equal(t, "snapshots", named(frames), []string{"pre-x bbb", "post-x aaa"})
	equal(t, "pairs", pairsOf(frames), []string{"pre-x..post-x pair:bbb..aaa"})
}

func TestFramesOfTheExamples(t *testing.T) {
	t.Parallel()
	for _, example := range []string{"shop", "bazaar"} {
		repo := thinkertest.Repo(t, example)
		git, err := gitrepo.Open(repo.Path)
		if err != nil {
			t.Fatal(err)
		}
		frames, err := runner.ResolveFrames(t.Context(), repo, git)
		if err := errors.Join(err, git.Close()); err != nil {
			t.Fatal(err)
		}
		equal(t, example, frames, thinkertest.Frames(t, example))
	}
}
