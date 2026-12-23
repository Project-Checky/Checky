package feeds

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const (
	maxItemBody     = 4000
	maxItemBodyRest = 61536 // what the cache holds after the limit
	maxTitle        = 100   // in a summary
)

// itemFile is a file of the cache with pull requests or issues.
type itemFile struct {
	name, kind string
	subject    string // the type of the subject
	label      string // how a summary names the item
	page       string // the folder of its page on GitHub
}

var itemFiles = []itemFile{
	{"pulls.jsonl", "github.pull_request", "pr", "Pull request", "pull"},
	{"issues.jsonl", "github.issue", "issue", "Issue", "issues"},
}

// feedGithub writes the pull requests and issues from the cache that "checky fetch" fills.
type feedGithub struct{}

func (feedGithub) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "feed.github", Version: "1.2.0", Type: thinker.Feeder, Level: 0, Stage: 1, Frame: note.RepoFrame,
		Sources:  []string{"GitHub cache"},
		Produces: []string{"github.pull_request", "github.issue"},
	}
}

func itemFileNames() []string {
	names := make([]string, 0, len(itemFiles))
	for _, file := range itemFiles {
		names = append(names, file.name)
	}
	return names
}

func (feedGithub) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	return config.HashFiles(inFolder(rc.Repo.GitHubCache, itemFileNames()...)...)
}

func (feedGithub) Run(ctx context.Context, rc *thinker.Run) error {
	folder := rc.Repo.GitHubCache
	if !anyExists(folder, itemFileNames()...) {
		rc.Logf("no pulls.jsonl or issues.jsonl in %s, run `checky fetch %s`; nothing to feed", folder, rc.Repo.Name)
		return nil
	}
	for _, file := range itemFiles {
		rows, err := readNumbered(filepath.Join(folder, file.name))
		if err != nil {
			return err
		}
		for _, row := range rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			item, err := kind.Decode[kind.GithubItem](row.text)
			if err != nil {
				refuse(rc, file.kind, fmt.Sprintf("%s %d: %v", file.subject, row.number, err))
				continue
			}
			if item.CreatedAt == "" {
				refuse(rc, file.kind, fmt.Sprintf("%s %d has no created_at", file.subject, row.number))
				continue
			}
			if _, err := rc.Emit(file.note(item, rc.Repo.URL())); err != nil {
				return err
			}
		}
	}
	rc.Logf("%d notes from %s", len(rc.Output().Notes), folder)
	return nil
}

func (f itemFile) note(item kind.GithubItem, repoURL string) note.Draft {
	number := strconv.Itoa(item.Number)
	item.Body = textutil.Truncate(item.Body, maxItemBody)
	item.BodyRest = textutil.Truncate(item.BodyRest, maxItemBodyRest)
	item.URL = cmp.Or(item.URL, repoURL+"/"+f.page+"/"+number)
	draft := note.Draft{
		Kind: f.kind, Summary: f.summary(item), Payload: item, ValidFrom: item.CreatedAt,
		Subjects: []note.Subject{note.About(f.subject, number)}, Locator: &note.Locator{URL: &item.URL},
	}
	if item.Author != "" {
		draft.Subjects = append(draft.Subjects, note.About("person", item.Author))
	}
	return draft
}

func (f itemFile) summary(item kind.GithubItem) string {
	by := ""
	if item.Author != "" {
		by = " by " + item.Author
	}
	end, at := "opened", item.CreatedAt
	if item.MergedAt != nil && *item.MergedAt != "" {
		end, at = "merged", *item.MergedAt
	} else if item.ClosedAt != nil && *item.ClosedAt != "" {
		end, at = "closed", *item.ClosedAt
	}
	return fmt.Sprintf("%s #%d ", f.label, item.Number) + `"` + textutil.Short(item.Title, maxTitle) + `"` +
		fmt.Sprintf("%s, %s on %s.", by, end, textutil.Truncate(at, 10))
}
