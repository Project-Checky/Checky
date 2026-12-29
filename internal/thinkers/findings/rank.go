package findings

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

// rankScore puts the findings of one snapshot in order. No model takes part.
//
// The score is severity x reach x activity x confidence. Every number comes from config/ranking.yaml, merged with the
// ranking part of the repo file.
//
//   - severity: per detector, else what a plugin suggests, else default_severity.
//   - reach and activity depend on what the finding is about, which is the type of its first subject: a file finding takes
//     the highest percentile of file.reach and of file.churn_12m over its files. A module finding takes the highest
//     percentile of module.fan_in and of module.churn_12m over its modules, because nearly every module holds one file
//     that many others reach, so the file table would not tell modules apart. The basis in the payload names the tables
//     used. A rule violation uses its modules. Both factors have the floor min_factor.
//   - confidence: the share of the edges involved that the resolver found through an import and not through a heuristic,
//     see confidence.
//   - A factor that cannot be computed gets missing_value and is named in missing.
//
// Order: score, then the fields of tie_break. A finding that only says a source is missing has score 0 and comes last.
//
// new_since marks a finding whose key did not exist at the earlier snapshot of the comparison that ends here (a key pair
// with drift items), when the earlier detector had coverage. It does not change the score (docs/adr/0044).
type rankScore struct{}

func (rankScore) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "rank.score", Version: "1.2.0", Type: thinker.Deterministic, Level: 2, Stage: 2,
		Frame:    note.SnapshotFrame,
		Consumes: slices.Concat(thinker.Needs("finding.candidate", "metric.value"), thinker.Optional("drift.item")),
		Produces: []string{"finding.ranked"},
	}
}

func (rankScore) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	graph, err := latestID(ctx, rc, "code.dependency_graph")
	if err != nil {
		return nil, err
	}
	before, err := readEarlier(ctx, rc)
	if err != nil {
		return nil, err
	}
	fingerprint := map[string]any{"ranking": rc.Repo.Ranking, "graph": graph, "earlier": nil}
	if before != nil {
		fingerprint["earlier"] = []any{
			before.label, slices.Sorted(maps.Keys(before.keys)), slices.Sorted(maps.Keys(before.writers)), before.counts, before.caps,
			slices.SortedFunc(maps.Keys(before.unavailable), coverage.compare),
		}
	}
	return fingerprint, nil
}

func (rankScore) Run(ctx context.Context, rc *thinker.Run) error {
	candidates, err := rc.InputsIn[kind.FindingCandidate](ctx, "finding.candidate", rc.Frame.Key)
	if err != nil {
		return err
	}
	s, err := newScorer(ctx, rc)
	if err != nil {
		return err
	}
	before, err := readEarlier(ctx, rc)
	if err != nil {
		return err
	}
	scored := make([]scoredFinding, len(candidates))
	for i, candidate := range candidates {
		if scored[i], err = s.score(candidate); err != nil {
			return err
		}
	}
	order, err := scoreOrder(s.ranking.TieBreak)
	if err != nil {
		return err
	}
	slices.SortStableFunc(scored, order)
	marked := 0
	for i, f := range scored {
		ranked := f.payload(i+1, rc.Frame.Commit)
		if before != nil && f.analysed {
			isNew, err := before.lacks(f.candidate)
			if err != nil {
				return err
			}
			if isNew {
				ranked.NewSince = before.label
				marked++
			}
		}
		hint := ""
		if len(f.missing) > 0 {
			hint = ", " + strings.Join(f.missing, " and ") + " not known"
		}
		summary := fmt.Sprintf("Rank %d at %s: %s (score %s%s).", ranked.Rank, rc.Frame.Label, ranked.Title, textutil.Fixed(f.score, 3), hint)
		if _, err := rc.Emit(rc.Draft("finding.ranked", summary, ranked, f.candidate.Subjects...), thinker.From(f.candidate.ID)); err != nil {
			return err
		}
	}
	since := ""
	if before != nil {
		since = fmt.Sprintf(", %d new since %s", marked, before.label)
	}
	rc.Logf("%s: %d findings ranked%s", rc.Frame.Label, len(scored), since)
	return nil
}

