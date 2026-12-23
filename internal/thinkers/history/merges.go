package history

import (
	"cmp"
	"context"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// merge is the merge commit of a pull request.
type merge struct {
	sha    string
	number int
	date   string
}

// pullsOfMerges returns the pull request of every commit that a merge brought to the default branch, by hash. That
// holds for a merge commit that is a commit note itself, as after a squash.
func (s *changeSources) pullsOfMerges(ctx context.Context, git *gitrepo.Repo) (map[string]int, error) {
	noted := make(map[string]bool, len(s.commits))
	for _, commit := range s.commits {
		noted[commit.Payload.SHA] = true
	}
	owner := make(map[string]int)
	var merges []merge
	for number, pull := range s.pulls {
		sha, date := text(pull.Payload.MergeCommitSHA), text(pull.Payload.MergedAt)
		if sha == "" || date == "" {
			continue
		}
		if !noted[sha] {
			merges = append(merges, merge{sha: sha, number: number, date: inUTC(date)})
		} else {
			owner[sha] = max(owner[sha], number)
		}
	}
	if len(merges) == 0 {
		return owner, nil
	}
	// an inner pull request gets its own commits before a roll-up merge can claim them
	slices.SortFunc(merges, func(a, b merge) int {
		return cmp.Or(strings.Compare(a.date, b.date), cmp.Compare(a.number, b.number))
	})
	mainline, err := newMainline(ctx, git, s.defaultRef)
	if err != nil {
		return nil, err
	}
	brought, err := mainline.broughtIn(ctx, merges)
	if err != nil {
		return nil, err
	}
	for i, commits := range brought {
		for _, sha := range commits {
			if _, claimed := owner[sha]; noted[sha] && !claimed {
				owner[sha] = merges[i].number
			}
		}
	}
	return owner, nil
}

// mainline is the first-parent line of the default branch.
type mainline struct {
	git     *gitrepo.Repo
	commits []string // the oldest first
	on      map[string]bool
}

func newMainline(ctx context.Context, git *gitrepo.Repo, ref string) (*mainline, error) {
	commits, err := git.FirstParentHistory(ctx, ref)
	if err != nil {
		return nil, err
	}
	m := &mainline{git: git, commits: commits, on: make(map[string]bool, len(commits))}
	for _, sha := range commits {
		m.on[sha] = true
	}
	return m, nil
}

// gitProcesses is how many Git processes look at merges at the same time. A repository that merges without a squash
// has thousands of them, and each needs at least one process.
const gitProcesses = 8

// broughtIn returns the commits each merge brought to the default branch, in the order of the merges.
func (m *mainline) broughtIn(ctx context.Context, merges []merge) ([][]string, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	found := make([][]string, len(merges))
	next := make(chan int)
	var workers sync.WaitGroup
	for range min(gitProcesses, len(merges)) {
		workers.Go(func() {
			for i := range next {
				if err := thinker.Safely(func() (err error) {
					found[i], err = m.broughtBy(ctx, merges[i].sha)
					return err
				}); err != nil {
					cancel(err) // the first error is the cause, the later ones only follow
				}
			}
		})
	}
	for i := range merges {
		if ctx.Err() != nil {
			break
		}
		next <- i
	}
	close(next)
	workers.Wait()
	return found, context.Cause(ctx)
}

func (m *mainline) broughtBy(ctx context.Context, sha string) ([]string, error) {
	if m.on[sha] {
		return m.git.MergedCommits(ctx, sha, "")
	}
	reached, err := m.git.IsAncestor(ctx, sha, m.commits[len(m.commits)-1])
	if err != nil || !reached {
		return nil, err
	}
	// a nested merge can claim only commits that were new to the default branch when it was rolled up
	enclosing := sort.Search(len(m.commits), func(i int) bool {
		if err != nil {
			return true
		}
		var ancestor bool
		ancestor, err = m.git.IsAncestor(ctx, sha, m.commits[i])
		return ancestor
	})
	if err != nil || enclosing == 0 { // the start of the clone holds it already
		return nil, err
	}
	return m.git.MergedCommits(ctx, sha, m.commits[enclosing-1])
}
