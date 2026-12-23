package facts

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const (
	balanceDecimals = 6 // the value is rounded to this, then compared: the page shows what was compared
	maxVerdicts     = 5
	// the export drops the links to sources of kinds it does not export when a note has more than this
	balanceSourceLimit = 50
)

// The headlines of a balance that are no status of a row.
const (
	headlineMixed     = "mixed"
	headlineUnchanged = "unchanged"
)

// verdictBalance answers whether the project is better than before the cutoff, with a ledger of a few measures.
//
// The pair is the key pair that spans the cutoff and ends at the newest snapshot. When several do, the one whose earlier
// snapshot is the latest before the cutoff. Every other pair gets no note.
//
// Each row has a fixed good direction (lower is better) and compares the earlier snapshot with the newest. Counts are
// divided by the lines of code of the same snapshot, so a codebase that doubled with the same number of problems reads
// better, not the same. Rule violations come from rule.check, never from findings: the findings of a detector are capped
// (docs/adr/0155). Hotspots without a test and duplicates exist only as findings, so a count at the cap is a lower bound,
// and a row stands only when that bound is on the worse side. A part one snapshot lacks is a row "not_measured" with a
// reason, and the log names it (docs/adr/0139). So is the median files per change when a period has too few changes.
//
// Every count, status and the headline are deterministic: the headline is a count of rows. The verdicts a worse row
// carries are not: classify.drift wrote them with the decision model. A verdict "intended" says that the model read in a
// change (or its pull request) that the difference was wanted (docs/adr/0272).
type verdictBalance struct{}

func (verdictBalance) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "verdict.balance", Version: "1.0.0", Type: thinker.Deterministic, Level: 3, Stage: 5, Frame: note.PairFrame,
		Consumes: slices.Concat(
			thinker.Needs("metric.value"),
			thinker.Optional("rule", "rule.check", "finding.candidate", "change", "drift.item", "drift.verdict")),
		Produces: []string{"verdict.balance"},
	}
}

func (verdictBalance) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	pair, err := balancePair(rc)
	if err != nil {
		return nil, err
	}
	if pair != rc.Frame.Key {
		return false, nil
	}
	ends := pairEnds(rc.Frame)
	caps, err := rc.Board.FindingCaps(ctx, ends[:])
	if err != nil {
		return nil, err
	}
	// whether a detector finished is not a note, and the cap a finding was written under is no input either
	completed := make(map[string][]bool)
	for _, row := range balanceRows {
		if row.writer == "" {
			continue
		}
		for _, frame := range ends {
			done, err := rc.Board.AnalysisCompleted(ctx, row.writer, frame)
			if err != nil {
				return nil, err
			}
			completed[row.writer] = append(completed[row.writer], done)
		}
	}
	return map[string]any{
		"cutoff": rc.Repo.Cutoff, "history_since": rc.Repo.HistorySince, "verdict": rc.Repo.Ranking.Verdict,
		"caps": caps, "completed": completed,
	}, nil
}

func (verdictBalance) Run(ctx context.Context, rc *thinker.Run) error {
	pair, err := balancePair(rc)
	if err != nil {
		return err
	}
	if pair != rc.Frame.Key {
		rc.Logf("%s: not the pair that spans the cutoff and ends at the newest snapshot", rc.Frame.Label)
		return nil
	}
	l, err := openLedger(ctx, rc)
	if err != nil {
		return err
	}
	return l.write(ctx)
}

// balancePair returns the key of the one pair the balance is written for, or "".
func balancePair(rc *thinker.Run) (string, error) {
	cutoff, err := isotime.Parse(rc.Repo.Cutoff)
	if err != nil {
		return "", err
	}
	snapshots := rc.Snapshots()
	newest := snapshots[len(snapshots)-1].Commit
	var best string
	var bestFrom time.Time
	for _, f := range rc.Frames {
		if f.Type != note.PairFrame || f.Light || f.Commit != newest {
			continue
		}
		from, err := isotime.Parse(f.DateFrom)
		if err != nil {
			return "", err
		}
		to, err := isotime.Parse(f.Date)
		if err != nil {
			return "", err
		}
		if !from.Before(cutoff) || cutoff.After(to) {
			continue
		}
		if best == "" || cmp.Or(from.Compare(bestFrom), cmp.Compare(f.Key, best)) > 0 {
			best, bestFrom = f.Key, from
		}
	}
	return best, nil
}

