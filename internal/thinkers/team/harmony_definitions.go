package team

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"slices"
)

// definitions are the signals and themes of the harmony ledger, in the order a reader sees them. The dashboard tests
// its own list against the same file, dashboard/scripts/harmony.test.mjs.
type definitions struct {
	Signals []signalDefinition `json:"signals"`
	Themes  []themeDefinition  `json:"themes"`
}

type signalDefinition struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Noun  string `json:"noun"`  // the signal inside of a sentence
	Group string `json:"group"` // collaboration | tone
	Unit  string `json:"unit"`
	Basis basis  `json:"basis"`
}

type themeDefinition struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Question string   `json:"question"` // asked when the theme is worth a look
	Signals  []string `json:"signals"`  // listed with the theme. The rules do not read all of them
}

// basis is what must be there often enough before the value of a signal is stated.
type basis string

const (
	basisPullRequests basis = "pull_requests"
	basisSigns        basis = "signs"  // positive or negative reactions and emoji
	basisJudged       basis = "judged" // comments with a tone
)

//go:embed harmony.json
var definitionsFile []byte

var ledger = mustRead(definitionsFile)

// mustRead panics on a broken file, as a pattern that does not compile would: the file is part of the program.
func mustRead(file []byte) definitions {
	var d definitions
	if err := json.Unmarshal(file, &d, json.RejectUnknownMembers(true)); err != nil {
		panic(fmt.Sprintf("harmony.json: %v", err))
	}
	return d
}

func (d definitions) signal(id string) signalDefinition {
	i := slices.IndexFunc(d.Signals, func(s signalDefinition) bool { return s.ID == id })
	if i < 0 {
		return signalDefinition{ID: id}
	}
	return d.Signals[i]
}

func (d definitions) theme(id string) themeDefinition {
	i := slices.IndexFunc(d.Themes, func(t themeDefinition) bool { return t.ID == id })
	if i < 0 {
		return themeDefinition{ID: id}
	}
	return d.Themes[i]
}

// The signals the rules name.
const (
	reviewersPerPR       = "reviewers_per_pr"
	sharePeopleReviewing = "share_people_reviewing"
	effectiveReviewers   = "effective_reviewers"
	shareChangesAsked    = "share_changes_requested"
	threadsPerPR         = "threads_per_pr"
	commentsPer100Lines  = "comments_per_100_lines"
	shareSelfMerged      = "share_self_merged"
	shareWithoutApproval = "share_without_approval"
	shareThin            = "share_thin"
	medianMinutes        = "median_minutes_to_merge"
	sharePositiveSigns   = "share_positive_signs"
	shareWarm            = "share_warm"
	shareTense           = "share_tense"
	shareThanks          = "share_thanks"
)
