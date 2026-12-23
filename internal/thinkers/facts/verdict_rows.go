package facts

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

// The ids of the rows and the bases of their values.
const (
	rowRules     = "rule_violations"
	rowUntested  = "untested_hotspots"
	rowDuplicate = "duplicated_lines"
	rowCycles    = "modules_in_cycle"
	rowFiles     = "files_per_change"

	perKLOC = "per_kloc"
	share   = "share"
	raw     = "raw"
)

// balanceRow is one measure of the ledger.
type balanceRow struct {
	id, label, basis string
	writer           string // the thinker whose finished run makes the count valid
	detector         string // the detector behind the row
}

var balanceRows = []balanceRow{
	{rowRules, "Rule violations", perKLOC, "detector.rules", kind.DetectorRuleViolation},
	{rowUntested, "Hotspots without a test", perKLOC, "detector.untested", kind.DetectorUntestedHotspot},
	{rowDuplicate, "Duplicated lines", perKLOC, "detector.duplicates", kind.DetectorDuplicates},
	{rowCycles, "Modules inside a cycle", share, "", kind.DetectorModuleCycle},
	{rowFiles, "Files touched per change, median", raw, "", ""},
}

// ledger is what one balance is made of. Index 0 is the earlier snapshot, 1 the newest.
type ledger struct {
	rc        *thinker.Run
	ends      [2]string
	labels    [2]string
	metrics   [2]*stats.Metrics
	loc       [2]*float64
	caps      map[string]map[string]*int
	metricIDs []string            // the repo metrics that were read: few, and every row reads them
	traces    map[string][]string // row id -> the notes behind that row, the most telling first
}

func openLedger(ctx context.Context, rc *thinker.Run) (*ledger, error) {
	l := &ledger{
		rc: rc, ends: pairEnds(rc.Frame), labels: [2]string{rc.Frame.LabelFrom, rc.Frame.LabelTo}, traces: make(map[string][]string),
	}
	var err error
	if l.caps, err = rc.Board.FindingCaps(ctx, l.ends[:]); err != nil {
		return nil, err
	}
	for i, frame := range l.ends {
		if l.metrics[i], err = stats.ReadMetrics(ctx, rc, frame); err != nil {
			return nil, err
		}
		l.loc[i] = l.repoMetric(i, "repo.loc")
	}
	return l, nil
}

func (l *ledger) repoMetric(side int, metric string) *float64 {
	n, found := l.metrics[side].Repo[metric]
	if !found || n.Payload.Value == nil {
		return nil
	}
	l.metricIDs = append(l.metricIDs, n.ID)
	return n.Payload.Value
}

// measured is the figure of a row at one snapshot.
type measured struct {
	count   float64
	of      float64 // the base of a share
	atLeast bool    // the count hit the cap of the findings
}

// measurement is the figure at both snapshots, or the reason why there is none.
type measurement struct {
	sides  [2]measured
	reason string
}

func notMeasured(format string, args ...any) measurement {
	return measurement{reason: fmt.Sprintf(format, args...)}
}

func (l *ledger) measure(ctx context.Context, spec balanceRow) (measurement, error) {
	switch spec.id {
	case rowRules:
		return l.ruleViolations(ctx, spec)
	case rowUntested:
		return l.findings(ctx, spec, "check for hotspots without a test")
	case rowDuplicate:
		return l.findings(ctx, spec, "search for duplicates")
	case rowCycles:
		return l.modulesInCycle(), nil
	default:
		return l.filesPerChange(ctx)
	}
}

func (l *ledger) row(ctx context.Context, spec balanceRow) (kind.BalanceRow, error) {
	row := kind.BalanceRow{
		ID: spec.id, Label: spec.label, Basis: spec.basis, Good: "lower", Status: kind.BalanceNotMeasured,
	}
	if spec.detector != "" {
		row.Detector = &spec.detector
	}
	found, err := l.measure(ctx, spec)
	if err != nil {
		return row, err
	}
	var values [2]float64
	for i := 0; i < len(values) && found.reason == ""; i++ {
		side := found.sides[i]
		values[i] = side.count
		switch spec.basis {
		case perKLOC:
			if l.loc[i] == nil || *l.loc[i] == 0 {
				found.reason = fmt.Sprintf("The snapshot %s has no count of lines of code.", l.labels[i])
				continue
			}
			values[i] = side.count * 1000 / *l.loc[i]
		case share:
			values[i] = side.count / side.of
		}
		values[i] = textutil.Round(values[i], balanceDecimals)
		stated := kind.BalanceSide{Count: &side.count, Value: &values[i], AtLeast: side.atLeast}
		if i == 0 {
			row.From = stated
		} else {
			row.To = stated
		}
	}
	if found.reason != "" {
		row.Reason = found.reason
		l.rc.Logf("%s: %s not measured: %s", l.rc.Frame.Label, spec.id, found.reason)
		return row, nil
	}
	row.Status = balanceStatus(values[0], values[1], l.rc.Repo.Ranking.Verdict.SameBand)
	if !certain(row) {
		var capped []string
		for i, side := range found.sides {
			if side.atLeast {
				capped = append(capped, l.labels[i])
			}
		}
		row.Status = kind.BalanceNotComparable
		row.Reason = fmt.Sprintf("The findings at %s reached the cap, so the count there is only a lower bound and the direction is "+
			"not certain.", strings.Join(capped, " and "))
		return row, nil
	}
	if row.Status == kind.BalanceWorse {
		row.Verdicts, err = l.verdicts(ctx, spec.id)
	}
	return row, err
}

