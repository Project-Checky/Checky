package kind

// Answer is the answer to a question: a view spec plus relations to every note it shows.
//
// A question that got no answer has an answer note without blocks, and Error says why. It shows nothing: a view
// says "no answer" with the reason (docs/views.md).
type Answer struct {
	Question     string             `json:"question" kind:"required"` // note id of the question
	Title        string             `json:"title" kind:"required"`
	Blocks       []Object           `json:"blocks" kind:"required"` // of a view spec, see internal/view
	Persona      string             `json:"persona"`
	Intent       string             `json:"intent"`
	Model        string             `json:"model"`
	Error        string             `json:"error"` // set only when no view could be built
	InputKey     string             `json:"input_key,omitzero" kind:"extra"`
	CandidateKey string             `json:"candidate_key,omitzero" kind:"extra"` // only with an error: hash of the notes the model was offered
	GraphFrames  map[string]*string `json:"graph_frames,omitzero" kind:"extra"`  // only for a question with a point in time: "<property>:<label>" -> key of the frame
}

// ViewSpec is a page made of blocks, see internal/view.
type ViewSpec struct {
	Title  string   `json:"title,omitzero"`
	Blocks []Object `json:"blocks,omitzero"`
}

// Briefing is the precomputed answer to the implicit question of one persona for one snapshot.
type Briefing struct {
	Persona      string           `json:"persona" kind:"required"`
	Snapshot     string           `json:"snapshot" kind:"required"` // label
	Headline     string           `json:"headline" kind:"required"`
	Mood         string           `json:"mood" kind:"required" enum:"calm|attentive|alarmed|happy"`
	FixFirst     []FixFirst       `json:"fix_first"`
	ModuleLights []ModuleLight    `json:"module_lights" kind:"free"`
	Trend        map[string]Trend `json:"trend" kind:"free"` // metric -> its course
	View         ViewSpec         `json:"view" kind:"free"`

	Commit         string          `json:"commit" kind:"extra"`
	MoodReason     string          `json:"mood_reason" kind:"extra"`
	Findings       int             `json:"findings" kind:"extra"`
	ByDetector     map[string]int  `json:"by_detector" kind:"extra"`
	NewFindings    int             `json:"new_findings" kind:"extra"`
	DriftVerdicts  map[string]int  `json:"drift_verdicts" kind:"extra"`
	MaxPerDetector int             `json:"max_per_detector" kind:"extra"`   // the limit in use, 0 = none
	PassedOver     map[string]int  `json:"passed_over" kind:"extra"`        // detector -> findings the selection went past because of the limit
	Detectors      map[string]bool `json:"detectors,omitzero" kind:"extra"` // only for a snapshot without findings: which detectors ran there
}

// The moods of a briefing.
const (
	MoodCalm      = "calm"
	MoodAttentive = "attentive"
	MoodAlarmed   = "alarmed"
	MoodHappy     = "happy"
)

// FixFirst is a finding the briefing puts at the top.
type FixFirst struct {
	Rank     int     `json:"rank" kind:"required"`
	Finding  string  `json:"finding" kind:"required"`
	Ranked   string  `json:"ranked" kind:"required"`
	Judgment *string `json:"judgment"`
	Title    string  `json:"title" kind:"required"`
}

// ModuleLight is the state of one module at a glance.
type ModuleLight struct {
	Module        string `json:"module"`
	Light         string `json:"light"` // green | amber | red
	Findings      int    `json:"findings"`
	InTop         int    `json:"in_top"`
	AlarmFindings int    `json:"alarm_findings"`
}

// Trend is the course of one metric. The fields from Against on compare with the previous key snapshot and are
// absent at the first one.
type Trend struct {
	Series     []TrendPoint     `json:"series"`
	After      *float64         `json:"after"`
	Against    string           `json:"against,omitzero"` // label of the previous key snapshot
	Before     *float64         `json:"before,omitzero"`
	RelativeTo Optional[string] `json:"relative_to,omitzero"` // the metric both values are divided by, null without one
	Change     *float64         `json:"change,omitzero"`      // relative
	Verdict    string           `json:"verdict,omitzero"`     // better | worse | steady
}

// TrendPoint is a metric at one snapshot.
type TrendPoint struct {
	Label string  `json:"label"`
	Date  string  `json:"date"`
	Value float64 `json:"value"`
	Key   bool    `json:"key"` // a key snapshot
}

// BriefingToday is the briefing of one role for one comparison: a model read the facts, weighed them and wrote it.
//
// The model chooses and orders the tiles and writes the texts, from the profile of the role (docs/adr/0333). The
// program checks every number, date, pull request, issue, file and module against the facts, puts a new rule break
// first and sets the mood by rule.
type BriefingToday struct {
	Role       string         `json:"role" kind:"required" enum:"cto|engineer"`
	Compare    string         `json:"compare" kind:"required"` // label of the comparison snapshot, as in the facts
	Facts      string         `json:"facts" kind:"required"`   // id of the news.facts note this was written from
	Mood       string         `json:"mood" kind:"required" enum:"calm|attentive|alarmed|happy"`
	Headline   string         `json:"headline" kind:"required"`
	Detail     string         `json:"detail"`
	Tiles      []BriefingTile `json:"tiles"`
	Usual      []string       `json:"usual"` // candidate types in no tile whose candidates are all inside the usual range
	MoodReason string         `json:"mood_reason" kind:"extra"`
	LeftOut    []string       `json:"left_out" kind:"extra"` // candidate types in no tile that are not usual: there are three tiles at most
	Model      string         `json:"model" kind:"extra"`
	InputKey   string         `json:"input_key" kind:"extra"`
}

// BriefingTile is one topic of the briefing.
type BriefingTile struct {
	Type       string    `json:"type" kind:"required"` // the candidate type that leads the tile
	Candidates []string  `json:"candidates"`           // candidate types the tile covers
	Title      string    `json:"title" kind:"required"`
	Statement  string    `json:"statement"` // one sentence: the whole topic at the level of the role. "" in a tile the program built
	Rows       []TileRow `json:"rows" kind:"free"`
	Why        string    `json:"why"`                            // one sentence: why this is here for the role
	Measured   bool      `json:"measured,omitzero" kind:"extra"` // the program built the tile, no model wrote it
}

// TileRow is one line of a tile.
type TileRow struct {
	Text string  `json:"text"`
	Note *string `json:"note"`
	Tag  string  `json:"tag"` // better | same | watch
}

func briefingSpecs() []*Spec {
	return []*Spec{
		define[Answer](Spec{
			Kind: "answer", Audience: Private, Levels: []int{4}, TimeModel: State, Stage: 4,
			Description:     "A view built for one question.",
			TextFields:      []string{"title"},
			TextTrees:       []string{"blocks"},
			ReferenceFields: []string{"question"},
		}),
		define[Briefing](Spec{
			Kind: "briefing", Audience: Public, Levels: []int{4}, TimeModel: State, Stage: 2,
			Description: "The start view of one persona.",
		}),
		define[BriefingToday](Spec{
			Kind: "briefing.today", Audience: Public, Levels: []int{4}, TimeModel: State, Stage: 5,
			Description:     "The briefing of one role for one comparison, written by a model from the measured facts.",
			TextFields:      []string{"headline", "detail"},
			TextTrees:       []string{"tiles"},
			ReferenceFields: []string{"facts"},
		}),
	}
}
