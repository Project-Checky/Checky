package facts

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

const (
	yearMonths      = 12 // long enough for a stable spread, short enough to be current
	flowSourceLimit = 50 // as team.harmony: the newest notes the figures rest on, not one link per change
)

// mergeTimes are the buckets of the merge time with their upper limit in minutes, which is not included. The last one has
// none.
var mergeTimes = []struct {
	label string
	limit int
}{
	{"under 1 hour", 60}, {"1 to 4 hours", 4 * 60}, {"4 to 24 hours", 24 * 60},
	{"1 to 3 days", 3 * 24 * 60}, {"3 to 7 days", 7 * 24 * 60}, {"over 7 days", 0},
}

// flowFacts writes each reviewed pull request as a point without identity, and the time from merge to release
// (docs/adr/0338). The export holds a change and a review record only when another note points to it, so this thinker
// reads them all and writes one note that the export carries whole.
//
// reviews: the review records of people merged in the twelve calendar months up to the newest of them. The points carry
// no number, title, author or time, so no point leads back to a pull request or a person.
//
// release: link.change names for every change the first release published at or after its merge. A release is known by its
// name, and its date is the earliest event with that name. A change whose release name has no event is left out of the
// lead time, and so is a change merged before the first release on the board: an earlier release that is not on the
// board may hold it. A change with no release name is unreleased.
//
// Privacy (docs/adr/0314, 0326): the records hold logins; they are read to count and never written, and the sources of the
// note are not exported.
type flowFacts struct{}

func (flowFacts) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "flow.facts", Version: "1.0.0", Type: thinker.Deterministic, Level: 3, Stage: 4, Frame: note.RepoFrame,
		Consumes: slices.Concat(thinker.Needs("change"), thinker.Optional("change.review", "deploy.event")),
		Produces: []string{"flow.facts"},
	}
}

func (flowFacts) Run(ctx context.Context, rc *thinker.Run) error {
	merged, err := mergedByID(ctx, rc)
	if err != nil {
		return err
	}
	if len(merged) == 0 {
		rc.Logf("no merged change on the board, no note")
		return nil
	}
	records, err := rc.Inputs[kind.ChangeReview](ctx, "change.review")
	if err != nil {
		return err
	}
	events, err := rc.Inputs[kind.DeployEvent](ctx, "deploy.event")
	if err != nil {
		return err
	}
	payload := kind.FlowFacts{
		WindowFrom: isotime.Format(merged[0].Time), WindowTo: isotime.Format(merged[len(merged)-1].Time),
	}
	var reviewSources, releaseSources []string
	if len(records) == 0 {
		rc.Logf("no change.review note, reviews is null")
	} else {
		payload.Reviews, reviewSources = reviewFlow(records)
	}
	if releases := datedReleases(events); len(releases) == 0 {
		rc.Logf("no release event on the board, release is null")
	} else {
		flow, left := releaseFlow(releases, merged)
		payload.Release, releaseSources = &flow, newestReleases(releases)
		rc.Logf("%d releases; left out of the lead time: %d changes with an unknown release, %d merged before the first release on the board",
			len(releases), left.unknown, left.early)
	}
	summary := flowSummary(payload)
	sources := slices.Concat(releaseSources, reviewSources)
	for _, n := range slices.Backward(merged) {
		if len(sources) >= flowSourceLimit {
			break
		}
		sources = append(sources, n.ID)
	}
	draft := rc.Draft("flow.facts", summary, payload, aboutRepo(rc))
	draft.ValidFrom = payload.WindowTo
	if _, err := rc.Emit(draft, thinker.From(sources[:min(flowSourceLimit, len(sources))]...)); err != nil {
		return err
	}
	rc.Logf("%s", summary)
	return nil
}

// mergedByID returns the merged changes, the oldest first and by change id at the same time.
func mergedByID(ctx context.Context, rc *thinker.Run) ([]mergedChange, error) {
	all, err := rc.Inputs[kind.Change](ctx, "change")
	if err != nil {
		return nil, err
	}
	merged := changes.ByTime(all, mergedAt)
	slices.SortStableFunc(merged, func(a, b mergedChange) int {
		return cmp.Or(a.Time.Compare(b.Time), cmp.Compare(a.Payload.ChangeID, b.Payload.ChangeID))
	})
	return merged, nil
}

func flowSummary(p kind.FlowFacts) string {
	var parts []string
	if r := p.Reviews; r != nil {
		parts = append(parts, fmt.Sprintf("%d reviewed pull requests in %d months, %d thinly", r.PRs, yearMonths, r.Thin))
	}
	if r := p.Release; r != nil {
		parts = append(parts, fmt.Sprintf("%d releases, %d merged changes not released yet", r.Releases, r.Unreleased))
	}
	if len(parts) == 0 {
		return "Review and release flow: no review records and no releases on the board."
	}
	return "Review and release flow: " + strings.Join(parts, "; ") + "."
}

// mergeTimeBucket returns the index of the bucket that holds a number of minutes.
func mergeTimeBucket(minutes int) int {
	last := len(mergeTimes) - 1
	for i, bucket := range mergeTimes[:last] {
		if minutes < bucket.limit {
			return i
		}
	}
	return last
}

