// Package reviewrule holds the one rule for "thinly reviewed" (docs/adr/0281).
package reviewrule

import (
	"embed"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/thinker"
)

//go:embed *.go
var files embed.FS

// Source is the code of this package, for the Sources of a topic that uses it.
var Source = thinker.Source{Package: "internal/thinkers/shared/reviewrule", Files: files}

// Rule is the part of the thresholds that decides whether a change was thinly reviewed. A thinker that reads such a
// verdict puts the Rule into its fingerprint.
type Rule struct {
	MaxApprovals      int     `json:"review_thin_max_approvals"`
	MaxCommentsPer100 float64 `json:"review_thin_max_comments_per_100"`
	MinLines          int     `json:"review_thin_min_lines"`
}

// Of returns the rule the thresholds state.
func Of(t config.Thresholds) Rule {
	return Rule{MaxApprovals: t.ReviewThinMaxApprovals, MaxCommentsPer100: t.ReviewThinMaxCommentsPer100, MinLines: t.ReviewThinMinLines}
}

// Thin reports whether a change of some size got few approvals and next to no inline review comment. A small change
// needs no discussion, so it never counts as thin. commentsPer100 is nil for a change without lines.
func (r Rule) Thin(approvals int, commentsPer100 *float64, changedLines int) bool {
	comments := 0.0
	if commentsPer100 != nil {
		comments = *commentsPer100
	}
	return changedLines >= r.MinLines && approvals <= r.MaxApprovals && comments <= r.MaxCommentsPer100
}
