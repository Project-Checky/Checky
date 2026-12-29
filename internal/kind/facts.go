package kind

// ModuleFacts are measured facts per module at one key snapshot, for the colours of the module map
// (docs/adr/0341). Counts, shares and booleans only: no name, login or key of a person (docs/adr/0314).
//
// The window is the twelve months before the date of the snapshot. It leaves its start out and holds its end, and
// the change that holds the snapshot commit counts inside.
type ModuleFacts struct {
	Commit       string              `json:"commit" kind:"required"`
	WindowFrom   string              `json:"window_from" kind:"required"`
	WindowTo     string              `json:"window_to" kind:"required"`
	Modules      []ModuleFact        `json:"modules" kind:"free"`           // one entry per module of the dependency graph, sorted
	BugRule      string              `json:"bug_rule" kind:"required"`      // when a merged change is a bug fix, as one plain sentence
	BugsMeasured bool                `json:"bugs_measured" kind:"required"` // false when no change carries a bug label and the board has no issue
	Cochange     ModuleCochange      `json:"cochange" kind:"free"`
	Coverage     ModuleFactsCoverage `json:"coverage" kind:"free"`
}

// ModuleFact holds the facts of one module. A nil count was not measured, a nil share has no base.
type ModuleFact struct {
	Module          string   `json:"module"`
	Files           int      `json:"files"` // production files at the snapshot
	LOC             *int     `json:"loc"`
	TestedFiles     *int     `json:"tested_files"` // with a direct test reference, nil without a test map
	TestedShare     *float64 `json:"tested_share"`
	OneAuthorFiles  *int     `json:"one_author_files"` // with exactly one author, nil without the ownership table
	OneAuthorShare  *float64 `json:"one_author_share"`
	Changes         int      `json:"changes"`   // merged changes of the window that touched the module
	BugFixes        *int     `json:"bug_fixes"` // of them
	BugFixesPerKLOC *float64 `json:"bug_fixes_per_kloc"`
	ReviewPRs       int      `json:"review_prs"` // merged pull requests of people with a review record
	ThinPRs         int      `json:"thin_prs"`   // of them the thinly reviewed ones
	ThinShare       *float64 `json:"thin_share"` // nil with fewer than 5 ReviewPRs
}

// ModuleCochange says which modules change together.
type ModuleCochange struct {
	MinShared   int                  `json:"min_shared"`
	MaxModules  int                  `json:"max_modules"`
	Changes     int                  `json:"changes"`      // merged changes that touched 2 to MaxModules modules
	SkippedWide int                  `json:"skipped_wide"` // those that touched more
	Pairs       []ModuleCochangePair `json:"pairs"`        // at most 200, the strongest first
}

// ModuleCochangePair is two modules, A before B.
type ModuleCochangePair struct {
	A       string  `json:"a"`
	B       string  `json:"b"`
	Shared  int     `json:"shared"`  // changes that touched both
	Share   float64 `json:"share"`   // of the changes of the less changed one
	Depends bool    `json:"depends"` // the dependency graph has an edge between them, in either direction
}

// ModuleFactsCoverage says which sources the facts had.
type ModuleFactsCoverage struct {
	TestMap       bool `json:"test_map"`
	Ownership     bool `json:"ownership"`
	ReviewRecords int  `json:"review_records"` // in the window
	Issues        bool `json:"issues"`
}

// WorkFacts is the work of the whole history per month: what kind of work was merged, the changes with a visible
// AI marker per tool, and the bug backlog (docs/adr/0337). One note for the repository. No name, login, key or
// hash of a person is stored: only counts (docs/adr/0314).
type WorkFacts struct {
	WindowFrom string      `json:"window_from" kind:"required"` // the first merged change
	WindowTo   string      `json:"window_to" kind:"required"`   // the newest one
	Months     []string    `json:"months"`                      // every UTC month between them, without gaps
	Mix        WorkMix     `json:"mix" kind:"free"`
	AI         *AIWork     `json:"ai" kind:"free"`   // nil when the board has no AI marker
	Bugs       *BugBacklog `json:"bugs" kind:"free"` // nil when the board has no issue
}

// WorkMix counts the merged changes per month and kind. A kind is the prefix of the title when at least half of
// the changes have one, else the label most changes carry when at least half have a label.
type WorkMix struct {
	By           *string    `json:"by"`    // title_prefix | label, nil when no kind could be read
	Kinds        []string   `json:"kinds"` // at most 7, the most frequent first, "other" always last
	Rows         []MixMonth `json:"rows"`
	BugRule      string     `json:"bug_rule"` // one plain sentence
	BugsMeasured bool       `json:"bugs_measured"`
	Rule         string     `json:"rule"` // how a kind was read, as one plain sentence
}

// MixMonth is one month of a WorkMix.
type MixMonth struct {
	Month    string         `json:"month"`
	Changes  int            `json:"changes"`
	BugFixes *int           `json:"bug_fixes"` // nil when bugs are not measured
	Counts   map[string]int `json:"counts"`    // for every kind, zeros included
}

