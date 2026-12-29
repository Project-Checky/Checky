package kind

// DriftItem is one difference between two snapshots (the pair frame). It is a measurement, not a judgment.
//
// Direction is read from the measurement alone: a new cycle is worse, a removed one better, and a new usage is
// neutral until a rule or decision says otherwise.
type DriftItem struct {
	Type           string        `json:"type" kind:"required"` // one of the Drift constants
	Title          string        `json:"title" kind:"required"`
	FromCommit     string        `json:"from_commit" kind:"required"`
	ToCommit       string        `json:"to_commit" kind:"required"`
	Direction      string        `json:"direction"` // worse | better | neutral
	Magnitude      float64       `json:"magnitude"` // relative size 0..1 within the pair, used to find changepoints
	Measures       DriftMeasures `json:"measures" kind:"free"`
	Modules        []string      `json:"modules"`
	GraphSelectors []string      `json:"graph_selectors"`
	Locations      []Location    `json:"locations" kind:"free"`
	Changes        []string      `json:"changes"` // change ids that introduced it, if known
}

func (p *DriftItem) setDefaults() { p.Direction = Neutral }

// The directions of a drift item, a trend or a news candidate.
const (
	Worse   = "worse"
	Better  = "better"
	Neutral = "neutral"
)

// The types of a DriftItem, each with the measures it states.
const (
	DriftNewUsage          = "new_usage"           // a module edge that did not exist before: Src, Dst, WeightAfter
	DriftEdgeRemoved       = "edge_removed"        // a module edge that is gone: Src, Dst, WeightBefore
	DriftEdgeWeight        = "edge_weight"         // an edge whose weight changed clearly: Src, Dst, WeightBefore, WeightAfter
	DriftEdgeTargets       = "edge_targets"        // an edge that stayed, with other imports behind it: the same and AddedCount, RemovedCount, Added, Removed
	DriftCycleAdded        = "cycle_added"         // a module cycle appeared: Modules. It grew: also Joined
	DriftCycleRemoved      = "cycle_removed"       // a module cycle disappeared: Modules. It shrank: also Left
	DriftCycleMerged       = "cycle_merged"        // several cycles became one: Modules, ModulesBefore, ModulesAfter, Joined
	DriftCycleSplit        = "cycle_split"         // one cycle became several: Modules, ModulesBefore, ModulesAfter, Left
	DriftMetricDelta       = "metric_delta"        // Metric, Before, After, Delta, Relative, for a module count also ShareBefore and ShareAfter, for repo.modules AddedModules and RemovedModules
	DriftHotspotEmerging   = "hotspot_emerging"    // a file whose hotspot value rose strongly: Path, Before, After, and with the churn table CommitsBefore and CommitsAfter
	DriftAPIAdded          = "api_added"           // Method, Path, Handler, File, Line
	DriftAPIRemoved        = "api_removed"         // the same
	DriftAPIChanged        = "api_changed"         // the same method and path with another handler or file: also HandlerBefore, FileBefore
	DriftAPIPathChanged    = "api_path_changed"    // the same method and handler with another path: also PathBefore, FileBefore
	DriftAPIPathUnresolved = "api_path_unresolved" // how many endpoints have no known path: CountBefore, CountAfter
)

// DriftMeasures are the measures of all types of a DriftItem. A type states its own fields only, the others are
// absent. A nil list is absent and an empty one is stated.
type DriftMeasures struct {
	Src          string        `json:"src,omitzero"`
	Dst          string        `json:"dst,omitzero"`
	WeightBefore *int          `json:"weight_before,omitzero"` // references
	WeightAfter  *int          `json:"weight_after,omitzero"`
	AddedCount   *int          `json:"added_count,omitzero"`
	RemovedCount *int          `json:"removed_count,omitzero"`
	Added        []AddedImport `json:"added,omitzero"`   // up to 5
	Removed      []ImportPair  `json:"removed,omitzero"` // up to 5

	Modules       []string   `json:"modules,omitzero"`
	Joined        []string   `json:"joined,omitzero"`
	Left          []string   `json:"left,omitzero"`
	ModulesBefore [][]string `json:"modules_before,omitzero"` // one list of modules per cycle
	ModulesAfter  [][]string `json:"modules_after,omitzero"`

	Metric string `json:"metric,omitzero"`
	// A metric that became defined or undefined has null on the undefined side, and in Delta and Relative.
	Before         Optional[float64] `json:"before,omitzero"`
	After          Optional[float64] `json:"after,omitzero"`
	Delta          Optional[float64] `json:"delta,omitzero"`
	Relative       Optional[float64] `json:"relative,omitzero"` // null also when Before is 0
	ShareBefore    *float64          `json:"share_before,omitzero"`
	ShareAfter     *float64          `json:"share_after,omitzero"`
	AddedModules   []string          `json:"added_modules,omitzero"`
	RemovedModules []string          `json:"removed_modules,omitzero"`

	Path          string `json:"path,omitzero"` // of the file, or of the endpoint
	CommitsBefore *int   `json:"commits_before,omitzero"`
	CommitsAfter  *int   `json:"commits_after,omitzero"`

	Method        string        `json:"method,omitzero"`
	Handler       *string       `json:"handler,omitzero"` // "" for an endpoint without a handler name
	File          string        `json:"file,omitzero"`
	Line          Optional[int] `json:"line,omitzero"` // null when the source position is unknown
	HandlerBefore *string       `json:"handler_before,omitzero"`
	FileBefore    string        `json:"file_before,omitzero"`
	PathBefore    string        `json:"path_before,omitzero"`
	CountBefore   *int          `json:"count_before,omitzero"`
	CountAfter    *int          `json:"count_after,omitzero"`
}

