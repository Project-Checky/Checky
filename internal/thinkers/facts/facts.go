// Package facts holds the thinkers that collect the measured facts the pages about modules, work and flow show.
package facts

import (
	"embed"
	"time"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/detectors"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/hotspot"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/reviewrule"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

//go:embed *.go
var files embed.FS

// Thinkers returns the thinkers of this package.
func Thinkers() []thinker.Thinker {
	return []thinker.Thinker{
		changeHotspots{}, cohortAI{}, flowFacts{}, moduleFacts{}, verdictBalance{}, workFacts{},
	}
}

// Sources returns the code the thinkers of this package are made of: this package and every shared library it uses.
func Sources() []thinker.Source {
	return []thinker.Source{
		{Package: "internal/thinkers/facts", Files: files},
		changes.Source, detectors.Source, hotspot.Source, reviewrule.Source, stats.Source,
	}
}

// bugLabels mark a change as a bug fix, in lower case.
var bugLabels = map[string]bool{"bug": true, "bugfix": true}

// hasBugLabel reports whether a change carries a label for a bug fix.
func hasBugLabel(change kind.Change) bool {
	for _, label := range change.Labels {
		if bugLabels[textutil.Fold(label)] {
			return true
		}
	}
	return false
}

// reportsBug reports whether an issue has the label "bug".
func reportsBug(issue kind.GithubItem) bool {
	for _, label := range issue.Labels {
		if textutil.Fold(label) == "bug" {
			return true
		}
	}
	return false
}

func mergedAt(change kind.Change) string { return change.MergedAt }

func aboutRepo(rc *thinker.Run) note.Subject { return note.About("repo", rc.Repo.Name) }

// days returns a duration in days. It counts whole microseconds, the precision of the times.
func days(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1e6 / 86400
}

// rounded is textutil.Round for a value that may be missing.
func rounded(value float64, known bool, digits int) *float64 {
	if !known {
		return nil
	}
	return new(textutil.Round(value, digits))
}
