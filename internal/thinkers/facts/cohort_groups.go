package facts

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/reviewrule"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

// cohorts compares groups of the changes after the cutoff.
func (r *cohortRun) cohorts(ctx context.Context) (kind.Cohorts, error) {
	paths, err := r.paths(ctx)
	if err != nil {
		return kind.Cohorts{}, err
	}
	signals, err := r.rc.Inputs[kind.AISignal](ctx, "change.ai_signal")
	if err != nil {
		return kind.Cohorts{}, err
	}
	markers := make(map[string]bool, len(signals))
	for _, signal := range signals {
		markers[signal.Payload.ChangeRef] = true
	}
	m := cohortMeasure{end: r.end, hot: r.hot, paths: paths, reworked: reworkedChanges(r.later, paths)}
	marked, unmarked := split(r.later, func(change datedChange) bool { return isMarked(change.Change, markers) })
	groups := kind.Cohorts{Marked: m.group(marked, len(r.later)), Unmarked: m.group(unmarked, len(r.later))}
	if len(marked) > 0 {
		first, last := marked[0].at, marked[len(marked)-1].at
		same, _ := split(unmarked, func(change datedChange) bool { return !change.at.Before(first) && !change.at.After(last) })
		groups.UnmarkedSamePeriod = m.group(same, len(r.later))
	}
	if len(r.reviews) == 0 {
		return groups, nil
	}
	// rework still counts a later touch by any change: the record decides the group, not the follow-up
	based, _ := split(r.later, func(change datedChange) bool {
		review, recorded := r.reviews[change.ChangeID]
		return recorded && !review.Bot
	})
	thin, reviewed := split(based, func(change datedChange) bool { return r.reviews[change.ChangeID].Thin })
	groups.ThinReview, groups.Reviewed = m.group(thin, len(based)), m.group(reviewed, len(based))
	groups.ThinReview.Base, groups.Reviewed.Base = new(len(based)), new(len(based))
	return groups, nil
}

func split(group []datedChange, holds func(datedChange) bool) (yes, no []datedChange) {
	for _, change := range group {
		if holds(change) {
			yes = append(yes, change)
		} else {
			no = append(no, change)
		}
	}
	return yes, no
}

func isMarked(change kind.Change, markers map[string]bool) bool {
	return markers[change.ChangeID] || (change.PRNumber != nil && markers[fmt.Sprintf("pr:%d", *change.PRNumber)]) ||
		slices.ContainsFunc(change.Commits, func(sha string) bool { return markers[commitRef(sha)] })
}

// paths returns the files of the changes after the cutoff by change id, as the commit notes record them.
func (r *cohortRun) paths(ctx context.Context) (map[string][]string, error) {
	notes, err := r.rc.Board.Notes(ctx, board.Query{Kind: "git.commit"})
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]bool)
	for _, change := range r.later {
		for _, sha := range change.Commits {
			wanted[sha] = true
		}
	}
	files := make(map[string][]committedFile, len(wanted))
	for _, n := range notes {
		commit, err := note.PayloadOf[commitFiles](n)
		if err != nil {
			return nil, err
		}
		if wanted[commit.SHA] {
			files[commit.SHA] = commit.Files
		}
	}
	paths := make(map[string][]string, len(r.later))
	for _, change := range r.later {
		var touched []string
		for _, sha := range change.Commits {
			for _, file := range files[sha] {
				touched = append(touched, file.Path)
			}
		}
		paths[change.ChangeID] = touched
	}
	return paths, nil
}

// commitFiles is the part of a git.commit the cohorts need. They read every commit of the history.
type commitFiles struct {
	SHA   string          `json:"sha"`
	Files []committedFile `json:"files"`
}

type committedFile struct {
	Path string `json:"path"`
}

// reworkedChanges returns the changes with a file that another change touched again within the time of follow-up. The
// first later touch of a file is enough to decide.
func reworkedChanges(dated []datedChange, paths map[string][]string) map[string]bool {
	reworked := make(map[string]bool)
	nextTouch := make(map[string]time.Time)
	for end := len(dated); end > 0; {
		at := dated[end-1].at
		start := end - 1
		for start > 0 && dated[start-1].at.Equal(at) {
			start--
		}
		// changes merged at the same time do not rework each other
		for _, change := range dated[start:end] {
			reworked[change.ChangeID] = slices.ContainsFunc(paths[change.ChangeID], func(path string) bool {
				next, touched := nextTouch[path]
				return touched && next.Sub(at) <= followUp
			})
		}
		for _, change := range dated[start:end] {
			for _, path := range paths[change.ChangeID] {
				nextTouch[path] = at
			}
		}
		end = start
	}
	return reworked
}

// cohortMeasure is what the measures of a group are read from.
type cohortMeasure struct {
	end      time.Time
	hot      map[string]bool // nil: not measured
	paths    map[string][]string
	reworked map[string]bool
}

