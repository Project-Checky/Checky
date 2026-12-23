package history

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// churnWalk goes over the commits of one snapshot from the newest to the oldest, so that it can follow a file back to
// its earlier paths.
type churnWalk struct {
	log       *commitLog
	window    window
	maxFiles  int             // a larger commit does not count for co-change
	ancestors map[string]bool // commits the snapshot can reach
	exists    []bool          // by path: whether it is in the snapshot
	// current maps a path at the time of a commit to the path of that file in the snapshot, or to gone.
	// What is before a rename is decided by the author date, so a change of the earlier path that is dated after the
	// rename is missed. The ancestry of the commits would tell, when a repository shows this.
	current []int

	files    map[int]*fileHistory
	names    map[string]map[string]int // author key -> names, with their commits
	modules  map[string]kind.ModuleChurn
	together [][]int  // per commit that counts for co-change: its production files
	notes    []string // commit notes in the window, the newest first
	cut      int
}

// gone marks a path in churnWalk.current that is not a file of the snapshot.
const gone = -1

// window is the time a snapshot looks back on, and the start of its last twelve months.
type window struct {
	from, to, yearAgo string
}

// fileHistory is what the commits did to one file of the snapshot, at any of its paths.
type fileHistory struct {
	kind.FileChurn

	authors     map[string]int // author key -> commits
	owners      map[string]int // the same, only for ancestors of the snapshot
	firstChange string         // among the ancestors
	earlier     []int          // paths, those with a counted commit
	earlier12M  int
}

func newChurnWalk(ctx context.Context, rc *thinker.Run, log *commitLog, w window) (*churnWalk, error) {
	tree, err := rc.Git.Tree(ctx, rc.Frame.Commit)
	if err != nil {
		return nil, err
	}
	walk := &churnWalk{
		log: log, window: w, maxFiles: rc.Repo.Limits.CochangeMaxFiles, exists: make([]bool, len(log.paths)), current: make([]int, len(log.paths)),
		files: make(map[int]*fileHistory), names: make(map[string]map[string]int), modules: make(map[string]kind.ModuleChurn),
	}
	for i := range walk.current {
		walk.current[i] = gone
	}
	for _, entry := range tree {
		if number, known := log.numbers[entry.Path]; known {
			walk.exists[number], walk.current[number] = true, number
		}
	}
	if len(log.commits) == 0 {
		return walk, nil
	}
	if walk.ancestors, err = rc.Git.Ancestors(ctx, rc.Frame.Commit, rc.Repo.HistorySince); err != nil {
		return nil, err
	}
	return walk, nil
}

// run walks the commits whose notes have these ids.
func (w *churnWalk) run(ids []string) {
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	for _, commit := range slices.Backward(w.log.commits) {
		if wanted[commit.note] {
			w.visit(commit)
		}
	}
}

func (w *churnWalk) visit(commit loggedCommit) {
	isAncestor, renamed := w.ancestors[commit.sha], w.log.renames[commit.sha]
	followed := renamed
	if !isAncestor {
		followed = nil
	}
	defer w.stepBack(followed)
	if commit.date < w.window.from || commit.date > w.window.to {
		return
	}
	w.notes = append(w.notes, commit.note)
	if commit.cut {
		w.cut++
	}
	if w.names[commit.author] == nil {
		w.names[commit.author] = make(map[string]int)
	}
	w.names[commit.author][commit.name]++

	recent := 0
	if commit.date >= w.window.yearAgo {
		recent = 1
	}
	w.count(commit, unchangedHalves(followed), isAncestor, recent)

	// a renamed file is two entries of the commit note, and one file
	if len(commit.files)-len(renamed) <= w.maxFiles {
		w.together = append(w.together, w.currentSources(commit))
	}
}

// currentSources returns the production files a commit changed at their current path, which is where co-change counts.
func (w *churnWalk) currentSources(commit loggedCommit) []int {
	var files []int
	for _, change := range commit.files {
		if w.exists[change.path] && w.log.paths[change.path].source {
			files = append(files, change.path)
		}
	}
	return files
}

// count adds one commit to the files and modules it touched.
func (w *churnWalk) count(commit loggedCommit, noChange map[int]bool, isAncestor bool, recent int) {
	var touched []string
	for _, change := range commit.files {
		number := w.current[change.path]
		if number == gone || noChange[change.path] {
			continue
		}
		file := w.files[number]
		if file == nil {
			file = &fileHistory{authors: make(map[string]int), owners: make(map[string]int)}
			file.LastChange = commit.date
			w.files[number] = file
		}
		file.Commits++
		file.Commits12M += recent
		file.Added += change.added
		file.Deleted += change.deleted
		file.authors[commit.author]++
		if number != change.path {
			if !slices.Contains(file.earlier, change.path) {
				file.earlier = append(file.earlier, change.path)
			}
			file.earlier12M += recent
		}
		if isAncestor {
			file.owners[commit.author]++
			file.firstChange = commit.date
		}
		if info := w.log.paths[number]; info.source && info.module != "" && !slices.Contains(touched, info.module) {
			touched = append(touched, info.module)
		}
	}
	for _, module := range touched {
		churn := w.modules[module]
		churn.Commits++
		churn.Commits12M += recent
		w.modules[module] = churn
	}
}

