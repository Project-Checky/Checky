package gitrepo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// author is the environment of the commits the tests make: always the same hashes, and nothing of the user.
func author(day string) []string {
	return append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_AUTHOR_NAME=Ann", "GIT_AUTHOR_EMAIL=ann@example.org", "GIT_AUTHOR_DATE="+day+"T10:00:00Z",
		"GIT_COMMITTER_NAME=Ann", "GIT_COMMITTER_EMAIL=ann@example.org", "GIT_COMMITTER_DATE="+day+"T10:00:00Z")
}

func git(t *testing.T, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// testRepo is a new repository whose commits stand on the given days.
type testRepo struct {
	t    *testing.T
	path string
}

func newTestRepo(t *testing.T) testRepo {
	t.Helper()
	path := filepath.Join(t.TempDir(), "repo")
	git(t, author("2026-01-01"), "init", "-q", "-b", "main", path)
	return testRepo{t, path}
}

func (r testRepo) commit(day, message string, files map[string]string) string {
	r.t.Helper()
	for name, text := range files {
		path := filepath.Join(r.path, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			r.t.Fatal(err)
		}
	}
	git(r.t, author(day), "-C", r.path, "add", "-A")
	git(r.t, author(day), "-C", r.path, "commit", "-q", "--allow-empty", "-m", message)
	return git(r.t, author(day), "-C", r.path, "rev-parse", "HEAD")
}

func (r testRepo) remove(name string) {
	r.t.Helper()
	if err := os.Remove(filepath.Join(r.path, name)); err != nil {
		r.t.Fatal(err)
	}
}

func open(t *testing.T, path string) *Repo {
	t.Helper()
	repo, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := repo.Close(); err != nil {
			t.Error(err)
		}
	})
	return repo
}

func shop(t *testing.T) *Repo {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shop")
	git(t, author("2026-01-01"), "clone", "-q", "-b", "main", "../../testdata/shop/repo.bundle", path)
	return open(t, path)
}

func check(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\ngot  %+v\nwant %+v", what, got, want)
	}
}

func TestHistoryOfTheShop(t *testing.T) {
	repo, ctx := shop(t), t.Context()
	t0, err := repo.CommitBefore(ctx, "2025-03-01", "main")
	if err != nil {
		t.Fatal(err)
	}
	if date, err := repo.CommitDate(ctx, t0); err != nil || date != "2025-02-10T10:00:00Z" {
		t.Errorf("date of t0: %s, %v", date, err)
	}
	if _, err := repo.CommitBefore(ctx, "2001-01-01", "main"); !errors.Is(err, ErrNoCommit) {
		t.Errorf("before the first commit: %v", err)
	}
	log, err := repo.Log(ctx, "main", "2024-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != 21 || len(log[0].Files) == 0 {
		t.Errorf("%d commits, the first with %d files", len(log), len(log[0].Files))
	}
	if !slices.ContainsFunc(log, func(c Commit) bool { return strings.Contains(c.Body, "Co-authored-by: Claude") }) {
		t.Error("no trailer in the bodies")
	}
	if date, err := repo.FirstCommitDate(ctx, "main", "docs/adr/0001-modules-talk-through-api.md"); err != nil || date != "2024-06-03T09:00:00Z" {
		t.Errorf("first commit of a decision: %q, %v", date, err)
	}
	if date, err := repo.FirstCommitDate(ctx, "main", "no/such/file"); err != nil || date != "" {
		t.Errorf("first commit of nothing: %q, %v", date, err)
	}
	ancestors, err := repo.Ancestors(ctx, t0, "2024-01-01")
	if err != nil {
		t.Fatal(err)
	}
	if !ancestors[t0] || ancestors[log[0].SHA] {
		t.Error("ancestors of t0")
	}
	if _, err := repo.Log(ctx, "no-such-ref", "2024-01-01"); err == nil {
		t.Error("the log of an unknown ref is no error")
	}
}

