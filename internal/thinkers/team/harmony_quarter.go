package team

import (
	"fmt"
	"math"
	"time"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

// quarter is a calendar quarter as the note states it, with what only the reasons read.
type quarter struct {
	note    kind.HarmonyQuarter
	records []record
	bases   map[basis]int
}

// measureQuarters returns every quarter from the one of start to the one of end, the oldest first.
func measureQuarters(records []record, sources activity, rules config.HarmonyRules, start, end time.Time) []quarter {
	var quarters []quarter
	for begin := isotime.QuarterStart(start); !begin.After(end); begin = isotime.NextQuarter(begin) {
		stop := isotime.NextQuarter(begin)
		var inside []record
		for _, r := range records {
			if !r.merged.Before(begin) && r.merged.Before(stop) {
				inside = append(inside, r)
			}
		}
		q := measureQuarter(inside, sources, rules)
		q.note.Quarter = isotime.Quarter(begin)
		q.note.Partial = begin.Before(start) || end.Before(stop)
		q.note.From, q.note.To = isotime.FormatExact(latest(begin, start)), isotime.FormatExact(earliest(stop, end))
		quarters = append(quarters, q)
	}
	return quarters
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func measureQuarter(records []record, sources activity, rules config.HarmonyRules) quarter {
	sums := sumReviews(records)
	crew := countPeople(records, sources.reviews)
	voice := countTones(records, sources, rules)
	pulls := len(records)

	values := map[string]*float64{
		reviewersPerPR:       stats.Ratio(sums.reviewers, pulls),
		shareChangesAsked:    stats.Ratio(sums.changesAsked, pulls),
		threadsPerPR:         stats.Ratio(sums.threads, pulls),
		commentsPer100Lines:  stats.Ratio(sums.comments*100, sums.lines),
		shareSelfMerged:      stats.Ratio(sums.selfMerged, pulls),
		shareWithoutApproval: stats.Ratio(sums.withoutApproval, pulls),
		shareThin:            stats.Ratio(sums.thin, pulls),
		sharePositiveSigns:   stats.Ratio(voice.positive, voice.positive+voice.negative),
		shareWarm:            stats.Ratio(voice.warm, voice.judged),
		shareTense:           stats.Ratio(voice.tense, voice.judged),
		shareThanks:          stats.Ratio(voice.thanks, voice.judged),
	}
	if minutes, ok := stats.Median(sums.minutes); ok {
		values[medianMinutes] = &minutes
	}
	bases := map[basis]int{basisPullRequests: pulls, basisSigns: voice.positive + voice.negative, basisJudged: voice.judged}
	counts := map[string]int{sharePeopleReviewing: 0, effectiveReviewers: 0}
	// Without the logins of every review record a share of people cannot be counted.
	if crew.known == pulls && pulls > 0 {
		values[sharePeopleReviewing] = stats.Ratio(len(crew.reviewers), len(crew.active))
		values[effectiveReviewers] = effectiveCount(crew.pairs)
		counts[sharePeopleReviewing], counts[effectiveReviewers] = len(crew.active), crew.pairCount()
	}

	q := quarter{records: records, bases: bases, note: kind.HarmonyQuarter{
		EnoughPeople: len(crew.active) >= rules.MinPeople, Values: make(map[string]*float64, len(ledger.Signals)),
	}}
	minimum := map[basis]int{
		basisPullRequests: rules.MinPullRequests, basisSigns: rules.MinSigns, basisJudged: rules.MinComments,
	}
	for _, d := range ledger.Signals {
		if _, counted := counts[d.ID]; !counted {
			counts[d.ID] = bases[d.Basis]
		}
		q.note.Values[d.ID] = nil
		if q.note.EnoughPeople && bases[d.Basis] >= minimum[d.Basis] {
			q.note.Values[d.ID] = rounded(values[d.ID])
		}
	}
	// A quarter of too few people states no count either: the base of the share of people is the headcount, and the
	// number of pull requests and pairs would point at the few people there were.
	if q.note.EnoughPeople {
		q.note.MergedPullRequests, q.note.N = pulls, counts
	}
	return q
}

func rounded(value *float64) *float64 {
	if value == nil {
		return nil
	}
	return new(textutil.Round(*value, 6))
}

type reviewSums struct {
	reviewers, changesAsked, threads, comments, lines int
	selfMerged, withoutApproval, thin                 int // pull requests
	minutes                                           []int
}

func sumReviews(records []record) reviewSums {
	var s reviewSums
	for _, r := range records {
		p := r.Payload
		s.reviewers += p.Reviewers
		s.changesAsked += one(p.ChangesRequested > 0)
		s.threads += p.ReviewThreads
		s.comments += p.ReviewComments
		s.lines += p.ChangedLines
		s.selfMerged += one(p.SelfMerge)
		s.withoutApproval += one(p.Approvals == 0)
		s.thin += one(p.Thin)
		if p.MinutesToMerge != nil {
			s.minutes = append(s.minutes, *p.MinutesToMerge)
		}
	}
	return s
}

func one(counts bool) int {
	if counts {
		return 1
	}
	return 0
}

// people are the logins behind a quarter. They are counted here and never written.
type people struct {
	active, reviewers map[string]bool
	pairs             map[string]int // reviewer -> pull requests of others with a review
	known             int            // pull requests with a review record
}

func countPeople(records []record, reviews map[int]kind.PullReview) people {
	p := people{active: make(map[string]bool), reviewers: make(map[string]bool), pairs: make(map[string]int)}
	for _, r := range records {
		if r.Payload.Author != "" {
			p.active[r.Payload.Author] = true
		}
		review, known := reviews[r.Payload.PRNumber]
		if !known {
			continue
		}
		p.known++
		for _, reviewer := range review.Reviewers {
			if reviewer != review.Author {
				p.active[reviewer], p.reviewers[reviewer] = true, true
				p.pairs[reviewer]++
			}
		}
	}
	return p
}

func (p people) pairCount() int {
	total := 0
	for _, pulls := range p.pairs {
		total += pulls
	}
	return total
}

// effectiveCount is 1 / the sum of the squared shares: how many reviewers the work is spread over as if they shared it
// evenly. nil without a review.
func effectiveCount(pairs map[string]int) *float64 {
	total, squares := 0, 0
	for _, pulls := range pairs {
		total += pulls
		squares += pulls * pulls
	}
	if total == 0 {
		return nil
	}
	return new(float64(total) * float64(total) / float64(squares))
}

type tones struct {
	positive, negative          int // reactions and emoji
	judged, warm, tense, thanks int // comments
}

func countTones(records []record, sources activity, rules config.HarmonyRules) tones {
	var t tones
	for _, r := range records {
		number := r.Payload.PRNumber
		d := sources.discussions[number]
		t.positive += d.ReactionsPositive + d.EmojiPositive
		t.negative += d.ReactionsNegative + d.EmojiNegative
		for _, tone := range judged(sources.tones[number], rules) {
			t.judged++
			t.warm += one(tone.Tone == toneWarm)
			t.tense += one(tone.Tone == toneTense)
			t.thanks += one(tone.Thanks != nil && *tone.Thanks >= 0.5)
		}
	}
	return t
}

// signalReader states the signals of the latest full quarter.
type signalReader struct {
	rules              config.HarmonyRules
	full               []quarter // the oldest first
	latest             *quarter  // the last of full, nil without one
	hasLogins, hasTone bool
}

func (r signalReader) read(d signalDefinition) kind.HarmonySignal {
	signal := kind.HarmonySignal{ID: d.ID, Label: d.Label, Group: d.Group, Unit: d.Unit, Movement: kind.MovementNotEnoughData}
	if r.latest == nil {
		signal.Reason = noFullQuarter
		return signal
	}
	name := r.latest.note.Quarter
	signal.Latest = kind.HarmonyLatest{Quarter: &name, Value: r.latest.note.Values[d.ID], N: r.latest.note.N[d.ID]}
	if signal.Latest.Value == nil {
		signal.Reason = r.missing(d)
		return signal
	}
	// the four quarters right before, not the last four with a value: a gap must not reach further back
	before := r.full[:len(r.full)-1]
	var earlier []float64
	for _, q := range before[max(0, len(before)-baselineQuarters):] {
		if value := q.note.Values[d.ID]; value != nil {
			earlier = append(earlier, *value)
		}
	}
	baseline, ok := stats.Median(earlier)
	if !ok {
		signal.Reason = fmt.Sprintf("No full quarter before %s states this value, so there is no baseline.", name)
		return signal
	}
	signal.Baseline = rounded(&baseline)
	signal.Movement = movementOf(signal.Latest.Value, signal.Baseline, r.rules.LevelBand)
	return signal
}

// missing says why the latest quarter does not state a value.
func (r signalReader) missing(d signalDefinition) string {
	name, base := r.latest.note.Quarter, r.latest.bases[d.Basis]
	if !r.latest.note.EnoughPeople {
		return fmt.Sprintf("Fewer than %d people opened or reviewed a pull request in %s, so the quarter states nothing.",
			r.rules.MinPeople, name)
	}
	switch {
	case d.Basis == basisSigns:
		return fmt.Sprintf("Only %d positive or negative reactions and emoji in %s, fewer than %d.", base, name, r.rules.MinSigns)
	case d.Basis == basisJudged && !r.hasTone:
		return toneNotMeasured
	case d.Basis == basisJudged:
		return fmt.Sprintf("Only %d judged comments in %s, fewer than %d.", base, name, r.rules.MinComments)
	case base < r.rules.MinPullRequests:
		return fmt.Sprintf("Only %d pull requests of people were merged in %s, fewer than %d.", base, name, r.rules.MinPullRequests)
	case d.ID != sharePeopleReviewing && d.ID != effectiveReviewers:
		return fmt.Sprintf("No pull request of %s gives this value.", name)
	case r.hasLogins:
		return fmt.Sprintf("Not every pull request of %s has a review record with its reviewers.", name)
	}
	return "No review record names the reviewers, so people cannot be counted."
}

// movementOf returns up or down against the baseline, or level within the band around it. The band is relative.
//
// Around zero a relative band is none: one tense comment in thirty would count as up. There it is an absolute step,
// which suits the shares. For counts and minutes it is so small that any real change still moves.
func movementOf(latest, baseline *float64, band float64) string {
	if latest == nil || baseline == nil {
		return kind.MovementNotEnoughData
	}
	change := math.Abs(*latest - *baseline)
	if *baseline != 0 {
		change /= math.Abs(*baseline)
	}
	switch {
	case textutil.Round(change, 9) <= band: // rounded, so a change of exactly the band is inside it despite the float error
		return kind.MovementLevel
	case *latest > *baseline:
		return kind.MovementUp
	}
	return kind.MovementDown
}
