package findings

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/finding"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/reviewrule"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

const (
	maxReviewEvidence = 20 // review notes per finding, the measures count all of them
	maxReviewPlaces   = 3
)

// detectorReview finds thinly reviewed lines that land in a module much else depends on.
//
// A finding per module, not per file: a file finding fired on dozens of files of the same busy module, and the question a
// reader asks is where unread code piles up. The finding fires for a module when, in the review_thin_window_days before
// the snapshot,
//
//   - the module is at or above review_thin_reach_percentile of the module fan-in (the reach rank.score reads for a
//     module finding),
//   - at least review_thin_min_module_lines lines were added to its production files by thinly reviewed pull requests
//     (the rule of review.depth), and
//   - these are at least the share review_thin_min_share of the lines added there by pull requests with a review record.
//     Changes without a record and pull requests of bots count neither way.
//
// The window ends at the snapshot, so every snapshot has its own count. Locations are the start of the files that took
// the most of these lines. The evidence is the review notes of the largest of these pull requests, each of which leads to
// its change and its pull request (docs/adr/0281).
type detectorReview struct{}

func (detectorReview) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "detector.review", Version: "1.1.0", Type: thinker.Deterministic, Level: 2, Stage: 3,
		Frame:    note.SnapshotFrame,
		Consumes: thinker.Needs("change.review", "metric.value"),
		Produces: []string{"finding.candidate"},
	}
}

func (detectorReview) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	t := rc.Repo.Ranking.Thresholds
	return map[string]any{
		"window_days": t.ReviewThinWindowDays, "reach_percentile": t.ReviewThinReachPercentile,
		"min_module_lines": t.ReviewThinMinModuleLines, "min_share": t.ReviewThinMinShare,
		"rule": reviewrule.Of(t), "cap": rc.Repo.Limits.MaxCandidatesPerDetector,
	}, nil
}

func (detectorReview) Run(ctx context.Context, rc *thinker.Run) error {
	metrics, err := stats.ReadMetrics(ctx, rc, rc.Frame.Key)
	if err != nil {
		return err
	}
	d := reviewInput{rc: rc, thresholds: rc.Repo.Ranking.Thresholds, metrics: metrics, fanIn: metrics.Values("module.fan_in")}
	if len(d.fanIn) == 0 {
		rc.Logf("%s: no module fan-in at this snapshot, nothing to place", rc.Frame.Label)
		return nil
	}
	if err := d.read(ctx); err != nil {
		return err
	}
	written, err := finding.Write(rc, d.drafts())
	if err != nil {
		return err
	}
	rc.Logf("%s: %d pull requests with a review record in the window, %s", rc.Frame.Label, d.reviews, written)
	return nil
}

// reviewInput is what detector.review reads of one snapshot.
type reviewInput struct {
	rc         *thinker.Run
	thresholds config.Thresholds
	metrics    *stats.Metrics
	fanIn      map[string]float64 // per module
	loc        map[string]float64 // per file
	present    map[string]float64 // the files of the snapshot, empty when they are not known
	start      time.Time          // of the window, which ends at the snapshot

	reviews int                     // pull requests in the window
	added   map[string]int          // per module: lines with a review record
	thin    map[string][]thinReview // per module
}

// thinReview is a thinly reviewed pull request with the lines it added to one module.
type thinReview struct {
	lines int
	note  thinker.Note[kind.ChangeReview]
}

func (d *reviewInput) read(ctx context.Context) error {
	var err error
	if d.loc, err = d.metrics.Rows("file.loc"); err != nil {
		return err
	}
	if d.present, err = d.metrics.Rows("file.reach"); err != nil {
		return err
	}
	if len(d.present) == 0 {
		d.present = d.loc
	}
	end, err := isotime.Parse(d.rc.Frame.Date)
	if err != nil {
		return fmt.Errorf("the date of the snapshot: %w", err)
	}
	d.start = end.Add(-time.Duration(d.thresholds.ReviewThinWindowDays) * 24 * time.Hour)
	reviews, err := d.rc.Inputs[kind.ChangeReview](ctx, "change.review")
	if err != nil {
		return err
	}
	d.added, d.thin = make(map[string]int), make(map[string][]thinReview)
	for _, review := range reviews {
		if review.Payload.Bot {
			continue
		}
		merged, err := isotime.Parse(review.Payload.MergedAt)
		if err != nil {
			return fmt.Errorf("the merge time of %s: %w", review.Payload.ChangeID, err)
		}
		if !merged.After(d.start) || merged.After(end) {
			continue
		}
		d.reviews++
		for module, lines := range review.Payload.ModuleAdded {
			d.added[module] += lines
			if review.Payload.Thin {
				d.thin[module] = append(d.thin[module], thinReview{lines, review})
			}
		}
	}
	return nil
}