func TestLogReadsUnusualNames(t *testing.T) {
	source := newTestRepo(t)
	source.commit("2026-01-01", "Start", map[string]string{
		".mailmap":     "Ann Lee <ann@example.org>\n",
		"größe/a b.ts": "1\n2\n", `q"q.ts`: "1\n", "binary": "\x00\x01",
	})
	source.commit("2026-01-02", "Second\u2028line\n\nbody\x1fmore\n\nSigned-off-by: A\n", map[string]string{"größe/a b.ts": "1\n"})
	repo := open(t, source.path)
	log, err := repo.Log(t.Context(), "main", "2025-01-01")
	if err != nil {
		t.Fatal(err)
	}
	check(t, "files", log[1].Files, []FileStat{{".mailmap", 1, 0}, {"binary", 0, 0}, {"größe/a b.ts", 2, 0}, {`"q\"q.ts"`, 1, 0}})
	check(t, "second files", log[0].Files, []FileStat{{"größe/a b.ts", 0, 1}})
	check(t, "author", log[0].AuthorName+" "+log[0].AuthorEmail, "Ann Lee ann@example.org")
	check(t, "subject", log[0].Subject, "Second\u2028line")
	check(t, "body", log[0].Body, "body")
	check(t, "parents", log[0].Parents, []string{log[1].SHA})

	files, err := repo.CommitFiles(t.Context(), log[1].SHA)
	if err != nil {
		t.Fatal(err)
	}
	check(t, "commit files", files, []FileStat{{".mailmap", 1, 0}, {"binary", 0, 0}, {"größe/a b.ts", 2, 0}, {`q"q.ts`, 1, 0}})
	paths, err := repo.ChangedPaths(t.Context(), log[1].SHA)
	if err != nil {
		t.Fatal(err)
	}
	check(t, "changed paths", paths, []string{".mailmap", "binary", "größe/a b.ts", `q"q.ts`})
}

