package facts

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// side is one snapshot of a ledger.
type side struct {
	loc              float64 // 0: no such metric
	modules, inCycle int     // 0 modules: no module graph
	rules            map[string]int
	untested         int
	duplicates       []float64 // lines per finding
}

type driftCase struct {
	typ, metric string
	magnitude   float64
	verdict     string
}

type merge struct {
	date  string
	files int
}

var merges = []merge{
	{"2024-06-01T10:00:00Z", 3}, {"2024-09-01T10:00:00Z", 5}, {"2025-06-01T10:00:00Z", 4}, {"2026-01-01T10:00:00Z", 6},
}

// ledgerCase is what a balance is made of. The sides start from the same figures.
type ledgerCase struct {
	sides   map[string]side
	changes []merge
	drift   []driftCase
}

func newLedger(change ...func(t0, head *side)) ledgerCase {
	base := func() side {
		return side{loc: 10000, modules: 4, rules: map[string]int{"layers": 10}, untested: 1, duplicates: []float64{20}}
	}
	t0, head := base(), base()
	for _, apply := range change {
		apply(&t0, &head)
	}
	return ledgerCase{sides: map[string]side{"t0": t0, "head": head}, changes: merges}
}

func onHead(change func(*side)) func(t0, head *side) { return func(_, head *side) { change(head) } }

// give puts the notes of the case on a bench and returns the thinkers that write the rest.
func (c ledgerCase) give(bench *thinkertest.Bench) []thinker.Thinker {
	bench.Repo.Ranking.Verdict.MinChanges = 1 // the histories here have a few changes per period
	checks, untested, duplicates := make(map[string][]note.Draft), make(map[string][]note.Draft), make(map[string][]note.Draft)
	rules := make(map[string]bool)
	for label, s := range c.sides {
		if s.loc != 0 {
			bench.Give(label, repoMetric("repo.loc", s.loc))
		}
		if s.modules != 0 {
			bench.Give(label, repoMetric("repo.modules", float64(s.modules)))
		}
		for i := range s.modules {
			value := 0.0
			if i < s.inCycle {
				value = 1
			}
			name := fmt.Sprintf("m%d", i)
			bench.Give(label, note.Draft{
				Kind: "metric.value", Summary: "In a cycle: " + name, Subjects: []note.Subject{note.About("module", name)},
				Payload: kind.MetricValue{Metric: "module.in_cycle", Scope: "module", Value: &value},
			})
		}
		for rule, violations := range s.rules {
			rules[rule] = true
			checks[label] = append(checks[label], note.Draft{
				Kind: "rule.check", Summary: rule + " checked", Subjects: append([]note.Subject{note.About("rule", rule)}, aboutShop()...),
				Payload: kind.RuleCheck{RuleID: rule, Violations: violations, ModulePairs: 1, FindingsWritten: 1},
			})
		}
		for i := range s.untested {
			untested[label] = append(untested[label], findingNote(kind.DetectorUntestedHotspot, i, 1))
		}
		for i, lines := range s.duplicates {
			duplicates[label] = append(duplicates[label], findingNote(kind.DetectorDuplicates, i, lines))
		}
	}
	for rule := range rules {
		bench.Give("repo", note.Draft{
			Kind: "rule", Summary: "Rule " + rule, Subjects: []note.Subject{note.About("rule", rule)},
			Payload: kind.Rule{RuleID: rule, Title: rule, Type: "forbidden_dependency", Origin: "documented"},
		})
	}
	for i, m := range c.changes {
		bench.Give("repo", note.Draft{
			Kind: "change", Summary: fmt.Sprintf("Change %d", i), Subjects: aboutShop(), ValidFrom: m.date,
			Payload: kind.Change{ChangeID: fmt.Sprintf("pr:%d", i), Title: fmt.Sprintf("Change %d", i), MergedAt: m.date, Files: m.files},
		})
	}
	verdicts := make(map[string]string)
	for i, d := range c.drift {
		title := fmt.Sprintf("Drift %d", i)
		verdicts[title] = d.verdict
		bench.Give("t0..head", note.Draft{
			Kind: "drift.item", Summary: title, Subjects: aboutShop(), Payload: kind.DriftItem{
				Type: d.typ, Title: title, FromCommit: "a", ToCommit: "b", Direction: kind.Neutral, Magnitude: d.magnitude,
				Measures: kind.DriftMeasures{Metric: d.metric},
			},
		})
	}
	return []thinker.Thinker{
		finishes("detector.rules", note.SnapshotFrame, "rule.check", checks),
		finishes("detector.untested", note.SnapshotFrame, "finding.candidate", untested),
		finishes("detector.duplicates", note.SnapshotFrame, "finding.candidate", duplicates),
		driftVerdicts(verdicts), verdictBalance{},
	}
}