func (d *reviewInput) drafts() []finding.Draft {
	reach := stats.PercentileRanks(d.fanIn)
	var drafts []finding.Draft
	for _, module := range slices.Sorted(maps.Keys(d.thin)) {
		rank, known := reach[module]
		if !known || rank < d.thresholds.ReviewThinReachPercentile {
			continue
		}
		pile := thinPile{
			module: module, added: d.added[module], maxApprovals: d.thresholds.ReviewThinMaxApprovals,
			fanIn: int(d.fanIn[module]), modules: len(d.fanIn),
			reviews: slices.SortedStableFunc(slices.Values(d.thin[module]), func(a, b thinReview) int {
				return cmp.Or(cmp.Compare(b.lines, a.lines), cmp.Compare(a.note.Payload.PRNumber, b.note.Payload.PRNumber))
			}),
		}
		for _, review := range pile.reviews {
			pile.lines += review.lines
			pile.comments += review.note.Payload.ReviewComments
			if review.note.Payload.Approvals == 0 {
				pile.unapproved++
			}
			if review.note.Payload.SelfMerge {
				pile.selfMerged++
			}
		}
		if pile.lines < d.thresholds.ReviewThinMinModuleLines || pile.share() < d.thresholds.ReviewThinMinShare {
			continue
		}
		drafts = append(drafts, d.draft(pile, rank))
	}
	return drafts
}

func (d *reviewInput) draft(pile thinPile, reach float64) finding.Draft {
	module, t := pile.module, d.thresholds
	rank := 1 // of the fan-in, equal values share the better place
	for _, value := range d.fanIn {
		if value > d.fanIn[module] {
			rank++
		}
	}
	pulls := len(pile.reviews)
	title := fmt.Sprintf("%s took %s lines through %s", module, textutil.Thousands(pile.lines), counted(pulls, "thinly reviewed pull request"))
	summary := fmt.Sprintf("%s in the %d days up to %s. That is %s%% of the %s lines added to %s by pull requests with a review record in "+
		"that time. Of these pull requests %d had no approval and %d %s merged by the author; together they drew %s. %s ranks %d of %d "+
		"modules by fan-in (modules that depend on it). Thinly reviewed means at most %s and at most %s review comments per 100 changed "+
		"lines, on a pull request of at least %d changed lines.",
		title, t.ReviewThinWindowDays, textutil.Truncate(d.rc.Frame.Date, 10), textutil.Percent(pile.share(), 0), textutil.Thousands(pile.added), module,
		pile.unapproved, pile.selfMerged, textutil.Plural(pile.selfMerged, "was", "were"), counted(pile.comments, "review comment"),
		module, rank, pile.modules, counted(t.ReviewThinMaxApprovals, "approval"), textutil.Number(t.ReviewThinMaxCommentsPer100), t.ReviewThinMinLines)

	draft := finding.Draft{
		Key: module, Strength: []float64{float64(pile.lines) * reach}, Summary: summary,
		Finding: kind.FindingCandidate{
			Detector: kind.DetectorThinReview, Category: kind.CategoryChangeRisk, Title: title,
			Impact: pile.impact(), Action: pile.action(), Modules: []string{module},
			Measures: kind.ObjectOf(kind.ThinReviewMeasures{
				ThinLines: pile.lines, AddedLines: pile.added, ThinShare: textutil.Round(pile.share(), 4), ThinPullRequests: pulls,
				WithoutApproval: pile.unapproved, SelfMerged: pile.selfMerged, ReviewComments: pile.comments, FanIn: pile.fanIn,
				FanInRank: rank, Modules: pile.modules, ReachPercentile: reach, WindowFrom: isotime.Format(d.start), WindowTo: d.rc.Frame.Date,
			}),
		},
	}
	draft.Finding.Locations, draft.Finding.Files = d.places(pile)
	var numbers []int
	for _, review := range pile.reviews[:min(maxReviewEvidence, pulls)] {
		numbers = append(numbers, review.note.Payload.PRNumber)
		draft.Evidence = append(draft.Evidence, finding.Evidence{Note: review.note.ID, Selector: review.note.Payload.ChangeID})
	}
	draft.Finding.Details = kind.ObjectOf(kind.ThinReviewDetails{PullRequests: numbers})
	draft.Evidence = append(draft.Evidence, finding.Evidence{Note: d.metrics.Modules["module.fan_in"][module].ID, Selector: module})
	return draft
}

