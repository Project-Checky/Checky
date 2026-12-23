package feeds

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const reviewsFile = "reviews.jsonl"

// feedPullReview writes how merged pull requests were reviewed, from the file reviews.jsonl that "checky fetch" fills.
//
// It is a feeder of its own and not a part of feed.github: the notes of feed.github feed model thinkers, and a new
// field there would run them again on every board (docs/adr/0280).
type feedPullReview struct{}

func (feedPullReview) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "feed.pull_review", Version: "1.0.0", Type: thinker.Feeder, Level: 0, Stage: 3, Frame: note.RepoFrame,
		Sources:  []string{"GitHub cache"},
		Produces: []string{"github.review"},
	}
}

func (feedPullReview) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	return config.HashFiles(filepath.Join(rc.Repo.GitHubCache, reviewsFile))
}

func (feedPullReview) Run(ctx context.Context, rc *thinker.Run) error {
	folder := rc.Repo.GitHubCache
	if !anyExists(folder, reviewsFile) {
		rc.Logf("no %s in %s, run `checky fetch %s --what reviews` with a GitHub login; nothing to feed", reviewsFile, folder, rc.Repo.Name)
		return nil
	}
	path := filepath.Join(folder, reviewsFile)
	rows, err := readNumbered(path)
	if err != nil {
		return err
	}
	for _, numbered := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		var row reviewRow
		if err := json.Unmarshal(numbered.text, &row, lenient); err != nil {
			refuse(rc, "github.review", fmt.Sprintf("pr %d: %v", numbered.number, err))
			continue
		}
		if row.MergedAt == "" {
			refuse(rc, "github.review", fmt.Sprintf("pr %d has no merged_at", numbered.number))
			continue
		}
		if _, err := rc.Emit(row.note(numbered.number, rc.Repo.URL())); err != nil {
			return err
		}
	}
	rc.Logf("%d notes from %s", len(rc.Output().Notes), path)
	return nil
}

type reviewRow struct {
	Author            string   `json:"author"`
	AuthorType        string   `json:"author_type"`
	MergedBy          string   `json:"merged_by"`
	MergedByType      string   `json:"merged_by_type"`
	CreatedAt         string   `json:"created_at"`
	MergedAt          string   `json:"merged_at"`
	Additions         whole    `json:"additions"`
	Deletions         whole    `json:"deletions"`
	ChangedFiles      whole    `json:"changed_files"`
	Approvals         whole    `json:"approvals"`
	ChangesRequested  whole    `json:"changes_requested"`
	ReviewComments    whole    `json:"review_comments"`
	BotReviewComments whole    `json:"bot_review_comments"`
	ReviewThreads     whole    `json:"review_threads"`
	Comments          whole    `json:"comments"`
	Reviews           whole    `json:"reviews"`
	Approvers         []string `json:"approvers"`
	Reviewers         []string `json:"reviewers"`
	ReviewsComplete   *bool    `json:"reviews_complete"`
}

func (r reviewRow) note(number int, repoURL string) note.Draft {
	url := fmt.Sprintf("%s/pull/%d", repoURL, number)
	draft := note.Draft{
		Kind: "github.review", Summary: r.summary(number), ValidFrom: r.MergedAt,
		Subjects: []note.Subject{note.About("pr", strconv.Itoa(number))}, Locator: &note.Locator{URL: &url},
		Payload: kind.PullReview{
			Number: number, Author: r.Author, AuthorType: authorType(r.AuthorType),
			MergedBy: optional(r.MergedBy), MergedByType: optional(r.MergedByType),
			CreatedAt: r.CreatedAt, MergedAt: &r.MergedAt,
			Additions: r.Additions.value, Deletions: r.Deletions.value, ChangedFiles: r.ChangedFiles.value,
			Approvals: r.Approvals.value, ChangesRequested: r.ChangesRequested.value,
			ReviewComments: r.ReviewComments.value, BotReviewComments: r.BotReviewComments.value,
			ReviewThreads: r.ReviewThreads.value, Comments: r.Comments.value, Reviews: r.Reviews.value,
			Approvers: slices.Sorted(slices.Values(r.Approvers)), Reviewers: slices.Sorted(slices.Values(r.Reviewers)),
			ReviewsComplete: r.ReviewsComplete == nil || *r.ReviewsComplete, URL: url,
		},
	}
	if r.Author != "" {
		draft.Subjects = append(draft.Subjects, note.About("person", r.Author))
	}
	return draft
}

func (r reviewRow) summary(number int) string {
	by := ""
	if r.MergedBy != "" {
		by = " by " + r.MergedBy
	}
	return fmt.Sprintf("Pull request #%d was merged%s on %s with %s, %s and %d changed lines.", number, by,
		textutil.Truncate(r.MergedAt, 10), textutil.Count(r.Approvals.value, "approval"),
		textutil.Count(r.ReviewComments.value, "review comment"), r.Additions.value+r.Deletions.value)
}

// authorType knows two types: what is no bot counts as a person, also an organization.
func authorType(stated string) string {
	if stated == kind.AuthorBot {
		return kind.AuthorBot
	}
	return kind.AuthorUser
}
