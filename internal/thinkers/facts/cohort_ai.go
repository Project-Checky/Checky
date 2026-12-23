package facts

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/detectors"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/hotspot"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/reviewrule"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

// cohortMetrics are the repo metrics a period states.
var cohortMetrics = []string{
	"repo.cross_module_refs", "repo.cycle_count", "repo.files", "repo.loc", "repo.module_edges", "repo.modules",
}

const (
	averageMonth = 2_629_746 * time.Second // 365.2425 days by 12
	followUp     = 14 * 24 * time.Hour     // a file touched again within this time was reworked
	smallGroup   = 30
)

// cohortAI compares the changes before and after the configured cutoff, and after it those with and without a visible AI
// marker.
//
// A snapshot of the pair without repo metrics gives a period without metric values: the log and a caveat of the report
// name it (docs/adr/0139).
//
// With review notes the report also compares thinly reviewed and reviewed changes after the cutoff, which needs no
// marker, and gives a series per quarter. Their base is the changes with a review record: a lone commit or a pull request
// outside the cache counts neither way. Without review notes these keys are absent (docs/adr/0282).
type cohortAI struct{}

func (cohortAI) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "cohort.ai", Version: "1.5.0", Type: thinker.Deterministic, Level: 2, Stage: 5, Frame: note.PairFrame,
		Consumes: slices.Concat(
			thinker.Needs("metric.value"), thinker.Optional("change.ai_signal", "change", "finding.candidate", "change.review")),
		Produces: []string{"cohort.report"},
	}
}

func (cohortAI) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	commits, err := rc.Board.NoteIDs(ctx, "git.commit", nil)
	if err != nil {
		return nil, err
	}
	coverage, err := detectorCoverage(ctx, rc)
	if err != nil {
		return nil, err
	}
	thresholds := rc.Repo.Ranking.Thresholds
	return []any{
		rc.Repo.Cutoff, rc.Repo.HistorySince, thresholds.HotspotPercentile, commits, coverage, reviewrule.Of(thresholds),
	}, nil
}

// pairEnds returns the keys of the two snapshots of a pair, the earlier one first.
func pairEnds(f note.Frame) [2]string {
	return [2]string{note.SnapshotKey(f.CommitFrom), note.SnapshotKey(f.Commit)}
}

// detectorCoverage says per snapshot of the pair and detector whether the detector checked it. A thinker that finished at
// one of the two snapshots checked each of its detectors there, also with no finding: a detector that finds nothing at
// both leaves no candidate that names it (docs/adr/0221).
func detectorCoverage(ctx context.Context, rc *thinker.Run) (map[string]map[string]bool, error) {
	ends := pairEnds(rc.Frame)
	completed := make(map[[2]string]bool) // thinker and frame
	ran := func(writer, frame string) (bool, error) {
		key := [2]string{writer, frame}
		if known, asked := completed[key]; asked {
			return known, nil
		}
		done, err := rc.Board.AnalysisCompleted(ctx, writer, frame)
		completed[key] = done
		return done, err
	}
	writers := make(map[string]string) // detector -> thinker
	for _, writer := range detectors.Writers() {
		for _, frame := range ends {
			done, err := ran(writer.Thinker, frame)
			if err != nil {
				return nil, err
			}
			if done {
				for _, detector := range writer.Detectors {
					writers[detector] = writer.Thinker
				}
			}
		}
	}
	notes, err := rc.RawInputs(ctx, "finding.candidate")
	if err != nil {
		return nil, err
	}
	candidates, err := thinker.AllAs[detectorName](notes)
	if err != nil {
		return nil, err
	}
	for _, n := range candidates {
		if n.Frame == ends[0] || n.Frame == ends[1] {
			writers[n.Payload.Detector] = n.Thinker
		}
	}
	snapshots := rc.Snapshots()
	newest := snapshots[len(snapshots)-1].Key
	coverage := make(map[string]map[string]bool, len(ends))
	for _, frame := range ends {
		coverage[frame] = make(map[string]bool, len(writers))
		for detector, writer := range writers {
			done, err := ran(writer, frame)
			if err != nil {
				return nil, err
			}
			// the scanner import only checks the newest snapshot
			coverage[frame][detector] = done && (detector != kind.DetectorScanner || frame == newest)
		}
	}
	return coverage, nil
}

// detectorName is the part of a finding.candidate the coverage needs. A fingerprint is asked for in every round.
type detectorName struct {
	Detector string `json:"detector"`
}

func (cohortAI) Run(ctx context.Context, rc *thinker.Run) error {
	span, err := readCutoff(rc)
	if err != nil {
		return err
	}
	if !span.crossed() {
		rc.Logf("%s: snapshots do not span the cutoff, no report", rc.Frame.Label)
		return nil
	}
	r := cohortRun{rc: rc, cutoffSpan: span, ends: pairEnds(rc.Frame)}
	sources, err := r.readMetrics(ctx)
	if err != nil {
		return err
	}
	if len(sources) == 0 {
		rc.Logf("%s: neither snapshot has repo metrics, no report", rc.Frame.Label)
		return nil
	}
	var without []string
	for i, label := range []string{rc.Frame.LabelFrom, rc.Frame.LabelTo} {
		if len(r.metrics[i]) == 0 {
			without = append(without, label)
			rc.Logf("%s: the snapshot %s has no repo metrics, its period states none", rc.Frame.Label, label)
		}
	}
	if err := r.readChanges(ctx); err != nil {
		return err
	}
	report, err := r.report(ctx, without)
	if err != nil {
		return err
	}
	_, err = rc.Emit(rc.Draft("cohort.report", cohortSummary(report), report, aboutRepo(rc)), thinker.From(sources...))
	return err
}