// scorer holds what the factors of one snapshot are read from.
type scorer struct {
	ranking config.Ranking
	ranks   map[string]map[string]float64 // table -> file or module -> percentile
	graph   *depgraph.View                // nil: the snapshot has none
	files   map[depgraph.Pair]depgraph.Edge
}

func newScorer(ctx context.Context, rc *thinker.Run) (*scorer, error) {
	metrics, err := stats.ReadMetrics(ctx, rc, rc.Frame.Key)
	if err != nil {
		return nil, err
	}
	s := &scorer{ranking: rc.Repo.Ranking, ranks: map[string]map[string]float64{
		"module.fan_in":    stats.PercentileRanks(metrics.Values("module.fan_in")),
		"module.churn_12m": stats.PercentileRanks(metrics.Values("module.churn_12m")),
	}}
	for _, table := range []string{"file.reach", "file.churn_12m"} {
		rows, err := metrics.Rows(table)
		if err != nil {
			return nil, err
		}
		s.ranks[table] = stats.PercentileRanks(rows)
	}
	graph, err := latest[kind.DependencyGraph](ctx, rc, "code.dependency_graph")
	if err != nil || graph == nil {
		return s, err
	}
	if s.graph, err = depgraph.Open(rc, *graph); err != nil {
		return nil, err
	}
	s.files = make(map[depgraph.Pair]depgraph.Edge, len(s.graph.Files.Edges))
	for _, edge := range s.graph.Edges() {
		s.files[depgraph.Pair{Src: edge.Src, Dst: edge.Dst}] = edge
	}
	return s, nil
}

// scoredFinding is a candidate with its score.
type scoredFinding struct {
	candidate thinker.Note[kind.FindingCandidate]
	factors   kind.RankFactors
	missing   []string // the factors that fell back to the default, sorted
	basis     kind.RankBasis
	score     float64
	analysed  bool
}

func (s *scorer) score(candidate thinker.Note[kind.FindingCandidate]) (scoredFinding, error) {
	p := candidate.Payload
	f := scoredFinding{candidate: candidate, analysed: p.AnalysisStatus != kind.NotAnalysed}
	about := candidate.Subjects[0].Type
	if about == "rule" {
		about = "module"
	}
	refs := candidate.Refs(about)
	switch about {
	case "file":
		f.basis = kind.RankBasis{Reach: "file.reach", Activity: "file.churn_12m"}
		if p.Members != nil { // the files of the payload are only some of them
			refs = append(refs, p.Members...)
		} else {
			refs = append(refs, p.Files...)
		}
	case "module":
		f.basis = kind.RankBasis{Reach: "module.fan_in", Activity: "module.churn_12m"}
		refs = append(refs, p.Modules...)
	}
	confidence, err := s.confidence(p)
	if err != nil {
		return f, fmt.Errorf("the confidence of %s: %w", candidate.ID, err)
	}
	severity, known := s.ranking.Severity[p.Detector]
	switch {
	case known:
	case p.Severity != nil: // a plugin suggests it
		severity = *p.Severity
	default:
		severity = s.ranking.DefaultSeverity
	}
	f.factors.Severity = textutil.Round(severity, 4)
	for _, factor := range []struct {
		name  string // in the order of missing
		value *float64
		into  *float64
	}{
		{"activity", s.highest(f.basis.Activity, refs), &f.factors.Activity},
		{"confidence", confidence, &f.factors.Confidence},
		{"reach", s.highest(f.basis.Reach, refs), &f.factors.Reach},
	} {
		value := s.ranking.MissingValue
		if factor.value == nil {
			f.missing = append(f.missing, factor.name)
		} else {
			value = *factor.value
		}
		*factor.into = textutil.Round(value, 4)
	}
	if f.analysed {
		f.score = textutil.Round(f.factors.Severity*f.factors.Reach*f.factors.Activity*f.factors.Confidence, 6)
	}
	return f, nil
}

// highest returns the highest percentile of some files or modules in a table, at least the floor, or nil when the table
// has none of them.
func (s *scorer) highest(table string, refs []string) *float64 {
	var top *float64
	for _, ref := range refs {
		if rank, known := s.ranks[table][ref]; known && (top == nil || rank > *top) {
			top = &rank
		}
	}
	if top == nil {
		return nil
	}
	return new(max(s.ranking.MinFactor, *top))
}