func findingNote(detector string, index int, lines float64) note.Draft {
	return note.Draft{
		Kind: "finding.candidate", Summary: fmt.Sprintf("Finding %d", index), Subjects: aboutShop(),
		FindingKey: fmt.Sprintf("%s:%d", detector, index),
		Payload: kind.FindingCandidate{
			Detector: detector, Category: kind.CategoryTesting, Title: fmt.Sprintf("Finding %d", index), AnalysisStatus: kind.Analysed,
			Measures: kind.ObjectOf(map[string]float64{"lines": lines}),
		},
	}
}

// driftVerdicts writes a verdict on every drift item, by its title.
func driftVerdicts(verdicts map[string]string) thinker.Thinker {
	return thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "test.verdicts", Type: thinker.Deterministic, Level: 3, Frame: note.PairFrame, Consumes: thinker.Needs("drift.item"),
			Produces: []string{"drift.verdict"},
		},
		OnRun: func(ctx context.Context, rc *thinker.Run) error {
			items, err := rc.Inputs[kind.DriftItem](ctx, "drift.item")
			if err != nil {
				return err
			}
			for _, item := range items {
				draft := rc.Draft("drift.verdict", "Verdict on "+item.Payload.Title,
					kind.DriftVerdict{DriftItem: item.ID, Verdict: verdicts[item.Payload.Title]}, aboutShop()...)
				if _, err := rc.Emit(draft); err != nil {
					return err
				}
			}
			return nil
		},
	}.Thinker()
}

type balance struct {
	thinker.Note[kind.VerdictBalance]

	rows map[string]kind.BalanceRow
}

func balanceOf(t *testing.T, bench *thinkertest.Bench) balance {
	t.Helper()
	b := balance{Note: only[kind.VerdictBalance](t, bench, "verdict.balance"), rows: make(map[string]kind.BalanceRow)}
	for _, row := range b.Payload.Rows {
		b.rows[row.ID] = row
	}
	return b
}

// play runs a case. change adapts the configuration.
func (c ledgerCase) play(t *testing.T, change ...func(*config.Repo)) (balance, *thinkertest.Bench) {
	t.Helper()
	bench := newBench(t)
	thinkers := c.give(bench)
	for _, apply := range change {
		apply(bench.Repo)
	}
	runAll(t, bench, thinkers...)
	return balanceOf(t, bench), bench
}

func TestAFlatCountOnDoubledLinesReadsBetter(t *testing.T) {
	t.Parallel()
	b, bench := newLedger(onHead(func(s *side) { s.loc = 20000 })).play(t)
	p := b.Payload
	frames := thinkertest.Frames(t, "shop")
	pair := frames[slices.IndexFunc(frames, func(f note.Frame) bool { return f.Label == "t0..head" })]
	if b.Frame != pair.Key || !slices.Equal(b.Subjects, aboutShop()) {
		t.Errorf("got frame %s and subjects %v", b.Frame, b.Subjects)
	}
	head := kind.VerdictBalance{
		From:   kind.BalanceEnd{Label: "t0", Commit: pair.CommitFrom, Date: "2025-02-10"},
		To:     kind.BalanceEnd{Label: "head", Commit: pair.Commit, Date: "2026-10-05"},
		Cutoff: "2025-03-01", SameBand: 0.02, LOC: kind.BalanceLOC{From: new(10000.0), To: new(20000.0)}, Verdict: "mixed",
		Counts: map[string]int{"better": 3, "same": 1, "worse": 1, "not_comparable": 0, "not_measured": 0},
	}
	var ids []string
	for _, row := range p.Rows {
		ids = append(ids, row.ID+" "+row.Status)
	}
	p.Rows = nil
	if diff := gocmp.Diff(head, p); diff != "" {
		t.Error(diff)
	}
	if want := []string{
		"rule_violations better", "untested_hotspots better", "duplicated_lines better", "modules_in_cycle same", "files_per_change worse",
	}; !slices.Equal(ids, want) {
		t.Errorf("got %v, want %v", ids, want)
	}
	rules := kind.BalanceRow{
		ID: "rule_violations", Label: "Rule violations", Basis: "per_kloc", Good: "lower", Status: "better",
		From: kind.BalanceSide{Count: new(10.0), Value: new(1.0)}, To: kind.BalanceSide{Count: new(10.0), Value: new(0.5)},
		Detector: new("rule_violation"), Verdicts: []kind.BalanceVerdict{},
	}
	if diff := gocmp.Diff(rules, b.rows["rule_violations"]); diff != "" {
		t.Error(diff)
	}
	if files := b.rows["files_per_change"]; *files.From.Value != 4 || *files.To.Value != 5 || files.Detector != nil {
		t.Errorf("got %+v", files)
	}
	if want := "Better on 3 counts, worse on 1, unchanged on 1 between t0 and head."; b.Summary != want {
		t.Errorf("got %q, want %q", b.Summary, want)
	}
	kinds := make(map[string]int)
	for _, source := range sourcesOf(t, bench, b.ID) {
		kinds[source.Kind]++
	}
	if diff := gocmp.Diff(map[string]int{"change": 4, "finding.candidate": 4, "metric.value": 4, "rule.check": 2}, kinds); diff != "" {
		t.Error(diff)
	}
}

