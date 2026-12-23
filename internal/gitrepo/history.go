package gitrepo

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// ResolveCommit returns the full hash of the commit a ref names.
func (r *Repo) ResolveCommit(ctx context.Context, ref string) (string, error) {
	return r.line(ctx, "rev-parse", "--verify", ref+"^{commit}")
}

// CommitBefore returns the last commit on the first-parent line of ref before the start of a day in UTC, written
// "2026-11-28". The error is ErrNoCommit when the history starts later.
func (r *Repo) CommitBefore(ctx context.Context, day, ref string) (string, error) {
	sha, err := r.line(ctx, "rev-list", "-1", "--first-parent", "--before="+day+"T00:00:00Z", ref)
	if err != nil {
		return "", err
	}
	if sha == "" {
		return "", fmt.Errorf("%w before %s on %s", ErrNoCommit, day, ref)
	}
	return sha, nil
}

// CommitDate returns the committer date as isotime writes it.
func (r *Repo) CommitDate(ctx context.Context, commit string) (string, error) {
	out, err := r.line(ctx, "show", "-s", "--format=%ct", commit)
	if err != nil {
		return "", err
	}
	return unixTime(out)
}

func unixTime(text string) (string, error) {
	seconds, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return "", fmt.Errorf("time of a commit: %w", err)
	}
	return isotime.FromUnix(seconds), nil
}

// FirstParentHistory returns the first-parent line of a branch, oldest first.
func (r *Repo) FirstParentHistory(ctx context.Context, ref string) ([]string, error) {
	return r.lines(ctx, "rev-list", "--first-parent", "--reverse", ref, "--")
}

// IsAncestor reports whether ref can reach commit. A commit the clone does not hold is no ancestor.
func (r *Repo) IsAncestor(ctx context.Context, commit, ref string) (bool, error) {
	_, err := r.git(ctx, nil, "merge-base", "--is-ancestor", commit, ref)
	if failed(err) {
		return false, nil
	}
	return err == nil, err
}

// MergedCommits returns the commits a merge brought in, without merges and without what exclude can reach. exclude
// may be empty. A squash merge and a commit outside the clone, which the GitHub cache can name, bring in nothing.
func (r *Repo) MergedCommits(ctx context.Context, merge, exclude string) ([]string, error) {
	args := []string{"rev-list", "--no-merges", merge + "^1.." + merge + "^2"}
	if exclude != "" {
		args = append(args, "^"+exclude)
	}
	commits, err := r.lines(ctx, append(args, "--")...)
	if failed(err) {
		return nil, nil
	}
	return commits, err
}

// Ancestors returns the commits since a day, without merges, that commit can reach.
func (r *Repo) Ancestors(ctx context.Context, commit, since string) (map[string]bool, error) {
	commits, err := r.lines(ctx, "rev-list", "--no-merges", "--since="+since+"T00:00:00Z", commit)
	if err != nil {
		return nil, err
	}
	found := make(map[string]bool, len(commits))
	for _, sha := range commits {
		found[sha] = true
	}
	return found, nil
}

// Roots returns the commits without a parent in the history of commit, sorted: where the history of the clone starts.
func (r *Repo) Roots(ctx context.Context, commit string) ([]string, error) {
	roots, err := r.lines(ctx, "rev-list", "--max-parents=0", commit)
	slices.Sort(roots)
	return roots, err
}

// Commit is an entry of the log.
type Commit struct {
	SHA         string
	Parents     []string
	AuthorName  string // after the .mailmap of the ref
	AuthorEmail string
	AuthorTime  int64 // Unix seconds
	Subject     string
	Body        string
	Files       []FileStat
}

// FileStat says how many lines of a file a commit added and deleted, 0 for a binary file.
type FileStat struct {
	Path    string
	Added   int
	Deleted int
}

const (
	fieldEnd  = "\x1f"
	recordEnd = "\x1e"
)

// Log returns the commits ref can reach since a day, newest first, without merges.
func (r *Repo) Log(ctx context.Context, ref, since string) ([]Commit, error) {
	format := recordEnd + strings.Join([]string{"%H", "%P", "%aN", "%aE", "%at", "%s", "%b"}, fieldEnd) + recordEnd
	out, err := r.Output(ctx,
		"-c", "core.quotePath=false", // paths as they are in the tree, also with other characters than ASCII
		"-c", "mailmap.blob="+ref+":.mailmap",
		// a rename is a delete and an add here, so no "{old => new}" has to be read
		"log", "--no-merges", "--no-renames", "--numstat", "--format="+format,
		"--since="+since+"T00:00:00Z", ref)
	if err != nil {
		return nil, err
	}
	// recordEnd, header, recordEnd, numstat lines, recordEnd, header, ...
	chunks := strings.Split(out, recordEnd)
	var commits []Commit
	for i := 1; i+1 < len(chunks); i += 2 {
		fields := strings.Split(chunks[i], fieldEnd)
		if len(fields) < 7 {
			continue
		}
		seconds, err := strconv.ParseInt(fields[4], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("log of %s: time of commit %s: %w", ref, fields[0], err)
		}
		commits = append(commits, Commit{
			SHA: fields[0], Parents: strings.Fields(fields[1]), AuthorName: fields[2], AuthorEmail: fields[3],
			AuthorTime: seconds, Subject: fields[5], Body: textutil.TrimSpace(fields[6]),
			Files: parseNumstat(chunks[i+1]),
		})
	}
	return commits, nil
}

