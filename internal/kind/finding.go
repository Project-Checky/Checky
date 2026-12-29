package kind

// FindingCandidate is a conspicuous place with its measurements. It is deterministic, no model is involved.
//
// Locations are the code places behind the finding, evidence.spans turns them into code.span notes.
// GraphSelectors point into the dependency graph note, for example "moduleA->moduleB". The status not_analysed
// marks a finding that only says a source is missing.
//
// Measures and Details have one type per detector, see measures.go. Read them with DecodeObject.
type FindingCandidate struct {
	Detector       string           `json:"detector" kind:"required"` // one of the Detector constants
	Category       string           `json:"category" kind:"required" enum:"architecture|change_risk|testing|security"`
	Title          string           `json:"title" kind:"required"`
	Measures       Object           `json:"measures"`
	Locations      []Location       `json:"locations"`
	GraphSelectors []string         `json:"graph_selectors"`
	Modules        []string         `json:"modules"`
	Files          []string         `json:"files"`
	AnalysisStatus string           `json:"analysis_status"` // Analysed | NotAnalysed
	Details        Object           `json:"details"`
	Commit         string           `json:"commit" kind:"extra"`
	Members        []string         `json:"members,omitzero" kind:"extra"`       // cycle.file: all files, when Files holds only some
	Impact         string           `json:"impact,omitzero" kind:"extra"`        // thin_review: the risk, stated without a model
	Action         string           `json:"action,omitzero" kind:"extra"`        // thin_review, disabled_tests: the next step
	Reason         *string          `json:"reason,omitzero" kind:"extra"`        // scanner without a result: why
	ScanRevision   Optional[string] `json:"scan_revision,omitzero" kind:"extra"` // scanner: null when the revision of the scan is unknown

	// What a plugin declares about its detector. Checky knows its own detectors by name.
	DetectorNames *DetectorNames `json:"detector_names,omitzero" kind:"extra"`
	Severity      *float64       `json:"severity,omitzero" kind:"extra"` // suggested. The severity in the ranking configuration wins
}

// DetectorNames are what one finding of a detector and several are called: "large file", "large files".
type DetectorNames struct {
	Singular string `json:"singular"`
	Plural   string `json:"plural"`
}

func (p *FindingCandidate) setDefaults() { p.AnalysisStatus = Analysed }

// The analysis status of a finding.
const (
	Analysed    = "analysed"
	NotAnalysed = "not_analysed"
)

// The detectors of a FindingCandidate.
const (
	DetectorModuleCycle        = "cycle.module"
	DetectorFileCycle          = "cycle.file"
	DetectorHub                = "hub"
	DetectorUnstableDependency = "unstable_dependency"
	DetectorOversizedComponent = "oversized_component"
	DetectorHotspot            = "hotspot"
	DetectorHiddenCoupling     = "hidden_coupling"
	DetectorKnowledgeIsland    = "knowledge_island"
	DetectorDuplicates         = "duplicates"
	DetectorRuleViolation      = "rule_violation"
	DetectorUntestedHotspot    = "untested_hotspot"
	DetectorScanner            = "scanner"
	DetectorThinReview         = "thin_review"
	DetectorDisabledTests      = "disabled_tests"
)

// The categories of a FindingCandidate.
const (
	CategoryArchitecture = "architecture"
	CategoryChangeRisk   = "change_risk"
	CategoryTesting      = "testing"
	CategorySecurity     = "security"
)

// Location is a place in the code.
type Location struct {
	Path  string `json:"path" kind:"required"`
	Start int    `json:"start" kind:"required"`
	End   int    `json:"end" kind:"required"`
	Role  string `json:"role"` // what this place shows, for example "import that closes the cycle"
}

// FindingRanked is the place of a finding in the order of its snapshot. It is fixed before any model runs.
type FindingRanked struct {
	Finding        string      `json:"finding" kind:"required"` // note id of the finding.candidate
	FindingKey     string      `json:"finding_key" kind:"required"`
	Detector       string      `json:"detector" kind:"required"`
	Title          string      `json:"title" kind:"required"`
	Category       string      `json:"category"`
	AnalysisStatus string      `json:"analysis_status"`
	Rank           int         `json:"rank" kind:"required"` // 1 = fix first
	Score          float64     `json:"score" kind:"required"`
	Factors        RankFactors `json:"factors" kind:"required,free"`
	Missing        []string    `json:"missing"` // factors that fell back to the default
	Commit         string      `json:"commit" kind:"extra"`
	Basis          RankBasis   `json:"basis" kind:"extra"`
	NewSince       string      `json:"new_since,omitzero" kind:"extra"` // label of the earlier snapshot without this finding, when the detector had coverage there

	DetectorNames *DetectorNames `json:"detector_names,omitzero" kind:"extra"` // as in the candidate
}

func (p *FindingRanked) setDefaults() { p.AnalysisStatus = Analysed }

// RankFactors are the factors whose product is the score.
type RankFactors struct {
	Severity   float64 `json:"severity"`
	Reach      float64 `json:"reach"`
	Activity   float64 `json:"activity"`
	Confidence float64 `json:"confidence"`
}

// RankBasis names the metric tables two of the factors were read from. It is empty for a finding about the
// repository.
type RankBasis struct {
	Reach    string `json:"reach,omitzero"`
	Activity string `json:"activity,omitzero"`
}

