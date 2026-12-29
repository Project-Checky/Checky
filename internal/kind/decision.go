package kind

// ADR is an architecture decision. Origin tells how far it can be trusted: a documented one is a file in the
// repository, a derived one is a draft written from history, a reasoned guess, and a confirmed one is a derived
// one a human accepted. Only documented and confirmed decisions may cause a rule violation.
type ADR struct {
	ADRID         string     `json:"adr_id" kind:"required"`
	Title         string     `json:"title" kind:"required"`
	Origin        string     `json:"origin" kind:"required" enum:"documented|derived|confirmed"`
	ADRStatus     string     `json:"adr_status"` // accepted | superseded | proposed
	Date          *string    `json:"date"`
	Context       string     `json:"context"`
	Decision      string     `json:"decision"`
	Kind          string     `json:"kind"`                // derived only: structure | technology | convention | cross-cutting
	KindReason    string     `json:"kind_reason"`         // derived only: one sentence why the decision meets that criterion
	Signals       ADRSignals `json:"signals" kind:"free"` // derived only, measured without a model
	KindUnsure    bool       `json:"kind_unsure"`         // the kind is "structure" and no change of the module graph was measured
	Continues     *string    `json:"continues"`           // derived only: the id of a known decision this one extends or replaces
	Reason        string     `json:"reason"`              // derived only: the reason a change states, empty when none does
	Alternatives  string     `json:"alternatives"`        // derived only: options a pull request or issue discusses
	Consequences  string     `json:"consequences"`
	Sources       []string   `json:"sources"`        // note ids: PRs, changes, changepoints
	ReasonSources []string   `json:"reason_sources"` // note ids: the notes that state the reason
	Path          *string    `json:"path"`           // documented only
	RemovedAfter  *string    `json:"removed_after"`  // documented only: the last snapshot that holds the file, when the head has none
	Model         string     `json:"model"`
	Review        *ADRVote   `json:"review" kind:"free"`    // confirmed only
	ReviewReason  string     `json:"reviewer_reason"`       // confirmed only: the reason in the words of the reviewer, next to Reason
	ReviewOptions string     `json:"reviewer_alternatives"` // confirmed only

	Occasion    string           `json:"occasion,omitzero" kind:"extra"`    // derived only: the key of the adr.occasion
	Changepoint Optional[string] `json:"changepoint,omitzero" kind:"extra"` // derived and confirmed: the drift.changepoint it was found at
	Change      Optional[string] `json:"change,omitzero" kind:"extra"`      // derived and confirmed: the id of the change that leads it
	InputKey    string           `json:"input_key,omitzero" kind:"extra"`
}

func (p *ADR) setDefaults() { p.ADRStatus = ADRAccepted }

// The origins of an ADR.
const (
	OriginDocumented = "documented"
	OriginDerived    = "derived"
	OriginConfirmed  = "confirmed"
)

// The values of ADR.ADRStatus.
const (
	ADRAccepted   = "accepted"
	ADRSuperseded = "superseded"
	ADRProposed   = "proposed"
	ADRRejected   = "rejected"
)

// ADRSignals is what was measured about a derived decision. It is empty for a documented one. MovedGraph is null
// when the cited changes were merged outside every step between snapshots: there is no graph to compare then.
type ADRSignals struct {
	MovedGraph Optional[bool] `json:"moved_graph,omitzero"`
	BuildFiles *bool          `json:"build_files,omitzero"`
}

// ADRVote is the verdict that confirmed a derived decision.
type ADRVote struct {
	Verdict  string `json:"verdict"`
	Reviewer string `json:"reviewer"`
	At       string `json:"at"`
	Comment  string `json:"comment"`
	Note     string `json:"note"` // id of the adr.review note
}

// ADRReview is one line of the review log: what a human said about a derived decision. The log may carry fields
// this version does not know, they stay in Extra.
type ADRReview struct {
	ADRID        string `json:"adr_id" kind:"required"`
	Verdict      string `json:"verdict" kind:"required" enum:"confirmed|corrected|rejected|withdrawn"`
	Reviewer     string `json:"reviewer" kind:"required"`
	At           string `json:"at" kind:"required"` // when the verdict was given
	Comment      string `json:"comment"`
	Reason       string `json:"reason"`       // corrected only: the reason in the words of the reviewer
	Alternatives string `json:"alternatives"` // corrected only
	Ground       string `json:"ground"`       // rejected only: GroundNotArchitecture when it is a feature or product decision
	InForce      bool   `json:"in_force"`     // the last line about this decision, and not withdrawn
	Line         int    `json:"line"`         // line of the log, from 1

	// Draft and Refs stay as the log states them, so a line of an older log keeps its note. Read them with
	// DecodeObject as an ADRDraft and an ADRRefs.
	Draft Object `json:"draft,omitzero" kind:"extra"`
	Refs  Object `json:"refs,omitzero" kind:"extra"`
	Extra Extra  `json:",embed"`
}

// The verdicts of an ADRReview.
const (
	ReviewConfirmed = "confirmed"
	ReviewCorrected = "corrected"
	ReviewRejected  = "rejected"
	ReviewWithdrawn = "withdrawn"
)

// GroundNotArchitecture is the ground of a rejection that says the choice is real, but no architecture decision.
const GroundNotArchitecture = "not_architecture"