func TestBalanceOfRules(t *testing.T) {
	t.Parallel()
	violations := func(before, after int) func(t0, head *side) {
		return func(t0, head *side) {
			t0.rules, head.rules = map[string]int{"layers": before}, map[string]int{"layers": after}
		}
	}
	for _, tt := range []struct {
		name   string
		change func(t0, head *side)
		band   float64
		want   string
		count  float64 // at head
	}{
		{"one percent more", violations(100, 101), 0.02, "same", 101},
		{"exactly the band", violations(100, 102), 0.02, "same", 102},
		{"above the band", violations(100, 103), 0.02, "worse", 103},
		{"below the band", violations(100, 97), 0.02, "better", 97},
		{"the band is a setting", violations(100, 104), 0.05, "same", 104},
		{"zero at both ends", func(t0, head *side) { violations(0, 0)(t0, head); head.loc = 30000 }, 0.02, "same", 0},
		{"a rule checked at one snapshot only", func(t0, head *side) {
			t0.rules, head.rules = map[string]int{"layers": 4}, map[string]int{"layers": 4, "late": 50}
		}, 0.02, "same", 4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b, _ := newLedger(tt.change).play(t, func(r *config.Repo) { r.Ranking.Verdict.SameBand = tt.band })
			row := b.rows["rule_violations"]
			if row.Status != tt.want || *row.To.Count != tt.count || row.To.AtLeast || b.Payload.SameBand != tt.band {
				t.Errorf("got %s with %v at head and the band %v", row.Status, *row.To.Count, b.Payload.SameBand)
			}
		})
	}
}

func TestBalanceStatus(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		before, after float64
		want          string
	}{
		{0, 0, "same"}, {0, 0.001, "worse"}, {0.001, 0, "better"}, {1, 1.02, "same"}, {1, 1.03, "worse"},
	} {
		if got := balanceStatus(tt.before, tt.after, 0.02); got != tt.want {
			t.Errorf("%v to %v: got %s, want %s", tt.before, tt.after, got, tt.want)
		}
	}
}

// A count at the cap is a lower bound: it stands only on the worse side.
func TestCappedCounts(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		t0, head int
		loc      float64 // of head
		want     string
	}{
		{"the cut side is the worse one", 3, 1, 10000, "better"},
		{"the cut side is the later and the worse one", 1, 3, 10000, "worse"},
		{"both are cut", 3, 3, 10000, "not_comparable"},
		{"the cut side reads better", 1, 3, 60000, "not_comparable"},
		{"cut and within the band", 3, 3, 10100, "not_comparable"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b, _ := newLedger(func(t0, head *side) { t0.untested, head.untested, head.loc = tt.t0, tt.head, tt.loc }).
				play(t, func(r *config.Repo) { r.Limits.MaxCandidatesPerDetector = 3 })
			row := b.rows["untested_hotspots"]
			if row.Status != tt.want || (row.Reason != "") != (tt.want == "not_comparable") {
				t.Errorf("got %s with the reason %q, want %s", row.Status, row.Reason, tt.want)
			}
			if row.From.AtLeast != (tt.t0 == 3) || row.To.AtLeast != (tt.head == 3) {
				t.Errorf("got lower bounds %v and %v", row.From.AtLeast, row.To.AtLeast)
			}
		})
	}
}