// unchangedHalves returns the paths of a commit that are no change of a file: the deleted half of a rename, which a
// file that takes the path later would count, and the added half when the content moved unchanged.
func unchangedHalves(renames []rename) map[int]bool {
	if len(renames) == 0 {
		return nil
	}
	halves := make(map[int]bool, 2*len(renames))
	for _, r := range renames {
		halves[r.from] = true
	}
	for _, r := range renames {
		delete(halves, r.to)
	}
	for _, r := range renames {
		if r.unchanged {
			halves[r.to] = true
		}
	}
	return halves
}

// stepBack goes back over the renames of one commit: before it, the file lived at the earlier path. What lived at the
// earlier path then is not the file that has the path now, also when the moved file itself is gone.
func (w *churnWalk) stepBack(renames []rename) {
	moved := make([]int, len(renames))
	for i, r := range renames {
		moved[i], w.current[r.to] = w.current[r.to], gone
	}
	for i, r := range renames {
		w.current[r.from] = moved[i]
	}
}

// churnTable returns the rows of the files and modules.
func (w *churnWalk) churnTable(who authors) kind.ChurnTable {
	table := kind.ChurnTable{Files: make(map[string]kind.FileChurn, len(w.files)), Modules: w.modules}
	for number, file := range w.files {
		row := file.FileChurn
		row.Authors = len(who.merge(file.authors))
		if len(file.earlier) > 0 {
			for _, path := range file.earlier {
				row.EarlierPaths = append(row.EarlierPaths, w.log.paths[path].name)
			}
			slices.Sort(row.EarlierPaths)
			row.Commits12MEarlier = new(file.earlier12M)
		}
		table.Files[w.log.paths[number].name] = row
	}
	return table
}

// ownership returns who changes the files, and how many authors that are.
func (w *churnWalk) ownership(who authors) (table kind.OwnershipTable, people int) {
	table.Files = make(map[string]kind.FileOwnership, len(w.files))
	all := make(map[string]bool)
	for number, file := range w.files {
		if len(file.owners) == 0 {
			continue
		}
		byAuthor, total := who.merge(file.owners), 0
		for author, commits := range byAuthor {
			all[author] = true
			total += commits
		}
		top := slices.MinFunc(slices.Collect(maps.Keys(byAuthor)), func(a, b string) int {
			return cmp.Or(cmp.Compare(byAuthor[b], byAuthor[a]), strings.Compare(who.shown[a], who.shown[b]), strings.Compare(a, b))
		})
		table.Files[w.log.paths[number].name] = kind.FileOwnership{
			Authors: len(byAuthor), TopAuthor: who.shown[top], TopAuthorKey: top, TopCommits: byAuthor[top], Commits: total,
			TopShare: textutil.Round(float64(byAuthor[top])/float64(total), 4), FirstChange: file.firstChange,
		}
	}
	return table, len(all)
}

// authors says which author keys are one person: those with the same most-used name.
type authors struct {
	shown map[string]string // key -> the most-used name
	key   map[string]string // key -> the first key with that name
}

func authorsOf(names map[string]map[string]int) authors {
	who := authors{shown: make(map[string]string, len(names)), key: make(map[string]string, len(names))}
	byName := make(map[string]string)
	for _, author := range slices.Sorted(maps.Keys(names)) {
		used := names[author]
		name := slices.MinFunc(slices.Collect(maps.Keys(used)), func(a, b string) int {
			return cmp.Or(cmp.Compare(used[b], used[a]), strings.Compare(a, b))
		})
		who.shown[author], who.key[author] = name, author
		if textutil.TrimSpace(name) == "" { // a blank name says nothing about who it is
			continue
		}
		if first, known := byName[name]; known {
			who.key[author] = first
		} else {
			byName[name] = author
		}
	}
	return who
}

// merge adds up the commits of the keys that are one person.
func (who authors) merge(commits map[string]int) map[string]int {
	merged := make(map[string]int, len(commits))
	for author, count := range commits {
		merged[who.key[author]] += count
	}
	return merged
}

// cochange returns the pairs of files with at least minShared common commits, the strongest first.
func (w *churnWalk) cochange(minShared int) []kind.CochangePair {
	type pair struct{ a, b int }
	counted := make([]int, len(w.log.paths))
	for _, files := range w.together {
		for _, file := range files {
			counted[file]++
		}
	}
	shared := make(map[pair]int)
	for _, files := range w.together {
		// a file with fewer commits than minShared is in no strong pair, and leaving it out keeps the table small
		files = slices.DeleteFunc(files, func(file int) bool { return counted[file] < minShared })
		slices.Sort(files)
		for i, a := range files {
			for _, b := range files[i+1:] {
				shared[pair{a, b}]++
			}
		}
	}
	var strong []kind.CochangePair
	for p, commits := range shared {
		if commits < minShared {
			continue
		}
		first, second := w.log.paths[p.a].name, w.log.paths[p.b].name
		strong = append(strong, kind.CochangePair{
			A: min(first, second), B: max(first, second), Shared: commits,
			Share: textutil.Round(float64(commits)/float64(min(counted[p.a], counted[p.b])), 4),
		})
	}
	slices.SortFunc(strong, func(a, b kind.CochangePair) int {
		return cmp.Or(cmp.Compare(b.Shared, a.Shared), cmp.Compare(b.Share, a.Share), comparePaths(a, b))
	})
	return strong
}

func comparePaths(a, b kind.CochangePair) int {
	return cmp.Or(strings.Compare(a.A, b.A), strings.Compare(a.B, b.B))
}