// balanceStatus compares two values of which the lower one is better. Zero stays zero: same. From zero to anything: worse.
func balanceStatus(before, after, band float64) string {
	switch {
	case before == 0 && after == 0:
		return kind.BalanceSame
	case before == 0:
		return kind.BalanceWorse
	// rounded, so a change of exactly the band (1 to 1.02) is inside it despite the float error
	case textutil.Round(math.Abs(after-before)/before, 9) <= band:
		return kind.BalanceSame
	case after < before:
		return kind.BalanceBetter
	default:
		return kind.BalanceWorse
	}
}

// balanceHeadline is a fixed function of the rows per status.
func balanceHeadline(counts map[string]int) string {
	better, worse := counts[kind.BalanceBetter] > 0, counts[kind.BalanceWorse] > 0
	switch {
	case better && worse:
		return headlineMixed
	case better:
		return kind.BalanceBetter
	case worse:
		return kind.BalanceWorse
	case counts[kind.BalanceSame] > 0:
		return headlineUnchanged
	default:
		return kind.BalanceNotMeasured
	}
}

// balanceSummary reads "Better on 2 counts, worse on 1, unchanged on 1 between t0 and head."
func balanceSummary(counts map[string]int, from, to string) string {
	var said []string
	for _, part := range []struct{ status, word string }{
		{kind.BalanceBetter, "better"}, {kind.BalanceWorse, "worse"}, {kind.BalanceSame, headlineUnchanged},
	} {
		count := counts[part.status]
		switch {
		case count == 0:
		case len(said) == 0:
			said = append(said, fmt.Sprintf("%s on %s", textutil.Capitalize(part.word), textutil.Count(count, "count")))
		default:
			said = append(said, fmt.Sprintf("%s on %d", part.word, count))
		}
	}
	if len(said) == 0 {
		return fmt.Sprintf("No measure could be compared between %s and %s.", from, to)
	}
	return fmt.Sprintf("%s between %s and %s.", strings.Join(said, ", "), from, to)
}

func (l *ledger) write(ctx context.Context) error {
	frame := l.rc.Frame
	payload := kind.VerdictBalance{
		From:   kind.BalanceEnd{Label: frame.LabelFrom, Commit: frame.CommitFrom, Date: textutil.Truncate(frame.DateFrom, 10)},
		To:     kind.BalanceEnd{Label: frame.LabelTo, Commit: frame.Commit, Date: textutil.Truncate(frame.Date, 10)},
		Cutoff: l.rc.Repo.Cutoff, LOC: kind.BalanceLOC{From: l.loc[0], To: l.loc[1]}, SameBand: l.rc.Repo.Ranking.Verdict.SameBand,
		Counts: make(map[string]int),
	}
	statuses := []string{
		kind.BalanceBetter, kind.BalanceSame, kind.BalanceWorse, kind.BalanceNotComparable, kind.BalanceNotMeasured,
	}
	for _, status := range statuses {
		payload.Counts[status] = 0
	}
	for _, spec := range balanceRows {
		row, err := l.row(ctx, spec)
		if err != nil {
			return err
		}
		payload.Rows = append(payload.Rows, row)
		payload.Counts[row.Status]++
		if slices.ContainsFunc(row.Verdicts, func(v kind.BalanceVerdict) bool { return v.Verdict == kind.DriftIntended }) {
			payload.WorseWithDecision++
		}
	}
	payload.Verdict = balanceHeadline(payload.Counts)
	said := make([]string, len(statuses))
	for i, status := range statuses {
		said[i] = fmt.Sprintf("%d %s", payload.Counts[status], status)
	}
	l.rc.Logf("%s: %s, %s", frame.Label, payload.Verdict, strings.Join(said, ", "))
	summary := balanceSummary(payload.Counts, frame.LabelFrom, frame.LabelTo)
	_, err := l.rc.Emit(l.rc.Draft("verdict.balance", summary, payload, aboutRepo(l.rc)), thinker.From(l.sources()...))
	return err
}

// sources are the repo metrics, then one note of each row in turn until the limit: every measured row keeps a trace, and
// a row with many notes (a rule check per rule and snapshot, a finding each) cannot crowd out the rest.
func (l *ledger) sources() []string {
	var chosen []string
	known := make(map[string]bool)
	add := func(id string) {
		if len(chosen) < balanceSourceLimit && !known[id] {
			known[id] = true
			chosen = append(chosen, id)
		}
	}
	for _, id := range l.metricIDs {
		add(id)
	}
	longest := 0
	for trace := range maps.Values(l.traces) {
		longest = max(longest, len(trace))
	}
	for i := range longest {
		for _, spec := range balanceRows {
			if trace := l.traces[spec.id]; i < len(trace) {
				add(trace[i])
			}
		}
	}
	return chosen
}