func TestAMissingSourceIsARowNotMeasured(t *testing.T) {
	t.Parallel()
	c := newLedger(func(t0, head *side) { t0.rules, head.rules, t0.loc = nil, nil, 0 })
	c.changes = merges[2:]
	bench := newBench(t)
	var log []string
	bench.Say = func(line string) { log = append(log, line) }
	thinkers := slices.DeleteFunc(c.give(bench), func(th thinker.Thinker) bool { return th.Manifest().ID == "detector.duplicates" })
	runAll(t, bench, thinkers...)
	b := balanceOf(t, bench)
	for id, reason := range map[string]string{
		"rule_violations":   "This repository states no rules.",
		"untested_hotspots": "The snapshot t0 has no count of lines of code.",
		"duplicated_lines":  "The search for duplicates did not finish at t0 and head.",
		"files_per_change":  "No change was merged before the cutoff, too few for a median.",
	} {
		row := b.rows[id]
		if row.Status != "not_measured" || row.Reason != reason || row.From != (kind.BalanceSide{}) || row.To != (kind.BalanceSide{}) {
			t.Errorf("%s: got %+v", id, row)
		}
		line := fmt.Sprintf("verdict.balance: t0..head: %s not measured: %s", id, reason)
		if !slices.ContainsFunc(log, func(said string) bool { return strings.Contains(said, line) }) {
			t.Errorf("the log lacks %q", line)
		}
	}
	if b.rows["modules_in_cycle"].Status != "same" || b.Payload.LOC.From != nil || *b.Payload.LOC.To != 10000 {
		t.Errorf("got %+v and %+v", b.rows["modules_in_cycle"], b.Payload.LOC)
	}
	if b.Payload.Verdict != "unchanged" || b.Summary != "Unchanged on 1 count between t0 and head." {
		t.Errorf("got %s: %q", b.Payload.Verdict, b.Summary)
	}
}

func TestAWorseRowCarriesItsVerdicts(t *testing.T) {
	t.Parallel()
	c := newLedger(onHead(func(s *side) { s.inCycle = 2 }))
	c.drift = []driftCase{
		{kind.DriftCycleAdded, "", 0.2, "incidental"}, {kind.DriftMetricDelta, "repo.cycle_count", 0.9, "goal_unknown"},
		// the item on repo.loc and the emerging hotspot do not belong to the row
		{kind.DriftMetricDelta, "repo.loc", 1, "intended"}, {kind.DriftHotspotEmerging, "", 0.5, "intended"},
	}
	for n := 1; n < 6; n++ {
		c.drift = append(c.drift, driftCase{kind.DriftCycleMerged, "", 0.11 * float64(n), "intended"})
	}
	b, bench := c.play(t)
	row := b.rows["modules_in_cycle"]
	if row.Status != "worse" || *row.From.Count != 0 || *row.From.Value != 0 || *row.To.Count != 2 || *row.To.Value != 0.5 {
		t.Errorf("got %+v", row)
	}
	sources := make(map[string]bool)
	for _, source := range sourcesOf(t, bench, b.ID) {
		sources[source.ID] = true
	}
	var got []string
	for _, v := range row.Verdicts {
		got = append(got, v.Title+" "+v.Verdict)
		if !sources[v.Note] {
			t.Errorf("the verdict on %s is no source", v.Title)
		}
	}
	if want := []string{"Drift 1 goal_unknown", "Drift 8 intended", "Drift 7 intended", "Drift 6 intended", "Drift 5 intended"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want the largest five %v", got, want)
	}
	if hotspots := b.rows["untested_hotspots"]; hotspots.Status != "same" || len(hotspots.Verdicts) != 0 {
		t.Errorf("got %+v", hotspots)
	}
	if b.Payload.WorseWithDecision != 1 {
		t.Errorf("got %d worse rows with a decision, want 1", b.Payload.WorseWithDecision)
	}
}

