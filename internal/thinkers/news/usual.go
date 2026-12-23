package news

import (
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

const (
	day              = 24 * time.Hour
	shortWindow      = 2 * day  // up to here a window is "a day or two" and is compared with single days
	usualDays        = 30       // single days before a short window: a month holds every weekday four times
	minHistory       = 14 * day // with less history one weekend decides what "usual" is
	shortPercentile  = 0.95     // a count of a short window is unusual when 19 of 20 days stayed below it
	shortMin         = 3        // and with at least three items: one or two are never a rate
	longFactor       = 1.5      // a count of a long window is unusual at one and a half times the span before
	longMinMore      = 5        // and with at least five items more, so small numbers do not flip it
	shareMinItems    = 8        // with fewer items one item moves a share by more than ten points
	shareFactor      = 2        // a share is unusual at twice the usual share
	shareMinPoints   = 10       // and at least ten percentage points above it, so 1% against 2% is no news
	seriesDays       = 14       // one point per day in the small line of a figure
	perDayBasisStart = "median per day, "
)

// reference is what "usual" is measured on: single UTC days before a short window, the span of the same length before a
// long one.
type reference struct {
	span changes.Window // of a long window
	days []string       // of a short one, the oldest first
}

// referenceOf returns the span "usual" is read from, or nil when the history before the window is too short. history is
// the time of the first event of the kind that is counted, nil without any.
func referenceOf(window changes.Window, history *time.Time) *reference {
	if history == nil || window.Start.Sub(*history) < max(minHistory, window.Length()) {
		return nil
	}
	if window.Length() > shortWindow {
		return &reference{span: changes.Window{Start: window.Start.Add(-window.Length()), End: window.Start}}
	}
	last := isotime.DayStart(window.Start)
	first := last.AddDate(0, 0, -usualDays)
	if start := isotime.DayStart(*history); start.After(first) {
		first = start
	}
	ref := &reference{}
	for d := first; d.Before(last); d = d.AddDate(0, 0, 1) {
		ref.days = append(ref.days, isotime.Day(d))
	}
	return ref
}

func (r reference) count(times []time.Time) int {
	if len(r.days) == 0 {
		return r.span.Count(times)
	}
	total := 0
	for _, n := range r.daily(times) {
		total += n
	}
	return total
}

// daily returns the number of events on each of the days.
func (r reference) daily(times []time.Time) []int {
	perDay := countPerDay(times)
	daily := make([]int, len(r.days))
	for i, d := range r.days {
		daily[i] = perDay[d]
	}
	return daily
}

func (r reference) basis() string {
	if len(r.days) == 0 {
		return "the " + span(r.span.Length()) + " before"
	}
	return "the " + count(len(r.days), "day") + " before"
}

func countPerDay(times []time.Time) map[string]int {
	perDay := make(map[string]int)
	for _, t := range times {
		perDay[isotime.Day(t)]++
	}
	return perDay
}

// usualCount returns the usual count for a window like this one, nil when there is none, and whether the count of the
// window is unusual.
func usualCount(events []time.Time, window changes.Window, history *time.Time) (usual *kind.Usual, unusual bool) {
	value, ref := window.Count(events), referenceOf(window, history)
	if ref == nil {
		return nil, false
	}
	if len(ref.days) == 0 {
		before := ref.count(events)
		return &kind.Usual{Value: float64(before), Basis: ref.basis()},
			float64(value) >= longFactor*float64(before) && value-before >= longMinMore
	}
	daily := ref.daily(events)
	median, _ := stats.Median(daily)
	cut, _ := stats.Quantile(daily, shortPercentile)
	return &kind.Usual{Value: median, Basis: perDayBasisStart + count(len(daily), "day") + " before"},
		value >= shortMin && float64(value) >= cut
}

// usualShare returns the usual share as a count of a base, nil when there is none, and whether the share of the window is
// unusual.
func usualShare(marked, base []time.Time, window changes.Window, history *time.Time) (usual *kind.Usual, unusual bool) {
	ref := referenceOf(window, history)
	if ref == nil {
		return nil, false
	}
	total := ref.count(base)
	if total == 0 {
		return nil, false
	}
	value, of, part := window.Count(marked), window.Count(base), ref.count(marked)
	// the shares value by of and part by total, compared in whole numbers
	unusual = of >= shareMinItems && value*total >= shareFactor*part*of && 100*(value*total-part*of) >= shareMinPoints*of*total
	return &kind.Usual{Value: float64(part), Of: &total, Basis: ref.basis()}, unusual
}

// daySeries returns one point per UTC day for the 14 days up to end, the oldest first.
func daySeries(times []time.Time, end time.Time) []kind.DayValue {
	perDay := countPerDay(times)
	points := make([]kind.DayValue, seriesDays)
	for i := range points {
		date := isotime.Day(end.AddDate(0, 0, i+1-seriesDays))
		points[i] = kind.DayValue{Date: date, Value: float64(perDay[date])}
	}
	return points
}
