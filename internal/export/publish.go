package export

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/Project-Checky/Checky/internal/atomicfile"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/filelock"
)

// place holds the folders of an export. The dashboard waits for a moment when the final folder is missing and the old
// one is there (waitForSwap in dashboard/src/lib/board.ts), so their names are a contract.
type place struct {
	root    string // the results, without symbolic links
	final   string
	staging string
	old     string
}

func newPlace(results, repo string) (place, error) {
	if repo == "" || repo == "." || repo == ".." || repo != filepath.Base(repo) {
		return place{}, fmt.Errorf("repo name %q is not a plain folder name", repo)
	}
	if err := os.MkdirAll(results, 0o755); err != nil {
		return place{}, err
	}
	root, err := filepath.Abs(results)
	if err == nil {
		root, err = filepath.EvalSymlinks(root)
	}
	if err != nil {
		return place{}, err
	}
	return place{
		root: root, final: filepath.Join(root, repo), staging: filepath.Join(root, "."+repo+".new"), old: filepath.Join(root, "."+repo+".old"),
	}, nil
}

// swap puts the new folder in the place of the final one.
func (p place) swap() error {
	if err := os.RemoveAll(p.old); err != nil {
		return err
	}
	if err := os.Rename(p.final, p.old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(p.staging, p.final); err != nil {
		return err
	}
	return os.RemoveAll(p.old)
}

// index lists the repositories with an export.
type index struct {
	Repos []indexEntry `json:"repos"`
}

type indexEntry struct {
	Name        string  `json:"name"`
	DisplayName string  `json:"display_name"`
	GitHub      *string `json:"github"`
}

// updateIndex puts a repository into the index. Two repositories may be exported at the same time.
func updateIndex(ctx context.Context, root string, repo *config.Repo) (err error) {
	lock, err := filelock.Acquire(ctx, filepath.Join(root, ".index.lock"), nil)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Release()) }()

	path := filepath.Join(root, "index.json")
	var list index
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	default:
		if err := json.Unmarshal(data, &list); err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
	}
	list.Repos = slices.DeleteFunc(list.Repos, func(e indexEntry) bool { return e.Name == repo.Name })
	list.Repos = append(list.Repos, indexEntry{Name: repo.Name, DisplayName: repo.DisplayName, GitHub: orNull(repo.GitHub)})
	slices.SortFunc(list.Repos, func(a, b indexEntry) int { return cmp.Compare(a.Name, b.Name) })
	if data, err = indented(list); err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o644)
}
