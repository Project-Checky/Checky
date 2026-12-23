package reviewrule

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/internal/vectors"
)

func TestThin(t *testing.T) {
	t.Parallel()
	rule := Of(config.Thresholds{ReviewThinMaxApprovals: 1, ReviewThinMaxCommentsPer100: 0.5, ReviewThinMinLines: 100})
	for _, tt := range vectors.Read[[]struct {
		Approvals, Lines int
		Per100           *float64 `json:"per_100"`
		Thin             bool
	}](t, "thin") {
		if got := rule.Thin(tt.Approvals, tt.Per100, tt.Lines); got != tt.Thin {
			t.Errorf("%+v: got %v", tt, got)
		}
	}
}
