package gitrepo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const body = "one\ntwo\nthree\nfour\nfive\nsix\n"

func TestBlameFollowsAFileWhoseEarlierPathHoldsAQuote(t *testing.T) {
	source := newTestRepo(t)
	oldPath, newPath := `old dir/A "q" ü.txt`, "new.txt"
	first := source.commit("2026-01-01", "Start", map[string]string{oldPath: body})
	source.remove(oldPath)
	second := source.commit("2026-01-02", "Move", map[string]string{newPath: strings.Replace(body, "two", "2", 1)})
	repo, ctx := open(t, source.path), t.Context()

	lines, err := repo.Blame(ctx, "main", newPath, []int{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	check(t, "lines", lines[1], BlameLine{SHA: first, AuthorTime: 1767261600, Path: oldPath, Line: 1})
	if lines[2].Previous == nil {
		t.Fatal("no previous version")
	}
	check(t, "previous", *lines[2].Previous, FileVersion{first, oldPath})
	check(t, "commit", lines[2].SHA, second)

	since, err := repo.BlameSince(ctx, first, "main", newPath, []int{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	check(t, "since", since, map[int]string{2: second})
}

func TestBlameSaysWhereTheHistoryIsCut(t *testing.T) {
	source := newTestRepo(t)
	root := source.commit("2026-01-01", "Start", map[string]string{"a": body})
	second := source.commit("2026-01-02", "Second", map[string]string{"b": "b\n"})
	source.commit("2026-01-03", "Third", map[string]string{"b": "c\n"})
	shallow := filepath.Join(t.TempDir(), "shallow")
	git(t, author("2026-01-01"), "clone", "-q", "--depth", "2", "file://"+source.path, shallow)
	ctx := t.Context()

	cut := open(t, shallow)
	lines, err := cut.Blame(ctx, "HEAD", "a", []int{2})
	if err != nil {
		t.Fatal(err)
	}
	if line := lines[2]; !line.Boundary || line.SHA != second || line.Previous != nil {
		t.Errorf("in the shallow clone: %+v", line)
	}
	roots, err := cut.Roots(ctx, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	check(t, "roots", roots, []string{second})

	// the first commit of a complete history is no cut: the line is as old as Git says
	lines, err = open(t, source.path).Blame(ctx, root, "a", []int{1})
	if err != nil {
		t.Fatal(err)
	}
	check(t, "in the full clone", lines[1], BlameLine{SHA: root, AuthorTime: 1767261600, Path: "a", Line: 1})
}

func TestBlameDoesNotFollowTheConfigurationOfTheUser(t *testing.T) {
	source := newTestRepo(t)
	first := source.commit("2026-01-01", "Start", map[string]string{"a": body})
	config := filepath.Join(t.TempDir(), "gitconfig")
	// a file the clone does not have: with it git blame ends with "could not open object name list"
	if err := os.WriteFile(config, []byte("[blame]\n\tignoreRevsFile = .git-blame-ignore-revs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	lines, err := open(t, source.path).Blame(t.Context(), "HEAD", "a", []int{2})
	if err != nil {
		t.Fatal(err)
	}
	check(t, "commit", lines[2].SHA, first)
}
