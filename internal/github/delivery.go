package github

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"regexp"
	"slices"
)

// workflowRun is a CI run in the answers of the REST API.
type workflowRun struct {
	listed

	Name       string `json:"name"`
	Path       string `json:"path"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HeadSHA    string `json:"head_sha"`
	Event      string `json:"event"`
	HTMLURL    string `json:"html_url"`
}

// runRow is a row of runs.jsonl.
type runRow struct {
	RunID      int64  `json:"run_id"`
	Workflow   string `json:"workflow"`
	Conclusion string `json:"conclusion"` // that of a run under way is its status
	HeadSHA    string `json:"head_sha"`
	CreatedAt  string `json:"created_at"`
	Event      string `json:"event"`
	URL        string `json:"url"`
}

func (s *source) runs(ctx context.Context) (table, error) {
	items, err := newestFirst[workflowRun](ctx, s, "actions/runs", url.Values{"branch": {s.meta.DefaultBranch}},
		"workflow_runs", s.sizes.runs)
	if err != nil {
		return nil, err
	}
	out := make(rows[runRow], 0, len(items))
	for i := range items {
		run := &items[i]
		if run.ID == nil {
			return nil, errors.New("answer of GitHub: a run has no id")
		}
		out = append(out, runRow{
			RunID: *run.ID, Workflow: cmp.Or(run.Name, run.Path), Conclusion: cmp.Or(run.Conclusion, run.Status),
			HeadSHA: run.HeadSHA, CreatedAt: run.CreatedAt, Event: run.Event, URL: run.HTMLURL,
		})
	}
	slices.SortStableFunc(out, func(a, b runRow) int {
		return cmp.Or(cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.RunID, b.RunID))
	})
	return out, nil
}

// deliveryRow is a row of releases.jsonl and of deployments.jsonl.
type deliveryRow struct {
	Type        string  `json:"type"` // release | deployment
	Name        string  `json:"name"`
	SHA         string  `json:"sha"` // empty when the commit is not known
	CreatedAt   string  `json:"created_at"`
	Environment *string `json:"environment"`
	URL         string  `json:"url"`
	Target      *string `json:"target,omitzero"` // of a release: the commit or the branch its tag was made from
}

// release is a release in the answers of the REST API.
type release struct {
	listed

	TagName         string `json:"tag_name"`
	Name            string `json:"name"`
	TargetCommitish string `json:"target_commitish"`
	PublishedAt     string `json:"published_at"`
	Draft           bool   `json:"draft"`
	HTMLURL         string `json:"html_url"`
}

var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

func newReleaseRow(r *release, tags map[string]string) deliveryRow {
	sha := tags[r.TagName]
	if sha == "" && fullSHA.MatchString(r.TargetCommitish) { // the name of a branch says nothing: it has moved on
		sha = r.TargetCommitish
	}
	return deliveryRow{
		Type: "release", Name: cmp.Or(r.TagName, r.Name), SHA: sha, CreatedAt: cmp.Or(r.PublishedAt, r.CreatedAt),
		URL: r.HTMLURL, Target: &r.TargetCommitish,
	}
}

func (s *source) releases(ctx context.Context) (table, error) {
	items, err := newestFirst[release](ctx, s, "releases", nil, "", 0)
	if err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(items, func(r release) bool { return r.Draft })
	var tags map[string]string
	if len(items) > 0 {
		if tags, err = s.tags(ctx); err != nil {
			return nil, err
		}
	}
	out := make(rows[deliveryRow], 0, len(items))
	for i := range items {
		out = append(out, newReleaseRow(&items[i], tags))
	}
	slices.SortStableFunc(out, byTimeAndName)
	return out, nil
}

func byTimeAndName(a, b deliveryRow) int {
	return cmp.Or(cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.Name, b.Name))
}

// tags returns the commits of the newest tags by name.
func (s *source) tags(ctx context.Context) (map[string]string, error) {
	type tag struct {
		Name   string `json:"name"`
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	commits := make(map[string]string)
	read := 0
	for tags, err := range pages[tag](ctx, s, "tags", nil, "") {
		if err != nil {
			return nil, err
		}
		for _, t := range tags {
			commits[t.Name] = t.Commit.SHA
		}
		read++
		if read >= s.sizes.tagPages {
			break
		}
	}
	return commits, nil
}

// deployment is a deployment in the answers of the REST API.
type deployment struct {
	listed

	SHA         string  `json:"sha"`
	Environment *string `json:"environment"`
	URL         string  `json:"url"`
}

func (s *source) deployments(ctx context.Context) (table, error) {
	items, err := newestFirst[deployment](ctx, s, "deployments", nil, "", s.sizes.deployments)
	if err != nil {
		return nil, err
	}
	out := make(rows[deliveryRow], 0, len(items))
	for _, d := range items {
		out = append(out, deliveryRow{
			Type: "deployment", Name: valueOf(d.Environment), SHA: d.SHA, CreatedAt: d.CreatedAt,
			Environment: d.Environment, URL: d.URL,
		})
	}
	slices.SortStableFunc(out, func(a, b deliveryRow) int {
		return cmp.Or(byTimeAndName(a, b), cmp.Compare(a.SHA, b.SHA))
	})
	return out, nil
}