// AIWork counts the merged changes with a visible AI marker.
type AIWork struct {
	Tools []string  `json:"tools"` // the most frequent first
	First *string   `json:"first"` // the day of the first marked change
	Rows  []AIMonth `json:"rows"`
}

// AIMonth is one month of an AIWork. Each change counts once, under the tool of its first marker.
type AIMonth struct {
	Month   string         `json:"month"`
	Changes int            `json:"changes"` // with a marker
	Of      int            `json:"of"`      // all merged changes of the month
	ByTool  map[string]int `json:"by_tool"`
}

// BugBacklog counts the issues with the bug label.
type BugBacklog struct {
	Label   string     `json:"label"`
	Total   int        `json:"total"`
	OpenNow int        `json:"open_now"`
	Rows    []BugMonth `json:"rows"`
}

// BugMonth is one month of a BugBacklog.
type BugMonth struct {
	Month             string   `json:"month"`
	Opened            int      `json:"opened"`
	Closed            int      `json:"closed"`
	OpenEnd           int      `json:"open_end"`             // open at the end of the month
	MedianDaysToClose *float64 `json:"median_days_to_close"` // of the bugs closed in that month, nil with fewer than 5
}

// FlowFacts says how pull requests flow from review to release (docs/adr/0338). One note per repository. The
// current quarter is the quarter of WindowTo: no clock of the machine is read. Counts, times and booleans only
// (docs/adr/0314).
type FlowFacts struct {
	WindowFrom string       `json:"window_from" kind:"required"` // the first merge on the board
	WindowTo   string       `json:"window_to" kind:"required"`   // the newest one
	Reviews    *ReviewFlow  `json:"reviews" kind:"free"`         // nil when the board has no change.review note
	Release    *ReleaseFlow `json:"release" kind:"free"`         // nil when the board has no release event
}

// ReviewFlow describes the pull requests of people with a review record in the twelve months up to the newest one.
type ReviewFlow struct {
	Months    int           `json:"months"`
	From      *string       `json:"from"`
	To        *string       `json:"to"`
	PRs       int           `json:"prs"`
	Thin      int           `json:"thin"`   // thinly reviewed among them
	Points    []ReviewPoint `json:"points"` // one per pull request, sorted by lines, then comments
	MergeTime MergeTime     `json:"merge_time"`
}

// ReviewPoint is a pull request without number, title and author.
type ReviewPoint struct {
	Lines    int  `json:"lines"`
	Comments int  `json:"comments"` // inline comments of people
	Thin     bool `json:"thin"`
	Minutes  *int `json:"minutes"` // from opening to merge
}

// MergeTime says how long pull requests were open.
type MergeTime struct {
	MedianMinutes *int              `json:"median_minutes"`
	P90Minutes    *int              `json:"p90_minutes"`
	Buckets       []MergeTimeBucket `json:"buckets"`
}

// MergeTimeBucket counts the pull requests of one span. A lower limit belongs to its bucket: 60 minutes is
// "1 to 4 hours".
type MergeTimeBucket struct {
	Label string `json:"label"`
	PRs   int    `json:"prs"`
}

// ReleaseFlow describes the time from merge to release. A release is a name, and its date the earliest event with
// that name.
type ReleaseFlow struct {
	Releases   int              `json:"releases"`
	Last       NamedRelease     `json:"last"`
	Unreleased int              `json:"unreleased"` // merged changes in no release
	Rows       []ReleaseQuarter `json:"rows"`       // one per UTC quarter with a merged change, oldest first
}

// NamedRelease is a release with its day.
type NamedRelease struct {
	Name string `json:"name"`
	Date string `json:"date"`
}

// ReleaseQuarter is one quarter of a ReleaseFlow. A change whose release has no event, and one merged before the
// first release on the board, are left out: what released it is not known.
type ReleaseQuarter struct {
	Quarter    string   `json:"quarter"`
	Changes    int      `json:"changes"` // merged in the quarter and in a release with a known date
	MedianDays *float64 `json:"median_days"`
	P90Days    *float64 `json:"p90_days"`
	Releases   int      `json:"releases"` // published in the quarter
	Partial    bool     `json:"partial"`  // the quarter of WindowTo
}

func factsSpecs() []*Spec {
	return []*Spec{
		define[ModuleFacts](Spec{
			Kind: "module.facts", Audience: Public, Levels: []int{2}, TimeModel: State, Stage: 2,
			Description: "Measured facts per module for the module map.",
		}),
		define[WorkFacts](Spec{
			Kind: "work.facts", Audience: Public, Levels: []int{3}, TimeModel: State, Stage: 5,
			Description: "The merged work per month by kind, the changes with an AI marker per tool and the bug backlog, counted.",
		}),
		define[FlowFacts](Spec{
			Kind: "flow.facts", Audience: Public, Levels: []int{3}, TimeModel: State, Stage: 4,
			Description: "Each reviewed pull request as a point without identity, and the time from merge to release.",
		}),
	}
}
