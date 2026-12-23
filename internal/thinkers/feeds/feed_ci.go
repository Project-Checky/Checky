package feeds

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/jsonl"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const (
	runsFile        = "runs.jsonl"
	releasesFile    = "releases.jsonl"
	deploymentsFile = "deployments.jsonl"
)

// feedCI writes the CI runs, releases and deployments from the cache that "checky fetch" fills.
//
// A release is a tag the team published. It is not a record that anything went to production, and the summary says only
// what the data says. A deployment keeps its environment.
type feedCI struct{}

func (feedCI) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "feed.ci", Version: "1.0.0", Type: thinker.Feeder, Level: 0, Stage: 3, Frame: note.RepoFrame,
		Sources:  []string{"GitHub cache"},
		Produces: []string{"ci.run", "deploy.event"},
	}
}

func (feedCI) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	return config.HashFiles(inFolder(rc.Repo.GitHubCache, runsFile, releasesFile, deploymentsFile)...)
}

func (feedCI) Run(_ context.Context, rc *thinker.Run) error {
	folder := rc.Repo.GitHubCache
	if !anyExists(folder, runsFile, releasesFile, deploymentsFile) {
		rc.Logf("no runs.jsonl, releases.jsonl or deployments.jsonl in %s, run `checky fetch %s`; nothing to feed", folder, rc.Repo.Name)
		return nil
	}
	if err := feedRuns(rc, filepath.Join(folder, runsFile)); err != nil {
		return err
	}
	for _, name := range []string{releasesFile, deploymentsFile} {
		if err := feedDeployEvents(rc, filepath.Join(folder, name)); err != nil {
			return err
		}
	}
	rc.Logf("%d notes from %s", len(rc.Output().Notes), folder)
	return nil
}

// readRows decodes the rows of a cache file one by one. A row that does not fit T is on record as refused.
func readRows[T any](rc *thinker.Run, path, kindName string) ([]T, error) {
	lines, err := jsonl.Read[jsontext.Value](path)
	if err != nil {
		return nil, err
	}
	rows := make([]T, 0, len(lines))
	for _, line := range lines {
		var row T
		if err := json.Unmarshal(line, &row, lenient); err != nil {
			refuse(rc, kindName, "row that cannot be read: "+err.Error())
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

type runRow struct {
	RunID      whole  `json:"run_id"`
	Workflow   string `json:"workflow"`
	Conclusion string `json:"conclusion"`
	HeadSHA    string `json:"head_sha"`
	CreatedAt  string `json:"created_at"`
	Event      string `json:"event"`
	URL        string `json:"url"`
}

func feedRuns(rc *thinker.Run, path string) error {
	rows, err := readRows[runRow](rc, path, "ci.run")
	if err != nil {
		return err
	}
	slices.SortStableFunc(rows, func(a, b runRow) int {
		return cmp.Or(cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.RunID.value, b.RunID.value))
	})
	for _, row := range rows {
		if !row.RunID.ok || row.CreatedAt == "" {
			refuse(rc, "ci.run", "run without run_id or created_at")
			continue
		}
		url := cmp.Or(row.URL, fmt.Sprintf("%s/actions/runs/%d", rc.Repo.URL(), row.RunID.value))
		draft := aboutCommit(rc.Repo, row.HeadSHA, url)
		draft.Kind, draft.ValidFrom = "ci.run", row.CreatedAt
		draft.Summary = `CI workflow "` + textutil.Short(row.Workflow, 60) + fmt.Sprintf(`" ended with %s on commit %s on %s.`,
			cmp.Or(row.Conclusion, "no result"), shortCommit(row.HeadSHA), textutil.Truncate(row.CreatedAt, 10))
		draft.Payload = kind.CIRun{
			RunID: row.RunID.value, Workflow: row.Workflow, Conclusion: row.Conclusion, HeadSHA: row.HeadSHA,
			CreatedAt: row.CreatedAt, Event: row.Event, URL: url,
		}
		if _, err := rc.Emit(draft); err != nil {
			return err
		}
	}
	return nil
}

const (
	releaseEvent    = "release"
	deploymentEvent = "deployment"
)

type deployRow struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	SHA         string `json:"sha"`
	CreatedAt   string `json:"created_at"`
	Environment string `json:"environment"`
	URL         string `json:"url"`
}

func feedDeployEvents(rc *thinker.Run, path string) error {
	rows, err := readRows[deployRow](rc, path, "deploy.event")
	if err != nil {
		return err
	}
	slices.SortStableFunc(rows, func(a, b deployRow) int {
		return cmp.Or(cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.Name, b.Name), cmp.Compare(a.SHA, b.SHA))
	})
	for _, row := range rows {
		if (row.Type != releaseEvent && row.Type != deploymentEvent) || row.CreatedAt == "" {
			refuse(rc, "deploy.event", "row without a known type or created_at")
			continue
		}
		if _, err := rc.Emit(row.note(rc.Repo)); err != nil {
			return err
		}
	}
	return nil
}

func (r deployRow) note(repo *config.Repo) note.Draft {
	payload := kind.DeployEvent{
		Type: r.Type, Name: r.Name, SHA: r.SHA, CreatedAt: r.CreatedAt, URL: cmp.Or(r.URL, repo.URL()),
	}
	day := textutil.Truncate(r.CreatedAt, 10)
	summary := fmt.Sprintf("Release %s was published on %s; the data does not say whether it was deployed.", r.Name, day)
	if r.Type == deploymentEvent {
		payload.Environment = optional(r.Environment)
		summary = `Deployment to the environment "` + cmp.Or(r.Environment, "unknown") +
			fmt.Sprintf(`" was created on %s for commit %s.`, day, shortCommit(r.SHA))
	}
	draft := aboutCommit(repo, r.SHA, payload.URL)
	draft.Kind, draft.Summary, draft.Payload, draft.ValidFrom = "deploy.event", summary, payload, r.CreatedAt
	return draft
}

// aboutCommit starts a note about a commit, or about the repository when the row names none.
func aboutCommit(repo *config.Repo, sha, url string) note.Draft {
	about := note.About("repo", repo.Name)
	if sha != "" {
		about = note.About("commit", sha)
	}
	return note.Draft{Subjects: []note.Subject{about}, Locator: &note.Locator{Commit: sha, URL: optional(url)}}
}

func shortCommit(sha string) string {
	return cmp.Or(textutil.Truncate(sha, 7), "unknown")
}
