package drift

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
	"github.com/Project-Checky/Checky/internal/thinkers/shared/driftitem"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

const (
	quarterDays           = 90
	maxChangepointItems   = 30
	maxChangepointModules = 5
)

// driftChangepoint finds the steps between neighbouring snapshots in which the module graph changed most.
//
// A step is a completed comparison of two neighbouring snapshots with dependency graphs. Only drift items about the module
// graph count: edges, cycles, the set of modules and the repo metrics of the graph. Growth of the code, hotspots and
// endpoints are not a restructuring.
//
// The score of a step is the sum of the magnitudes of these items, per quarter: the sum times 90 divided by the days of
// the step. A step shorter than a quarter is not scaled up, so two commits next to each other cannot look like a quarter of
// restructuring. Only items at or above drift_light_min_magnitude count, because a light step holds no smaller ones and
// every step is measured the same way.
//
// A step is a changepoint when its score is at least changepoint_min_factor times the median score of all steps and it is
// among the changepoint_top highest. With fewer than changepoint_min_steps steps there is no median worth the name: then
// the key pair with the highest score is the one changepoint, when it has such items (docs/adr/0063).
//
// A snapshot that is counted back from the head commit ("prev", "d30", a day) is no end of a step, and its comparison with
// the head is no changepoint: it moves with every new head (docs/adr/0251).
type driftChangepoint struct{}

func (driftChangepoint) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "drift.changepoint", Version: "1.2.1", Type: thinker.Deterministic, Level: 2, Stage: 3,
		Frame:    note.RepoFrame,
		Consumes: thinker.Optional("drift.item", "code.dependency_graph"),
		Produces: []string{"drift.changepoint"},
	}
}

func (driftChangepoint) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	completed, err := completedPairs(ctx, rc)
	if err != nil {
		return nil, err
	}
	keys := make([]string, len(completed))
	for i, pair := range completed {
		keys[i] = pair.Key
	}
	t := rc.Repo.Ranking.Thresholds
	return map[string]any{
		"frames":          slices.DeleteFunc(slices.Clone(rc.Frames), func(f note.Frame) bool { return f.Type == note.RepoFrame }),
		"completed_pairs": keys,
		"thresholds": map[string]any{
			"changepoint_min_factor": t.ChangepointMinFactor, "changepoint_min_steps": t.ChangepointMinSteps,
			"changepoint_top": t.ChangepointTop, "drift_light_min_magnitude": t.DriftLightMinMagnitude,
		},
	}, nil
}

// completedPairs returns the pairs that drift.diff has compared. One without a drift item is a step without a change, one
// that was not compared is unknown.
func completedPairs(ctx context.Context, rc *thinker.Run) ([]note.Frame, error) {
	var pairs []note.Frame
	for _, frame := range rc.Frames {
		if frame.Type != note.PairFrame {
			continue
		}
		done, err := rc.Board.AnalysisCompleted(ctx, driftDiff{}.Manifest().ID, frame.Key)
		if err != nil {
			return nil, err
		}
		if done {
			pairs = append(pairs, frame)
		}
	}
	return pairs, nil
}

func (driftChangepoint) Run(ctx context.Context, rc *thinker.Run) error {
	s, err := readSteps(ctx, rc)
	if err != nil {
		return err
	}
	t := rc.Repo.Ranking.Thresholds
	steps := s.steps(rc.Snapshots())
	scores := make(map[string]float64)
	var middle *float64
	var chosen []string
	if len(steps) >= t.ChangepointMinSteps {
		if err := s.score(scores, steps); err != nil {
			return err
		}
		if median, ok := stats.Median(slices.Collect(maps.Values(scores))); ok {
			middle = &median
		}
		chosen = pick(scores, t.ChangepointMinFactor, t.ChangepointTop)
	} else {
		if err := s.score(scores, s.comparisons(rc.Snapshots())); err != nil {
			return err
		}
		chosen = byScore(scores)
		chosen = chosen[:min(1, len(chosen))]
	}
	for _, key := range chosen {
		if err := emitChangepoint(rc, s.pairs[key], s.items[key], scores[key], middle, len(scores)); err != nil {
			return err
		}
	}
	median := ""
	if middle != nil {
		median = ", median score " + textutil.Fixed(*middle, 4)
	}
	rc.Logf("%d steps, %d changepoints%s", len(steps), len(chosen), median)
	return nil
}

// measured is the completed comparisons of snapshots that both have a graph, with their items about the graph.
type measured struct {
	pairs map[string]note.Frame // by key
	items map[string][]thinker.Note[kind.DriftItem]
}

func readSteps(ctx context.Context, rc *thinker.Run) (*measured, error) {
	s := &measured{pairs: make(map[string]note.Frame), items: make(map[string][]thinker.Note[kind.DriftItem])}
	items, err := rc.Inputs[kind.DriftItem](ctx, "drift.item")
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if driftitem.AboutTheGraph(item.Payload) && item.Payload.Magnitude >= rc.Repo.Ranking.Thresholds.DriftLightMinMagnitude {
			s.items[item.Frame] = append(s.items[item.Frame], item)
		}
	}
	notes, err := rc.RawInputs(ctx, "code.dependency_graph")
	if err != nil {
		return nil, err
	}
	graphs := make(map[string]bool)
	for _, n := range notes {
		graphs[n.Frame] = true
	}
	completed, err := completedPairs(ctx, rc)
	if err != nil {
		return nil, err
	}
	for _, pair := range completed {
		if graphs[note.SnapshotKey(pair.CommitFrom)] && graphs[note.SnapshotKey(pair.Commit)] {
			s.pairs[pair.Key] = pair
		}
	}
	return s, nil
}

