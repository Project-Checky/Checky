package kind

// CohortReport compares the time before and after the cutoff date, and marked against unmarked changes after it.
// Every group states its size. Small groups are a signal, never proof.
type CohortReport struct {
	Cutoff     string        `json:"cutoff" kind:"required"`
	WindowFrom string        `json:"window_from" kind:"required"`
	WindowTo   string        `json:"window_to" kind:"required"`
	Periods    CohortPeriods `json:"periods" kind:"free"`
	Cohorts    Cohorts       `json:"cohorts" kind:"free"`
	Caveats    []string      `json:"caveats"`
	CommitFrom string        `json:"commit_from" kind:"extra"`
	Commit     string        `json:"commit" kind:"extra"`
	Review     *CohortReview `json:"review,omitzero" kind:"extra"` // absent without a review record
}

// CohortPeriods are the two sides of the cutoff. A period is nil only in a report that does not state it.
type CohortPeriods struct {
	Before *CohortPeriod `json:"before,omitzero"`
	After  *CohortPeriod `json:"after,omitzero"`
}

// CohortPeriod sums up the changes of a period and the snapshot that stands for it.
type CohortPeriod struct {
	Changes              int                 `json:"changes"`
	ChangesPerMonth      *float64            `json:"changes_per_month"`
	MedianFilesPerChange *float64            `json:"median_files_per_change"`
	ShareMultiModule     *float64            `json:"share_multi_module"`
	Metrics              map[string]*float64 `json:"metrics"` // repo metric -> value
	Per1000Files         map[string]*float64 `json:"per_1000_files"`
	FindingsByDetector   map[string]*int     `json:"findings_by_detector"` // nil for a detector that did not check the snapshot
	DetectorsAnalysed    []string            `json:"detectors_analysed"`
	DetectorsNotAnalysed []string            `json:"detectors_not_analysed"`
}

// Cohorts are groups of the changes after the cutoff.
type Cohorts struct {
	Marked             *Cohort `json:"marked,omitzero"` // with a visible AI marker
	Unmarked           *Cohort `json:"unmarked,omitzero"`
	UnmarkedSamePeriod *Cohort `json:"unmarked_same_period,omitzero"` // between the first and the last marked change, absent without one
	ThinReview         *Cohort `json:"thin_review,omitzero"`          // the two review groups are absent without a review record
	Reviewed           *Cohort `json:"reviewed,omitzero"`
}

// Cohort is one group of changes with its observed date range. A rework share counts only changes with 14 days of
// follow-up.
type Cohort struct {
	N                    int      `json:"n"`
	Share                *float64 `json:"share"`
	FirstChange          *string  `json:"first_change"`
	LastChange           *string  `json:"last_change"`
	MedianFilesPerChange *float64 `json:"median_files_per_change"`
	ShareMultiModule     *float64 `json:"share_multi_module"`
	ShareHotspot         *float64 `json:"share_hotspot"`
	ReworkShare          *float64 `json:"rework_share"`
	ReworkEligible       int      `json:"rework_eligible"`
	Base                 *int     `json:"base,omitzero"` // review groups only: the changes with a review record
}

// CohortReview says how the changes were reviewed.
type CohortReview struct {
	Rule     ThinReviewRule       `json:"rule"`
	Coverage CohortReviewCoverage `json:"coverage"`
	Quarters []ReviewQuarter      `json:"quarters"`
}

// ThinReviewRule holds the thresholds that make a review thin.
type ThinReviewRule struct {
	MinLines               float64 `json:"min_lines"`
	MaxApprovals           float64 `json:"max_approvals"`
	MaxCommentsPer100Lines float64 `json:"max_comments_per_100_lines"`
}

// CohortReviewCoverage says how many changes after the cutoff have a review record.
type CohortReviewCoverage struct {
	Changes            int      `json:"changes"`
	PullRequestChanges int      `json:"pull_request_changes"`
	WithRecord         int      `json:"with_record"`
	BotPullRequests    int      `json:"bot_pull_requests"`
	Base               int      `json:"base"` // WithRecord without the bots
	ShareWithRecord    *float64 `json:"share_with_record"`
}

// ReviewQuarter describes the reviews of one calendar quarter. The rates count pull requests of people with a
// review record.
type ReviewQuarter struct {
	Quarter                   string   `json:"quarter"`
	From                      string   `json:"from"`
	To                        string   `json:"to"`
	Partial                   bool     `json:"partial"`
	Changes                   int      `json:"changes"`
	WithRecord                int      `json:"with_record"`
	BotPullRequests           int      `json:"bot_pull_requests"`
	MergedPullRequests        int      `json:"merged_pull_requests"`
	ChangedLines              int      `json:"changed_lines"`
	ReviewComments            int      `json:"review_comments"`
	ReviewCommentsPer100Lines *float64 `json:"review_comments_per_100_lines"`
	MedianMinutesToMerge      *float64 `json:"median_minutes_to_merge"`
	ShareThin                 *float64 `json:"share_thin"`
	ShareSelfMerged           *float64 `json:"share_self_merged"`
	ShareWithoutApproval      *float64 `json:"share_without_approval"`
}

