package github

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/textutil"
)

const (
	reviewNodes  = 50 // the latest reviews per pull request; more than 50 occurred once in 400 pull requests
	opinionNodes = 20 // reviewers with an approval or a change request, one entry each
)

const approvedState = "APPROVED"

const reviewsQuery = `
query($owner: String!, $name: String!, $first: Int!, $cursor: String, $opinions: Int!, $reviews: Int!) {
  rateLimit { cost remaining resetAt }
  repository(owner: $owner, name: $name) {
    pullRequests(first: $first, after: $cursor, states: MERGED, orderBy: {field: CREATED_AT, direction: DESC}) {
      pageInfo { hasNextPage endCursor }
      nodes {
        number createdAt mergedAt additions deletions changedFiles
        author { __typename login }
        mergedBy { __typename login }
        comments { totalCount }
        reviewThreads { totalCount }
        latestOpinionatedReviews(first: $opinions) { nodes { state author { __typename login } } }
        reviews(last: $reviews) { totalCount nodes { state author { __typename login } comments { totalCount } } }
      }
    }
  }
}
`

type total struct {
	TotalCount int `json:"totalCount"`
}

type reviewNode struct {
	State    string `json:"state"`
	Author   *actor `json:"author"`
	Comments total  `json:"comments"`
}

// reviewedPull is a merged pull request in the answer to reviewsQuery.
type reviewedPull struct {
	Number        int64                  `json:"number"`
	CreatedAt     string                 `json:"createdAt"`
	MergedAt      *string                `json:"mergedAt"`
	Additions     int                    `json:"additions"`
	Deletions     int                    `json:"deletions"`
	ChangedFiles  int                    `json:"changedFiles"`
	Author        *actor                 `json:"author"`
	MergedBy      *actor                 `json:"mergedBy"`
	Comments      total                  `json:"comments"`
	ReviewThreads total                  `json:"reviewThreads"`
	Opinions      connection[reviewNode] `json:"latestOpinionatedReviews"`
	Reviews       connection[reviewNode] `json:"reviews"`
}

// reviewRow is a row of reviews.jsonl: how one merged pull request was reviewed.
type reviewRow struct {
	Number            int64    `json:"number"`
	Author            string   `json:"author"`
	AuthorType        string   `json:"author_type"`
	MergedBy          *string  `json:"merged_by"`
	MergedByType      *string  `json:"merged_by_type"`
	CreatedAt         string   `json:"created_at"`
	MergedAt          *string  `json:"merged_at"`
	Additions         int      `json:"additions"`
	Deletions         int      `json:"deletions"`
	ChangedFiles      int      `json:"changed_files"`
	Approvals         int      `json:"approvals"`
	Approvers         []string `json:"approvers"`
	ChangesRequested  int      `json:"changes_requested"`
	Reviewers         []string `json:"reviewers"`
	ReviewComments    int      `json:"review_comments"` // inline
	BotReviewComments int      `json:"bot_review_comments"`
	ReviewThreads     int      `json:"review_threads"`
	Comments          int      `json:"comments"` // in the conversation
	Reviews           int      `json:"reviews"`
	ReviewsComplete   bool     `json:"reviews_complete"`
}

// newReviewRow counts people only. On Artemis a review bot wrote more reviews than people did, and an automatic comment
// is no sign that a person read the change, so the inline comments of bots are kept apart. The replies of the author in
// a review thread are no review either.
func newReviewRow(p *reviewedPull) reviewRow {
	author := p.Author.login()
	byPerson := func(r reviewNode) bool { return r.Author != nil && !r.Author.isBot() && r.Author.Login != author }

	approvers, requesting, reviewers := make(map[string]bool), make(map[string]bool), make(map[string]bool)
	for _, opinion := range p.Opinions.Nodes {
		if !byPerson(opinion) {
			continue
		}
		switch opinion.State {
		case approvedState:
			approvers[opinion.Author.Login] = true
		case "CHANGES_REQUESTED":
			requesting[opinion.Author.Login] = true
		}
	}
	maps.Copy(reviewers, approvers)
	maps.Copy(reviewers, requesting)
	row := reviewRow{
		Number: p.Number, Author: author, AuthorType: accountType(p.Author.isBot()),
		CreatedAt: p.CreatedAt, MergedAt: p.MergedAt,
		Additions: p.Additions, Deletions: p.Deletions, ChangedFiles: p.ChangedFiles,
		Approvals: len(approvers), Approvers: slices.Sorted(maps.Keys(approvers)), ChangesRequested: len(requesting),
		ReviewThreads: p.ReviewThreads.TotalCount, Comments: p.Comments.TotalCount,
		Reviews: p.Reviews.TotalCount, ReviewsComplete: !p.Reviews.cut(),
	}
	for _, review := range p.Reviews.Nodes {
		switch {
		case byPerson(review):
			reviewers[review.Author.Login] = true
			row.ReviewComments += review.Comments.TotalCount
		case review.Author.isBot():
			row.BotReviewComments += review.Comments.TotalCount
		}
	}
	row.Reviewers = slices.Sorted(maps.Keys(reviewers))
	if p.MergedBy != nil {
		row.MergedBy, row.MergedByType = &p.MergedBy.Login, new(accountType(p.MergedBy.isBot()))
	}
	return row
}

// reviews reads the pull requests that are merged and were created since the first day of the fetch, newest first like
// pulls, one row each. A walk that ends early writes nothing.
func (s *source) reviews(ctx context.Context) (table, error) {
	type page struct {
		PullRequests struct {
			PageInfo struct {
				HasNextPage bool    `json:"hasNextPage"`
				EndCursor   *string `json:"endCursor"`
			} `json:"pageInfo"`
			Nodes []reviewedPull `json:"nodes"`
		} `json:"pullRequests"`
	}
	owner, name, err := s.ownerAndName()
	if err != nil {
		return nil, err
	}
	found := make(map[int64]reviewRow) // a pull request merged during the walk shifts the pages, so one can come twice
	var cursor *string
	first := s.sizes.reviews
	for {
		answer, left, err := query[page](ctx, s, reviewsQuery, map[string]any{
			"owner": owner, "name": name, "first": first, "cursor": cursor, "opinions": opinionNodes, "reviews": reviewNodes,
		})
		if failure, ok := errors.AsType[*APIError](err); ok && failure.timedOut() && first > s.sizes.reviewsMin {
			first /= 2
			continue
		}
		if err != nil {
			return nil, err
		}
		for i := range answer.PullRequests.Nodes {
			pull := &answer.PullRequests.Nodes[i]
			if textutil.Truncate(pull.CreatedAt, len("2006-01-02")) < s.since {
				return byNumber(found), nil
			}
			if _, twice := found[pull.Number]; !twice {
				found[pull.Number] = newReviewRow(pull)
			}
		}
		if !answer.PullRequests.PageInfo.HasNextPage {
			return byNumber(found), nil
		}
		if left.spent {
			return nil, left.limitError()
		}
		cursor = answer.PullRequests.PageInfo.EndCursor
	}
}

func byNumber[T any](found map[int64]T) rows[T] {
	out := make(rows[T], 0, len(found))
	for _, number := range slices.Sorted(maps.Keys(found)) {
		out = append(out, found[number])
	}
	return out
}
