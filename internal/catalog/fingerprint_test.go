package catalog

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// readers names the thinkers that read a setting while they run. A thinker runs again when its input set changes, and of
// the settings only the fingerprint is a part of that: a setting that is missing there could change while the board keeps
// the results of the old value (docs/adr/0316).
//
// A new setting needs a row here. A thinker that starts to read a setting belongs into its row.
var readers = map[string][]string{
	"limits.judge_top_n":    {"judge.finding"},
	"limits.triage_top_n":   {"triage.finding"},
	"limits.classify_top_n": {"classify.drift"},
	"limits.max_candidates_per_detector": {
		"detector.change", "detector.disabled", "detector.duplicates", "detector.review", "detector.rules", "detector.structure",
		"detector.untested", "import.scan",
	},
	"limits.cochange_max_files": {"detector.disabled", "history.churn"},
	"limits.span_max_lines":     {"evidence.spans"},
	"limits.relate_max_pairs":   {"relate.adr"},
	"limits.adr_budget_tokens":  {}, // moves where a run of adr.retro stops: that run is partial and goes on later
	"limits.adr_ask":            {}, // off: adr.retro asks nothing and is partial, so the next run asks
	"limits.model_snapshots":    {"briefing.today", "judge.finding", "topic.cluster", "triage.finding"},
	"limits.review_apply":       {}, // says when a round starts, no thinker reads it

	"ranking.severity":         {"rank.score"},
	"ranking.default_severity": {"rank.score"},
	"ranking.missing_value":    {"rank.score"},
	"ranking.min_factor":       {"rank.score"},
	"ranking.tie_break":        {"rank.score"},

	"ranking.thresholds.hub_percentile":                   {"detector.structure"},
	"ranking.thresholds.hotspot_percentile":               {"cohort.ai", "detector.change", "detector.untested", "drift.diff"},
	"ranking.thresholds.oversized_percentile":             {"detector.structure"},
	"ranking.thresholds.oversized_median_factor":          {"detector.structure"},
	"ranking.thresholds.unstable_share":                   {"detector.structure"},
	"ranking.thresholds.unstable_max_instability":         {"detector.structure"},
	"ranking.thresholds.cochange_min_shared":              {"history.churn"},
	"ranking.thresholds.cochange_min_share":               {"detector.change"},
	"ranking.thresholds.knowledge_island_top_share":       {"detector.change"},
	"ranking.thresholds.knowledge_island_min_commits":     {"detector.change"},
	"ranking.thresholds.duplicate_min_tokens":             {"detector.duplicates"},
	"ranking.thresholds.duplicate_max_file_bytes":         {"detector.duplicates"},
	"ranking.thresholds.drift_edge_weight_factor":         {"drift.diff"},
	"ranking.thresholds.drift_edge_weight_min_refs":       {"drift.diff"},
	"ranking.thresholds.drift_edge_targets_max":           {"drift.diff"},
	"ranking.thresholds.drift_module_metric_min_relative": {"drift.diff"},
	"ranking.thresholds.drift_hotspot_min_rise":           {"drift.diff"},
	"ranking.thresholds.drift_light_min_magnitude":        {"drift.changepoint"},
	"ranking.thresholds.changepoint_min_steps":            {"drift.changepoint"},
	"ranking.thresholds.changepoint_min_factor":           {"drift.changepoint"},
	"ranking.thresholds.changepoint_top":                  {"drift.changepoint"},
	"ranking.thresholds.review_thin_min_lines":            {"cohort.ai", "detector.review", "review.depth"},
	"ranking.thresholds.review_thin_max_approvals":        {"cohort.ai", "detector.review", "review.depth"},
	"ranking.thresholds.review_thin_max_comments_per_100": {"cohort.ai", "detector.review", "review.depth"},
	"ranking.thresholds.review_thin_window_days":          {"detector.review"},
	"ranking.thresholds.review_thin_reach_percentile":     {"detector.review"},
	"ranking.thresholds.review_thin_min_module_lines":     {"detector.review"},
	"ranking.thresholds.review_thin_min_share":            {"detector.review"},

	"ranking.briefing.max_per_detector":     {"briefing.persona"},
	"ranking.briefing.alarm_detectors":      {"briefing.persona"},
	"ranking.briefing.alarm_top":            {"briefing.persona"},
	"ranking.briefing.red_top_share":        {"briefing.persona"},
	"ranking.briefing.red_max_module_share": {"briefing.persona"},
	"ranking.briefing.trend_steady_band":    {"briefing.persona"},
	"ranking.briefing.trend_relative_to":    {"briefing.persona"},

	"ranking.verdict.same_band":   {"verdict.balance"},
	"ranking.verdict.min_changes": {"verdict.balance"},

	"ranking.harmony.min_people":              {"team.harmony"},
	"ranking.harmony.min_pull_requests":       {"team.harmony"},
	"ranking.harmony.min_comments":            {"team.harmony"},
	"ranking.harmony.min_signs":               {"team.harmony"},
	"ranking.harmony.tone_min_confidence":     {"team.harmony"},
	"ranking.harmony.tone_sample_per_quarter": {"feed.discussion", "team.harmony"},
	"ranking.harmony.level_band":              {"team.harmony"},
}

