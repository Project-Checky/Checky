// Package changes reads the changes and commits of a repository: when they were made and which files they touched.
package changes

import (
	"cmp"
	"context"
	"embed"
	"slices"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/thinker"
)

//go:embed *.go
var files embed.FS

// Source is the code of this package, for the Sources of a topic that uses it.
var Source = thinker.Source{Package: "internal/thinkers/shared/changes", Files: files}

// Window is a time span that leaves its start out and holds its end.
type Window struct {
	Start, End time.Time
}

// Length returns the time between the two ends.
func (w Window) Length() time.Duration { return w.End.Sub(w.Start) }

// Holds reports whether t lies in the window.
func (w Window) Holds(t time.Time) bool { return t.After(w.Start) && !t.After(w.End) }

// Count returns how many of the times lie in the window.
func (w Window) Count(times []time.Time) int {
	count := 0
	for _, t := range times {
		if w.Holds(t) {
			count++
		}
	}
	return count
}

// Dated is a note with the time it counts at.
type Dated[T any] struct {
	thinker.Note[T]

	Time time.Time
}

// ByTime returns the notes with a time, the oldest first and by id at the same time. when gives the time of a note as
// text. A note without a readable time is left out.
func ByTime[T any](notes []thinker.Note[T], when func(T) string) []Dated[T] {
	var dated []Dated[T]
	for _, n := range notes {
		if t, err := isotime.Parse(when(n.Payload)); err == nil {
			dated = append(dated, Dated[T]{Note: n, Time: t})
		}
	}
	sortByTime(dated)
	return dated
}

// UpTo is ByTime for the notes up to end. A note after it is left out: it counts with the next commit.
//
// A note whose id is in at is a commit of the pair of snapshots and counts at that time when its own is later: GitHub
// stamps the merge of a pull request a second after the date of its commit.
func UpTo[T any](notes []thinker.Note[T], when func(T) string, end time.Time, at map[string]time.Time) []Dated[T] {
	dated := ByTime(notes, when)
	for i, n := range dated {
		if t, moved := at[n.ID]; moved && t.Before(n.Time) {
			dated[i].Time = t
		}
	}
	dated = slices.DeleteFunc(dated, func(n Dated[T]) bool { return n.Time.After(end) })
	sortByTime(dated)
	return dated
}

func sortByTime[T any](dated []Dated[T]) {
	slices.SortFunc(dated, func(a, b Dated[T]) int { return cmp.Or(a.Time.Compare(b.Time), strings.Compare(a.ID, b.ID)) })
}

// CommitFiles returns every file of a git.commit note with its line counts. The payload holds the first files only, the
// others are in the attachment, and a commit without one is read from the clone.
func CommitFiles(ctx context.Context, rc *thinker.Run, commit thinker.Note[kind.GitCommit]) ([]kind.ChangedFile, error) {
	p := commit.Payload
	if p.NFiles <= len(p.Files) {
		return p.Files, nil
	}
	if commit.Attachment == "" {
		stats, err := rc.Git.CommitFiles(ctx, p.SHA)
		if err != nil {
			return nil, err
		}
		all := make([]kind.ChangedFile, len(stats))
		for i, s := range stats {
			all[i] = kind.ChangedFile{Path: s.Path, Added: s.Added, Deleted: s.Deleted}
		}
		return all, nil
	}
	rest, err := rc.Attachment[kind.CommitFiles](commit.Note)
	if err != nil {
		return nil, err
	}
	all := slices.Clone(p.Files)
	for _, s := range rest.Remaining {
		all = append(all, kind.ChangedFile(s))
	}
	return all, nil
}

// Paths names the files of changes from their commits. Each commit is read once.
type Paths struct {
	rc      *thinker.Run
	commits map[string]thinker.Note[kind.GitCommit] // by hash
	known   map[string][]string                     // hash -> paths
}

// NewPaths reads the git.commit inputs of a run.
func NewPaths(ctx context.Context, rc *thinker.Run) (*Paths, error) {
	notes, err := rc.Inputs[kind.GitCommit](ctx, "git.commit")
	if err != nil {
		return nil, err
	}
	p := &Paths{rc: rc, commits: make(map[string]thinker.Note[kind.GitCommit], len(notes)), known: make(map[string][]string)}
	for _, n := range notes {
		p.commits[n.Payload.SHA] = n
	}
	return p, nil
}

// Of returns the paths the commits of a change touched, sorted, each once. A commit that is no input names none.
func (p *Paths) Of(ctx context.Context, change kind.Change) ([]string, error) {
	var paths []string
	for _, sha := range change.Commits {
		commit, found := p.commits[sha]
		if !found {
			continue
		}
		if _, read := p.known[sha]; !read {
			touched, err := CommitFiles(ctx, p.rc, commit)
			if err != nil {
				return nil, err
			}
			for _, file := range touched {
				p.known[sha] = append(p.known[sha], file.Path)
			}
		}
		paths = append(paths, p.known[sha]...)
	}
	slices.Sort(paths)
	return slices.Compact(paths), nil
}