// certain reports whether the direction of a row holds although a count is only a lower bound: then the cut side is the
// worse one, and its true count is worse still.
func certain(row kind.BalanceRow) bool {
	switch row.Status {
	case kind.BalanceWorse:
		return !row.From.AtLeast
	case kind.BalanceBetter:
		return !row.To.AtLeast
	default:
		return !row.From.AtLeast && !row.To.AtLeast
	}
}

// unfinished returns the reason when a detector did not finish at one of the snapshots, or "".
func (l *ledger) unfinished(ctx context.Context, writer, name string) (string, error) {
	var missing []string
	for i, frame := range l.ends {
		done, err := l.rc.Board.AnalysisCompleted(ctx, writer, frame)
		if err != nil {
			return "", err
		}
		if !done {
			missing = append(missing, l.labels[i])
		}
	}
	if len(missing) == 0 {
		return "", nil
	}
	return fmt.Sprintf("The %s did not finish at %s.", name, strings.Join(missing, " and ")), nil
}

// findings counts the findings of a detector, for duplicates their lines. name says what the detector does.
func (l *ledger) findings(ctx context.Context, spec balanceRow, name string) (measurement, error) {
	if reason, err := l.unfinished(ctx, spec.writer, name); err != nil || reason != "" {
		return measurement{reason: reason}, err
	}
	var found measurement
	var traces [2][]string
	for i, frame := range l.ends {
		notes, err := l.rc.InputsIn[kind.FindingCandidate](ctx, "finding.candidate", frame)
		if err != nil {
			return found, err
		}
		side := &found.sides[i]
		for _, n := range notes {
			if n.Payload.Detector != spec.detector {
				continue
			}
			if n.Payload.AnalysisStatus == kind.NotAnalysed {
				return notMeasured("The %s could not analyse %s.", name, l.labels[i]), nil
			}
			traces[i] = append(traces[i], n.ID)
			if spec.id != rowDuplicate {
				side.count++
				continue
			}
			measures, err := kind.DecodeObject[struct {
				Lines float64 `json:"lines"`
			}](n.Payload.Measures)
			if err != nil {
				return found, err
			}
			side.count += measures.Lines
		}
		// without a recorded cap the count may have been cut, so it is a lower bound too
		limit := l.caps[frame][spec.detector]
		side.atLeast = len(traces[i]) > 0 && (limit == nil || len(traces[i]) >= *limit)
	}
	l.traces[spec.id] = alternate(traces[0], traces[1])
	return found, nil
}

// alternate takes one of each list in turn, so a trace that is cut still names both snapshots or both periods.
func alternate(a, b []string) []string {
	mixed := make([]string, 0, len(a)+len(b))
	for i := range max(len(a), len(b)) {
		if i < len(a) {
			mixed = append(mixed, a[i])
		}
		if i < len(b) {
			mixed = append(mixed, b[i])
		}
	}
	return mixed
}

func (l *ledger) ruleViolations(ctx context.Context, spec balanceRow) (measurement, error) {
	rules, err := l.rc.InputIDs("rule")
	if err != nil {
		return measurement{}, err
	}
	if len(rules) == 0 {
		return notMeasured("This repository states no rules."), nil
	}
	if reason, err := l.unfinished(ctx, spec.writer, "rule check"); err != nil || reason != "" {
		return measurement{reason: reason}, err
	}
	var checks [2]map[string]thinker.Note[kind.RuleCheck]
	for i, frame := range l.ends {
		notes, err := l.rc.InputsIn[kind.RuleCheck](ctx, "rule.check", frame)
		if err != nil {
			return measurement{}, err
		}
		checks[i] = make(map[string]thinker.Note[kind.RuleCheck], len(notes))
		for _, n := range notes {
			checks[i][n.Payload.RuleID] = n
		}
	}
	var both []string // a rule checked at one snapshot only has nothing to compare with
	for id := range checks[0] {
		if _, found := checks[1][id]; found {
			both = append(both, id)
		}
	}
	if len(both) == 0 {
		return notMeasured("No rule is checked at both %s and %s.", l.labels[0], l.labels[1]), nil
	}
	slices.Sort(both)
	var found measurement
	for _, id := range both {
		for i := range l.ends {
			found.sides[i].count += float64(checks[i][id].Payload.Violations)
			l.traces[spec.id] = append(l.traces[spec.id], checks[i][id].ID)
		}
	}
	return found, nil
}