func TestEverySettingAThinkerReadsIsInItsFingerprint(t *testing.T) {
	t.Parallel()
	repo := thinkertest.Repo(t, "shop")
	settings := append(settingsOf(t, "limits", reflect.ValueOf(&repo.Limits).Elem()),
		settingsOf(t, "ranking", reflect.ValueOf(&repo.Ranking).Elem())...)
	for path := range readers {
		if !slices.ContainsFunc(settings, func(s setting) bool { return s.path == path }) {
			t.Errorf("%s is no setting any more", path)
		}
	}

	moved := make(map[string]map[string]bool) // setting -> thinkers whose fingerprint changes with it in some frame
	for _, s := range settings {
		moved[s.path] = make(map[string]bool)
		if _, found := readers[s.path]; !found {
			t.Errorf("%s needs a row in readers", s.path)
		}
	}
	thinkers := all(t)
	for i := range thinkers {
		thinkers[i].Thinker = &probe{Thinker: thinkers[i].Thinker, settings: settings, moved: moved}
	}
	r, err := runner.New(t.Context(), runner.Options{
		Repo: repo, Board: thinkertest.NewBoard(t), Thinkers: thinkers, Gateway: llm.Fake{}, Env: thinkertest.NoEnv, DataDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	for path, ids := range readers {
		for _, id := range ids {
			if !moved[path][id] {
				t.Errorf("%s reads %s, but its fingerprint stays the same when that changes", id, path)
			}
		}
	}
}

// setting is a number, a text or a list of the configuration.
type setting struct {
	path  string
	value reflect.Value
}

// settingsOf returns the settings below a struct by the names they have in a repo file.
func settingsOf(t *testing.T, prefix string, group reflect.Value) []setting {
	t.Helper()
	var found []setting
	for field, value := range group.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		path := prefix + "." + name
		if value.Kind() == reflect.Struct {
			found = append(found, settingsOf(t, path, value)...)
			continue
		}
		found = append(found, setting{path, value})
	}
	return found
}

// other returns another value of the same type.
func other(value reflect.Value) reflect.Value {
	changed := reflect.New(value.Type()).Elem()
	switch value.Kind() {
	case reflect.Bool:
		changed.SetBool(!value.Bool())
	case reflect.Int:
		changed.SetInt(value.Int()*2 + 1)
	case reflect.Float64:
		changed.SetFloat(value.Float()*2 + 1)
	case reflect.String:
		changed.SetString(value.String() + "x")
	case reflect.Slice:
		changed.Set(reflect.AppendSlice(changed, value))
		changed.Set(reflect.Append(changed, other(reflect.Zero(value.Type().Elem()))))
	case reflect.Map:
		changed.Set(reflect.MakeMap(value.Type()))
		for key, entry := range value.Seq2() {
			changed.SetMapIndex(key, other(entry))
		}
	default:
		panic("a setting of a new type: " + value.Type().String())
	}
	return changed
}

// probe asks a thinker for its fingerprint with every setting changed in turn.
type probe struct {
	thinker.Thinker

	settings []setting
	moved    map[string]map[string]bool
}

func (p *probe) fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	if inner, ok := p.Thinker.(thinker.Fingerprinter); ok {
		return inner.Fingerprint(ctx, rc)
	}
	return nil, nil
}

func (p *probe) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	fingerprint, err := p.fingerprint(ctx, rc)
	if err != nil {
		return nil, err
	}
	before, err := canon.Hash(fingerprint, 64)
	if err != nil {
		return nil, err
	}
	for _, s := range p.settings {
		kept := reflect.ValueOf(s.value.Interface())
		s.value.Set(other(s.value))
		changed, err := p.fingerprint(ctx, rc)
		if err == nil {
			var after string
			if after, err = canon.Hash(changed, 64); after != before {
				p.moved[s.path][p.Manifest().ID] = true
			}
		}
		s.value.Set(kept)
		if err != nil {
			return nil, err
		}
	}
	return p.fingerprint(ctx, rc)
}

func (p *probe) TokenBudget(rc *thinker.Run) (int, error) {
	if inner, ok := p.Thinker.(thinker.TokenBudgeter); ok {
		return inner.TokenBudget(rc)
	}
	return p.Manifest().TokenBudget, nil
}

func (p *probe) EndRound() {
	if inner, ok := p.Thinker.(thinker.RoundEnder); ok {
		inner.EndRound()
	}
}
