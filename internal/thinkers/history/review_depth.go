package history

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/reviewrule"
)

// reviewDepth says how each change that came from a pull request was reviewed.
//
// It writes one note per change with a pull request number and a review record. A lone commit and a pull request the
// cache does not hold get no note, so a missing cache never reads as "not reviewed": the views and the report count
// the changes with a note as the base of every review rate.
//
// Changed lines are the additions and deletions GitHub reports for the pull request. Only when the record has none does
// the sum over the commits stand in. The lines per module come from the commits in any case, because GitHub reports no
// split by file here (docs/adr/0281).
type reviewDepth struct{}

func (reviewDepth) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "review.depth", Version: "1.1.0", Type: thinker.Deterministic, Level: 1, Stage: 3,
		Frame:    note.RepoFrame,
		Consumes: slices.Concat(thinker.Needs("change", "github.review"), thinker.Optional("github.pull_request", "git.commit")),
		Produces: []string{"change.review"},
	}
}

func (reviewDepth) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	return struct {
		Thresholds reviewrule.Rule `json:"thresholds"`
		Layout     kind.ModuleMap  `json:"layout"`
	}{reviewrule.Of(rc.Repo.Ranking.Thresholds), rc.Repo.Layout.ModuleMap()}, nil
}

func (reviewDepth) Run(ctx context.Context, rc *thinker.Run) error {
	reviews, err := rc.Inputs[kind.PullReview](ctx, "github.review")
	if err != nil {
		return err
	}
	pulls, err := itemsByNumber(ctx, rc, "github.pull_request")
	if err != nil {
		return err
	}
	commits, err := rc.Inputs[kind.GitCommit](ctx, "git.commit")
	if err != nil {
		return err
	}
	linked, err := rc.Inputs[kind.Change](ctx, "change")
	if err != nil {
		return err
	}
	slices.SortFunc(linked, func(a, b thinker.Note[kind.Change]) int {
		return cmp.Or(strings.Compare(a.Payload.MergedAt, b.Payload.MergedAt), strings.Compare(a.Payload.ChangeID, b.Payload.ChangeID))
	})
	byNumber := make(map[int]thinker.Note[kind.PullReview], len(reviews))
	for _, review := range reviews {
		byNumber[review.Payload.Number] = review
	}
	lines := newLineCounter(rc.Repo.Layout, commits)
	rule := reviewrule.Of(rc.Repo.Ranking.Thresholds)

	var lone, noRecord, bots, thin int
	for _, change := range linked {
		number := change.Payload.PRNumber
		if number == nil {
			lone++
			continue
		}
		review, found := byNumber[*number]
		if !found {
			noRecord++
			continue
		}
		sources := []string{change.ID, review.ID}
		var pull *kind.GithubItem
		if n, known := pulls[*number]; known {
			pull = &n.Payload
			sources = append(sources, n.ID)
		}
		depth := measureReview(change.Payload, review.Payload, pull, lines.of(change.Payload.Commits), rule)
		if depth.Bot {
			bots++
		}
		if depth.Thin {
			thin++
		}
		draft := rc.Draft("change.review", reviewSummary(depth), depth, reviewSubjects(*number, change.Note)...)
		draft.ValidFrom = depth.MergedAt
		if _, err := rc.Emit(draft, thinker.From(sources...)); err != nil {
			return err
		}
	}
	rc.Logf("%d changes with a review record, %d thinly reviewed, %d opened by bots; no record for %d pull requests outside the "+
		"cache and %d lone commits", len(rc.Output().Notes), thin, bots, noRecord, lone)
	return nil
}

func reviewSubjects(number int, change *note.Note) []note.Subject {
	subjects := []note.Subject{note.About("pr", strconv.Itoa(number))}
	for _, module := range change.Refs("module") {
		subjects = append(subjects, note.About("module", module))
	}
	return subjects
}