// AddedImport is an import that is new behind an edge, at the later snapshot.
type AddedImport struct {
	SrcFile string `json:"src_file"`
	DstFile string `json:"dst_file"`
	Line    int    `json:"line"`
}

// ImportPair is an import that is gone, without a line, because it has none at the later snapshot.
type ImportPair struct {
	SrcFile string `json:"src_file"`
	DstFile string `json:"dst_file"`
}

// DriftChangepoint is a time window with a large restructuring.
type DriftChangepoint struct {
	WindowFrom  string   `json:"window_from" kind:"required"`
	WindowTo    string   `json:"window_to" kind:"required"`
	FromCommit  string   `json:"from_commit" kind:"required"`
	ToCommit    string   `json:"to_commit" kind:"required"`
	Score       float64  `json:"score" kind:"required"`
	Modules     []string `json:"modules"`
	Items       []string `json:"items"` // drift.item note ids, the largest
	Title       string   `json:"title"`
	LabelFrom   string   `json:"label_from" kind:"extra"`
	LabelTo     string   `json:"label_to" kind:"extra"`
	ItemCount   int      `json:"item_count" kind:"extra"`
	MedianScore *float64 `json:"median_score" kind:"extra"` // of all steps, nil with too few to compare
	Steps       int      `json:"steps" kind:"extra"`
}

// DriftVerdict says how one drift item relates to the goal.
type DriftVerdict struct {
	DriftItem         string             `json:"drift_item" kind:"required"`
	Verdict           string             `json:"verdict" kind:"required" enum:"intended|incidental|against_goal|goal_unknown"`
	Confidence        *float64           `json:"confidence"`
	Basis             []string           `json:"basis"`               // note ids of changes and decisions used
	AgainstDerivedADR bool               `json:"against_derived_adr"` // deviation from a decision that is only a draft
	Model             string             `json:"model"`
	InputKey          string             `json:"input_key" kind:"extra"`
	Probabilities     map[string]float64 `json:"probabilities,omitzero" kind:"extra"` // the answers the verdict was drawn from, absent when none was asked
}

// The verdicts of a DriftVerdict.
const (
	DriftIntended    = "intended"
	DriftIncidental  = "incidental"
	DriftAgainstGoal = "against_goal"
	DriftGoalUnknown = "goal_unknown"
)

// DriftCause names the changes behind the new imports of a key pair, measured with git blame (docs/adr/0339). No
// model wrote any of it.
//
// A line counts for a change when git blame at ToCommit, limited to the commits after FromCommit, names a commit
// that a change note lists, or the merge commit of the pull request of a change. No name, login or e-mail of a
// person is stored.
type DriftCause struct {
	FromCommit string                       `json:"from_commit" kind:"required"`
	ToCommit   string                       `json:"to_commit" kind:"required"`
	Method     string                       `json:"method" kind:"required"` // one plain sentence on how it was measured
	Asked      int                          `json:"asked" kind:"required"`  // items of the types new_usage and edge_targets with a location
	Found      int                          `json:"found" kind:"required"`  // of them the ones with at least one change
	Items      map[string][]DriftCauseEntry `json:"items"`                  // id of the drift.item -> at most 5 changes: most lines, then newest, then change id
}

// DriftCauseEntry is a change that last touched import lines of a drift item.
type DriftCauseEntry struct {
	Change   string `json:"change" kind:"required"` // the change_id of the change note
	Lines    int    `json:"lines" kind:"required"`  // how many of the item's lines this change touched last
	PR       *int   `json:"pr"`
	Title    string `json:"title"`
	MergedAt string `json:"merged_at"` // "" when the change note has none
}

func driftSpecs() []*Spec {
	return []*Spec{
		define[DriftItem](Spec{
			Kind: "drift.item", Audience: Public, Levels: []int{2}, TimeModel: State, Stage: 3,
			Description: "One difference between two snapshots.",
		}),
		define[DriftChangepoint](Spec{
			Kind: "drift.changepoint", Audience: Public, Levels: []int{2}, TimeModel: State, Stage: 3,
			Description: "A time window with a large restructuring.",
		}),
		define[DriftVerdict](Spec{
			Kind: "drift.verdict", Audience: Public, Levels: []int{3}, TimeModel: State, Stage: 3,
			Description:    "How one drift item relates to the goal.",
			CitationFields: []string{"basis"}, ReferenceFields: []string{"drift_item"},
		}),
		define[DriftCause](Spec{
			Kind: "drift.cause", Audience: Public, Levels: []int{2}, TimeModel: State, Stage: 3,
			Description: "The changes that last touched the new import lines of a drift item, by git blame.",
		}),
	}
}
