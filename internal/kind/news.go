package kind

// NewsFacts is what happened between a comparison snapshot and the newest snapshot, measured. No model wrote any
// of it. There is one note per comparison that ends at the newest snapshot, in the frame of that pair.
type NewsFacts struct {
	Compare    string                 `json:"compare" kind:"required"` // label of the comparison snapshot: prev | d30 | t0 | ...
	Window     NewsWindow             `json:"window" kind:"free"`
	Figures    []NewsFigure           `json:"figures" kind:"free"`    // the fixed key figures, in display order
	Candidates []NewsCandidate        `json:"candidates" kind:"free"` // one entry per thing that happened, by tier, then by a fixed order of types
	Lines      map[string][]LinePoint `json:"lines" kind:"free"`      // metric -> one point per daily snapshot of the last 14 days, oldest first
	Coverage   NewsCoverage           `json:"coverage" kind:"free"`
	Known      []string               `json:"known"` // standing facts that are not news, as measured sentences
	// Landed and Files are measured data for two charts. They are not sent to the model of the briefing.
	Landed []LandedModule `json:"landed" kind:"extra"` // one entry per module at the newer snapshot
	Files  []ChartFile    `json:"files" kind:"extra"`  // the files with the highest hotspot value, and every file of a ranked hotspot
}

// NewsWindow is the time a news.facts note is about. The labels are names of the repo file that no sentence uses.
//
// Events carry their own time: the span of events runs from the date of the earlier commit to that of the later
// one, and an event after the later commit counts with the next one.
type NewsWindow struct {
	FromLabel  string  `json:"from_label"`
	ToLabel    string  `json:"to_label"`
	FromDay    string  `json:"from_day"` // as a reader names it: "Thursday 26 Nov 2026"
	ToDay      string  `json:"to_day"`
	FromCommit string  `json:"from_commit"`
	ToCommit   string  `json:"to_commit"`
	FromDate   string  `json:"from_date"`
	ToDate     string  `json:"to_date"`
	EventsFrom string  `json:"events_from"`
	EventsTo   string  `json:"events_to"`
	Days       float64 `json:"days"`    // length of the event span
	Changes    int     `json:"changes"` // merged changes in the span, without the change that is the earlier commit
}

// NewsFigure is one key figure.
type NewsFigure struct {
	ID     string     `json:"id"` // rule_breaks | modules_in_cycle | merged_changes | bug_reports | ai_marker_prs | unapproved_merges
	Label  string     `json:"label"`
	Value  *float64   `json:"value"`  // nil when not measured
	Of     *int       `json:"of"`     // the base of a share
	Unit   string     `json:"unit"`   // agrees with Of when that is set, else with Value: "1 issue", "3 issues", "1 of 17 changes"
	Usual  *Usual     `json:"usual"`  // nil with fewer than 14 days of history
	State  string     `json:"state"`  // better | same | watch | none
	Series []DayValue `json:"series"` // one point per day for the 14 days up to the later commit, or none
	Hint   string     `json:"hint"`   // one short measured sentence
}

// Usual is what a figure was before the window.
type Usual struct {
	Value float64 `json:"value"`
	Of    *int    `json:"of"`
	Basis string  `json:"basis"`
}

// DayValue is a number for one day.
type DayValue struct {
	Date  string  `json:"date"`
	Value float64 `json:"value"`
}

// LinePoint is a metric at one snapshot.
type LinePoint struct {
	Date  string  `json:"date"`
	Label string  `json:"label"`
	Value float64 `json:"value"`
}

// The types of a NewsCandidate. The roles of a type are fixed (docs/adr/0333).
const (
	NewsRuleBreak     = "rule-break"
	NewsStructure     = "structure"
	NewsLargeChange   = "large-change"
	NewsAIMarker      = "ai-marker"
	NewsBugReports    = "bug-reports"
	NewsReview        = "review"
	NewsTeam          = "team"
	NewsDecision      = "decision"
	NewsFindings      = "findings"
	NewsEndpoints     = "endpoints"
	NewsHotspotChange = "hotspot-change"
)

