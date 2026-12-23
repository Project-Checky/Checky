package github

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/Project-Checky/Checky/internal/textutil"
)

const (
	bodyLimit = 4000
	bodyMax   = 65536 // the longest text GitHub stores for a pull request
)

// item is an issue or a pull request in the answers of the REST API.
type item struct {
	listed

	Number *int64  `json:"number"`
	Title  string  `json:"title"`
	Body   string  `json:"body"`
	State  string  `json:"state"`
	User   account `json:"user"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
	ClosedAt       *string `json:"closed_at"`
	MergedAt       *string `json:"merged_at"`
	MergeCommitSHA *string `json:"merge_commit_sha"`
	HTMLURL        string  `json:"html_url"`
	PullRequest    *struct {
		URL string `json:"url"`
	} `json:"pull_request"` // set on an issue that is a pull request
}

type account struct {
	Login string `json:"login"`
	Type  string `json:"type"`
}

const (
	person = "User"
	bot    = "Bot"
)

func accountType(isBot bool) string {
	if isBot {
		return bot
	}
	return person
}

// itemRow is a row of issues.jsonl, and the start of one of pulls.jsonl.
type itemRow struct {
	Number     int64    `json:"number"`
	Title      string   `json:"title"`
	Body       string   `json:"body"`
	Author     string   `json:"author"`
	AuthorType string   `json:"author_type"`
	Labels     []string `json:"labels"`
	State      string   `json:"state"`
	CreatedAt  string   `json:"created_at"`
	ClosedAt   *string  `json:"closed_at"`
	MergedAt   *string  `json:"merged_at"`
	URL        string   `json:"url"`
}

// pullRow is a row of pulls.jsonl.
type pullRow struct {
	itemRow

	// BodyRest is what follows the limit of the body. A text is often longer: a template first, then the words of the
	// author. Kept apart, readers of the body stay as they are and a credit at the end is not lost.
	BodyRest       string  `json:"body_rest"`
	MergeCommitSHA *string `json:"merge_commit_sha"`
	// Approved says whether a review approved the pull request at or before the merge. Null: not merged, or not asked.
	Approved *bool `json:"approved"`
}

func (r *pullRow) mergedAt() string { return valueOf(r.MergedAt) }

func valueOf(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

var errNoNumber = errors.New("answer of GitHub: an entry has no number")

func newItemRow(i *item) (itemRow, error) {
	if i.Number == nil {
		return itemRow{}, errNoNumber
	}
	labels := make([]string, 0, len(i.Labels))
	for _, label := range i.Labels {
		labels = append(labels, label.Name)
	}
	slices.Sort(labels)
	return itemRow{
		Number: *i.Number, Title: i.Title, Body: textutil.Truncate(i.Body, bodyLimit),
		Author: i.User.Login, AuthorType: accountType(i.User.Type == bot), Labels: labels, State: i.State,
		CreatedAt: i.CreatedAt, ClosedAt: i.ClosedAt, MergedAt: i.MergedAt, URL: i.HTMLURL,
	}, nil
}

func newPullRow(i *item) (pullRow, error) {
	common, err := newItemRow(i)
	if err != nil {
		return pullRow{}, err
	}
	row := pullRow{itemRow: common, BodyRest: textutil.Slice(i.Body, bodyLimit, bodyMax)}
	// the API also fills this field for an open pull request, with the commit of a trial merge
	if row.mergedAt() != "" {
		row.MergeCommitSHA = i.MergeCommitSHA
	}
	return row, nil
}

func byCreation() url.Values {
	return url.Values{"state": {"all"}, "sort": {"created"}, "direction": {"desc"}}
}

func (s *source) pulls(ctx context.Context) (table, error) {
	old, err := readRows[pullRow](filepath.Join(s.folder, "pulls.jsonl"))
	if err != nil {
		return nil, err
	}
	items, err := newestFirst[item](ctx, s, "pulls", byCreation(), "", 0)
	if err != nil {
		return nil, err
	}
	out := make(rows[pullRow], 0, len(items))
	for i := range items {
		row, err := newPullRow(&items[i])
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	slices.SortStableFunc(out, func(a, b pullRow) int { return cmp.Compare(a.Number, b.Number) })
	if err := s.addApprovals(ctx, out, old); err != nil {
		if _, limited := errors.AsType[*RateLimitError](err); limited {
			return out, err // the list is complete. The approvals not read yet stay null
		}
		return nil, err
	}
	return out, nil
}

// addApprovals fills in Approved for the merged pull requests. That is one request each, asked once: an answer in the
// old file is kept. Those merged in the recentDays before the newest merge are asked, the newest merge first, and all
// others stay null.
func (s *source) addApprovals(ctx context.Context, all []pullRow, old []kept[pullRow]) error {
	known := make(map[int64]*bool)
	for i := range old {
		if row := &old[i].row; row.mergedAt() != "" && row.Approved != nil {
			known[row.Number] = row.Approved
		}
	}
	var merged []*pullRow
	newest := ""
	for i := range all {
		if row := &all[i]; row.mergedAt() != "" {
			row.Approved = known[row.Number]
			newest = max(newest, row.mergedAt())
			merged = append(merged, row)
		}
	}
	if len(merged) == 0 {
		return nil
	}
	start, err := recentSince(newest)
	if err != nil {
		return err
	}
	ask := slices.DeleteFunc(merged, func(r *pullRow) bool { return r.Approved != nil || r.mergedAt() < start })
	slices.SortStableFunc(ask, func(a, b *pullRow) int {
		return cmp.Or(cmp.Compare(b.mergedAt(), a.mergedAt()), cmp.Compare(b.Number, a.Number))
	})
	for _, row := range ask {
		approved, err := s.approvedBefore(ctx, row.Number, row.mergedAt())
		if err != nil {
			return err
		}
		row.Approved = &approved
	}
	return nil
}

// approvedBefore reads the reviews of a pull request. An approval that came after the merge did not let the change in,
// so it does not count.
func (s *source) approvedBefore(ctx context.Context, number int64, mergedAt string) (bool, error) {
	type review struct {
		State       string `json:"state"`
		SubmittedAt string `json:"submitted_at"`
	}
	approved := false
	for reviews, err := range pages[review](ctx, s, "pulls/"+strconv.FormatInt(number, 10)+"/reviews", nil, "") {
		if err != nil {
			return false, err
		}
		approved = approved || slices.ContainsFunc(reviews, func(r review) bool {
			return r.State == approvedState && r.SubmittedAt <= mergedAt
		})
	}
	return approved, nil
}

func (s *source) issues(ctx context.Context) (table, error) {
	if s.meta.HasIssues != nil && !*s.meta.HasIssues {
		return rows[itemRow]{}, nil // the endpoint then lists only pull requests, which have a file of their own
	}
	items, err := newestFirst[item](ctx, s, "issues", byCreation(), "", 0)
	if err != nil {
		return nil, err
	}
	out := make(rows[itemRow], 0, len(items))
	for i := range items {
		if items[i].PullRequest != nil {
			continue
		}
		row, err := newItemRow(&items[i])
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	slices.SortStableFunc(out, func(a, b itemRow) int { return cmp.Compare(a.Number, b.Number) })
	return out, nil
}
