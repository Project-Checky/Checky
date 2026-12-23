package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// History is what the frames of an analysis are resolved with, a *gitrepo.Repo.
type History interface {
	ResolveCommit(ctx context.Context, ref string) (string, error)
	CommitBefore(ctx context.Context, day, ref string) (string, error)
	CommitDate(ctx context.Context, commit string) (string, error)
}

// ResolveFrames returns the frame of the whole repository, one frame per snapshot by date, and the pairs between them.
//
// There are three sorts of snapshot: the named ones of the repo file, light ones at every quarter start, and relative
// ones that are counted back from the head commit (docs/adr/0251).
func ResolveFrames(ctx context.Context, repo *config.Repo, git History) ([]note.Frame, error) {
	s := &snapshots{repo: repo, git: git, taken: make(map[string]bool)}
	for _, add := range []func(context.Context) error{s.addNamed, s.addQuarters, s.addRelative} {
		if err := add(ctx); err != nil {
			return nil, err
		}
	}
	// Two snapshots of the same moment keep the order of the repo file, so "before" stays before "after" whatever their
	// labels are.
	slices.SortStableFunc(s.frames, func(a, b note.Frame) int { return cmp.Compare(a.Date, b.Date) })
	return slices.Concat([]note.Frame{note.WholeRepo()}, s.frames, pairs(repo.Compare, s.frames)), nil
}

type snapshots struct {
	repo   *config.Repo
	git    History
	frames []note.Frame
	head   *note.Frame     // the first snapshot that names a ref or nothing: relative ones count back from it
	taken  map[string]bool // commits that have a snapshot
}

func (s *snapshots) add(ctx context.Context, frame note.Frame) error {
	date, err := s.git.CommitDate(ctx, frame.Commit)
	if err != nil {
		return fmt.Errorf("snapshot %s: %w", frame.Label, err)
	}
	frame.Type, frame.Key, frame.Date = note.SnapshotFrame, note.SnapshotKey(frame.Commit), date
	s.frames = append(s.frames, frame)
	s.taken[frame.Commit] = true
	return nil
}

func (s *snapshots) addNamed(ctx context.Context) error {
	for _, snap := range s.repo.Snapshots {
		var commit string
		var err error
		isHead := false
		switch {
		case snap.Commit != "":
			commit, err = s.git.ResolveCommit(ctx, snap.Commit)
		case snap.Before != "":
			commit, err = s.git.CommitBefore(ctx, snap.Before, s.repo.DefaultRef)
		case snap.DaysBeforeHead != nil:
			continue // needs the head
		default:
			isHead = true
			commit, err = s.git.ResolveCommit(ctx, cmp.Or(snap.Ref, s.repo.DefaultRef))
		}
		if err != nil {
			return fmt.Errorf("snapshot %s: %w", snap.Label, err)
		}
		if err := s.add(ctx, note.Frame{Label: snap.Label, Commit: commit, Light: snap.Light}); err != nil {
			return err
		}
		if isHead && s.head == nil {
			head := s.frames[len(s.frames)-1]
			s.head = &head
		}
	}
	return nil
}

// addQuarters adds a light snapshot at every quarter start: enough for metrics and drift over time.
func (s *snapshots) addQuarters(ctx context.Context) error {
	if s.repo.QuarterlySince == "" || len(s.frames) == 0 {
		return nil
	}
	since, err := firstQuarter(s.repo.QuarterlySince)
	if err != nil {
		return err
	}
	latest := slices.MaxFunc(s.frames, func(a, b note.Frame) int { return cmp.Compare(a.Date, b.Date) })
	last := latest.Date[:len(time.DateOnly)]
	for quarter := since; isotime.Day(quarter) <= last; quarter = isotime.NextQuarter(quarter) {
		commit, err := s.git.CommitBefore(ctx, isotime.Day(quarter), s.repo.DefaultRef)
		if errors.Is(err, gitrepo.ErrNoCommit) || err == nil && s.taken[commit] {
			continue
		}
		if err != nil {
			return err
		}
		if err := s.add(ctx, note.Frame{Label: isotime.Month(quarter), Commit: commit, Light: true}); err != nil {
			return err
		}
	}
	return nil
}