// reviewFlow returns the points of the last year and the ids of their records, the newest first.
func reviewFlow(records []thinker.Note[kind.ChangeReview]) (flow *kind.ReviewFlow, sources []string) {
	people := slices.DeleteFunc(slices.Clone(records), func(n thinker.Note[kind.ChangeReview]) bool { return n.Payload.Bot })
	dated := changes.ByTime(people, func(r kind.ChangeReview) string { return r.MergedAt })
	slices.SortStableFunc(dated, func(a, b changes.Dated[kind.ChangeReview]) int {
		return cmp.Or(a.Time.Compare(b.Time), cmp.Compare(a.Payload.ChangeID, b.Payload.ChangeID))
	})
	flow = &kind.ReviewFlow{Months: yearMonths}
	for _, bucket := range mergeTimes {
		flow.MergeTime.Buckets = append(flow.MergeTime.Buckets, kind.MergeTimeBucket{Label: bucket.label})
	}
	if len(dated) == 0 {
		return flow, nil
	}
	year := changes.Window{End: dated[len(dated)-1].Time}
	year.Start = changes.MonthsBefore(year.End, yearMonths)
	flow.From, flow.To = new(isotime.Format(year.Start)), new(isotime.Format(year.End))
	var timed []int
	for _, n := range slices.Backward(dated) {
		if !year.Holds(n.Time) {
			break // sorted by time
		}
		r := n.Payload
		sources = append(sources, n.ID)
		flow.PRs++
		flow.Points = append(flow.Points, kind.ReviewPoint{
			Lines: r.ChangedLines, Comments: r.ReviewComments, Thin: r.Thin, Minutes: r.MinutesToMerge,
		})
		if r.Thin {
			flow.Thin++
		}
		if r.MinutesToMerge != nil {
			timed = append(timed, *r.MinutesToMerge)
			flow.MergeTime.Buckets[mergeTimeBucket(*r.MinutesToMerge)].PRs++
		}
	}
	slices.SortFunc(flow.Points, comparePoints)
	flow.MergeTime.MedianMinutes, flow.MergeTime.P90Minutes = minutesAt(timed, 0.5), minutesAt(timed, 0.9)
	return flow, sources
}

func comparePoints(a, b kind.ReviewPoint) int {
	return cmp.Or(cmp.Compare(a.Lines, b.Lines), cmp.Compare(a.Comments, b.Comments), compareMinutes(a.Minutes, b.Minutes),
		cmp.Compare(asInt(a.Thin), asInt(b.Thin)))
}

// compareMinutes puts an unknown time last.
func compareMinutes(a, b *int) int {
	if a == nil || b == nil {
		return cmp.Compare(asInt(a == nil), asInt(b == nil))
	}
	return cmp.Compare(*a, *b)
}

func asInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func minutesAt(timed []int, percentile float64) *int {
	value, ok := stats.Quantile(timed, percentile)
	if !ok {
		return nil
	}
	return new(textutil.RoundInt(value))
}

type release = changes.Dated[kind.DeployEvent]

// datedReleases returns the earliest event of every release name.
func datedReleases(events []thinker.Note[kind.DeployEvent]) map[string]release {
	dated := make(map[string]release)
	for _, n := range events {
		at, err := isotime.Parse(n.Payload.CreatedAt)
		if n.Payload.Type != kind.DeployRelease || n.Payload.Name == "" || err != nil {
			continue
		}
		if known, found := dated[n.Payload.Name]; !found || at.Before(known.Time) {
			dated[n.Payload.Name] = release{Note: n, Time: at}
		}
	}
	return dated
}

func newestReleases(releases map[string]release) []string {
	newest := slices.SortedFunc(maps.Values(releases), func(a, b release) int {
		return cmp.Or(b.Time.Compare(a.Time), cmp.Compare(b.ID, a.ID))
	})
	ids := make([]string, len(newest))
	for i, n := range newest {
		ids[i] = n.ID
	}
	return ids
}

// leftOut counts the changes without a lead time.
type leftOut struct {
	unknown, early int
}

func releaseFlow(releases map[string]release, merged []mergedChange) (kind.ReleaseFlow, leftOut) {
	byDate := slices.SortedFunc(maps.Values(releases), func(a, b release) int {
		return cmp.Or(a.Time.Compare(b.Time), cmp.Compare(a.Payload.Name, b.Payload.Name))
	})
	first, last := byDate[0].Time, byDate[len(byDate)-1]
	flow := kind.ReleaseFlow{
		Releases: len(releases), Last: kind.NamedRelease{Name: last.Payload.Name, Date: isotime.Day(last.Time)},
	}
	var left leftOut
	var quarters []string
	leadTimes := make(map[string][]float64) // quarter -> days from merge to release
	for _, n := range merged {
		quarter := isotime.Quarter(n.Time)
		if len(quarters) == 0 || quarters[len(quarters)-1] != quarter {
			quarters = append(quarters, quarter)
		}
		if n.Payload.Release == nil || *n.Payload.Release == "" {
			flow.Unreleased++
			continue
		}
		released, known := releases[*n.Payload.Release]
		switch {
		case !known:
			left.unknown++
		case n.Time.Before(first):
			left.early++
		default:
			leadTimes[quarter] = append(leadTimes[quarter], days(max(0, released.Time.Sub(n.Time))))
		}
	}
	published := make(map[string]int)
	for _, n := range byDate {
		published[isotime.Quarter(n.Time)]++
	}
	current := quarters[len(quarters)-1]
	for _, quarter := range quarters {
		row := kind.ReleaseQuarter{
			Quarter: quarter, Changes: len(leadTimes[quarter]), Releases: published[quarter], Partial: quarter == current,
		}
		median, ok := stats.Quantile(leadTimes[quarter], 0.5)
		row.MedianDays = rounded(median, ok, 1)
		p90, ok := stats.Quantile(leadTimes[quarter], 0.9)
		row.P90Days = rounded(p90, ok, 1)
		flow.Rows = append(flow.Rows, row)
	}
	return flow, left
}