// VerdictBalance is a ledger of a few measures between the snapshot before the cutoff and the newest snapshot. It
// answers whether the project is better than before.
//
// Every count, status and the headline are deterministic; the headline is a count of rows. Only the attached
// verdicts come from a model: classify.drift wrote them with the decision model. There is one note, in the frame
// of the key pair that spans the cutoff and ends at the newest snapshot.
type VerdictBalance struct {
	From              BalanceEnd     `json:"from" kind:"required,name=from_"`
	To                BalanceEnd     `json:"to" kind:"required"`
	Cutoff            string         `json:"cutoff" kind:"required"`
	LOC               BalanceLOC     `json:"loc" kind:"free"`
	SameBand          float64        `json:"same_band" kind:"required"` // a relative change within it is "same"
	Verdict           string         `json:"verdict" kind:"required"`   // better | worse | mixed | unchanged | not_measured, a fixed function of Counts
	Counts            map[string]int `json:"counts"`                    // status -> rows
	WorseWithDecision int            `json:"worse_with_decision"`       // worse rows with at least one verdict "intended"
	Rows              []BalanceRow   `json:"rows"`
}

// BalanceEnd is one of the two snapshots.
type BalanceEnd struct {
	Label  string `json:"label" kind:"required"`
	Commit string `json:"commit" kind:"required"`
	Date   string `json:"date" kind:"required"` // YYYY-MM-DD
}

// BalanceLOC holds the lines of code at the two snapshots.
type BalanceLOC struct {
	From *float64 `json:"from"`
	To   *float64 `json:"to"`
}

// BalanceSide is a measure at one snapshot. Both numbers are nil when it could not be measured.
type BalanceSide struct {
	Count   *float64 `json:"count"`    // the raw figure: violations, findings, lines, modules in a cycle, the median
	Value   *float64 `json:"value"`    // the figure that is compared, rounded to 6 decimals
	AtLeast bool     `json:"at_least"` // the count hit the finding cap, so it is a lower bound
}

// The values of BalanceRow.Status.
const (
	BalanceBetter        = "better"
	BalanceSame          = "same"
	BalanceWorse         = "worse"
	BalanceNotComparable = "not_comparable"
	BalanceNotMeasured   = "not_measured"
)

// BalanceRow is one measure of the ledger.
type BalanceRow struct {
	ID       string           `json:"id" kind:"required"` // rule_violations | untested_hotspots | duplicated_lines | modules_in_cycle | files_per_change
	Label    string           `json:"label" kind:"required"`
	Basis    string           `json:"basis" kind:"required"` // per_kloc: per 1,000 lines of code, so growth is no decay | share: of the modules | raw
	Good     string           `json:"good"`                  // the good direction: lower
	From     BalanceSide      `json:"from" kind:"required,name=from_"`
	To       BalanceSide      `json:"to" kind:"required"`
	Status   string           `json:"status" kind:"required"`
	Reason   string           `json:"reason"` // one plain sentence when the status is not_comparable or not_measured
	Detector *string          `json:"detector"`
	Verdicts []BalanceVerdict `json:"verdicts"` // only on a worse row: at most 5, the largest drift item first
}

func (p *BalanceRow) setDefaults() { p.Good = "lower" }

// BalanceVerdict is a drift verdict that belongs to the measure of a row.
type BalanceVerdict struct {
	Note      string `json:"note" kind:"required"` // id of the drift.verdict note
	DriftItem string `json:"drift_item" kind:"required"`
	Title     string `json:"title" kind:"required"`
	Verdict   string `json:"verdict" kind:"required"` // intended | incidental | against_goal | goal_unknown
}

func compareSpecs() []*Spec {
	return []*Spec{
		define[CohortReport](Spec{
			Kind: "cohort.report", Audience: Public, Levels: []int{2}, TimeModel: State, Stage: 5,
			Description: "Changes with and without AI marker compared.",
		}),
		define[VerdictBalance](Spec{
			Kind: "verdict.balance", Audience: Public, Levels: []int{3}, TimeModel: State, Stage: 5,
			Description: "Better or worse than before the cutoff: a few measures per size of the code, counted.",
		}),
	}
}