// NewsCandidate is one thing that happened. No body text of an issue or a pull request is stored here: the reader
// of the briefing fetches it from the notes the entries name.
type NewsCandidate struct {
	Type      string      `json:"type"`      // one of the News constants
	Tier      int         `json:"tier"`      // 1 target broken, 2 one change needs a look, 3 unusual rate, 4 standing
	Unusual   bool        `json:"unusual"`   // false when the count is inside the usual range
	Direction string      `json:"direction"` // worse | better | neutral
	Roles     []string    `json:"roles"`     // cto, engineer
	Title     string      `json:"title"`     // a measured sentence
	Value     *float64    `json:"value"`     // nil for structure: its title counts dependencies and modules
	Of        *int        `json:"of"`
	Unit      string      `json:"unit"`
	Usual     *Usual      `json:"usual"`
	Facts     []string    `json:"facts"` // measured sentences, each with its numbers and units written out
	Modules   []string    `json:"modules"`
	Entries   []NewsEntry `json:"entries"` // at most 8
	More      int         `json:"more"`    // entries left out
}

// NewsEntry is one item behind a candidate.
type NewsEntry struct {
	Ref     string   `json:"ref"` // "pr:14808" | "issue:14834" | "file:<path>" | "module:<name>" | "rule:<id>" | "endpoint:<METHOD path>" | "adr:<id>" | "team:<theme id>"
	Note    *string  `json:"note"`
	Title   string   `json:"title"`
	Date    string   `json:"date"`
	Labels  []string `json:"labels"`
	Modules []string `json:"modules"`
	Files   *int     `json:"files"`
	URL     string   `json:"url"`
	Detail  string   `json:"detail"` // one measured sentence or ""
	// Flag and Question are set only on the entries of the candidate team, one per flagged theme of team.harmony.
	Flag     string  `json:"flag,omitzero"`     // look | good
	Question *string `json:"question,omitzero"` // of a theme that needs a look, or ""
}

// NewsCoverage says what the facts compare and what Checky does not look at.
type NewsCoverage struct {
	Compared   []string `json:"compared"`
	NotCovered []string `json:"not_covered"`
}

// LandedModule says what arrived in one module.
type LandedModule struct {
	Module  string   `json:"module"`
	LOC     int      `json:"loc"`
	Changes int      `json:"changes"` // merged changes of the event span that touched the module
	News    []string `json:"news"`    // the candidate types rule-break and structure that name this module and did not get better
}

// ChartFile is a file in the hotspot chart.
type ChartFile struct {
	Path       string  `json:"path"`
	Module     *string `json:"module"`
	Commits    int     `json:"commits"`    // in the twelve months before
	Complexity int     `json:"complexity"` // functions plus decision points
	Hotspot    *int    `json:"hotspot"`    // rank of its ranked hotspot finding
	Touched    bool    `json:"touched"`    // a merged change of the event span changed the file
}

// InsightsFacts is the data of the charts on the page Insights that a view cannot count from the export
// (docs/adr/0326). There is one note per comparison that ends at the newest snapshot, beside its news.facts.
//
// No name, login, key or hash of a person is stored: only shares, counts and booleans (docs/adr/0314).
type InsightsFacts struct {
	Compare  string          `json:"compare" kind:"required"` // as in news.facts
	Window   InsightsWindow  `json:"window" kind:"free"`
	Widest   *WidestMerges   `json:"widest" kind:"free"` // nil without the dependency graph of the newest snapshot
	ByModule ChangesByModule `json:"by_module" kind:"free"`
	// Areas is the whole history up to the newest snapshot, the same for every comparison. nil without the
	// dependency graph, and with fewer than three people in the months of the chart.
	Areas *AreaChart `json:"areas" kind:"free"`
}

// InsightsWindow is the part of the NewsWindow the charts show.
type InsightsWindow struct {
	FromDay    string `json:"from_day"`
	ToDay      string `json:"to_day"`
	EventsFrom string `json:"events_from"`
	EventsTo   string `json:"events_to"`
	Changes    int    `json:"changes"`
}

