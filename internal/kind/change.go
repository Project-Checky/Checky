package kind

// Change is one change as the team saw it: a pull request with its commits, or a lone commit.
type Change struct {
	ChangeID     string   `json:"change_id" kind:"required"` // "pr:123" or "commit:<sha12>"
	Title        string   `json:"title" kind:"required"`
	PRNumber     *int     `json:"pr_number"`
	IssueNumbers []int    `json:"issue_numbers"`
	ExternalRefs []string `json:"external_refs"` // for example "KAFKA-1234"
	Commits      []string `json:"commits"`
	Authors      []string `json:"authors"`
	MergedAt     string   `json:"merged_at"`
	Labels       []string `json:"labels"`
	Intent       string   `json:"intent"` // title and start of the PR text: what the change was meant to do
	Files        int      `json:"files"`
	Modules      []string `json:"modules"`
	CI           CICounts `json:"ci" kind:"free"`
	Release      *string  `json:"release"` // first release that contains it
}

// CICounts counts the CI runs of a change.
type CICounts struct {
	Runs   int `json:"runs"`
	Failed int `json:"failed"`
}

// ChangeReview says how a change that came from a pull request was reviewed (docs/adr/0281).
//
// A lone commit and a pull request without a review record get no note: no review record is not the same as no
// review. Counts are of people, see PullReview.
type ChangeReview struct {
	ChangeID             string         `json:"change_id" kind:"required"`
	PRNumber             int            `json:"pr_number" kind:"required"`
	Title                string         `json:"title"` // of the change, so a view can name the pull request without the change note
	MergedAt             string         `json:"merged_at" kind:"required"`
	OpenedAt             *string        `json:"opened_at"`
	Author               string         `json:"author"`
	MergedBy             *string        `json:"merged_by"`
	Bot                  bool           `json:"bot"` // opened by a bot: views and the report leave those out
	SelfMerge            bool           `json:"self_merge"`
	Approvals            int            `json:"approvals"`
	ChangesRequested     int            `json:"changes_requested"`
	Reviewers            int            `json:"reviewers"`
	ReviewComments       int            `json:"review_comments"`
	ReviewThreads        int            `json:"review_threads"`
	ConversationComments int            `json:"conversation_comments"`
	ChangedLines         int            `json:"changed_lines"`          // additions and deletions
	LinesSource          string         `json:"lines_source"`           // github: as GitHub reports them | git: the sum of the commits
	CommentsPer100Lines  *float64       `json:"comments_per_100_lines"` // nil for 0 lines
	MinutesToMerge       *int           `json:"minutes_to_merge"`       // from opening to merging, nil when the opening time is not known
	Thin                 bool           `json:"thin"`                   // by the thresholds review_thin_* of config/ranking.yaml, never for a bot
	ReviewsComplete      bool           `json:"reviews_complete"`
	Modules              []string       `json:"modules"`
	ModuleAdded          map[string]int `json:"module_added"` // lines added to production files per module
	FileAdded            map[string]int `json:"file_added"`   // the same per path, at most 300 files per commit
}

func (p *ChangeReview) setDefaults() {
	p.LinesSource = "github"
	p.ReviewsComplete = true
}

// ChangeTriage is what the decision model says a change decides, from its title and the start of its pull request
// text.
type ChangeTriage struct {
	Change     string   `json:"change" kind:"required"`    // id of the change note
	ChangeID   string   `json:"change_id" kind:"required"` // "pr:123" or "commit:<sha12>"
	Sort       string   `json:"sort" kind:"required" enum:"architecture|feature|none|unclear"`
	Confidence *float64 `json:"confidence"`
	Model      string   `json:"model"`
	InputKey   string   `json:"input_key"`
}

// The sorts of a ChangeTriage.
const (
	SortArchitecture = "architecture"
	SortFeature      = "feature"
	SortNone         = "none"
	SortUnclear      = "unclear"
)

// AISignal is a visible sign that an AI tool took part in a change. A lower bound: most use is unmarked.
type AISignal struct {
	ChangeRef string `json:"change_ref" kind:"required"` // "commit:<sha12>" or "pr:123"
	Tool      string `json:"tool" kind:"required" enum:"claude|copilot|cursor|codex|jules|devin|aider|gemini|other"`
	Source    string `json:"source" kind:"required" enum:"commit_trailer|pr_body|bot_author|commit_message"`
	Marker    string `json:"marker" kind:"required"` // the matched text
	Date      string `json:"date"`
}

// ChangeHotspots names the ranked hotspot files one merged change of the last twelve months touched
// (docs/adr/0351). There is one note per change that touched at least one.
type ChangeHotspots struct {
	ChangeID string        `json:"change_id" kind:"required"`
	PRNumber *int          `json:"pr_number"`
	Title    string        `json:"title"`
	MergedAt string        `json:"merged_at" kind:"required"`
	Snapshot string        `json:"snapshot" kind:"required"` // label of the newest key snapshot, whose ranked findings name the hotspots
	Ranked   int           `json:"ranked" kind:"required"`   // how many hotspots they name
	Touched  int           `json:"touched" kind:"required"`  // the files of this change among them
	Files    []HotspotFile `json:"files" kind:"free"`        // by rank
}