// steps returns the keys of the pairs of neighbouring snapshots. A relative snapshot would split a step in two.
func (s *measured) steps(snapshots []note.Frame) []string {
	snapshots = slices.DeleteFunc(slices.Clone(snapshots), func(f note.Frame) bool { return f.Relative })
	var keys []string
	for i := 1; i < len(snapshots); i++ {
		key := note.PairKey(snapshots[i-1].Commit, snapshots[i].Commit)
		if _, known := s.pairs[key]; known {
			keys = append(keys, key)
		}
	}
	return keys
}

// comparisons returns the keys of the key pairs with items. The comparison with "prev" or "d30" is of another day after
// the next head, so it is none of them.
func (s *measured) comparisons(snapshots []note.Frame) []string {
	moving := make(map[string]bool)
	for _, snapshot := range snapshots {
		if snapshot.Relative {
			moving[snapshot.Label] = true
		}
	}
	var keys []string
	for key, pair := range s.pairs {
		if !pair.Light && !moving[pair.LabelFrom] && len(s.items[key]) > 0 {
			keys = append(keys, key)
		}
	}
	return keys
}

func (s *measured) score(scores map[string]float64, keys []string) error {
	for _, key := range keys {
		days, err := daysBetween(s.pairs[key].DateFrom, s.pairs[key].Date)
		if err != nil {
			return fmt.Errorf("the length of %s: %w", s.pairs[key].Label, err)
		}
		var magnitudes []float64
		for _, item := range s.items[key] {
			magnitudes = append(magnitudes, item.Payload.Magnitude)
		}
		scores[key] = stepScore(magnitudes, days)
	}
	return nil
}

func daysBetween(start, end string) (float64, error) {
	from, err := isotime.Parse(start)
	if err != nil {
		return 0, err
	}
	to, err := isotime.Parse(end)
	if err != nil {
		return 0, err
	}
	return to.Sub(from).Seconds() / 86400, nil
}

// stepScore returns the sum of the magnitudes per quarter. A shorter step counts as it is.
func stepScore(magnitudes []float64, days float64) float64 {
	return textutil.Round(textutil.Sum(magnitudes)*quarterDays/max(days, quarterDays), 6)
}

// byScore returns the keys, the highest score first.
func byScore(scores map[string]float64) []string {
	return slices.SortedFunc(maps.Keys(scores), func(a, b string) int {
		return cmp.Or(cmp.Compare(scores[b], scores[a]), strings.Compare(a, b))
	})
}

// pick returns the keys of the steps that are changepoints, the highest score first.
func pick(scores map[string]float64, factor float64, top int) []string {
	middle, _ := stats.Median(slices.Collect(maps.Values(scores)))
	keys := byScore(scores)
	return slices.DeleteFunc(keys[:min(top, len(keys))], func(key string) bool {
		return scores[key] <= 0 || scores[key] < factor*middle
	})
}

// emitChangepoint writes one step. middle is the median of the scores of all steps, nil with too few to compare.
func emitChangepoint(rc *thinker.Run, pair note.Frame, items []thinker.Note[kind.DriftItem], score float64, middle *float64, steps int) error {
	items = slices.SortedFunc(slices.Values(items), largestFirst)
	weight := make(map[string]float64)
	for _, item := range items {
		for _, module := range item.Payload.Modules {
			weight[module] += item.Payload.Magnitude
		}
	}
	modules := byScore(weight)
	modules = modules[:min(maxChangepointModules, len(modules))]
	largest := thinker.IDs(items[:min(maxChangepointItems, len(items))])
	what := textutil.Count(len(items), "difference") + " in the module graph"
	if len(modules) > 0 {
		what += ", most in " + strings.Join(modules, ", ")
	}
	span := fmt.Sprintf("Between %s (%s) and %s (%s)", pair.LabelFrom, textutil.Truncate(pair.DateFrom, 10), pair.LabelTo, textutil.Truncate(pair.Date, 10))
	summary := fmt.Sprintf("%s the module graph changed with a score of %s per quarter; there are too few snapshots to compare periods, %s.",
		span, textutil.Fixed(score, 3), what)
	if middle != nil {
		summary = fmt.Sprintf("%s the module graph changed more than in other periods: score %s per quarter against a median of %s over %d steps, %s.",
			span, textutil.Fixed(score, 3), textutil.Fixed(*middle, 3), steps, what)
	}
	about := []note.Subject{note.About("repo", rc.Repo.Name)}
	for _, module := range modules {
		about = append(about, note.About("module", module))
	}
	draft := rc.Draft("drift.changepoint", summary, kind.DriftChangepoint{
		WindowFrom: pair.DateFrom, WindowTo: pair.Date, FromCommit: pair.CommitFrom, ToCommit: pair.Commit, Score: score, Modules: modules,
		Items: largest, Title: fmt.Sprintf("Large restructuring between %s and %s: %s", pair.LabelFrom, pair.LabelTo, what),
		LabelFrom: pair.LabelFrom, LabelTo: pair.LabelTo, ItemCount: len(items), MedianScore: middle, Steps: steps,
	}, about...)
	draft.ValidFrom = pair.Date
	_, err := rc.Emit(draft, thinker.From(largest...))
	return err
}

// largestFirst orders drift items by their magnitude, then by id.
func largestFirst(a, b thinker.Note[kind.DriftItem]) int {
	return cmp.Or(cmp.Compare(b.Payload.Magnitude, a.Payload.Magnitude), strings.Compare(a.ID, b.ID))
}