func TestTreeAndFiles(t *testing.T) {
	source := newTestRepo(t)
	if err := os.Symlink("b.txt", filepath.Join(source.path, "link")); err != nil {
		t.Fatal(err)
	}
	head := source.commit("2026-01-01", "Start", map[string]string{"b.txt": "bb\n", "a/z.txt": "z", "a b/c d.txt": "\xffx", "empty": ""})
	repo, ctx := open(t, source.path), t.Context()
	tree, err := repo.Tree(ctx, head)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range tree {
		names = append(names, entry.Path)
		data, err := repo.Blob(ctx, entry.Blob)
		if err != nil || int64(len(data)) != entry.Size {
			t.Errorf("%s: %d bytes of %d, %v", entry.Path, len(data), entry.Size, err)
		}
	}
	check(t, "names", names, []string{"a b/c d.txt", "a/z.txt", "b.txt", "empty"})

	if text, err := repo.FileText(ctx, head, "a b/c d.txt"); err != nil || text != "\ufffdx" {
		t.Errorf("text %q, %v", text, err)
	}
	for _, missing := range []string{"nothing", "a b/no such file", "a b/x 12", "line\nfeed"} {
		if _, err := repo.File(ctx, head, missing); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", missing, err)
		}
		if found, err := repo.Exists(ctx, head, missing); err != nil || found {
			t.Errorf("%q exists: %v, %v", missing, found, err)
		}
	}
	if found, err := repo.Exists(ctx, head, "b.txt"); err != nil || !found { // the reader is still in step
		t.Errorf("b.txt exists: %v, %v", found, err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	if text, err := repo.FileText(ctx, head, "b.txt"); err != nil || text != "bb\n" {
		t.Errorf("after Close: %q, %v", text, err)
	}
}

func TestReadersWorkAtTheSameTime(t *testing.T) {
	repo, ctx := shop(t), t.Context()
	head, err := repo.ResolveCommit(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			reader := repo.NewBlobReader()
			tree, err := repo.Tree(ctx, head)
			if err != nil {
				t.Error(err)
			}
			for _, entry := range tree {
				own, err := reader.Read(ctx, entry.Blob)
				if err != nil {
					t.Error(err)
				}
				if shared, err := repo.Blob(ctx, entry.Blob); err != nil || !slices.Equal(own, shared) {
					t.Errorf("%s differs: %v", entry.Path, err)
				}
			}
			if err := reader.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestACanceledContextEndsACall(t *testing.T) {
	repo := shop(t)
	ctx, cancel := context.WithCancelCause(t.Context())
	stopped := errors.New("stopped by the user")
	cancel(stopped)
	if _, err := repo.Log(ctx, "main", "2024-01-01"); !errors.Is(err, stopped) {
		t.Errorf("log: %v", err)
	}
	if _, err := repo.File(ctx, "main", "README.md"); !errors.Is(err, stopped) {
		t.Errorf("file: %v", err)
	}
	if _, err := repo.IsAncestor(ctx, "main", "main"); !errors.Is(err, stopped) {
		t.Errorf("ancestor: %v", err)
	}
	if _, err := repo.MergedCommits(ctx, "main", ""); !errors.Is(err, stopped) {
		t.Errorf("merged: %v", err)
	}
}

func TestAFolderWithoutARepository(t *testing.T) {
	folder := t.TempDir()
	if _, err := Open(folder); !errors.Is(err, ErrNotRepository) || err.Error() != "not a Git repository: "+folder {
		t.Errorf("open: %v", err)
	}
	repo := New(folder) // no error yet
	if _, err := repo.ResolveCommit(t.Context(), "HEAD"); !errors.Is(err, ErrNotRepository) {
		t.Errorf("first call: %v", err)
	}
	if _, err := repo.Blob(t.Context(), "abc"); !errors.Is(err, ErrNotRepository) {
		t.Errorf("first read: %v", err)
	}
}

func TestMerges(t *testing.T) {
	source := newTestRepo(t)
	env := author("2026-01-03")
	first := source.commit("2026-01-01", "Start", map[string]string{"a": "1"})
	git(t, env, "-C", source.path, "checkout", "-q", "-b", "side")
	side := source.commit("2026-01-02", "Side", map[string]string{"b": "1"})
	git(t, env, "-C", source.path, "checkout", "-q", "main")
	git(t, env, "-C", source.path, "merge", "-q", "--no-ff", "-m", "Merge", "side")
	merge := git(t, env, "-C", source.path, "rev-parse", "HEAD")
	repo, ctx := open(t, source.path), t.Context()

	line, err := repo.FirstParentHistory(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	check(t, "first parents", line, []string{first, merge})
	for _, test := range []struct {
		name, merge, exclude string
		want                 []string
	}{
		{"all", merge, "", []string{side}},
		{"excluded", merge, side, nil},
		{"no merge", side, "", nil},
		{"unknown commit", strings.Repeat("0", 40), "", nil},
	} {
		got, err := repo.MergedCommits(ctx, test.merge, test.exclude)
		if err != nil || !slices.Equal(got, test.want) {
			t.Errorf("%s: %v, %v, want %v", test.name, got, err, test.want)
		}
	}
	for _, test := range []struct {
		commit, ref string
		want        bool
	}{{side, "main", true}, {merge, side, false}, {strings.Repeat("0", 40), "main", false}} {
		if got, err := repo.IsAncestor(ctx, test.commit, test.ref); err != nil || got != test.want {
			t.Errorf("%s is an ancestor of %s: %v, %v", test.commit, test.ref, got, err)
		}
	}
}

func TestPathHistoryFindsRenames(t *testing.T) {
	source := newTestRepo(t)
	first := source.commit("2026-01-01", "Start", map[string]string{"a b.txt": "1\n2\n3\n4\n", "keep": "k", "gone": "g"})
	source.remove("a b.txt")
	source.remove("gone")
	second := source.commit("2026-01-02", "Move", map[string]string{"dir/ü.txt": "1\n2\n3\n4\n", "keep": "kk"})
	third := source.commit("2026-01-03", "Empty", nil)
	repo, ctx := open(t, source.path), t.Context()
	history, err := repo.PathHistory(ctx, "main", "2025-01-01")
	if err != nil {
		t.Fatal(err)
	}
	check(t, "history", history, []CommitChanges{
		{SHA: third},
		{SHA: second, Changes: []PathChange{{"R100", "a b.txt", "dir/ü.txt"}, {"D", "gone", "gone"}, {"M", "keep", "keep"}}},
		{SHA: first, Changes: []PathChange{{"A", "a b.txt", "a b.txt"}, {"A", "gone", "gone"}, {"A", "keep", "keep"}}},
	})
	away, err := repo.RenamedAway(ctx, first, third)
	if err != nil {
		t.Fatal(err)
	}
	check(t, "renamed away", away, map[string]bool{"a b.txt": true})
	if nothing, err := repo.PathHistory(ctx, "main", "2027-01-01"); err != nil || nothing != nil {
		t.Errorf("no commits: %v, %v", nothing, err)
	}
}

func TestFetchAndClone(t *testing.T) {
	source := newTestRepo(t)
	source.commit("2026-01-01", "Start", nil)
	path := filepath.Join(t.TempDir(), "clone")
	if err := Clone(t.Context(), "file://"+source.path, path); err != nil {
		t.Fatal(err)
	}
	second := source.commit("2026-01-02", "Second", nil)
	repo := open(t, path)
	if err := repo.Fetch(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, err := repo.ResolveCommit(t.Context(), "origin/main"); err != nil || got != second {
		t.Errorf("origin/main is %s, %v, want %s", got, err, second)
	}
	if err := Clone(t.Context(), "file://"+source.path+"-missing", path+"2"); !failed(err) {
		t.Errorf("clone of nothing: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Errorf("beside the clone: %v, %v", entries, err)
	}
}

// A git in PATH that never gets done writes what a real one has at that moment.
func TestAStoppedCloneLeavesNothing(t *testing.T) {
	folder, tools := t.TempDir(), t.TempDir()
	const slow = "#!/bin/sh\nfor target; do :; done\nmkdir -p \"$target/.git\"\n: > \"$STARTED\"\nexec sleep 60\n"
	if err := os.WriteFile(filepath.Join(tools, "git"), []byte(slow), 0o700); err != nil { //nolint:gosec // it has to run
		t.Fatal(err)
	}
	started := filepath.Join(tools, "started")
	t.Setenv("PATH", tools+":"+os.Getenv("PATH"))
	t.Setenv("STARTED", started)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(started); err == nil {
				stop()
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	if err := Clone(ctx, "file:///nowhere", filepath.Join(folder, "clone")); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if entries, err := os.ReadDir(folder); err != nil || len(entries) != 0 {
		t.Errorf("left are %v, %v", entries, err)
	}
}

func TestAPathIsNoPattern(t *testing.T) {
	source := newTestRepo(t)
	source.commit("2026-01-01", "Start", map[string]string{":(foo)/a.md": "a", "b*.md": "b"})
	source.commit("2026-01-02", "Another file", map[string]string{"bc.md": "c"})
	repo := open(t, source.path)
	for _, path := range []string{":(foo)/a.md", "b*.md"} {
		if date, err := repo.FirstCommitDate(t.Context(), "HEAD", path); err != nil || date != "2026-01-01T10:00:00Z" {
			t.Errorf("%s: %q, %v", path, date, err)
		}
	}
}

func TestALargeBlobIsNotRead(t *testing.T) {
	source := newTestRepo(t)
	source.commit("2026-01-01", "Start", map[string]string{"large": strings.Repeat("x", 100_000), "small": "s"})
	repo := open(t, source.path)
	repo.blobs.limit = 99_999
	if _, err := repo.File(t.Context(), "HEAD", "large"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("got %v", err)
	}
	if found, err := repo.Exists(t.Context(), "HEAD", "large"); err != nil || !found {
		t.Errorf("exists: %t, %v", found, err)
	}
	if text, err := repo.FileText(t.Context(), "HEAD", "small"); err != nil || text != "s" { // the process is still in step
		t.Errorf("the next one: %q, %v", text, err)
	}
}

func TestText(t *testing.T) {
	for in, want := range map[string]string{
		"größe": "größe", "a\xff\xfe\xe2\x82b": "a\ufffd\ufffd\ufffdb", "\xf0\x9f\x9b": "\ufffd", "\xed\xa0\x80": "\ufffd\ufffd\ufffd",
		"\xe2\x28\xa1": "\ufffd(\ufffd", "\xc3": "\ufffd", "\ufffd\xc0": "\ufffd\ufffd", "": "",
	} {
		if got := Text([]byte(in)); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
