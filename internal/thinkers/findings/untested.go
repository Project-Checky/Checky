package findings

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/finding"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/hotspot"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

// detectorUntested finds hot production files without a direct test reference.
//
// A direct test reference is one of the two kinds test.map records: a test file imports the file, or a test file calls one
// of its endpoints over HTTP (docs/adr/0273). One reference of either kind is enough: this is no coverage measurement, and
// test.map does not read every way a test can build a path. A test file that only carries the name of the file is no
// reference. The finding states it in referenced_by_name.
//
// The summary says what was looked at for the file. Every finding says that no test file imports it. A file with endpoints
// also says what the look for calls over HTTP gave, see overHTTP. A finding has no measure for the test files that import
// it or for the endpoints a test calls: both are zero in every finding.
type detectorUntested struct{}

func (detectorUntested) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "detector.untested", Version: "1.4.0", Type: thinker.Deterministic, Level: 2, Stage: 4,
		Frame:    note.SnapshotFrame,
		Consumes: thinker.Needs("code.test_map", "metric.value"),
		Produces: []string{"finding.candidate"},
	}
}

func (detectorUntested) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	symbols, err := latestID(ctx, rc, "code.symbols")
	return []any{rc.Repo.Ranking.Thresholds.HotspotPercentile, rc.Repo.Limits.MaxCandidatesPerDetector, symbols}, err
}

func (detectorUntested) Run(ctx context.Context, rc *thinker.Run) error {
	testMap, err := rc.One[kind.TestMap](ctx, "code.test_map")
	if err != nil {
		return err
	}
	metrics, err := stats.ReadMetrics(ctx, rc, rc.Frame.Key)
	if err != nil {
		return err
	}
	table, measured := metrics.Tables["file.hotspot"]
	if testMap == nil || !measured {
		return nil
	}
	u := untested{rc: rc, metrics: metrics}
	if u.tests, err = rc.Attachment[kind.TestReferences](testMap.Note); err != nil {
		return err
	}
	if u.hotspot, err = metrics.Rows("file.hotspot"); err != nil {
		return err
	}
	paths := u.paths()
	if limit := rc.Repo.Limits.MaxCandidatesPerDetector; len(paths) > limit {
		rc.Logf("Dropped %d candidates beyond the limit of %d.", len(paths)-limit, limit)
		paths = paths[:limit]
	}
	if len(paths) == 0 {
		return nil
	}
	symbolsNote, symbols, err := symbolsOf(ctx, rc)
	if err != nil {
		return err
	}
	u.symbols = symbols
	var sources []string
	for _, metric := range []string{"file.churn_12m", "file.complexity"} {
		if n := metrics.Tables[metric]; n.Note != nil {
			sources = append(sources, n.ID)
		}
	}
	if symbolsNote != nil {
		sources = append(sources, symbolsNote.ID)
	}
	var drafts []finding.Draft
	for _, path := range paths {
		draft, err := u.draft(ctx, path)
		if err != nil {
			return err
		}
		draft.Evidence = []finding.Evidence{{Note: testMap.ID, Selector: path}, {Note: table.ID, Selector: path}}
		drafts = append(drafts, draft)
	}
	_, err = finding.Write(rc, drafts, sources...)
	return err
}

// untested is what detector.untested reads of one snapshot.
type untested struct {
	rc      *thinker.Run
	metrics *stats.Metrics
	hotspot map[string]float64
	tests   kind.TestReferences
	symbols kind.SymbolTable
}

// paths returns the hotspots without a reference, the hottest first. The cut is taken over all files.
func (u untested) paths() []string {
	hot := hotspot.Top(u.hotspot, u.rc.Repo.Ranking.Thresholds.HotspotPercentile)
	maps.DeleteFunc(hot, func(path string, _ bool) bool {
		return len(u.tests.FileTests[path]) > 0 || len(u.tests.HTTPTests[path]) > 0
	})
	return slices.SortedFunc(maps.Keys(hot), func(a, b string) int {
		return cmp.Or(cmp.Compare(u.hotspot[b], u.hotspot[a]), strings.Compare(a, b))
	})
}