// cutoffSpan is the analysed history with the cutoff in it.
type cutoffSpan struct {
	snapshot           time.Time // the earlier one of the pair
	start, cutoff, end time.Time // end is the later snapshot
}

func readCutoff(rc *thinker.Run) (cutoffSpan, error) {
	var s cutoffSpan
	for _, date := range []struct {
		text string
		into *time.Time
	}{
		{rc.Frame.DateFrom, &s.snapshot}, {rc.Repo.HistorySince, &s.start}, {rc.Repo.Cutoff, &s.cutoff}, {rc.Frame.Date, &s.end},
	} {
		t, err := isotime.Parse(date.text)
		if err != nil {
			return s, err
		}
		*date.into = t
	}
	return s, nil
}

// crossed reports whether the cutoff lies between the two snapshots.
func (s cutoffSpan) crossed() bool { return s.snapshot.Before(s.cutoff) && !s.cutoff.After(s.end) }

// before reports whether t lies in the period before the cutoff.
func (s cutoffSpan) before(t time.Time) bool { return !t.Before(s.start) && t.Before(s.cutoff) }

// after reports whether t lies in the period from the cutoff to the later snapshot.
func (s cutoffSpan) after(t time.Time) bool { return !t.Before(s.afterStart()) && !t.After(s.end) }

func (s cutoffSpan) afterStart() time.Time {
	if s.start.After(s.cutoff) {
		return s.start
	}
	return s.cutoff
}

// datedChange is a change with the time it was merged.
type datedChange struct {
	kind.Change

	at time.Time
}

// cohortRun is what one report is made of.
type cohortRun struct {
	cutoffSpan

	rc      *thinker.Run
	ends    [2]string                                    // frames of the two snapshots
	metrics [2]map[string]thinker.Note[kind.MetricValue] // the repo metrics of each
	hot     map[string]bool                              // the hotspot files at the later snapshot, nil without the table
	dated   []datedChange                                // merged changes, the oldest first
	later   []datedChange                                // of them those after the cutoff
	reviews map[string]kind.ChangeReview                 // by change id
}

// readMetrics reads the repo metrics of both snapshots, and returns their ids.
func (r *cohortRun) readMetrics(ctx context.Context) ([]string, error) {
	var sources []string
	for i, frame := range r.ends {
		metrics, err := stats.ReadMetrics(ctx, r.rc, frame)
		if err != nil {
			return nil, err
		}
		r.metrics[i] = make(map[string]thinker.Note[kind.MetricValue])
		for _, name := range cohortMetrics {
			if n, found := metrics.Repo[name]; found {
				r.metrics[i][name] = n
				sources = append(sources, n.ID)
			}
		}
		if _, found := metrics.Tables["file.hotspot"]; i == 1 && found {
			rows, err := metrics.Rows("file.hotspot")
			if err != nil {
				return nil, err
			}
			r.hot = hotspot.Top(rows, r.rc.Repo.Ranking.Thresholds.HotspotPercentile)
		}
	}
	return sources, nil
}

func (r *cohortRun) readChanges(ctx context.Context) error {
	notes, err := r.rc.Inputs[kind.Change](ctx, "change")
	if err != nil {
		return err
	}
	byID := make(map[string]kind.Change, len(notes))
	for _, n := range notes {
		if n.Payload.MergedAt != "" {
			byID[n.Payload.ChangeID] = n.Payload
		}
	}
	for _, change := range byID {
		at, err := isotime.Parse(change.MergedAt)
		if err != nil {
			return err
		}
		r.dated = append(r.dated, datedChange{Change: change, at: at})
	}
	slices.SortFunc(r.dated, func(a, b datedChange) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.ChangeID, b.ChangeID)) })
	for _, change := range r.dated {
		if r.after(change.at) {
			r.later = append(r.later, change)
		}
	}
	reviews, err := r.rc.Inputs[kind.ChangeReview](ctx, "change.review")
	if err != nil {
		return err
	}
	r.reviews = make(map[string]kind.ChangeReview, len(reviews))
	for _, n := range reviews {
		r.reviews[n.Payload.ChangeID] = n.Payload
	}
	return nil
}

