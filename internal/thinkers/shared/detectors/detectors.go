// Package detectors says which thinker writes which findings (docs/adr/0221). A thinker that finished a snapshot has
// checked each of its detectors there, also when it found nothing.
package detectors

import (
	"embed"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/thinker"
)

//go:embed *.go
var files embed.FS

// Source is the code of this package, for the Sources of a topic that uses it.
var Source = thinker.Source{Package: "internal/thinkers/shared/detectors", Files: files}

// Writer is a thinker with the detectors whose finding.candidate notes it writes.
type Writer struct {
	Thinker   string
	Detectors []string
}

// Writers returns every thinker that writes finding.candidate notes, sorted by id.
func Writers() []Writer {
	return []Writer{
		{"detector.change", []string{kind.DetectorHiddenCoupling, kind.DetectorHotspot, kind.DetectorKnowledgeIsland}},
		{"detector.disabled", []string{kind.DetectorDisabledTests}},
		{"detector.duplicates", []string{kind.DetectorDuplicates}},
		{"detector.review", []string{kind.DetectorThinReview}},
		{"detector.rules", []string{kind.DetectorRuleViolation}},
		{"detector.structure", []string{
			kind.DetectorFileCycle, kind.DetectorModuleCycle, kind.DetectorHub, kind.DetectorOversizedComponent, kind.DetectorUnstableDependency,
		}},
		{"detector.untested", []string{kind.DetectorUntestedHotspot}},
		{"import.scan", []string{kind.DetectorScanner}},
	}
}
