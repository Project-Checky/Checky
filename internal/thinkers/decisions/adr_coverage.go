package decisions

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/reviews"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/decisiontext"
)

// waiting is the sort of a change that was passed on and that no model has read yet.
const waiting = "waiting"

// writeCoverage writes the one note that says how far the record is: how many changes are sorted, how many a model read
// and what it made of them, per quarter. A view reads it instead of thousands of notes.
func (r *retro) writeCoverage() error {
	classified := r.classified()
	total, periods := kind.ADRPeriod{}, make(map[string]*kind.ADRPeriod)
	var since *string
	for id, change := range r.changes {
		sort, sorted := r.sorts[id]
		if decisiontext.PassedOn(sort) {
			sort = waiting
		}
		// what the larger model said wins over the first sort
		if said := classified[id]; said != "" {
			sort = said
		}
		if periods[change.quarter] == nil {
			periods[change.quarter] = &kind.ADRPeriod{Period: change.quarter}
		}
		count(periods[change.quarter], sort, sorted)
		count(&total, sort, sorted)
		if since == nil || change.merged < *since {
			since = &change.merged
		}
	}
	coverage := kind.ADRCoverage{
		Changes: total.Changes, Sorted: total.Sorted, Architecture: total.Architecture, Feature: total.Feature, None: total.None,
		Waiting: total.Waiting, Decisions: len(r.written) - len(r.reviews) + r.frozen, Read: len(classified), Occasions: len(r.markers),
		Since: since, Steps: r.stepCoverage(),
	}
	for _, sort := range r.sorts {
		if decisiontext.PassedOn(sort) {
			coverage.PassedOn++
		}
	}
	for _, review := range r.reviews {
		if review.Payload.Verdict == kind.ReviewRejected && review.Payload.Ground == kind.GroundNotArchitecture {
			coverage.NotArchitecture++
		}
	}
	for _, period := range slices.Sorted(maps.Keys(periods)) {
		coverage.Periods = append(coverage.Periods, *periods[period])
	}
	record := "complete"
	if total.Waiting > 0 || total.Sorted != total.Changes {
		record = "not complete yet"
	}
	triaged, err := r.rc.InputIDs("change.triage")
	if err != nil {
		return err
	}
	_, err = r.rc.Emit(r.rc.Draft("adr.coverage",
		fmt.Sprintf("%d of %d changes are sorted and a model read %d of them for decisions: %d architecture decisions, the record is %s.",
			total.Sorted, total.Changes, len(classified), coverage.Decisions, record),
		coverage, note.About("repo", r.rc.Repo.Name)),
		// one small source: the counts are in the payload, and an export must not follow this note to every marker and
		// from there to every change a model read
		thinker.From(triaged[:min(1, len(triaged))]...))
	return err
}

// classified returns what a model or a human made of the changes, by change id.
func (r *retro) classified() map[string]string {
	classified := make(map[string]string)
	for _, marker := range r.markers {
		maps.Copy(classified, marker.Classified)
	}
	// a change that leads a reviewed decision is never asked about: the verdict says what it is
	for id, change := range r.changes {
		review, reviewed := r.reviews[change.draftID()]
		if _, known := classified[id]; known || !reviewed {
			continue
		}
		switch {
		case reviews.Accepts(review.Payload.Verdict):
			classified[id] = kind.SortArchitecture
		case review.Payload.Ground == kind.GroundNotArchitecture:
			classified[id] = kind.SortFeature
		default:
			classified[id] = kind.SortNone
		}
	}
	return classified
}

func count(period *kind.ADRPeriod, sort string, sorted bool) {
	period.Changes++
	if sorted {
		period.Sorted++
	}
	switch sort {
	case kind.SortArchitecture:
		period.Architecture++
	case kind.SortFeature:
		period.Feature++
	case kind.SortNone:
		period.None++
	case waiting:
		period.Waiting++
	}
}

func (r *retro) stepCoverage() []kind.ADRStep {
	var steps []kind.ADRStep
	for _, frame := range r.closed {
		key := stepKey(frame)
		steps = append(steps, kind.ADRStep{
			From: frame.DateFrom, To: frame.Date, LabelFrom: frame.LabelFrom, LabelTo: frame.LabelTo,
			Asked: slices.ContainsFunc(r.markers, func(m kind.ADROccasion) bool { return m.Key == key }),
		})
	}
	return steps
}
