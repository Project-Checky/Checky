// Package gitrepo reads a Git clone without a checkout: file trees, blobs, the commit log and blame.
package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

var (
	// ErrNotRepository says that the folder is no Git clone.
	ErrNotRepository = errors.New("not a Git repository")
	// ErrNotFound says that the clone does not hold the blob or the path asked for.
	ErrNotFound = errors.New("not in the repository")
	// ErrTooLarge says that a blob is larger than maxBlob.
	ErrTooLarge = errors.New("too large to be read")
	// ErrNoCommit says that the history does not reach back to the day asked for.
	ErrNoCommit = errors.New("no commit")
)

// timeout ends a Git call that hangs. A log over the whole history of a large repository takes minutes.
const (
	timeout      = 30 * time.Minute
	cloneTimeout = time.Hour
)

// Repo is a clone. It is safe for concurrent use. Close it to end the process that reads blobs.
type Repo struct {
	path  string
	blobs *BlobReader

	mu    sync.Mutex
	trees map[string][]TreeEntry // by full commit hash: a ref can move, a hash cannot
}

// Open returns the clone at path.
func Open(path string) (*Repo, error) {
	repo := New(path)
	if err := repo.check(); err != nil {
		return nil, err
	}
	return repo, nil
}

// New is Open without the check, which every Git call then makes: a question that is answered from recorded
// snapshots needs no clone, as on the public dashboard (docs/adr/0227).
func New(path string) *Repo {
	repo := &Repo{path: path, trees: map[string][]TreeEntry{}}
	repo.blobs = repo.NewBlobReader()
	return repo
}

// Clone makes a clone of the repository at url without a word on the terminal. It works in a folder beside path and
// moves the clone when it is complete: whoever finds a folder at path takes it for a clone and never makes it again.
func Clone(ctx context.Context, url, path string) (err error) {
	folder, err := os.MkdirTemp(filepath.Dir(path), "."+filepath.Base(path)+"-")
	if err != nil {
		return fmt.Errorf("clone %s: %w", url, err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(folder)) }()
	unfinished := filepath.Join(folder, "clone") // one level down, because the folder itself is only for its owner
	if _, err := run(ctx, cloneTimeout, nil, "clone", "--quiet", url, unfinished); err != nil {
		return err
	}
	if err := os.Rename(unfinished, path); err != nil {
		return fmt.Errorf("clone %s: %w", url, err)
	}
	return nil
}

// Path returns the folder of the clone.
func (r *Repo) Path() string {
	return r.path
}

// Close ends the process that reads blobs. The next read starts another.
func (r *Repo) Close() error {
	return r.blobs.Close()
}

func (r *Repo) check() error {
	for _, name := range []string{".git", "HEAD"} { // HEAD: a bare clone
		if _, err := os.Stat(filepath.Join(r.path, name)); err == nil {
			return nil
		}
	}
	return fmt.Errorf("%w: %s", ErrNotRepository, r.path)
}

// Output runs a Git command in the clone and returns what it prints. A command that fails gives an error that wraps
// *exec.ExitError.
func (r *Repo) Output(ctx context.Context, args ...string) (string, error) {
	out, err := r.git(ctx, nil, args...)
	return Text(out), err
}

func (r *Repo) git(ctx context.Context, env []string, args ...string) ([]byte, error) {
	if err := r.check(); err != nil {
		return nil, err
	}
	return run(ctx, timeout, env, append([]string{"-C", r.path}, args...)...)
}

// run runs git until ctx or the time limit ends and returns its output. env is added to the environment.
func run(ctx context.Context, limit time.Duration, env []string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, limit, fmt.Errorf("git ran longer than %s", limit))
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	// a path comes from the analysed repository, and ":(" at its start would be read as a pattern
	cmd.Env = append(append(os.Environ(), "GIT_LITERAL_PATHSPECS=1"), env...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) } // git then removes its lock files
	cmd.WaitDelay = 10 * time.Second                                         // then it is killed, and a helper cannot hold the pipes open
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.Bytes(), nil
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), context.Cause(ctx))
	}
	return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, bytes.TrimSpace(stderr.Bytes()))
}

// failed reports whether Git itself refused a call, not the context or the system.
func failed(err error) bool {
	_, ok := errors.AsType[*exec.ExitError](err)
	return ok
}

// Text decodes bytes that should be UTF-8. Every broken sequence becomes one U+FFFD, however many bytes it has.
func Text(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	var out strings.Builder
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r == utf8.RuneError && size == 1 {
			size = brokenLength(data)
		}
		out.WriteRune(r)
		data = data[size:]
	}
	return out.String()
}

// brokenLength returns how many bytes at the start of data begin a character that then breaks off: at least one.
func brokenLength(data []byte) int {
	n := 1
	for n < min(len(data), utf8.UTFMax) && !utf8.FullRune(data[:n]) {
		if data[n]&0xC0 != 0x80 { // the next byte does not continue a character
			break
		}
		n++
	}
	if n > 1 && utf8.FullRune(data[:n]) { // the last byte is what made the sequence impossible
		n--
	}
	return n
}

// Fetch updates the remote-tracking refs of the clone. Nothing is checked out.
func (r *Repo) Fetch(ctx context.Context) error {
	_, err := r.git(ctx, nil, "fetch", "--quiet", "--prune")
	return err
}

// lines runs a command that prints one hash per line.
func (r *Repo) lines(ctx context.Context, args ...string) ([]string, error) {
	out, err := r.Output(ctx, args...)
	return strings.Fields(out), err
}

// line runs a command that prints one line.
func (r *Repo) line(ctx context.Context, args ...string) (string, error) {
	out, err := r.Output(ctx, args...)
	return strings.TrimSpace(out), err
}

// TreeEntry is a file of a commit.
type TreeEntry struct {
	Path string
	Blob string
	Size int64
}

// Tree returns the files of a commit, sorted by path, without symbolic links and submodules. Do not change the
// slice: the tree of a full hash is kept, because several thinkers ask for it.
func (r *Repo) Tree(ctx context.Context, commit string) ([]TreeEntry, error) {
	r.mu.Lock()
	entries, found := r.trees[commit]
	r.mu.Unlock()
	if found {
		return entries, nil
	}
	out, err := r.git(ctx, nil, "ls-tree", "-r", "-l", "-z", commit)
	if err != nil {
		return nil, err
	}
	entries, err = parseTree(out)
	if err != nil {
		return nil, fmt.Errorf("tree of %s: %w", commit, err)
	}
	if isFullHash(commit) {
		r.mu.Lock()
		r.trees[commit] = entries
		r.mu.Unlock()
	}
	return entries, nil
}

func isFullHash(name string) bool {
	return len(name) == 40 && strings.Trim(name, "0123456789abcdef") == ""
}

func parseTree(out []byte) ([]TreeEntry, error) {
	var entries []TreeEntry
	for record := range bytes.SplitSeq(out, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		var mode, kind, blob, size string
		meta, path, _ := bytes.Cut(record, []byte{'\t'})
		if _, err := fmt.Sscan(string(meta), &mode, &kind, &blob, &size); err != nil {
			return nil, fmt.Errorf("record %q: %w", record, err)
		}
		if kind != "blob" || mode == "120000" {
			continue
		}
		length, err := parseSize(size)
		if err != nil {
			return nil, err
		}
		entries = append(entries, TreeEntry{Path: Text(path), Blob: blob, Size: length})
	}
	slices.SortStableFunc(entries, func(a, b TreeEntry) int { return strings.Compare(a.Path, b.Path) })
	return entries, nil
}