// firstQuarter reads quarterly_since. Only its month counts, so a month without a day will do.
func firstQuarter(text string) (time.Time, error) {
	const month = "2006-01"
	since, err := time.Parse(month, textutil.Truncate(text, len(month)))
	if err != nil {
		return time.Time{}, fmt.Errorf("quarterly_since %q is no day (YYYY-MM-DD) or month (YYYY-MM)", text)
	}
	return isotime.QuarterStart(since), nil
}

// addRelative adds the snapshots that move with the head: each is the last commit before 00:00 UTC of a day counted
// back from the UTC day of the head commit, on the line of the head commit and not of the default ref.
func (s *snapshots) addRelative(ctx context.Context) error {
	if s.head == nil {
		return nil
	}
	headTime, err := isotime.Parse(s.head.Date)
	if err != nil {
		return fmt.Errorf("date of the head commit: %w", err)
	}
	headDay := isotime.DayStart(headTime)
	for _, snap := range s.repo.Snapshots {
		if snap.DaysBeforeHead == nil || snap.Commit != "" || snap.Before != "" {
			continue
		}
		commit, err := s.git.CommitBefore(ctx, isotime.Day(headDay.AddDate(0, 0, -*snap.DaysBeforeHead)), s.head.Commit)
		if errors.Is(err, gitrepo.ErrNoCommit) {
			continue // the history does not reach that far back
		}
		if err != nil {
			return err
		}
		if err := s.add(ctx, note.Frame{Label: snap.Label, Commit: commit, Light: snap.Light, Relative: true}); err != nil {
			return err
		}
	}
	// then one light snapshot per day before "0 days before the head", oldest first. Its label is the day whose end it
	// shows, and for a commit that stays the last one over several days the first of them
	for days := s.repo.DailyLight; days > 0; days-- {
		commit, err := s.git.CommitBefore(ctx, isotime.Day(headDay.AddDate(0, 0, -days)), s.head.Commit)
		if errors.Is(err, gitrepo.ErrNoCommit) || err == nil && s.taken[commit] {
			continue // a day without a commit of its own: that commit is a snapshot already
		}
		if err != nil {
			return err
		}
		label := isotime.Day(headDay.AddDate(0, 0, -days-1))
		if err := s.add(ctx, note.Frame{Label: label, Commit: commit, Light: true, Relative: true}); err != nil {
			return err
		}
	}
	return nil
}

// pairs returns the comparisons a reader asks for, for example before and after the cutoff, and then every step in
// between, for drift over time. A relative snapshot is no step: daily steps would change what counts as a usual step.
func pairs(compare [][]string, snapshots []note.Frame) []note.Frame {
	byLabel := make(map[string]note.Frame)
	var steps []note.Frame
	for _, f := range snapshots {
		byLabel[f.Label] = f
		if !f.Relative {
			steps = append(steps, f)
		}
	}
	var out []note.Frame
	seen := make(map[string]bool)
	add := func(a, b note.Frame, light bool) {
		key := note.PairKey(a.Commit, b.Commit)
		if a.Commit == b.Commit || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, note.Frame{
			Type: note.PairFrame, Key: key, Label: a.Label + ".." + b.Label, Commit: b.Commit, Date: b.Date,
			CommitFrom: a.Commit, DateFrom: a.Date, LabelFrom: a.Label, LabelTo: b.Label, Light: light,
		})
	}
	for _, labels := range compare {
		if len(labels) != 2 {
			continue
		}
		a, hasFirst := byLabel[labels[0]]
		b, hasSecond := byLabel[labels[1]]
		if hasFirst && hasSecond {
			add(a, b, false)
		}
	}
	for i := 1; i < len(steps); i++ {
		a, b := steps[i-1], steps[i]
		add(a, b, a.Light || b.Light || len(steps) != 2)
	}
	return out
}

// visible returns the keys of the frames whose notes a run in frame may read. nil means all.
func visible(frame note.Frame, frames []note.Frame) []string {
	switch frame.Type {
	case note.SnapshotFrame:
		keys := []string{note.WholeRepo().Key, frame.Key}
		for _, f := range frames {
			if f.Type == note.PairFrame && f.Commit == frame.Commit {
				keys = append(keys, f.Key)
			}
		}
		return keys
	case note.PairFrame:
		return []string{note.WholeRepo().Key, frame.Key, note.SnapshotKey(frame.CommitFrom), note.SnapshotKey(frame.Commit)}
	default:
		return nil
	}
}