// places returns the files of the module that took the most of the lines.
func (d *reviewInput) places(pile thinPile) (locations []kind.Location, paths []string) {
	lines := make(map[string]int)
	for _, review := range pile.reviews {
		for path, count := range review.note.Payload.FileAdded {
			_, exists := d.present[path]
			if module, _ := d.rc.Repo.Layout.Module(path); module == pile.module && (exists || len(d.present) == 0) {
				lines[path] += count
			}
		}
	}
	paths = slices.SortedFunc(maps.Keys(lines), func(a, b string) int {
		return cmp.Or(cmp.Compare(lines[b], lines[a]), strings.Compare(a, b))
	})
	paths = paths[:min(maxReviewPlaces, len(paths))]
	for _, path := range paths {
		end := finding.HeadLines
		if loc := int(d.loc[path]); loc > 0 {
			end = min(end, loc)
		}
		locations = append(locations, kind.Location{
			Path: path, Start: 1, End: end, Role: fmt.Sprintf("took %s of these lines", textutil.Thousands(lines[path])),
		})
	}
	return locations, paths
}

// thinPile is the thinly reviewed pull requests of one module and what they add up to.
//
// Its two texts, the risk and a next step, follow from the measures alone, so a page can show them for every thin_review
// finding, judged by a model or not.
type thinPile struct {
	module       string
	reviews      []thinReview // the most lines first
	lines        int
	added        int // lines of all pull requests with a review record
	unapproved   int
	selfMerged   int
	comments     int
	fanIn        int
	modules      int // of the snapshot
	maxApprovals int // of a thin review
}

func (p thinPile) share() float64 { return float64(p.lines) / float64(p.added) }

// impact says why the finding matters. It says what the module carries, not that the lines are wrong.
func (p thinPile) impact() string {
	drew := "no inline review comment"
	if p.comments != 0 {
		drew = counted(p.comments, "inline review comment") + " in all"
	}
	where, reach := p.module+", which no other module depends on yet", "stays in that module for now"
	if p.fanIn > 0 {
		where = fmt.Sprintf("%s, which %d of the %d other modules %s on", p.module, p.fanIn, p.modules-1, textutil.Plural(p.fanIn, "depends", "depend"))
		if p.modules == 2 {
			where = p.module + ", which the only other module depends on"
		}
		reach = "can reach that module"
		if p.fanIn != 1 {
			reach = fmt.Sprintf("can reach those %d modules", p.fanIn)
		}
	}
	return fmt.Sprintf("%s lines that %s and that drew %s landed in %s. A mistake in them %s, and the review record shows next to no "+
		"discussion of them.", textutil.Thousands(p.lines), p.approvedBy(), drew, where, reach)
}

func (p thinPile) approvedBy() string {
	switch p.maxApprovals {
	case 0:
		return "nobody approved"
	case 1:
		return "at most one person approved"
	default:
		return fmt.Sprintf("at most %d people approved", p.maxApprovals)
	}
}

func (p thinPile) action() string {
	approvals := fmt.Sprintf("at least %d approvals", p.maxApprovals+1)
	switch p.maxApprovals {
	case 0:
		approvals = "an approval"
	case 1:
		approvals = "a second approval"
	}
	largest := p.reviews[0]
	read := "Read the largest of these pull requests after the fact, starting with #%d (%s lines added to %s)"
	if len(p.reviews) == 1 {
		read = "Read pull request #%d after the fact (%s lines added to %s)"
	}
	return fmt.Sprintf(read+", or require %s for changes to %s.",
		largest.note.Payload.PRNumber, textutil.Thousands(largest.lines), p.module, approvals, p.module)
}

// counted is textutil.Count with the thousands grouped.
func counted(count int, noun string) string {
	return textutil.Thousands(count) + " " + textutil.Plural(count, noun, noun+"s")
}
