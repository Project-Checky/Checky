package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
)

// Ranking holds the numbers behind the order of the findings and the fixed functions of the briefing, the balance
// and the harmony ledger. config/ranking.yaml says what each one does, and a repo file may change them under
// "ranking".
type Ranking struct {
	Severity        map[string]float64 `json:"severity"` // per detector, 0..1
	DefaultSeverity float64            `json:"default_severity"`
	MissingValue    float64            `json:"missing_value"` // used when a factor cannot be computed
	MinFactor       float64            `json:"min_factor"`    // floor of reach and activity
	TieBreak        []string           `json:"tie_break"`
	Thresholds      Thresholds         `json:"thresholds"`
	Briefing        BriefingRules      `json:"briefing"`
	Verdict         VerdictRules       `json:"verdict"`
	Harmony         HarmonyRules       `json:"harmony"`
}

// Thresholds decide what a detector reports. Percentiles and shares are 0..1.
type Thresholds struct {
	HubPercentile             float64 `json:"hub_percentile"`
	HotspotPercentile         float64 `json:"hotspot_percentile"`
	OversizedPercentile       float64 `json:"oversized_percentile"`
	OversizedMedianFactor     float64 `json:"oversized_median_factor"`
	UnstableShare             float64 `json:"unstable_share"`
	UnstableMaxInstability    float64 `json:"unstable_max_instability"`
	CochangeMinShared         int     `json:"cochange_min_shared"`
	CochangeMinShare          float64 `json:"cochange_min_share"`
	KnowledgeIslandTopShare   float64 `json:"knowledge_island_top_share"`
	KnowledgeIslandMinCommits int     `json:"knowledge_island_min_commits"`
	DuplicateMinTokens        int     `json:"duplicate_min_tokens"`
	DuplicateMaxFileBytes     int     `json:"duplicate_max_file_bytes"`

	DriftEdgeWeightFactor        float64 `json:"drift_edge_weight_factor"`
	DriftEdgeWeightMinRefs       int     `json:"drift_edge_weight_min_refs"`
	DriftEdgeTargetsMax          int     `json:"drift_edge_targets_max"`
	DriftModuleMetricMinRelative float64 `json:"drift_module_metric_min_relative"`
	DriftHotspotMinRise          float64 `json:"drift_hotspot_min_rise"`
	DriftLightMinMagnitude       float64 `json:"drift_light_min_magnitude"`
	ChangepointMinSteps          int     `json:"changepoint_min_steps"`
	ChangepointMinFactor         float64 `json:"changepoint_min_factor"`
	ChangepointTop               int     `json:"changepoint_top"`

	ReviewThinMinLines          int     `json:"review_thin_min_lines"`
	ReviewThinMaxApprovals      int     `json:"review_thin_max_approvals"`
	ReviewThinMaxCommentsPer100 float64 `json:"review_thin_max_comments_per_100"`
	ReviewThinWindowDays        int     `json:"review_thin_window_days"`
	ReviewThinReachPercentile   float64 `json:"review_thin_reach_percentile"`
	ReviewThinMinModuleLines    int     `json:"review_thin_min_module_lines"`
	ReviewThinMinShare          float64 `json:"review_thin_min_share"`
}

// BriefingRules decide the mood of the mascot, the module lights and the trend.
type BriefingRules struct {
	MaxPerDetector    int               `json:"max_per_detector,omitzero"` // 0 or not stated: no limit
	AlarmDetectors    []string          `json:"alarm_detectors"`
	AlarmTop          int               `json:"alarm_top"`
	RedTopShare       float64           `json:"red_top_share"`
	RedMaxModuleShare float64           `json:"red_max_module_share"`
	TrendSteadyBand   float64           `json:"trend_steady_band"`
	TrendRelativeTo   map[string]string `json:"trend_relative_to"` // metric -> the size it is divided by
}

// VerdictRules decide when a row of the balance counts as better or worse.
type VerdictRules struct {
	SameBand   float64 `json:"same_band"`
	MinChanges int     `json:"min_changes"`
}

// HarmonyRules say how much a quarter needs before a value of the team ledger is stated (docs/adr/0314).
type HarmonyRules struct {
	MinPeople            int     `json:"min_people"`
	MinPullRequests      int     `json:"min_pull_requests"`
	MinComments          int     `json:"min_comments"`
	MinSigns             int     `json:"min_signs"`
	ToneMinConfidence    float64 `json:"tone_min_confidence"`
	ToneSamplePerQuarter int     `json:"tone_sample_per_quarter"`
	LevelBand            float64 `json:"level_band"`
}

// ranking reads the shared ranking and puts the section of a repo file over it. A group of numbers is merged one by
// one, everything below a group is replaced as a whole.
func (d Dirs) ranking(override jsontext.Value) (Ranking, error) {
	path := filepath.Join(d.Config, "ranking.yaml")
	fields, err := ReadYAML(path, map[string]any{})
	if err != nil {
		return Ranking{}, err
	}
	if override.Kind() == jsontext.KindBeginObject {
		var changes map[string]any
		if err := json.Unmarshal(override, &changes); err != nil {
			return Ranking{}, fmt.Errorf("ranking: %w", err)
		}
		for key, value := range changes {
			group, isGroup := fields[key].(map[string]any)
			change, changesGroup := value.(map[string]any)
			if isGroup && changesGroup {
				maps.Copy(group, change)
			} else {
				fields[key] = value
			}
		}
	}
	if err := checkComplete(fields); err != nil {
		return Ranking{}, fmt.Errorf("read %s: %w", path, err)
	}
	ranking, err := decode(fields, Ranking{})
	if err != nil {
		return Ranking{}, fmt.Errorf("ranking: %w", err)
	}
	return ranking, nil
}

// checkComplete refuses a ranking without one of its numbers: read as 0, a missing threshold would report every file.
func checkComplete(fields map[string]any) error {
	text, err := json.Marshal(Ranking{}) // names every key that is not optional
	if err != nil {
		return err
	}
	var wanted map[string]any
	if err := json.Unmarshal(text, &wanted); err != nil {
		return err
	}
	return missingKeys("", wanted, fields)
}

func missingKeys(prefix string, wanted, fields map[string]any) error {
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(wanted)) {
		value, found := fields[key]
		if !found || value == nil {
			errs = append(errs, fmt.Errorf("%s%s is missing", prefix, key))
			continue
		}
		group, isGroup := wanted[key].(map[string]any)
		if stated, ok := value.(map[string]any); ok && isGroup {
			errs = append(errs, missingKeys(prefix+key+".", group, stated))
		}
	}
	return errors.Join(errs...)
}