func measureReview(
	change kind.Change, review kind.PullReview, pull *kind.GithubItem, counted changedLines, rule reviewrule.Rule,
) kind.ChangeReview {
	depth := kind.ChangeReview{
		ChangeID: change.ChangeID, PRNumber: *change.PRNumber, Title: change.Title, MergedAt: change.MergedAt,
		Author: review.Author, MergedBy: review.MergedBy, Bot: review.AuthorType == kind.AuthorBot,
		SelfMerge: review.Author != "" && review.Author == text(review.MergedBy),
		Approvals: review.Approvals, ChangesRequested: review.ChangesRequested, Reviewers: len(review.Reviewers),
		ReviewComments: review.ReviewComments, ReviewThreads: review.ReviewThreads, ConversationComments: review.Comments,
		ChangedLines: review.Additions + review.Deletions, LinesSource: "github", ReviewsComplete: review.ReviewsComplete,
		Modules: change.Modules, ModuleAdded: counted.modules, FileAdded: counted.files,
	}
	if depth.ChangedLines == 0 && counted.total > 0 {
		depth.ChangedLines, depth.LinesSource = counted.total, "git"
	}
	// the review record was read together with the merge, so its opening time comes first
	opened := review.CreatedAt
	if opened == "" && pull != nil {
		opened = pull.CreatedAt
	}
	if opened != "" {
		depth.OpenedAt, depth.MinutesToMerge = &opened, minutesBetween(opened, change.MergedAt)
	}
	if depth.ChangedLines != 0 {
		depth.CommentsPer100Lines = new(textutil.Round(float64(review.ReviewComments*100)/float64(depth.ChangedLines), 3))
	}
	// a list of reviews that was cut can hold only those of bots, so its number of comments is a lower bound, not a zero
	depth.Thin = !depth.Bot && depth.ReviewsComplete && rule.Thin(depth.Approvals, depth.CommentsPer100Lines, depth.ChangedLines)
	return depth
}

// minutesBetween returns the whole minutes from start to end, nil when one cannot be read or end is the earlier one.
func minutesBetween(start, end string) *int {
	from, err := isotime.Parse(start)
	if err != nil {
		return nil
	}
	to, err := isotime.Parse(end)
	if err != nil || to.Before(from) {
		return nil
	}
	return new(int(to.Sub(from) / time.Minute))
}

func reviewSummary(p kind.ChangeReview) string {
	text := fmt.Sprintf("Pull request #%d was merged with %s and %s on %d changed lines", p.PRNumber,
		textutil.Count(p.Approvals, "approval"), textutil.Count(p.ReviewComments, "review comment"), p.ChangedLines)
	if p.MinutesToMerge != nil {
		text += fmt.Sprintf(", %d minutes after it was opened", *p.MinutesToMerge)
	}
	switch {
	case p.Bot:
		text += "; a bot opened it"
	case p.Thin:
		text += "; it counts as thinly reviewed"
	}
	return text + "."
}

// lineCounter adds up the changed lines of commits.
type lineCounter struct {
	layout  *config.Layout
	commits map[string][]kind.ChangedFile // by hash
	places  map[string]place              // by path
}

type place struct {
	production bool
	module     string
}

// changedLines are the lines of one change. modules and files hold only lines added to production files.
type changedLines struct {
	total          int
	modules, files map[string]int
}

func newLineCounter(layout *config.Layout, commits []commitNote) lineCounter {
	c := lineCounter{layout: layout, commits: make(map[string][]kind.ChangedFile, len(commits)), places: make(map[string]place)}
	for _, commit := range commits {
		c.commits[commit.Payload.SHA] = commit.Payload.Files
	}
	return c
}

func (c lineCounter) of(commits []string) changedLines {
	lines := changedLines{modules: make(map[string]int), files: make(map[string]int)}
	for _, sha := range commits {
		for _, file := range c.commits[sha] {
			lines.total += file.Added + file.Deleted
			if file.Added == 0 {
				continue
			}
			at := c.placeOf(file.Path)
			if !at.production {
				continue
			}
			lines.files[file.Path] += file.Added
			if at.module != "" {
				lines.modules[at.module] += file.Added
			}
		}
	}
	return lines
}

func (c lineCounter) placeOf(path string) place {
	at, known := c.places[path]
	if !known {
		at.production = c.layout.Role(path) == config.RoleProduction
		at.module, _ = c.layout.Module(path)
		c.places[path] = at
	}
	return at
}