func TestAWorseRowWithoutAnIntendedVerdict(t *testing.T) {
	t.Parallel()
	c := newLedger(onHead(func(s *side) { s.inCycle = 1 }))
	c.drift = []driftCase{{kind.DriftCycleAdded, "", 0.2, "against_goal"}}
	b, _ := c.play(t)
	if v := b.rows["modules_in_cycle"].Verdicts; len(v) != 1 || v[0].Verdict != "against_goal" || b.Payload.WorseWithDecision != 0 {
		t.Errorf("got %+v and %d with a decision", v, b.Payload.WorseWithDecision)
	}
}

func TestBalanceHeadlineAndSummary(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		counts            map[string]int
		headline, summary string
	}{
		{map[string]int{"better": 2, "not_measured": 3}, "better", "Better on 2 counts between t0 and head."},
		{map[string]int{"worse": 1, "same": 4}, "worse", "Worse on 1 count, unchanged on 4 between t0 and head."},
		{map[string]int{"worse": 1, "same": 2}, "worse", "Worse on 1 count, unchanged on 2 between t0 and head."},
		{map[string]int{"better": 1, "worse": 1}, "mixed", "Better on 1 count, worse on 1 between t0 and head."},
		{map[string]int{"same": 1, "not_comparable": 4}, "unchanged", "Unchanged on 1 count between t0 and head."},
		{map[string]int{"not_comparable": 2, "not_measured": 3}, "not_measured", "No measure could be compared between t0 and head."},
	} {
		if got := balanceHeadline(tt.counts); got != tt.headline {
			t.Errorf("%v: got %s, want %s", tt.counts, got, tt.headline)
		}
		if got := balanceSummary(tt.counts, "t0", "head"); got != tt.summary {
			t.Errorf("%v: got %q, want %q", tt.counts, got, tt.summary)
		}
	}
}

func TestEachHeadlineOnTheBoard(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		want    string
		head    func(*side)
		changes []merge
	}{
		{"mixed", func(s *side) { s.loc = 20000 }, merges},
		{"worse", func(s *side) { s.loc, s.duplicates = 5000, []float64{10} }, []merge{merges[0], merges[2]}},
		{"better", func(s *side) { s.loc = 20000 }, []merge{merges[1], merges[2]}},
		{"unchanged", func(*side) {}, []merge{merges[0], merges[0]}},
	} {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			c := newLedger(onHead(tt.head))
			c.changes = tt.changes
			if b, _ := c.play(t); b.Payload.Verdict != tt.want {
				t.Errorf("got %s: %+v", b.Payload.Verdict, b.Payload.Counts)
			}
		})
	}
	t.Run("not_measured", func(t *testing.T) {
		t.Parallel()
		bench := newBench(t)
		for _, label := range []string{"t0", "head"} { // two snapshots without a file
			bench.Give(label, repoMetric("repo.modules", 0))
		}
		runAll(t, bench, verdictBalance{})
		b := balanceOf(t, bench)
		if b.Payload.Verdict != "not_measured" || b.Payload.Counts["not_measured"] != 5 ||
			b.Summary != "No measure could be compared between t0 and head." {
			t.Errorf("got %+v, %q", b.Payload.Counts, b.Summary)
		}
	})
}

// Of three key pairs only the one that spans the cutoff and ends at the newest snapshot gets a note.
func TestOnlyOnePairGetsABalance(t *testing.T) {
	t.Parallel()
	c := newLedger()
	c.sides["recent"] = c.sides["t0"]
	bench := newBench(t)
	bench.Repo.Snapshots = append(slices.Clone(bench.Repo.Snapshots), config.Snapshot{Label: "recent", Before: "2026-10-01"})
	bench.Repo.Compare = [][]string{{"t0", "head"}, {"recent", "head"}, {"t0", "recent"}}
	var log []string
	bench.Say = func(line string) { log = append(log, line) }
	runAll(t, bench, c.give(bench)...)
	if b := balanceOf(t, bench); b.Payload.From.Label != "t0" || b.Payload.To.Label != "head" {
		t.Errorf("got the pair %s", b.Frame)
	}
	if !slices.ContainsFunc(log, func(line string) bool { return strings.Contains(line, "verdict.balance: recent..head: not the pair") }) {
		t.Errorf("the log does not name the pair that was left out: %v", log)
	}
}

