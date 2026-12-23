package kind

// EdgeConfidence is the part of the measures that says how sure the edges behind a finding are. rank.score reads
// the confidence of a finding from it. Both are nil when a detector does not state them.
type EdgeConfidence struct {
	FileEdges          *int `json:"file_edges,omitzero"`
	HeuristicFileEdges *int `json:"heuristic_file_edges,omitzero"` // of them found through a heuristic
}

// ModuleCycleMeasures are the measures of the detector cycle.module.
type ModuleCycleMeasures struct {
	Modules            int    `json:"modules"`
	Edges              int    `json:"edges"`
	WeakestEdge        string `json:"weakest_edge"`
	WeakestEdgeWeight  int    `json:"weakest_edge_weight"`
	References         int    `json:"references"`
	FileEdges          int    `json:"file_edges"`
	HeuristicFileEdges int    `json:"heuristic_file_edges"`
}

// ModuleCycleDetails are the details of the detector cycle.module.
type ModuleCycleDetails struct {
	Edges []WeightedEdge `json:"edges"` // the weakest first
}

// WeightedEdge is a dependency between two modules with its number of references.
type WeightedEdge struct {
	Src    string `json:"src"`
	Dst    string `json:"dst"`
	Weight int    `json:"weight"`
}

// FileCycleMeasures are the measures of the detector cycle.file.
type FileCycleMeasures struct {
	Files              int        `json:"files"`
	Modules            int        `json:"modules"`
	FileEdges          int        `json:"file_edges"`
	HeuristicFileEdges int        `json:"heuristic_file_edges"`
	ThinnestLinks      []ThinLink `json:"thinnest_links"`
}

// ThinLink is a link of a file cycle with few references.
type ThinLink struct {
	From       string `json:"from"`
	To         string `json:"to"`
	References int    `json:"references"`
	Between    string `json:"between"` // modules | folders | folder
}

// HubMeasures are the measures of the detector hub. A hub that is a file also states the edges it was found with.
type HubMeasures struct {
	FanIn      int     `json:"fan_in"`
	FanOut     int     `json:"fan_out"`
	FanInCut   float64 `json:"fan_in_cut"`
	FanOutCut  float64 `json:"fan_out_cut"`
	Percentile float64 `json:"percentile"`
	EdgeConfidence
}

// HubDetails are the details of a hub that is a module.
type HubDetails struct {
	Users []ModuleReferences `json:"users,omitzero"`
	Used  []ModuleReferences `json:"used,omitzero"`
}

// ModuleReferences is a module with the number of references from or to it.
type ModuleReferences struct {
	Module     string `json:"module"`
	References int    `json:"references"`
}

// UnstableDependencyMeasures are the measures of the detector unstable_dependency.
type UnstableDependencyMeasures struct {
	Instability      float64 `json:"instability"`
	Dependencies     int     `json:"dependencies"`
	LessStable       int     `json:"less_stable"`
	Share            float64 `json:"share"`
	Worst            string  `json:"worst"`
	WorstInstability float64 `json:"worst_instability"`
	WorstReferences  int     `json:"worst_references"`
}

// UnstableDependencyDetails are the details of the detector unstable_dependency.
type UnstableDependencyDetails struct {
	LessStable []LessStableModule `json:"less_stable"`
}

// LessStableModule is a dependency that changes more easily than the module that uses it.
type LessStableModule struct {
	Module      string  `json:"module"`
	Instability float64 `json:"instability"`
	References  int     `json:"references"`
}

// OversizedMeasures are the measures of the detector oversized_component.
type OversizedMeasures struct {
	LOC         int      `json:"loc"`
	MedianLOC   float64  `json:"median_loc"`
	Ratio       *float64 `json:"ratio"` // to the median, nil when the median is 0
	LOCCut      float64  `json:"loc_cut"`
	ShareOfRepo float64  `json:"share_of_repo"`
	Percentile  float64  `json:"percentile"`
}

// SizeMeasures say how large a file is. All are nil when its symbols are not known, and HighestComplexity also
// for a file without a function.
type SizeMeasures struct {
	NonBlankLines     *int `json:"non_blank_lines,omitzero"`
	Functions         *int `json:"functions,omitzero"`
	HighestComplexity *int `json:"highest_complexity,omitzero"`
}

// HotspotMeasures are the measures of the detector hotspot. Complexity counts functions plus decision points.
type HotspotMeasures struct {
	Commits12M int `json:"commits_12m"`
	SizeMeasures
	Complexity           int     `json:"complexity"`
	ChurnPercentile      float64 `json:"churn_percentile"`
	ComplexityPercentile float64 `json:"complexity_percentile"`
	Hotspot              float64 `json:"hotspot"`
	Commits12MEarlier    int     `json:"commits_12m_earlier,omitzero"` // the part of the commits at an earlier path of the file
	SyntaxErrors         bool    `json:"syntax_errors,omitzero"`       // the parser recovered from an error, so the size is an estimate
}