// ADRDraft is a derived decision as the reviewer saw it. An older one lacks the later fields.
type ADRDraft struct {
	Title         string               `json:"title"`
	Context       string               `json:"context"`
	Decision      string               `json:"decision"`
	Reason        string               `json:"reason"`
	Alternatives  string               `json:"alternatives"`
	Consequences  string               `json:"consequences"`
	Date          *string              `json:"date"`
	Sources       []string             `json:"sources"`
	ReasonSources []string             `json:"reason_sources"`
	Modules       []string             `json:"modules"`
	Model         Optional[string]     `json:"model,omitzero"`
	Changepoint   Optional[string]     `json:"changepoint,omitzero"`
	Change        Optional[string]     `json:"change,omitzero"`
	Confidence    Optional[float64]    `json:"confidence,omitzero"`
	Kind          Optional[string]     `json:"kind,omitzero"`
	KindReason    Optional[string]     `json:"kind_reason,omitzero"`
	KindUnsure    Optional[bool]       `json:"kind_unsure,omitzero"`
	Signals       Optional[ADRSignals] `json:"signals,omitzero"`
	Extra         Extra                `json:",embed"`
}

// ADRRefs are the references the sources of a draft stood for.
type ADRRefs struct {
	PRs     []int    `json:"prs"`
	Issues  []int    `json:"issues"`
	Commits []string `json:"commits"`
}

// ADROccasion is one occasion adr.retro asked a model about, and what came back. It is the memory of the thinker:
// a change a marker names is not sent to a model again, and a step with a marker is not asked again, whatever the
// answer was, also when it held no decision.
type ADROccasion struct {
	Occasion   string            `json:"occasion" kind:"required"` // step: the time between two snapshots | batch: changes of one quarter
	Key        string            `json:"key" kind:"required"`      // "step:<pair frame>" or "batch:<hash of the change ids>"
	AskedBy    string            `json:"asked_by" kind:"required"` // the thinker version and the models: a marker of another version does not count
	Changes    []string          `json:"changes"`                  // change ids ("pr:123") the model read
	Classified map[string]string `json:"classified"`               // change id -> architecture (a decision cites it) | feature (the model lists it as one) | none
	Decisions  int               `json:"decisions"`                // entries of the answer that passed the checks
	ADRIDs     []string          `json:"adr_ids"`                  // the decisions of the answer
	Drafts     []string          `json:"drafts"`                   // note ids of the drafts written from the answer
	Refused    int               `json:"refused"`                  // entries that failed a check after one more request
	Period     *string           `json:"period"`                   // batch only: "2025-Q2"
	WindowFrom *string           `json:"window_from"`              // step only
	WindowTo   *string           `json:"window_to"`
	Model      string            `json:"model"`
	InputKey   string            `json:"input_key"`
}

// ADRCoverage says how far the record of derived decisions is, counted in changes.
type ADRCoverage struct {
	Changes         int         `json:"changes" kind:"required"` // all changes of the history
	Sorted          int         `json:"sorted" kind:"required"`  // changes triage.change has sorted
	PassedOn        int         `json:"passed_on"`               // sorted as architecture or unclear, so a larger model reads them
	Read            int         `json:"read"`                    // changes a larger model read
	Waiting         int         `json:"waiting"`                 // passed on and not read yet: the record is not complete
	Architecture    int         `json:"architecture"`            // changes a derived decision cites
	Feature         int         `json:"feature"`                 // feature or product decisions: by the first sort, or by the larger model
	None            int         `json:"none"`
	Decisions       int         `json:"decisions"`           // derived decisions on the board, drafts and confirmed ones
	Occasions       int         `json:"occasions"`           // requests answered so far
	NotArchitecture int         `json:"not_architecture"`    // drafts a human rejected as no architecture topic
	Periods         []ADRPeriod `json:"periods" kind:"free"` // one entry per quarter, in order
	Steps           []ADRStep   `json:"steps" kind:"free"`   // the closed steps between snapshots
	Since           *string     `json:"since"`               // merge date of the first change
}

// ADRPeriod counts the changes of one quarter.
type ADRPeriod struct {
	Period       string `json:"period"`
	Changes      int    `json:"changes"`
	Sorted       int    `json:"sorted"`
	Architecture int    `json:"architecture"`
	Feature      int    `json:"feature"`
	None         int    `json:"none"`
	Waiting      int    `json:"waiting"`
}

// ADRStep is the time between two snapshots.
type ADRStep struct {
	From      string `json:"from"`
	To        string `json:"to"`
	LabelFrom string `json:"label_from"`
	LabelTo   string `json:"label_to"`
	Asked     bool   `json:"asked"`
}

func decisionSpecs() []*Spec {
	return []*Spec{
		define[ADR](Spec{
			Kind: "adr", Audience: Public, Levels: []int{0, 3}, TimeModel: Decision, Stage: 3,
			Description:    "An architecture decision, documented or derived.",
			TextFields:     []string{"title", "kind_reason", "context", "decision", "reason", "alternatives", "consequences"},
			CitationFields: []string{"sources", "reason_sources"},
		}),
		define[ADRReview](Spec{
			Kind: "adr.review", Audience: Public, Levels: []int{0}, TimeModel: Event, Stage: 3,
			Description: "A verdict a human gave on a derived decision.",
		}),
		define[ADROccasion](Spec{
			Kind: "adr.occasion", Audience: Public, Levels: []int{3}, TimeModel: State, Stage: 3,
			Description: "An occasion a model was asked about for decisions, with the number it gave.",
			OnlyLinked:  true,
		}),
		define[ADRCoverage](Spec{
			Kind: "adr.coverage", Audience: Public, Levels: []int{3}, TimeModel: State, Stage: 3,
			Description: "How many changes were checked for architecture decisions, and what they were.",
		}),
	}
}