// parseNumstat reads "added<tab>deleted<tab>path" lines. Git puts a path with a quote, a backslash or a control
// character between quotes, and it stays so here: notes hold it that way.
func parseNumstat(text string) []FileStat {
	var files []FileStat
	for _, line := range textutil.Lines(text) {
		if fields := strings.Split(line, "\t"); len(fields) == 3 {
			files = append(files, FileStat{Path: fields[2], Added: lineCount(fields[0]), Deleted: lineCount(fields[1])})
		}
	}
	return files
}

// lineCount reads a number of lines. A binary file has "-" there.
func lineCount(text string) int {
	n, err := strconv.Atoi(text)
	if err != nil {
		return 0
	}
	return n
}

// CommitFiles returns the statistics of all files of a commit, sorted by path: the note of a large commit does not
// hold them all.
func (r *Repo) CommitFiles(ctx context.Context, commit string) ([]FileStat, error) {
	out, err := r.Output(ctx, "show", "--format=", "--no-renames", "--numstat", "-z", commit)
	if err != nil {
		return nil, err
	}
	var files []FileStat
	for record := range strings.SplitSeq(out, "\x00") {
		if record == "" {
			continue
		}
		fields := strings.SplitN(record, "\t", 3)
		if len(fields) != 3 {
			return nil, fmt.Errorf("files of commit %s: record %q", commit, record)
		}
		files = append(files, FileStat{Path: fields[2], Added: lineCount(fields[0]), Deleted: lineCount(fields[1])})
	}
	slices.SortFunc(files, func(a, b FileStat) int {
		return cmp.Or(strings.Compare(a.Path, b.Path), a.Added-b.Added, a.Deleted-b.Deleted)
	})
	return files, nil
}

// ChangedPaths returns the paths a commit changed, in the order of Git.
func (r *Repo) ChangedPaths(ctx context.Context, commit string) ([]string, error) {
	out, err := r.Output(ctx, "show", "--name-only", "--no-renames", "--format=", "-z", commit, "--")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(strings.TrimRight(out, "\x00"), "\x00"), nil
}

// CommitChanges are the paths one commit changed.
type CommitChanges struct {
	SHA     string
	Changes []PathChange
}

// PathChange is a changed path. From and To differ only for a rename.
type PathChange struct {
	Status string // the letter of Git; for a rename with the similarity: R100 is a file that moved unchanged
	From   string
	To     string
}

// IsRename reports whether the file moved.
func (c PathChange) IsRename() bool {
	return strings.HasPrefix(c.Status, "R")
}

var errCutOff = errors.New("the output of git breaks off")

// PathHistory returns the changed paths of every commit since a day, a commit before its parents.
//
// A rename is a deleted and an added file of one commit with at least half of the content in common. The similarity
// and the limit of the search are the defaults of Git, stated here so that a setting of the user cannot change the
// result.
func (r *Repo) PathHistory(ctx context.Context, ref, since string) ([]CommitChanges, error) {
	out, err := r.Output(ctx, "log", "--topo-order", "--no-merges", "--find-renames=50%", "-l1000", "--name-status",
		"-z", "--format=%x00%H", "--since="+since+"T00:00:00Z", ref)
	if err != nil {
		return nil, err
	}
	history, err := parsePathHistory(out)
	if err != nil {
		return nil, fmt.Errorf("path history of %s: %w", ref, err)
	}
	return history, nil
}

// parsePathHistory reads, per commit, an empty field, the hash, and for every change the status and one or two paths.
func parsePathHistory(out string) ([]CommitChanges, error) {
	fields := strings.Split(out, "\x00")[1:]
	next := func() (field string, ok bool) {
		if len(fields) == 0 {
			return "", false
		}
		field, fields = fields[0], fields[1:]
		return field, true
	}
	var history []CommitChanges
	for {
		sha, _ := next()
		if sha == "" {
			return history, nil
		}
		commit := CommitChanges{SHA: sha}
		for {
			status, _ := next()
			if status == "" { // the field in front of the next commit, or the end
				break
			}
			change := PathChange{Status: strings.TrimLeft(status, "\n")}
			var ok bool
			if change.From, ok = next(); !ok {
				return nil, errCutOff
			}
			change.To = change.From
			if change.IsRename() {
				if change.To, ok = next(); !ok {
					return nil, errCutOff
				}
			}
			commit.Changes = append(commit.Changes, change)
		}
		history = append(history, commit)
	}
}

// RenamedAway returns the paths of the commit older that newer holds under another name, as Git detects renames.
func (r *Repo) RenamedAway(ctx context.Context, older, newer string) (map[string]bool, error) {
	out, err := r.Output(ctx, "diff", "--name-status", "-M", "--diff-filter=R", "-z", older, newer)
	if err != nil {
		return nil, err
	}
	fields := strings.Split(out, "\x00")
	paths := map[string]bool{}
	for i := 0; i+2 < len(fields); i += 3 { // status, old path, new path
		if strings.HasPrefix(fields[i], "R") {
			paths[fields[i+1]] = true
		}
	}
	return paths, nil
}

// FirstCommitDate returns the date of the commit that added a file, following renames, or "" when none is known.
func (r *Repo) FirstCommitDate(ctx context.Context, commit, path string) (string, error) {
	times, err := r.lines(ctx, "log", "--diff-filter=A", "--follow", "--format=%ct", commit, "--", path)
	if err != nil || len(times) == 0 {
		return "", err
	}
	return unixTime(times[len(times)-1])
}