// HiddenCouplingMeasures are the measures of the detector hidden_coupling.
type HiddenCouplingMeasures struct {
	SharedCommits     int     `json:"shared_commits"`
	Share             float64 `json:"share"`
	MaxFilesPerCommit int     `json:"max_files_per_commit"`
}

// KnowledgeIslandMeasures are the measures of the detector knowledge_island.
type KnowledgeIslandMeasures struct {
	TopAuthor  string  `json:"top_author"`
	TopShare   float64 `json:"top_share"`
	TopCommits int     `json:"top_commits"`
	Commits    int     `json:"commits"`
	Authors    int     `json:"authors"`
	Hotspot    float64 `json:"hotspot"`
}

// DuplicateMeasures are the measures of the detector duplicates.
type DuplicateMeasures struct {
	Tokens                int      `json:"tokens"`
	Lines                 int      `json:"lines"`
	LinesA                int      `json:"lines_a"`
	LinesB                int      `json:"lines_b"`
	WholeLines            bool     `json:"whole_lines"`
	Runs                  int      `json:"runs"` // that the two files share
	TokensInAllRuns       int      `json:"tokens_in_all_runs"`
	ModulePair            []string `json:"module_pair"`
	FilePairsInModulePair int      `json:"file_pairs_in_module_pair"`
	TokensInModulePair    int      `json:"tokens_in_module_pair"`
}

// RuleViolationMeasures are the measures of the detector rule_violation.
type RuleViolationMeasures struct {
	Edges              int     `json:"edges"`
	Files              int     `json:"files"`
	TargetFiles        int     `json:"target_files"`
	HeuristicEdges     int     `json:"heuristic_edges"`
	HeuristicShare     float64 `json:"heuristic_share"`
	FileEdges          int     `json:"file_edges"`
	HeuristicFileEdges int     `json:"heuristic_file_edges"`
}

// RuleViolationDetails are the details of the detector rule_violation.
type RuleViolationDetails struct {
	RuleID        string       `json:"rule_id"`
	RuleType      string       `json:"rule_type"`
	RuleTitle     string       `json:"rule_title"`
	Approximation string       `json:"approximation"`
	Decision      *string      `json:"decision"` // the id of the decision behind the rule
	Targets       []RuleTarget `json:"targets"`
}

// RuleTarget is a file the violating imports point to.
type RuleTarget struct {
	Path  string `json:"path"`
	Edges int    `json:"edges"`
}

// UntestedHotspotMeasures are the measures of the detector untested_hotspot. Churn12M and Complexity are nil when
// the table of the metric is missing.
type UntestedHotspotMeasures struct {
	Hotspot  float64 `json:"hotspot"`
	Churn12M *int    `json:"churn_12m"`
	SizeMeasures
	Complexity       *int `json:"complexity"`
	ReferencedByName bool `json:"referenced_by_name"`
	Endpoints        *int `json:"endpoints,omitzero"` // for a file with HTTP endpoints
}

// ScannerMeasures are the measures of the detector scanner. A finding that says no scan was read has none.
type ScannerMeasures struct {
	Severity    string `json:"severity"`
	Occurrences int    `json:"occurrences"`
}

// ThinReviewMeasures are the measures of the detector thin_review.
type ThinReviewMeasures struct {
	ThinLines        int     `json:"thin_lines"`
	AddedLines       int     `json:"added_lines"`
	ThinShare        float64 `json:"thin_share"`
	ThinPullRequests int     `json:"thin_pull_requests"`
	WithoutApproval  int     `json:"without_approval"`
	SelfMerged       int     `json:"self_merged"`
	ReviewComments   int     `json:"review_comments"`
	FanIn            int     `json:"fan_in"`
	FanInRank        int     `json:"fan_in_rank"`
	Modules          int     `json:"modules"`
	ReachPercentile  float64 `json:"reach_percentile"`
	WindowFrom       string  `json:"window_from"`
	WindowTo         string  `json:"window_to"`
}

// ThinReviewDetails are the details of the detector thin_review.
type ThinReviewDetails struct {
	PullRequests []int `json:"pull_requests"`
}

// DisabledTestsMeasures are the measures of the detector disabled_tests.
type DisabledTestsMeasures struct {
	Tests              int    `json:"tests"`
	Markers            int    `json:"markers"`
	TestFiles          int    `json:"test_files"`
	WithoutText        int    `json:"without_text"`
	OldestSince        string `json:"oldest_since"`
	OldestIsLowerBound bool   `json:"oldest_is_lower_bound"`
}

// DisabledTestsDetails are the details of the detector disabled_tests.
type DisabledTestsDetails struct {
	Tests []DisabledTest `json:"tests"` // the oldest first
}

// DisabledTest is a marker that switches a test or a group of tests off.
type DisabledTest struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Marker  string `json:"marker"`
	Name    string `json:"name"`
	Group   bool   `json:"group"`
	Tests   int    `json:"tests"`
	Text    string `json:"text"` // next to the marker
	Since   string `json:"since"`
	Commit  string `json:"commit"`
	AtLeast bool   `json:"at_least"` // Since is a lower bound
}