func (r *cohortRun) report(ctx context.Context, without []string) (kind.CohortReport, error) {
	report := kind.CohortReport{
		Cutoff: r.rc.Repo.Cutoff, WindowFrom: r.rc.Repo.HistorySince, WindowTo: r.rc.Frame.Date,
		CommitFrom: r.rc.Frame.CommitFrom, Commit: r.rc.Frame.Commit,
	}
	coverage, err := detectorCoverage(ctx, r.rc)
	if err != nil {
		return report, err
	}
	var earlier []datedChange
	for _, change := range r.dated {
		if r.before(change.at) {
			earlier = append(earlier, change)
		}
	}
	if report.Periods.Before, err = r.period(ctx, 0, earlier, r.cutoff.Sub(r.start), coverage); err != nil {
		return report, err
	}
	if report.Periods.After, err = r.period(ctx, 1, r.later, r.end.Sub(r.afterStart()), coverage); err != nil {
		return report, err
	}
	if report.Cohorts, err = r.cohorts(ctx); err != nil {
		return report, err
	}
	report.Caveats = cohortCaveats(report.Cohorts, without)
	if len(r.reviews) > 0 {
		report.Review = r.review()
		report.Caveats = append(report.Caveats, reviewCaveats(report.Review)...)
	}
	return report, nil
}

func cohortSummary(report kind.CohortReport) string {
	summary := fmt.Sprintf("After the cutoff, %d changes had a visible AI marker and %d had no visible marker.",
		report.Cohorts.Marked.N, report.Cohorts.Unmarked.N)
	if thin := report.Cohorts.ThinReview; thin != nil {
		summary += fmt.Sprintf(" %d of the %d changes with a review record were thinly reviewed.", thin.N, *thin.Base)
	}
	return summary
}

func cohortCaveats(groups kind.Cohorts, without []string) []string {
	caveats := []string{
		"Visible AI markers give a lower bound on use.",
		"A change without a visible marker can still involve an AI tool.",
		fmt.Sprintf("Group sizes are %d marked and %d unmarked.", groups.Marked.N, groups.Unmarked.N),
		"The full comparison is not adjusted for time. Hotspots are measured at the later snapshot.",
		"File-based shares use the paths recorded in commit notes.",
		"Rework shares include only changes with 14 days of follow-up by the later snapshot.",
		"Detector counts require a completed check. Finding notes can also say that a check was unavailable.",
	}
	if groups.Marked.N < smallGroup {
		caveats = append(caveats, "The marked group has fewer than 30 changes, so its shares can vary widely.")
	}
	for _, label := range without {
		caveats = append(caveats, fmt.Sprintf("The snapshot %s has no repo metrics, so its period states none.", label))
	}
	return caveats
}

// period sums up the changes of one side of the cutoff and the snapshot that stands for it: 0 the earlier one, 1 the later.
func (r *cohortRun) period(
	ctx context.Context, side int, group []datedChange, length time.Duration, coverage map[string]map[string]bool,
) (*kind.CohortPeriod, error) {
	candidates, err := r.rc.InputsIn[kind.FindingCandidate](ctx, "finding.candidate", r.ends[side])
	if err != nil {
		return nil, err
	}
	p := &kind.CohortPeriod{
		Changes: len(group), MedianFilesPerChange: medianFiles(group), ShareMultiModule: shareMultiModule(group),
		Metrics: make(map[string]*float64), Per1000Files: make(map[string]*float64), FindingsByDetector: make(map[string]*int),
	}
	if length > 0 {
		months := float64(length.Microseconds()) / float64(averageMonth.Microseconds())
		p.ChangesPerMonth = stats.Ratio(len(group), months)
	}
	files := r.metrics[side]["repo.files"].Payload.Value
	for _, name := range cohortMetrics {
		value := r.metrics[side][name].Payload.Value
		p.Metrics[name], p.Per1000Files[name] = value, nil
		if value != nil && files != nil {
			p.Per1000Files[name] = stats.Ratio(*value*1000, *files)
		}
	}
	analysed, unavailable := make(map[string]int), make(map[string]bool)
	for _, n := range candidates {
		switch n.Payload.AnalysisStatus {
		case kind.Analysed:
			analysed[n.Payload.Detector]++
		case kind.NotAnalysed:
			unavailable[n.Payload.Detector] = true
		}
	}
	for detector, checked := range coverage[r.ends[side]] {
		p.FindingsByDetector[detector] = nil
		if checked && !unavailable[detector] {
			p.FindingsByDetector[detector] = new(analysed[detector])
			p.DetectorsAnalysed = append(p.DetectorsAnalysed, detector)
		}
	}
	slices.Sort(p.DetectorsAnalysed)
	p.DetectorsNotAnalysed = slices.Sorted(maps.Keys(unavailable))
	return p, nil
}

func medianFiles(group []datedChange) *float64 {
	files := make([]int, len(group))
	for i, change := range group {
		files[i] = change.Files
	}
	return medianOf(files)
}

func medianOf(values []int) *float64 {
	median, ok := stats.Median(values)
	if !ok {
		return nil
	}
	return &median
}

func shareMultiModule(group []datedChange) *float64 {
	return shareWhere(group, func(change datedChange) bool {
		return slices.ContainsFunc(change.Modules, func(module string) bool { return module != change.Modules[0] })
	})
}

func shareWhere[T any](items []T, holds func(T) bool) *float64 {
	return stats.Ratio(*countWhere(items, holds), len(items))
}