func (m cohortMeasure) group(group []datedChange, base int) *kind.Cohort {
	cohort := &kind.Cohort{
		N: len(group), Share: stats.Ratio(len(group), base),
		MedianFilesPerChange: medianFiles(group), ShareMultiModule: shareMultiModule(group),
	}
	if len(group) > 0 {
		cohort.FirstChange = new(isotime.FormatExact(group[0].at))
		cohort.LastChange = new(isotime.FormatExact(group[len(group)-1].at))
	}
	if m.hot != nil {
		cohort.ShareHotspot = shareWhere(group, func(change datedChange) bool {
			return slices.ContainsFunc(m.paths[change.ChangeID], func(path string) bool { return m.hot[path] })
		})
	}
	eligible, _ := split(group, func(change datedChange) bool { return !change.at.After(m.end.Add(-followUp)) })
	cohort.ReworkEligible = len(eligible)
	cohort.ReworkShare = shareWhere(eligible, func(change datedChange) bool { return m.reworked[change.ChangeID] })
	return cohort
}

// review says how the changes were reviewed: after the cutoff as a whole, and per quarter of the whole window.
func (r *cohortRun) review() *kind.CohortReview {
	rule := reviewrule.Of(r.rc.Repo.Ranking.Thresholds)
	review := &kind.CohortReview{
		Rule: kind.ThinReviewRule{
			MinLines: float64(rule.MinLines), MaxApprovals: float64(rule.MaxApprovals), MaxCommentsPer100Lines: rule.MaxCommentsPer100,
		},
		Coverage: kind.CohortReviewCoverage{Changes: len(r.later)},
	}
	c := &review.Coverage
	for _, change := range r.later {
		if change.PRNumber != nil {
			c.PullRequestChanges++
		}
		record, found := r.reviews[change.ChangeID]
		if !found {
			continue
		}
		c.WithRecord++
		if record.Bot {
			c.BotPullRequests++
		}
	}
	c.Base = c.WithRecord - c.BotPullRequests
	c.ShareWithRecord = stats.Ratio(c.WithRecord, len(r.later))
	for begin := isotime.QuarterStart(r.start); !begin.After(r.end); begin = isotime.NextQuarter(begin) {
		review.Quarters = append(review.Quarters, r.quarter(begin))
	}
	return review
}

// quarter counts the changes of one calendar quarter inside the window.
func (r *cohortRun) quarter(begin time.Time) kind.ReviewQuarter {
	stop := isotime.NextQuarter(begin)
	from, to := begin, stop
	if r.start.After(from) {
		from = r.start
	}
	if r.end.Before(to) {
		to = r.end
	}
	q := kind.ReviewQuarter{
		Quarter: isotime.Quarter(begin), From: isotime.FormatExact(from), To: isotime.FormatExact(to),
		Partial: begin.Before(r.start) || r.end.Before(stop),
	}
	var people []kind.ChangeReview
	var minutes []int
	for _, change := range r.dated {
		if change.at.Before(from) || !change.at.Before(stop) || change.at.After(r.end) {
			continue
		}
		q.Changes++
		record, found := r.reviews[change.ChangeID]
		if !found {
			continue
		}
		q.WithRecord++
		if record.Bot {
			q.BotPullRequests++
			continue
		}
		people = append(people, record)
		q.ChangedLines += record.ChangedLines
		q.ReviewComments += record.ReviewComments
		if record.MinutesToMerge != nil {
			minutes = append(minutes, *record.MinutesToMerge)
		}
	}
	q.MergedPullRequests = len(people)
	q.ReviewCommentsPer100Lines = stats.Ratio(q.ReviewComments*100, q.ChangedLines)
	q.MedianMinutesToMerge = medianOf(minutes)
	q.ShareThin = shareWhere(people, func(r kind.ChangeReview) bool { return r.Thin })
	q.ShareSelfMerged = shareWhere(people, func(r kind.ChangeReview) bool { return r.SelfMerge })
	q.ShareWithoutApproval = shareWhere(people, func(r kind.ChangeReview) bool { return r.Approvals == 0 })
	return q
}

func reviewCaveats(review *kind.CohortReview) []string {
	rule, coverage := review.Rule, review.Coverage
	caveats := []string{
		"Review measures describe the review activity GitHub recorded, not what caused it and not its quality.",
		"Inline review comments are not the only form of review: an approval after reading, a talk or pair work leave no comment.",
		fmt.Sprintf("Thinly reviewed means at least %s changed lines, at most %s %s and at most %s inline review comments per 100 "+
			"changed lines. Bots do not count as reviewers.", textutil.Number(rule.MinLines), textutil.Number(rule.MaxApprovals),
			textutil.Plural(int(rule.MaxApprovals), "approval", "approvals"), textutil.Number(rule.MaxCommentsPer100Lines)),
		fmt.Sprintf("%d of the %d changes after the cutoff have a review record. Lone commits and pull requests missing from the "+
			"cache are in neither review group, so a missing record never counts as unreviewed.", coverage.WithRecord, coverage.Changes),
		"Changed lines are the additions and deletions GitHub reports for the whole pull request, tests and generated files included.",
	}
	if coverage.BotPullRequests > 0 {
		caveats = append(caveats, fmt.Sprintf("%d pull requests opened by bots are left out of the review groups.", coverage.BotPullRequests))
	}
	if last := len(review.Quarters) - 1; last >= 0 && review.Quarters[last].Partial {
		caveats = append(caveats, "The last quarter ends at the later snapshot and is partial.")
	}
	return caveats
}
