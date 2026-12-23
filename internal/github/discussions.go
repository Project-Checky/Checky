package github

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/textutil"
)

const (
	discussionNodes = 50 // conversation comments, reviews and review threads per pull request; more makes a row incomplete
	threadNodes     = 20 // comments per review thread
	// commentLimit leaves room for the long quote or code a comment often starts with, which the feeder removes before
	// it cuts the words to 2,000 characters.
	commentLimit = 8000
)

const (
	reactedFields = "reactionGroups { content reactors { totalCount } }"
	textFields    = "id createdAt body author { __typename login } " + reactedFields
)

// discussionsQuery asks count pull requests by number, each under its own alias p0, p1, ...
func discussionsQuery(count int) string {
	numbers, aliases := make([]string, count), make([]string, count)
	for i := range count {
		numbers[i] = fmt.Sprintf("$n%d: Int!", i)
		aliases[i] = fmt.Sprintf("p%d: pullRequest(number: $n%d) { ...Discussion }", i, i)
	}
	return fmt.Sprintf(`query($owner: String!, $name: String!, %s) {
  rateLimit { cost remaining resetAt }
  repository(owner: $owner, name: $name) {
    %s
  }
}

fragment Discussion on PullRequest {
  number createdAt mergedAt author { __typename login } %s
  comments(first: %d) { totalCount nodes { %s } }
  reviews(first: %d) { totalCount nodes { state %s } }
  reviewThreads(first: %d) {
    totalCount nodes { comments(first: %d) { totalCount nodes { %s } } }
  }
}
`, strings.Join(numbers, ", "), strings.Join(aliases, "\n    "), reactedFields,
		discussionNodes, textFields, discussionNodes, textFields, discussionNodes, threadNodes, textFields)
}

type reactionGroup struct {
	Content  string `json:"content"`
	Reactors total  `json:"reactors"`
}

type textNode struct {
	ID             string          `json:"id"`
	CreatedAt      string          `json:"createdAt"`
	Body           string          `json:"body"`
	Author         *actor          `json:"author"`
	ReactionGroups []reactionGroup `json:"reactionGroups"`
	State          *string         `json:"state"` // of a review
}

type threadNode struct {
	Comments connection[textNode] `json:"comments"`
}

// discussedPull is a pull request in the answer to discussionsQuery.
type discussedPull struct {
	Number         int64                  `json:"number"`
	CreatedAt      string                 `json:"createdAt"`
	MergedAt       *string                `json:"mergedAt"`
	Author         *actor                 `json:"author"`
	ReactionGroups []reactionGroup        `json:"reactionGroups"`
	Comments       connection[textNode]   `json:"comments"`
	Reviews        connection[textNode]   `json:"reviews"`
	ReviewThreads  connection[threadNode] `json:"reviewThreads"`
}

// discussionRow is a row of discussions.jsonl.
type discussionRow struct {
	Number     int64          `json:"number"`
	CreatedAt  string         `json:"created_at"`
	MergedAt   *string        `json:"merged_at"`
	Author     string         `json:"author"`
	AuthorType string         `json:"author_type"`
	Reactions  map[string]int `json:"reactions"`
	Complete   bool           `json:"complete"`
	Comments   []commentRow   `json:"comments"` // the oldest first
}

type commentRow struct {
	ID          string         `json:"id"`
	Type        string         `json:"type"` // conversation | review | inline
	Author      string         `json:"author"`
	AuthorType  string         `json:"author_type"`
	CreatedAt   string         `json:"created_at"`
	Body        string         `json:"body"`
	ReviewState *string        `json:"review_state"`
	Reactions   map[string]int `json:"reactions"`
}

// missingRow stands for a pull request GitHub no longer has, so it is not asked again on every fetch.
type missingRow struct {
	Number   int64  `json:"number"`
	MergedAt string `json:"merged_at"`
	Missing  bool   `json:"missing"`
}

func reactions(groups []reactionGroup) map[string]int {
	used := make(map[string]int)
	for _, group := range groups {
		if group.Content != "" && group.Reactors.TotalCount > 0 {
			used[group.Content] = group.Reactors.TotalCount
		}
	}
	return used
}

func newCommentRow(n *textNode, kind string) commentRow {
	return commentRow{
		ID: n.ID, Type: kind, Author: n.Author.login(), AuthorType: accountType(n.Author.isBot()), CreatedAt: n.CreatedAt,
		Body: textutil.Truncate(n.Body, commentLimit), Reactions: reactions(n.ReactionGroups),
	}
}