func TestNoBalanceWhenNoPairSpansTheCutoff(t *testing.T) {
	t.Parallel()
	// long before t0, the day of t0 and its exact time
	for _, cutoff := range []string{"2020-01-01", "2025-02-10", "2025-02-10T10:00:00Z"} {
		t.Run(cutoff, func(t *testing.T) {
			t.Parallel()
			bench := newBench(t)
			thinkers := newLedger().give(bench)
			bench.Repo.Cutoff = cutoff
			runAll(t, bench, thinkers...)
			if notes := thinkertest.Notes[kind.VerdictBalance](t, bench.Board, "verdict.balance"); len(notes) > 0 {
				t.Errorf("got %d notes, want none", len(notes))
			}
		})
	}
}

func TestTheOrderOfTheThinkersDoesNotMatter(t *testing.T) {
	t.Parallel()
	var ids []string
	for _, reversed := range []bool{false, true} {
		c := newLedger(onHead(func(s *side) { s.loc, s.inCycle, s.rules = 20000, 1, map[string]int{"layers": 30} }))
		c.drift = []driftCase{{kind.DriftCycleAdded, "", 0.2, "intended"}}
		bench := newBench(t)
		thinkers := c.give(bench)
		if reversed {
			slices.Reverse(thinkers)
		}
		runAll(t, bench, thinkers...)
		ids = append(ids, balanceOf(t, bench).ID)
	}
	if ids[0] != ids[1] {
		t.Errorf("got the notes %v, want the same one twice", ids)
	}
}

func TestAMedianNeedsEnoughChanges(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		changes []merge
		reason  string
		counts  [2]float64
	}{
		{"both are short", merges, "Only 2 changes were merged before the cutoff, too few for a median.", [2]float64{}},
		{"two after", slices.Concat(merges[:1], merges), "Only 2 changes were merged from the cutoff on, too few for a median.", [2]float64{}},
		{"one after", slices.Concat(merges[:1], merges[:3]), "Only 1 change was merged from the cutoff on, too few for a median.", [2]float64{}},
		{"none after", slices.Concat(merges[:2], merges[:2]), "No change was merged from the cutoff on, too few for a median.", [2]float64{}},
		// 3, 3, 5 before against 4, 4, 6 after
		{"enough", slices.Concat(merges[:1], merges[:2], merges[2:3], merges[2:]), "", [2]float64{3, 4}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := newLedger()
			c.changes = tt.changes
			b, _ := c.play(t, func(r *config.Repo) { r.Ranking.Verdict.MinChanges = 3 })
			row := b.rows["files_per_change"]
			if row.Reason != tt.reason {
				t.Errorf("got the reason %q, want %q", row.Reason, tt.reason)
			}
			if tt.reason != "" {
				if row.Status != "not_measured" || row.From != (kind.BalanceSide{}) || row.To != (kind.BalanceSide{}) {
					t.Errorf("got %+v", row)
				}
				return
			}
			if row.Status != "worse" || *row.From.Count != tt.counts[0] || *row.To.Count != tt.counts[1] {
				t.Errorf("got %+v", row)
			}
		})
	}
}

// An idle round does nothing. A setting or the cap of the findings is part of the input.
func TestAChangedSettingRunsTheBalanceAgain(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	thinkers := newLedger(onHead(func(s *side) { s.loc = 20000 })).give(bench)
	runs := func() []runner.Line {
		report := runAll(t, bench, thinkers...)
		return slices.DeleteFunc(report.Lines, func(line runner.Line) bool { return line.Thinker != "verdict.balance" })
	}
	if first := runs(); len(first) != 1 || first[0].Notes != 1 {
		t.Fatalf("got %+v", first)
	}
	if again := runs(); len(again) != 0 {
		t.Errorf("an idle round ran %+v", again)
	}
	original := *bench.Repo
	for name, change := range map[string]func(*config.Repo){
		"same_band":   func(r *config.Repo) { r.Ranking.Verdict.SameBand = 0.05 },
		"min_changes": func(r *config.Repo) { r.Ranking.Verdict.MinChanges = 2 },
		"the cap":     func(r *config.Repo) { r.Limits.MaxCandidatesPerDetector = 7 },
	} {
		repo := original
		change(&repo)
		bench.Repo = &repo
		if again := runs(); len(again) != 1 {
			t.Errorf("a change of %s ran %+v, want one run", name, again)
		}
		if again := runs(); len(again) != 0 {
			t.Errorf("an idle round after a change of %s ran %+v", name, again)
		}
	}
}