// HotspotFile is a hotspot file with its place in the ranking.
type HotspotFile struct {
	Name    string  `json:"name"` // without the folder
	Module  string  `json:"module"`
	Rank    int     `json:"rank"`
	Score   float64 `json:"score"`
	Path    string  `json:"path"`
	Finding string  `json:"finding"` // id of the finding.ranked note
}

// CommentTone is what the decision model reads in one sampled comment. The model saw the cleaned text and the sort
// of comment, nothing else: no login, no pull request.
type CommentTone struct {
	Comment    string   `json:"comment" kind:"required"` // id of the github.comment note
	Number     int      `json:"number" kind:"required"`  // copied from the comment, as MergedAt, so team.harmony can place it in a quarter
	MergedAt   string   `json:"merged_at" kind:"required"`
	Tone       string   `json:"tone" kind:"required"` // warm | neutral (plain criticism of code included) | tense (aimed at the person) | unclear
	Confidence *float64 `json:"confidence"`
	Thanks     *float64 `json:"thanks"` // probability that the comment thanks or praises a person or their work
	Model      string   `json:"model"`
	InputKey   string   `json:"input_key"`
}

// CIRun is one CI run on the default branch.
type CIRun struct {
	RunID      int    `json:"run_id" kind:"required"`
	Workflow   string `json:"workflow" kind:"required"`
	Conclusion string `json:"conclusion" kind:"required" enum:"success|failure|cancelled|..."`
	HeadSHA    string `json:"head_sha" kind:"required"`
	CreatedAt  string `json:"created_at" kind:"required"`
	Event      string `json:"event"`
	URL        string `json:"url"`
}

// DeployEvent is a release or an entry of the deployments API.
type DeployEvent struct {
	Type        string  `json:"type" kind:"required" enum:"release|deployment"`
	Name        string  `json:"name" kind:"required"` // tag or environment
	SHA         string  `json:"sha"`
	CreatedAt   string  `json:"created_at" kind:"required"`
	Environment *string `json:"environment"` // deployments only. A test environment is not production
	URL         string  `json:"url"`
}

// The types of a DeployEvent.
const (
	DeployRelease    = "release"
	DeployDeployment = "deployment"
)

func changeSpecs() []*Spec {
	return []*Spec{
		define[Change](Spec{
			Kind: "change", Audience: Public, Levels: []int{1}, TimeModel: Event, Stage: 3,
			Description:  "A change with PR, issues, commits, CI and release.",
			HalfLifeDays: 365, OnlyLinked: true,
		}),
		define[ChangeReview](Spec{
			Kind: "change.review", Audience: Public, Levels: []int{1}, TimeModel: Event, Stage: 3,
			Description:  "How one change from a pull request was reviewed.",
			HalfLifeDays: 365, OnlyLinked: true,
		}),
		define[ChangeTriage](Spec{
			Kind: "change.triage", Audience: Public, Levels: []int{2}, TimeModel: State, Stage: 3,
			Description: "The sort of decision a change makes, if any.",
			OnlyLinked:  true, ReferenceFields: []string{"change"},
		}),
		define[AISignal](Spec{
			Kind: "change.ai_signal", Audience: Public, Levels: []int{1}, TimeModel: Event, Stage: 5,
			Description:  "A visible AI marker on a commit or PR.",
			HalfLifeDays: 365, OnlyLinked: true,
		}),
		define[ChangeHotspots](Spec{
			Kind: "change.hotspots", Audience: Public, Levels: []int{2}, TimeModel: State, Stage: 4,
			Description: "For one merged change, the ranked hotspot files it touched.",
		}),
		define[CommentTone](Spec{
			Kind: "comment.tone", Audience: BoardOnly, Levels: []int{2}, TimeModel: State, Stage: 5,
			Description: "The tone the decision model reads in one sampled comment.",
			OnlyLinked:  true, ReferenceFields: []string{"comment"},
		}),
		define[CIRun](Spec{
			Kind: "ci.run", Audience: Public, Levels: []int{0}, TimeModel: Event, Stage: 4,
			Description:  "One CI run on the default branch.",
			HalfLifeDays: 30, NeedsLocator: true, OnlyLinked: true,
		}),
		define[DeployEvent](Spec{
			Kind: "deploy.event", Audience: Public, Levels: []int{0}, TimeModel: Event, Stage: 4,
			Description:  "A release or an entry of the deployments API.",
			HalfLifeDays: 90, NeedsLocator: true,
		}),
	}
}