// confidence is read from the measures when the detector states its edges there, otherwise from the file edges behind the
// graph selectors ("moduleA->moduleB" or "fileA->fileB"). A finding without edges has confidence 1. It is nil when the
// snapshot has no graph to look the selectors up in.
func (s *scorer) confidence(p kind.FindingCandidate) (*float64, error) {
	stated, err := kind.DecodeObject[kind.EdgeConfidence](p.Measures)
	if err != nil {
		return nil, err
	}
	if stated.FileEdges != nil && stated.HeuristicFileEdges != nil && *stated.FileEdges > 0 {
		return new(1 - float64(*stated.HeuristicFileEdges)/float64(*stated.FileEdges)), nil
	}
	if len(p.GraphSelectors) == 0 {
		return new(1.0), nil
	}
	if s.graph == nil {
		return nil, nil
	}
	edges, heuristic := 0, 0
	for _, selector := range p.GraphSelectors {
		src, dst, _ := strings.Cut(selector, "->")
		pair := depgraph.Pair{Src: src, Dst: dst}
		if edge, known := s.files[pair]; known {
			edges++
			heuristic += depgraph.Heuristics([]depgraph.Edge{edge})
		}
		between := s.graph.Between()[pair]
		edges += len(between)
		heuristic += depgraph.Heuristics(between)
	}
	if edges == 0 {
		return new(1.0), nil
	}
	return new(1 - float64(heuristic)/float64(edges)), nil
}

func (f scoredFinding) payload(rank int, commit string) kind.FindingRanked {
	p := f.candidate.Payload
	status := kind.Analysed
	if !f.analysed {
		status = kind.NotAnalysed
	}
	return kind.FindingRanked{
		Finding: f.candidate.ID, FindingKey: f.candidate.FindingKey, Detector: p.Detector, Title: p.Title, Rank: rank,
		Score: f.score, Factors: f.factors, Missing: f.missing, Category: p.Category, AnalysisStatus: status, Commit: commit,
		Basis: f.basis, DetectorNames: p.DetectorNames,
	}
}

