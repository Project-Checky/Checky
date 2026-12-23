package gitrepo

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// BlameLine says where a line of a file comes from.
type BlameLine struct {
	SHA        string
	AuthorTime int64  // Unix seconds
	Path       string // the file in that commit
	Line       int    // the line in that commit
	// Previous is the file before that commit, nil when the commit has no earlier version of it.
	Previous *FileVersion
	// Boundary says that the history of the clone is cut at that commit, so the line may be older.
	Boundary bool
}

// FileVersion is a file at a commit.
type FileVersion struct {
	Commit string
	Path   string
}

// Blame returns the commit that last changed each of the lines, counted from 1, of a file at a commit. Renames of the
// file are followed.
func (r *Repo) Blame(ctx context.Context, commit, path string, lines []int) (map[int]BlameLine, error) {
	found, err := r.blame(ctx, commit, path, lines)
	if err != nil {
		return nil, err
	}
	for number, line := range found {
		if !line.Boundary {
			continue
		}
		// Git says this of the first commit it sees. The history is cut there only when the commit names a parent
		// the clone does not hold, as in a shallow clone.
		if line.Boundary, err = r.namesParent(ctx, line.SHA); err != nil {
			return nil, err
		}
		found[number] = line
	}
	return found, nil
}

// BlameSince returns the commit that last changed each of the lines of a file at newer, among the commits that older
// cannot reach. A line that was last changed before has no entry.
func (r *Repo) BlameSince(ctx context.Context, older, newer, path string, lines []int) (map[int]string, error) {
	found, err := r.blame(ctx, older+".."+newer, path, lines)
	if err != nil {
		return nil, err
	}
	commits := make(map[int]string, len(found))
	for number, line := range found {
		if !line.Boundary {
			commits[number] = line.SHA
		}
	}
	return commits, nil
}

func (r *Repo) blame(ctx context.Context, revisions, path string, lines []int) (map[int]BlameLine, error) {
	args := []string{"-c", "core.quotePath=false", "blame", "--line-porcelain"}
	for _, line := range lines {
		args = append(args, fmt.Sprintf("-L%d,%d", line, line))
	}
	// A blame.ignoreRevsFile of the user would give other answers on other machines, and makes blame fail in a clone
	// without that file. No option takes a configured file back, so the call does not read that configuration at all.
	out, err := r.git(ctx, []string{"GIT_CONFIG_GLOBAL=" + os.DevNull}, append(args, revisions, "--", path)...)
	if err != nil {
		return nil, err
	}
	found, err := parseBlame(Text(out))
	if err != nil {
		return nil, fmt.Errorf("blame of %s at %s: %w", path, revisions, err)
	}
	return found, nil
}

// parseBlame reads, per line, a row with the commit and the line numbers, rows with a key and a value, and the line
// itself behind a tab. Names and mail addresses are read past.
func parseBlame(out string) (map[int]BlameLine, error) {
	found := map[int]BlameLine{}
	var entry BlameLine
	final := 0                                     // 0: the next row starts an entry
	for row := range strings.SplitSeq(out, "\n") { // a subject may hold other line separators
		if row == "" {
			continue
		}
		if final == 0 {
			var err error
			if entry, final, err = parseBlameStart(row); err != nil {
				return nil, err
			}
			continue
		}
		if row[0] == '\t' {
			found[final] = entry
			final = 0
			continue
		}
		key, value, _ := strings.Cut(row, " ")
		switch key {
		case "author-time":
			seconds, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("row %q: %w", row, err)
			}
			entry.AuthorTime = seconds
		case "filename":
			entry.Path = unquote(value)
		case "previous":
			commit, path, _ := strings.Cut(value, " ")
			entry.Previous = &FileVersion{Commit: commit, Path: unquote(path)}
		case "boundary":
			entry.Boundary = true
		}
	}
	return found, nil
}

func parseBlameStart(row string) (entry BlameLine, final int, err error) {
	fields := strings.Fields(row)
	if len(fields) < 3 {
		return entry, 0, fmt.Errorf("row %q does not start a line", row)
	}
	entry.SHA = fields[0]
	if entry.Line, err = strconv.Atoi(fields[1]); err != nil {
		return entry, 0, fmt.Errorf("row %q: %w", row, err)
	}
	if final, err = strconv.Atoi(fields[2]); err != nil {
		return entry, 0, fmt.Errorf("row %q: %w", row, err)
	}
	return entry, final, nil
}

// unquote reads a path as Git prints it. One with a double quote, a backslash or a control character stands between
// double quotes with these escaped, also when core.quotePath is off.
func unquote(path string) string {
	if !strings.HasPrefix(path, `"`) {
		return path
	}
	plain, err := strconv.Unquote(path) // Git uses the escapes of C, which are those of Go
	if err != nil {
		return path
	}
	return Text([]byte(plain))
}