// newDiscussionRow collects the conversation, the texts of the reviews and the inline comments, each with its reactions.
// A review without text, an approval alone, is no comment. Bots are kept and marked, the feeder counts them apart.
func newDiscussionRow(p *discussedPull) discussionRow {
	row := discussionRow{
		Number: p.Number, CreatedAt: p.CreatedAt, MergedAt: p.MergedAt,
		Author: p.Author.login(), AuthorType: accountType(p.Author.isBot()), Reactions: reactions(p.ReactionGroups),
		Complete: !p.Comments.cut() && !p.Reviews.cut() && !p.ReviewThreads.cut(),
	}
	for i := range p.Comments.Nodes {
		row.Comments = append(row.Comments, newCommentRow(&p.Comments.Nodes[i], "conversation"))
	}
	for i := range p.Reviews.Nodes {
		review := &p.Reviews.Nodes[i]
		if textutil.TrimSpace(review.Body) == "" {
			continue
		}
		comment := newCommentRow(review, "review")
		comment.ReviewState = review.State
		row.Comments = append(row.Comments, comment)
	}
	for _, thread := range p.ReviewThreads.Nodes {
		row.Complete = row.Complete && !thread.Comments.cut()
		for i := range thread.Comments.Nodes {
			row.Comments = append(row.Comments, newCommentRow(&thread.Comments.Nodes[i], "inline"))
		}
	}
	slices.SortStableFunc(row.Comments, func(a, b commentRow) int {
		return cmp.Or(cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	return row
}

// numbered is what the discussions need of a row of the cache.
type numbered struct {
	Number   *int64 `json:"number"`
	MergedAt string `json:"merged_at"`
}

// discussions writes one row per merged pull request of reviews.jsonl. An old row is kept unless its pull request merged
// in the recentDays before the newest merge, when new comments and reactions still come in; those and the missing ones
// are asked, the newest merge first.
func (s *source) discussions(ctx context.Context) (table, error) {
	walk, err := s.newDiscussionWalk()
	if err != nil {
		return nil, err
	}
	err = walk.run(ctx)
	_, limited := errors.AsType[*RateLimitError](err)
	_, refused := errors.AsType[*APIError](err)
	switch {
	case err == nil:
		return byNumber(walk.rows), nil
	case limited, refused && walk.answered:
		// A walk on Kafka is about 425 calls: whatever ends it, what was asked is kept, and an old row not asked again
		// yet is better than none. Before the first answer a failure has nothing new, and the file stays.
		all := maps.Clone(walk.old)
		maps.Copy(all, walk.rows)
		return byNumber(all), err
	default:
		return nil, err
	}
}

type discussionWalk struct {
	source   *source
	merged   map[int64]string         // number to the time of the merge, of every pull request that gets a row
	old      map[int64]jsontext.Value // rows of the old file, as they stand there
	rows     map[int64]jsontext.Value // rows of the new one
	ask      []int64
	answered bool
}

func (s *source) newDiscussionWalk() (*discussionWalk, error) {
	path := filepath.Join(s.folder, "reviews.jsonl")
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, &APIError{Status: http.StatusNotFound, Message: "no reviews.jsonl yet: fetch the reviews first"}
	}
	reviews, err := readRows[numbered](path)
	if err != nil {
		return nil, err
	}
	discussions, err := readRows[numbered](filepath.Join(s.folder, "discussions.jsonl"))
	if err != nil {
		return nil, err
	}
	w := &discussionWalk{
		source: s, merged: make(map[int64]string), old: make(map[int64]jsontext.Value), rows: make(map[int64]jsontext.Value),
	}
	for _, review := range reviews {
		if review.row.Number != nil && review.row.MergedAt != "" {
			w.merged[*review.row.Number] = review.row.MergedAt
		}
	}
	if len(w.merged) == 0 {
		return w, nil
	}
	start, err := recentSince(slices.Max(slices.Collect(maps.Values(w.merged))))
	if err != nil {
		return nil, err
	}
	for _, row := range discussions {
		if row.row.Number == nil || w.merged[*row.row.Number] == "" {
			continue
		}
		number := *row.row.Number
		w.old[number] = row.raw
		if w.merged[number] < start {
			w.rows[number] = row.raw
		}
	}
	for number := range w.merged {
		if _, have := w.rows[number]; !have {
			w.ask = append(w.ask, number)
		}
	}
	slices.SortFunc(w.ask, func(a, b int64) int {
		return cmp.Or(cmp.Compare(w.merged[b], w.merged[a]), cmp.Compare(b, a))
	})
	return w, nil
}

func (w *discussionWalk) run(ctx context.Context) error {
	owner, name, err := w.source.ownerAndName()
	if err != nil {
		return err
	}
	first, least := w.source.sizes.discussions, w.source.sizes.discussMin
	for len(w.ask) > 0 {
		batch := w.ask[:min(first, len(w.ask))]
		variables := map[string]any{"owner": owner, "name": name}
		for i, number := range batch {
			variables[fmt.Sprintf("n%d", i)] = number
		}
		pulls, left, err := query[map[string]*discussedPull](ctx, w.source, discussionsQuery(len(batch)), variables)
		if failure, ok := errors.AsType[*APIError](err); ok && failure.timedOut() && first > least {
			first = max(least, first/2)
			continue
		}
		if err != nil {
			return err
		}
		w.answered = true
		for i, number := range batch {
			if err := w.add(number, pulls[fmt.Sprintf("p%d", i)]); err != nil {
				return err
			}
		}
		w.ask = w.ask[len(batch):]
		if left.spent && len(w.ask) > 0 {
			return left.limitError()
		}
	}
	return nil
}

func (w *discussionWalk) add(number int64, pull *discussedPull) error {
	var row any
	switch {
	case pull == nil:
		row = missingRow{Number: number, MergedAt: w.merged[number], Missing: true}
	case pull.Number == number:
		row = newDiscussionRow(pull)
	default:
		return nil // another pull request than the one asked: the next fetch asks again
	}
	raw, err := canon.Marshal(row)
	if err != nil {
		return fmt.Errorf("discussion of pull request %d: %w", number, err)
	}
	w.rows[number] = raw
	return nil
}