// scoreOrder puts the highest score first. At the same score the fields decide: the higher factor or the smaller text of
// the candidate, then its id.
func scoreOrder(tieBreak []string) (func(a, b scoredFinding) int, error) {
	factor := func(value func(kind.RankFactors) float64) func(a, b scoredFinding) int {
		return func(a, b scoredFinding) int { return cmp.Compare(value(b.factors), value(a.factors)) }
	}
	var ties []func(a, b scoredFinding) int
	for _, field := range tieBreak {
		switch field {
		case "severity":
			ties = append(ties, factor(func(f kind.RankFactors) float64 { return f.Severity }))
		case "reach":
			ties = append(ties, factor(func(f kind.RankFactors) float64 { return f.Reach }))
		case "activity":
			ties = append(ties, factor(func(f kind.RankFactors) float64 { return f.Activity }))
		case "confidence":
			ties = append(ties, factor(func(f kind.RankFactors) float64 { return f.Confidence }))
		case "finding_key":
			ties = append(ties, func(a, b scoredFinding) int { return strings.Compare(a.candidate.FindingKey, b.candidate.FindingKey) })
		case "summary":
			ties = append(ties, func(a, b scoredFinding) int { return strings.Compare(a.candidate.Summary, b.candidate.Summary) })
		case "id": // decides at the end anyway
		default:
			return nil, fmt.Errorf("ranking.tie_break names %q, which is no factor and no text of a finding", field)
		}
	}
	return func(a, b scoredFinding) int {
		if a.analysed != b.analysed {
			if a.analysed {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		for _, tie := range ties {
			if c := tie(a, b); c != 0 {
				return c
			}
		}
		return strings.Compare(a.candidate.ID, b.candidate.ID)
	}, nil
}

// earlier is the earlier key snapshot of the comparison that ends here, with the candidate coverage recorded there.
type earlier struct {
	label       string
	keys        map[string]bool // of the findings
	writers     map[string]bool // the thinkers whose analysis is complete there
	counts      map[string]int  // findings per group of a cap, see capGroup
	caps        map[string]*int // the recorded cap per detector (docs/adr/0246)
	unavailable map[coverage]bool
}

// coverage is what a marker for a missing input applies to: its own rule or type of finding.
type coverage struct {
	Thinker  string `json:"thinker"`
	Detector string `json:"detector"`
	Rule     string `json:"rule"` // rule violations are capped per rule
}

func (c coverage) compare(other coverage) int {
	return cmp.Or(strings.Compare(c.Thinker, other.Thinker), strings.Compare(c.Detector, other.Detector), strings.Compare(c.Rule, other.Rule))
}

func coverageOf(n thinker.Note[kind.FindingCandidate]) coverage {
	c := coverage{Thinker: n.Thinker, Detector: n.Payload.Detector}
	if n.Subjects[0].Type == "rule" {
		c.Rule = n.Subjects[0].Ref
	}
	return c
}

// readEarlier returns nil when no comparison with drift items ends at this snapshot.
func readEarlier(ctx context.Context, rc *thinker.Run) (*earlier, error) {
	items, err := rc.Inputs[kind.DriftItem](ctx, "drift.item")
	if err != nil {
		return nil, err
	}
	starts := make(map[string]bool)
	for _, item := range items {
		if item.Payload.ToCommit == rc.Frame.Commit {
			starts[item.Payload.FromCommit] = true
		}
	}
	i := slices.IndexFunc(rc.Frames, func(f note.Frame) bool {
		return f.Type == note.PairFrame && !f.Light && f.Commit == rc.Frame.Commit && starts[f.CommitFrom]
	})
	if i < 0 {
		return nil, nil
	}
	pair := rc.Frames[i]
	source := note.SnapshotKey(pair.CommitFrom)
	notes, err := rc.Board.Notes(ctx, board.Query{Kind: "finding.candidate", Frames: []string{source}})
	if err != nil {
		return nil, err
	}
	candidates, err := thinker.AllAs[kind.FindingCandidate](notes)
	if err != nil {
		return nil, err
	}
	e := &earlier{
		label: pair.LabelFrom, keys: make(map[string]bool), writers: make(map[string]bool), counts: make(map[string]int),
		unavailable: make(map[coverage]bool),
	}
	asked := make(map[string]bool)
	for _, n := range candidates {
		if n.FindingKey != "" {
			e.keys[n.FindingKey] = true
		}
		if n.Payload.AnalysisStatus == kind.NotAnalysed {
			e.unavailable[coverageOf(n)] = true
		}
		group, err := capGroup(n.Payload)
		if err != nil {
			return nil, err
		}
		e.counts[group]++
		if asked[n.Thinker] {
			continue
		}
		asked[n.Thinker] = true
		completed, err := rc.Board.AnalysisCompleted(ctx, n.Thinker, source)
		if err != nil {
			return nil, err
		}
		if completed {
			e.writers[n.Thinker] = true
		}
	}
	caps, err := rc.Board.FindingCaps(ctx, []string{source})
	if err != nil {
		return nil, err
	}
	e.caps = caps[source]
	return e, nil
}

// lacks reports whether the earlier snapshot did not have a finding, as far as its detector had coverage there.
func (e *earlier) lacks(candidate thinker.Note[kind.FindingCandidate]) (bool, error) {
	if e.keys[candidate.FindingKey] || !e.writers[candidate.Thinker] || e.unavailable[coverageOf(candidate)] {
		return false, nil
	}
	// The detector must have written fewer findings of this group than the cap it ran with, so it dropped none. A group
	// without a finding there wrote none at all; a detector without a recorded cap may have dropped some.
	group, err := capGroup(candidate.Payload)
	if err != nil {
		return false, err
	}
	count, limit := e.counts[group], e.caps[candidate.Payload.Detector]
	return count == 0 || (limit != nil && count < *limit), nil
}

// capGroup returns what one cap covers: a detector, and for detector.rules one rule, of which it writes at most the cap.
func capGroup(p kind.FindingCandidate) (string, error) {
	if p.Detector != kind.DetectorRuleViolation {
		return p.Detector, nil
	}
	details, err := kind.DecodeObject[struct {
		RuleID *string `json:"rule_id"`
	}](p.Details)
	if err != nil {
		return "", fmt.Errorf("the rule of a finding: %w", err)
	}
	if details.RuleID == nil {
		return p.Detector, nil
	}
	return p.Detector + ":" + *details.RuleID, nil
}