// FindingTriage is the pre-sorting of one finding by the decision model. The values are checked: a note with a
// probability above 1 or a severity above 5 is refused.
type FindingTriage struct {
	Finding            string   `json:"finding" kind:"required"`
	Plausible          float64  `json:"plausible" kind:"required"` // probability
	SeverityScore      *float64 `json:"severity_score"`            // level 1 (cosmetic) to 5 (critical)
	SeverityConfidence *float64 `json:"severity_confidence"`
	Model              string   `json:"model"`
	InputKey           string   `json:"input_key,omitzero" kind:"extra"`
}

func (p *FindingTriage) validate() error {
	if err := inRange("plausible", &p.Plausible, 0, 1); err != nil {
		return err
	}
	if err := inRange("severity_score", p.SeverityScore, 1, 5); err != nil {
		return err
	}
	return inRange("severity_confidence", p.SeverityConfidence, 0, 1)
}

// Judgment is what a model says about one ranked finding.
type Judgment struct {
	Finding    string        `json:"finding" kind:"required"`
	Verdict    string        `json:"verdict" kind:"required" enum:"confirmed|disputed|needs_context"`
	Claim      string        `json:"claim" kind:"required"`  // one checkable sentence (interpretation)
	Impact     string        `json:"impact" kind:"required"` // what happens on change
	Action     string        `json:"action" kind:"required"` // next step (proposal)
	Confidence string        `json:"confidence" kind:"required" enum:"high|medium|low"`
	Evidence   []EvidenceRef `json:"evidence" kind:"required"` // a judgment without evidence is refused
	Model      string        `json:"model"`
	InputKey   string        `json:"input_key,omitzero" kind:"extra"`
}

func (p *Judgment) validate() error {
	if len(p.Evidence) == 0 {
		return &PayloadError{Path: "evidence", Reason: "List should have at least 1 item after validation, not 0"}
	}
	return nil
}

// The verdicts of a Judgment.
const (
	JudgmentConfirmed    = "confirmed"
	JudgmentDisputed     = "disputed"
	JudgmentNeedsContext = "needs_context"
)

// EvidenceRef cites a note.
type EvidenceRef struct {
	Note  string  `json:"note" kind:"required"`
	Quote *string `json:"quote"` // must appear word for word in the note it cites
}

// Topic brings several insights under one heading.
type Topic struct {
	Title       string   `json:"title" kind:"required"`
	Description string   `json:"description" kind:"required"`
	Members     []string `json:"members"`   // note ids of judgments and decisions
	Dimension   string   `json:"dimension"` // architecture | change_risk | ...
	Model       string   `json:"model"`
	InputKey    string   `json:"input_key,omitzero" kind:"extra"`
}

// RuleCheck is the result of checking one rule at one snapshot, with the true numbers.
//
// detector.rules writes one finding per module pair that breaks the rule, up to a cap. This note states what the
// cap may have cut. A view reads the count of violations from here.
type RuleCheck struct {
	RuleID          string `json:"rule_id" kind:"required"`
	Violations      int    `json:"violations" kind:"required"`   // violating imports
	ModulePairs     int    `json:"module_pairs" kind:"required"` // one finding each, unless the cap cut it
	FindingsWritten int    `json:"findings_written" kind:"required"`
	Commit          string `json:"commit" kind:"extra"`
}

// ScanFinding is one result of a third-party scanner (SARIF).
type ScanFinding struct {
	Tool     string   `json:"tool" kind:"required"`
	Revision *string  `json:"revision"`
	RuleID   string   `json:"rule_id" kind:"required"`
	Severity string   `json:"severity"`
	Message  string   `json:"message"`
	Path     string   `json:"path"`
	Line     *int     `json:"line"`
	Package  *string  `json:"package"`
	Advisory *string  `json:"advisory"`
	CVSS     *float64 `json:"cvss" kind:"extra"`
	Level    string   `json:"level" kind:"extra"` // of SARIF: error | warning | note | none
}

func findingSpecs() []*Spec {
	return []*Spec{
		define[FindingCandidate](Spec{
			Kind: "finding.candidate", Audience: Public, Levels: []int{2}, TimeModel: State, Stage: 2,
			Description: "A candidate finding of one detector.",
		}),
		define[FindingRanked](Spec{
			Kind: "finding.ranked", Audience: Public, Levels: []int{2}, TimeModel: State, Stage: 2,
			Description:     "A finding with score and rank.",
			ReferenceFields: []string{"finding"},
		}),
		define[FindingTriage](Spec{
			Kind: "finding.triage", Audience: Public, Levels: []int{2}, TimeModel: State, Stage: 2,
			Description:     "Decision-model pre-sorting of one finding.",
			ReferenceFields: []string{"finding"},
		}),
		define[Judgment](Spec{
			Kind: "judgment", Audience: Public, Levels: []int{3}, TimeModel: State, Stage: 2,
			Description:     "A model's judgment of one ranked finding.",
			TextFields:      []string{"claim", "impact", "action"},
			CitationFields:  []string{"evidence"},
			ReferenceFields: []string{"finding"},
		}),
		define[Topic](Spec{
			Kind: "topic", Audience: Public, Levels: []int{4}, TimeModel: State, Stage: 5,
			Description:    "Several insights under one heading.",
			TextFields:     []string{"title", "description"},
			CitationFields: []string{"members"},
		}),
		define[RuleCheck](Spec{
			Kind: "rule.check", Audience: Public, Levels: []int{2}, TimeModel: State, Stage: 3,
			Description: "The true number of violations of one rule at one snapshot.",
		}),
		define[ScanFinding](Spec{
			Kind: "scan.finding", Audience: Public, Levels: []int{0}, TimeModel: State, Stage: 4,
			Description: "One result of a third-party scanner (SARIF).",
			OnlyLinked:  true,
		}),
	}
}