// WidestMerges are the merged changes of the window that reach the most modules.
type WidestMerges struct {
	Modules   []GroupedModule `json:"modules"`    // group by group in the order of the first module of each group, then by name
	SignKinds []string        `json:"sign_kinds"` // the warning signs measured for this window: large | unapproved | hotspot | ai-marker
	Rows      []WideMerge     `json:"rows"`       // at most 6
	Rest      OtherMerges     `json:"rest"`
}

// GroupedModule is a module with its group.
type GroupedModule struct {
	Name  string `json:"name"`
	Group string `json:"group"`
}

// WideMerge is one merged change with the modules it reaches.
type WideMerge struct {
	Ref     string   `json:"ref"`
	Title   string   `json:"title"`
	URL     string   `json:"url"`
	Files   int      `json:"files"`   // file paths it changed
	Changed []string `json:"changed"` // the modules it changed
	Uses    []string `json:"uses"`    // the other modules with a production file that imports a file it changed
	Reach   int      `json:"reach"`   // the number of both
	Signs   []string `json:"signs"`
}

// OtherMerges sums up the merged changes of the window without a row.
type OtherMerges struct {
	Merges   int  `json:"merges"`
	Reaching int  `json:"reaching"`  // of them the ones that reach a module
	ReachMin *int `json:"reach_min"` // of those
	ReachMax *int `json:"reach_max"`
	NoModule int  `json:"no_module"` // the ones that reach no module
}

// ChangesByModule lists the newest merged changes per module, each change once, newest first. The first PerModule
// rows that name a module are its newest changes.
type ChangesByModule struct {
	PerModule int            `json:"per_module"`
	Rows      []MergedChange `json:"rows"`
}

// MergedChange is a merged change with the modules it names.
type MergedChange struct {
	Ref     string   `json:"ref"`
	Title   string   `json:"title"`
	URL     string   `json:"url"`
	Day     string   `json:"day"`
	Modules []string `json:"modules"`
}

// AreaChart says how the merges of the busiest areas spread over people.
type AreaChart struct {
	Months         []string   `json:"months"`      // up to the month of the newest snapshot
	RecentFrom     string     `json:"recent_from"` // the first of the last four months, which "recent" means everywhere
	MinMonthMerges int        `json:"min_month_merges"`
	BusyMerges     int        `json:"busy_merges"`
	Rows           []AreaRow  `json:"rows"`         // at most 14, the one with the most merges first
	SameTop        *AreaShare `json:"same_top"`     // of the areas with BusyMerges recent merges, the largest number with the same top author
	OwnerIsTop     *AreaShare `json:"owner_is_top"` // the rows whose only owner in CODEOWNERS is the top author, nil without that file
}

// AreaRow is one area: a module, with the server and the client part of a module folded into one.
type AreaRow struct {
	Area   string     `json:"area"`
	Merges int        `json:"merges"` // of people, in the months
	Cells  []AreaCell `json:"cells"`  // one per month
	Owner  *string    `json:"owner"`  // "one person" | "team", from the CODEOWNERS file of the newest snapshot
}

// AreaCell is one area in one month.
type AreaCell struct {
	Merges int      `json:"merges"`
	Share  *float64 `json:"share"` // of the person with the most merges, nil with fewer than MinMonthMerges
	Same   bool     `json:"same"`  // that person is the top author of the area in the recent months
}

// AreaShare is a number of areas out of a base.
type AreaShare struct {
	Areas int `json:"areas"`
	Of    int `json:"of"`
}

func newsSpecs() []*Spec {
	return []*Spec{
		define[NewsFacts](Spec{
			Kind: "news.facts", Audience: Public, Levels: []int{3}, TimeModel: State, Stage: 5,
			Description: "The measured facts between a comparison snapshot and the newest one: key figures and candidates.",
		}),
		define[InsightsFacts](Spec{
			Kind: "insights.facts", Audience: Public, Levels: []int{3}, TimeModel: State, Stage: 5,
			Description: "The measured data of the charts on the page Insights that a view cannot count from the export.",
		}),
	}
}