func (u untested) draft(ctx context.Context, path string) (finding.Draft, error) {
	measures := kind.UntestedHotspotMeasures{
		Hotspot: u.hotspot[path], SizeMeasures: hotspot.Size(u.symbols, path), ReferencedByName: len(u.tests.ByName[path]) > 0,
	}
	var err error
	if measures.Churn12M, err = u.measure("file.churn_12m", path); err != nil {
		return finding.Draft{}, err
	}
	if measures.Complexity, err = u.measure("file.complexity", path); err != nil {
		return finding.Draft{}, err
	}
	checked := "no test file imports it"
	if calls, known := u.tests.Endpoints[path]; known {
		measures.Endpoints = &calls.Total
		checked += overHTTP(calls, len(u.tests.HTTPTests) > 0)
	}
	locations, err := u.locations(ctx, path)
	if err != nil {
		return finding.Draft{}, err
	}
	title := "Hotspot without a direct test reference: " + finding.Name(path)
	return finding.Draft{
		Key: path, Strength: []float64{u.hotspot[path]}, Summary: fmt.Sprintf("%s; %s.", title, checked), AboutFile: true,
		Finding: kind.FindingCandidate{
			Detector: kind.DetectorUntestedHotspot, Category: kind.CategoryTesting, Title: title, Measures: kind.ObjectOf(measures),
			Files: []string{path}, Modules: modulesOf(u.rc, path), Locations: locations,
		},
	}, nil
}

// measure returns the number of a file in a table, nil when the table or the row is missing.
func (u untested) measure(metric, path string) (*int, error) {
	rows, err := u.metrics.Rows(metric)
	if err != nil {
		return nil, err
	}
	value, known := rows[path]
	if !known {
		return nil, nil
	}
	return new(int(value)), nil
}

// locations returns the most complex function of a file, or its first lines when it has none.
func (u untested) locations(ctx context.Context, path string) ([]kind.Location, error) {
	functions := u.symbols.Files[path].Functions
	if len(functions) > 0 {
		f := slices.MinFunc(functions, func(a, b kind.Function) int {
			return cmp.Or(cmp.Compare(b.Complexity, a.Complexity), cmp.Compare(a.Start, b.Start), cmp.Compare(a.End, b.End),
				strings.Compare(a.Name, b.Name))
		})
		return []kind.Location{{Path: path, Start: f.Start, End: f.End, Role: "most complex function"}}, nil
	}
	text, err := u.rc.Git.FileText(ctx, u.rc.Frame.Commit, path)
	if errors.Is(err, gitrepo.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if end := min(finding.HeadLines, len(textutil.Lines(text))); end > 0 {
		return []kind.Location{{Path: path, Start: 1, End: end}}, nil
	}
	return nil, nil
}

// overHTTP is what the summary says about calls of the endpoints of a file over HTTP. read says whether test.map read such
// a call for any file: without one, nothing could be compared, because the tests may send requests in a form it does not
// read.
func overHTTP(calls kind.EndpointCalls, read bool) string {
	its, one, paths := fmt.Sprintf("its %d endpoints", calls.Total), fmt.Sprintf("one of its %d endpoints", calls.Total), "their paths"
	if calls.Total == 1 {
		its, one, paths = "its endpoint", "its endpoint", "its path"
	}
	switch {
	case !read:
		return fmt.Sprintf(", and %s could not be checked, because no call over HTTP was read in any test file", its)
	case calls.Compared == 0:
		return fmt.Sprintf(", and %s could not be checked, because %s could not be compared", its, paths)
	case calls.Compared < calls.Total:
		return fmt.Sprintf(", and no call over HTTP was found in a test file for the %d of %s whose path could be compared", calls.Compared, its)
	default:
		return fmt.Sprintf(", and no call of %s over HTTP was found in a test file", one)
	}
}