func (l *ledger) modulesInCycle() measurement {
	var found measurement
	for i := range l.ends {
		modules := l.repoMetric(i, "repo.modules")
		flags := l.metrics[i].Modules["module.in_cycle"]
		if modules == nil || *modules == 0 || len(flags) == 0 {
			return notMeasured("The snapshot %s has no module graph.", l.labels[i])
		}
		found.sides[i].of = *modules
		var inside []string
		for _, n := range flags {
			if n.Payload.Value != nil && *n.Payload.Value != 0 {
				found.sides[i].count += *n.Payload.Value
				inside = append(inside, n.ID)
			}
		}
		slices.Sort(inside)
		l.traces[rowCycles] = append(l.traces[rowCycles], inside...)
	}
	return found
}

func (l *ledger) filesPerChange(ctx context.Context) (measurement, error) {
	span, err := readCutoff(l.rc)
	if err != nil {
		return measurement{}, err
	}
	notes, err := l.rc.Inputs[kind.Change](ctx, "change")
	if err != nil {
		return measurement{}, err
	}
	var files [2][]int
	var ids [2][]string
	for _, n := range notes {
		if n.Payload.MergedAt == "" {
			continue
		}
		at, err := isotime.Parse(n.Payload.MergedAt)
		if err != nil {
			return measurement{}, err
		}
		for i, inside := range []bool{span.before(at), span.after(at)} {
			if inside {
				files[i], ids[i] = append(files[i], n.Payload.Files), append(ids[i], n.ID)
			}
		}
	}
	var found measurement
	for i, period := range []string{"before the cutoff", "from the cutoff on"} {
		// a median of a handful of changes swings with one large change
		switch count := len(files[i]); {
		case count == 0:
			return notMeasured("No change was merged %s, too few for a median.", period), nil
		case count < l.rc.Repo.Ranking.Verdict.MinChanges:
			return notMeasured("Only %d %s merged %s, too few for a median.",
				count, textutil.Plural(count, "change was", "changes were"), period), nil
		}
		found.sides[i].count, _ = stats.Median(files[i])
	}
	l.traces[rowFiles] = alternate(ids[0], ids[1])
	return found, nil
}

// explains reports whether a drift item explains a worse row. The other measures have no drift item of their own.
func explains(item kind.DriftItem, row string) bool {
	switch row {
	case rowCycles:
		return item.Type == kind.DriftCycleAdded || item.Type == kind.DriftCycleMerged ||
			(item.Type == kind.DriftMetricDelta && item.Measures.Metric == "repo.cycle_count")
	case rowUntested:
		return item.Type == kind.DriftHotspotEmerging
	default:
		return false
	}
}

// verdicts returns the verdicts on the drift items behind a worse row, the largest item first.
func (l *ledger) verdicts(ctx context.Context, row string) ([]kind.BalanceVerdict, error) {
	notes, err := l.rc.InputsIn[kind.DriftItem](ctx, "drift.item", l.rc.Frame.Key)
	if err != nil {
		return nil, err
	}
	items := make(map[string]kind.DriftItem)
	for _, n := range notes {
		if explains(n.Payload, row) {
			items[n.ID] = n.Payload
		}
	}
	found, err := l.rc.InputsIn[kind.DriftVerdict](ctx, "drift.verdict", l.rc.Frame.Key)
	if err != nil {
		return nil, err
	}
	found = slices.DeleteFunc(found, func(n thinker.Note[kind.DriftVerdict]) bool {
		_, explained := items[n.Payload.DriftItem]
		return !explained
	})
	slices.SortFunc(found, func(a, b thinker.Note[kind.DriftVerdict]) int {
		return cmp.Or(
			cmp.Compare(items[b.Payload.DriftItem].Magnitude, items[a.Payload.DriftItem].Magnitude),
			cmp.Compare(a.Payload.DriftItem, b.Payload.DriftItem), cmp.Compare(a.ID, b.ID))
	})
	found = found[:min(maxVerdicts, len(found))]
	l.traces[row] = slices.Concat(thinker.IDs(found), l.traces[row])
	verdicts := make([]kind.BalanceVerdict, len(found))
	for i, n := range found {
		verdicts[i] = kind.BalanceVerdict{
			Note: n.ID, DriftItem: n.Payload.DriftItem, Title: items[n.Payload.DriftItem].Title, Verdict: n.Payload.Verdict,
		}
	}
	return verdicts, nil
}
