// Package finding writes the candidates of the detectors: the strongest of each detector, up to a cap.
package finding

import (
	"cmp"
	"embed"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

//go:embed *.go
var files embed.FS

// Source is the code of this package, for the Sources of a topic that uses it.
var Source = thinker.Source{Package: "internal/thinkers/shared/finding", Files: files}

// HeadLines is how many lines from the top of a file a finding shows that has no narrower place in it.
const HeadLines = 30

// maxSubjectFiles is how many files of a finding are its subject.
const maxSubjectFiles = 5

// Draft is a candidate before the cap.
type Draft struct {
	Key      string    // the part of the finding key behind the detector
	Strength []float64 // the higher the stronger, compared one by one
	Ties     []string  // the order among drafts of equal strength, before Key decides
	Summary  string
	Finding  kind.FindingCandidate // without the commit, which Write sets
	Evidence []Evidence
	// AboutFile says that the finding is about its files and not about its modules. The subject starts with them, and
	// rank.score reads reach and activity from the tables of files.
	AboutFile bool
	Person    string // the login or name the finding is also about, may be empty
}

// Evidence is a note a finding rests on, with the place in it.
type Evidence struct {
	Note     string // id
	Selector string
}

// Written is the number of findings written per detector. A detector whose drafts were all refused has 0.
type Written map[string]int

// String is the end of the log line of a detector: "3 hotspot, 1 knowledge_island".
func (w Written) String() string {
	if len(w) == 0 {
		return "no findings"
	}
	var parts []string
	for _, detector := range slices.Sorted(maps.Keys(w)) {
		parts = append(parts, fmt.Sprintf("%d %s", w[detector], detector))
	}
	return strings.Join(parts, ", ")
}

// Write emits the strongest drafts of every detector, up to the limit max_candidates_per_detector. Every finding is
// derived from sources, the ids of notes, and from its evidence.
func Write(rc *thinker.Run, drafts []Draft, sources ...string) (Written, error) {
	byDetector := make(map[string][]Draft)
	for _, d := range drafts {
		byDetector[d.Finding.Detector] = append(byDetector[d.Finding.Detector], d)
	}
	limit := rc.Repo.Limits.MaxCandidatesPerDetector
	written := make(Written, len(byDetector))
	for _, detector := range slices.Sorted(maps.Keys(byDetector)) {
		found := byDetector[detector]
		slices.SortStableFunc(found, strongerFirst)
		if len(found) > limit {
			rc.Logf("%s: %d found, the %d strongest kept, %d dropped", detector, len(found), limit, len(found)-limit)
			found = found[:limit]
		}
		written[detector] = 0
		for _, d := range found {
			accepted, err := emit(rc, d, sources)
			if err != nil {
				return written, err
			}
			if accepted {
				written[detector]++
			}
		}
	}
	return written, nil
}

func strongerFirst(a, b Draft) int {
	return cmp.Or(
		slices.Compare(b.Strength, a.Strength),
		slices.Compare(a.Ties, b.Ties),
		strings.Compare(a.Key, b.Key),
	)
}

func emit(rc *thinker.Run, d Draft, sources []string) (accepted bool, err error) {
	d.Finding.Commit = rc.Frame.Commit
	if d.Finding.AnalysisStatus == "" {
		d.Finding.AnalysisStatus = kind.Analysed
	}
	draft := rc.Draft("finding.candidate", d.Summary, d.Finding, d.subjects()...)
	draft.FindingKey = d.Finding.Detector + ":" + d.Key

	from := slices.Clone(sources)
	for _, e := range d.Evidence {
		if !slices.Contains(from, e.Note) {
			from = append(from, e.Note)
		}
	}
	n, err := rc.Emit(draft, thinker.From(from...))
	if err != nil || n == nil {
		return false, err
	}
	for _, e := range d.Evidence {
		rc.Relate(note.Relation{Src: n.ID, Dst: e.Note, Type: note.Evidence, Selector: e.Selector})
	}
	return true, nil
}

func (d Draft) subjects() []note.Subject {
	var modules, paths []note.Subject
	for _, module := range d.Finding.Modules {
		modules = append(modules, note.About("module", module))
	}
	for _, path := range d.Finding.Files[:min(maxSubjectFiles, len(d.Finding.Files))] {
		paths = append(paths, note.About("file", path))
	}
	subjects := slices.Concat(modules, paths)
	if d.AboutFile {
		subjects = slices.Concat(paths, modules)
	}
	if d.Person != "" {
		subjects = append(subjects, note.About("person", d.Person))
	}
	return subjects
}

// Name returns the last part of a path, "" for the root folder "" (package path says "." there).
func Name(path string) string {
	return textutil.BaseName(path)
}

// Folder returns the folder of a path without a slash at its end, "" for a file in the root folder.
func Folder(path string) string {
	return path[:max(0, strings.LastIndexByte(path, '/'))]
}
