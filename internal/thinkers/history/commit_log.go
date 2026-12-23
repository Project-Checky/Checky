package history

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
)

// commitLog holds the commit notes in a form that is cheap to walk: sorted by date, with numbers for the paths.
//
// It serves all snapshots of a round, because each of them walks most of the same commits: a snapshot adds the notes
// the log does not hold yet and walks its own. The numbers of the paths depend on which notes came first. No output
// does: everything is keyed and sorted by path.
type commitLog struct {
	paths   []pathInfo
	numbers map[string]int // path -> index in paths
	commits []loggedCommit
	held    map[string]bool // ids of the notes

	moves   map[string][]gitrepo.PathChange // sha -> renames as Git reports them
	renames map[string][]rename             // the moves between paths the notes know
	place   map[string]int                  // sha -> place in the walk of Git, which visits a commit before its parents
}

type pathInfo struct {
	name   string
	source bool   // a production source file
	module string // "" for none
}

type loggedCommit struct {
	note         string // id
	sha, date    string
	author, name string
	cut          bool // its note lists only the first files
	files        []fileChange
}

type fileChange struct {
	path           int
	added, deleted int
}

// rename is a deleted and an added file of one commit that Git takes for the same file.
type rename struct {
	from, to  int
	unchanged bool // the content moved as it was
}

// logKey says what a commitLog was made for. The renames come from the history of the default ref, so its head is part
// of the key.
type logKey struct {
	clone, head, since, layout string
}

func logKeyOf(ctx context.Context, rc *thinker.Run) (logKey, error) {
	head, err := rc.Git.ResolveCommit(ctx, rc.Repo.DefaultRef)
	if err != nil {
		return logKey{}, err
	}
	layout, err := canon.Hash(rc.Repo.Layout.ModuleMap(), 32)
	if err != nil {
		return logKey{}, fmt.Errorf("layout of the repository: %w", err)
	}
	return logKey{clone: rc.Git.Path(), head: head, since: rc.Repo.HistorySince, layout: layout}, nil
}

func newCommitLog(ctx context.Context, rc *thinker.Run) (*commitLog, error) {
	history, err := rc.Git.PathHistory(ctx, rc.Repo.DefaultRef, rc.Repo.HistorySince)
	if err != nil {
		return nil, err
	}
	l := &commitLog{
		numbers: make(map[string]int), held: make(map[string]bool), moves: make(map[string][]gitrepo.PathChange),
		place: make(map[string]int, len(history)),
	}
	for i, commit := range history {
		l.place[commit.SHA] = i
		for _, change := range commit.Changes {
			if change.IsRename() {
				l.moves[commit.SHA] = append(l.moves[commit.SHA], change)
			}
		}
	}
	return l, nil
}

// add reads the notes with these ids that the log does not hold yet.
func (l *commitLog) add(ctx context.Context, rc *thinker.Run, ids []string) error {
	var missing []string
	for _, id := range ids {
		if !l.held[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	raw, err := rc.Board.GetMany(ctx, missing)
	if err != nil {
		return fmt.Errorf("commit notes: %w", err)
	}
	notes, err := thinker.AllAs[kind.GitCommit](raw)
	if err != nil {
		return err
	}
	for _, n := range notes {
		files, err := changes.CommitFiles(ctx, rc, n)
		if err != nil {
			return err
		}
		p := n.Payload
		commit := loggedCommit{
			note: n.ID, sha: p.SHA, date: p.AuthorDate, author: p.AuthorKey, name: p.AuthorName, cut: p.NFiles > len(p.Files),
			files: make([]fileChange, len(files)),
		}
		for i, file := range files {
			commit.files[i] = fileChange{path: l.number(rc.Repo.Layout, file.Path), added: file.Added, deleted: file.Deleted}
		}
		l.commits = append(l.commits, commit)
		l.held[n.ID] = true
	}
	l.connect()
	return nil
}

func (l *commitLog) number(layout *config.Layout, path string) int {
	if number, known := l.numbers[path]; known {
		return number
	}
	module, _ := layout.Module(path)
	source := layout.Role(path) == config.RoleProduction && layout.Language(path) != ""
	l.numbers[path] = len(l.paths)
	l.paths = append(l.paths, pathInfo{name: path, source: source, module: module})
	return len(l.paths) - 1
}

// connect finds the renames between the known paths and puts the commits in order.
func (l *commitLog) connect() {
	l.renames = make(map[string][]rename, len(l.moves))
	for sha, moves := range l.moves {
		for _, move := range moves {
			from, knownFrom := l.numbers[move.From]
			to, knownTo := l.numbers[move.To]
			if knownFrom && knownTo {
				l.renames[sha] = append(l.renames[sha], rename{from: from, to: to, unchanged: move.Status == "R100"})
			}
		}
	}
	// two commits of the same second: the parent first, so a rename and a change of one second stay in order
	slices.SortFunc(l.commits, func(a, b loggedCommit) int {
		return cmp.Or(strings.Compare(a.date, b.date), cmp.Compare(l.place[b.sha], l.place[a.sha]), strings.Compare(a.sha, b.sha))
	})
}
