package kind

// TeamHarmony says how the team works together, from the review and comment activity GitHub recorded
// (docs/adr/0314). It is a ledger of signals, no score: none of them alone has an agreed good direction.
//
// Team level only: no login, no name and no row per person. Every count and value is deterministic; the tone
// shares count the answers the decision model gave per comment (comment.tone).
type TeamHarmony struct {
	WindowFrom string            `json:"window_from" kind:"required"`
	WindowTo   string            `json:"window_to" kind:"required"`
	Rule       string            `json:"rule"` // in plain words, with the thresholds used
	Caveats    []string          `json:"caveats"`
	ToneModel  *string           `json:"tone_model"` // nil when none was asked
	Thresholds HarmonyThresholds `json:"thresholds" kind:"free"`
	Coverage   HarmonyCoverage   `json:"coverage" kind:"required"`
	Signals    []HarmonySignal   `json:"signals"`  // in a fixed order
	Quarters   []HarmonyQuarter  `json:"quarters"` // every quarter of the window, oldest first
	Headline   string            `json:"headline"` // one sentence counting the themes flagged look and good
	Themes     []HarmonyTheme    `json:"themes"`   // spread, depth, flow and tone
}

// HarmonyThresholds are the numbers behind the rule, from the part harmony of config/ranking.yaml.
type HarmonyThresholds struct {
	MinPeople            float64 `json:"min_people"`
	MinPullRequests      float64 `json:"min_pull_requests"`
	MinComments          float64 `json:"min_comments"`
	MinSigns             float64 `json:"min_signs"`
	ToneMinConfidence    float64 `json:"tone_min_confidence"`
	LevelBand            float64 `json:"level_band"`
	ToneSamplePerQuarter float64 `json:"tone_sample_per_quarter"`
	BaselineQuarters     int     `json:"baseline_quarters"`
}

// HarmonyCoverage says what the signals rest on.
type HarmonyCoverage struct {
	PullRequests   int `json:"pull_requests"`   // of people with a review record in the window
	WithDiscussion int `json:"with_discussion"` // of them with a github.discussion note
	Comments       int `json:"comments"`        // of people on them
	CommentsJudged int `json:"comments_judged"` // of them with a comment.tone note
	BotComments    int `json:"bot_comments"`
}

// The movements of a HarmonySignal.
const (
	MovementUp            = "up"
	MovementDown          = "down"
	MovementLevel         = "level"
	MovementNotEnoughData = "not_enough_data"
)

// HarmonySignal is one measure over the quarters.
type HarmonySignal struct {
	ID       string        `json:"id" kind:"required"`
	Label    string        `json:"label" kind:"required"`
	Group    string        `json:"group" kind:"required"` // collaboration | tone
	Unit     string        `json:"unit" kind:"required"`  // share (0..1) | minutes | per pull request | people | per 100 lines
	Latest   HarmonyLatest `json:"latest" kind:"required"`
	Baseline *float64      `json:"baseline"`                 // median of the values of the four full quarters right before the latest one
	Movement string        `json:"movement" kind:"required"` // one of the Movement constants
	Reason   string        `json:"reason"`                   // one plain sentence when the latest value or the movement is missing
}

// HarmonyLatest is a signal in the latest full quarter.
type HarmonyLatest struct {
	Quarter *string  `json:"quarter"` // "2026-Q3", nil when the window holds no full quarter
	Value   *float64 `json:"value"`
	N       int      `json:"n"` // the base of the value: pull requests, people, pairs, signs or judged comments
}

// HarmonyQuarter is one calendar quarter. One with fewer active people than the threshold states no value and no
// count, because the numbers would point at the few people there were.
type HarmonyQuarter struct {
	Quarter            string              `json:"quarter" kind:"required"`
	From               string              `json:"from" kind:"required,name=from_"`
	To                 string              `json:"to" kind:"required"`
	Partial            bool                `json:"partial" kind:"required"`
	EnoughPeople       bool                `json:"enough_people" kind:"required"`
	MergedPullRequests int                 `json:"merged_pull_requests"`
	Values             map[string]*float64 `json:"values"` // signal id -> value
	N                  map[string]int      `json:"n"`      // signal id -> base of the value
}

// The flags of a HarmonyTheme.
const (
	FlagLook = "look"
	FlagGood = "good"
	FlagNone = "none"
)

// HarmonyTheme is several signals read together by a fixed rule. It is the only part that judges.
type HarmonyTheme struct {
	ID       string   `json:"id" kind:"required"` // spread | depth | flow | tone
	Label    string   `json:"label" kind:"required"`
	Reading  string   `json:"reading" kind:"required"` // one or two words: "Broadening", "Getting shallower", ...
	Flag     string   `json:"flag"`
	Sentence string   `json:"sentence"` // one plain sentence naming what moved, with the figures
	Question string   `json:"question"` // only with the flag look: about the practice, never about a person
	Signals  []string `json:"signals"`  // ids of the signals the theme is read from
}

func (p *HarmonyTheme) setDefaults() { p.Flag = FlagNone }

func harmonySpecs() []*Spec {
	return []*Spec{
		define[TeamHarmony](Spec{
			Kind: "team.harmony", Audience: Public, Levels: []int{2}, TimeModel: State, Stage: 5,
			Description: "How the team reviews and talks in pull requests, per quarter, at team level.",
		}),
	}
}
