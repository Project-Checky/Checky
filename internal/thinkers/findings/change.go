package findings

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/finding"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/hotspot"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

// detectorChange finds hotspots, hidden coupling and knowledge islands of one snapshot.
//
//   - hotspot: a production file whose hotspot value is at or above hotspot_percentile of the table (the same cut as
//     detector.untested) and above 0. The title says what was measured: the commits of twelve months, the non-blank
//     lines, the functions and the complexity of the most complex function. The summary adds the second factor of the
//     hotspot value by its name, functions plus decision points, and the two percentiles (docs/adr/0322). The commits
//     include those at the earlier paths of a renamed file (docs/adr/0274). When there are such commits in the twelve
//     months, the summary says how many, because git log of the current path does not show them.
//   - hidden_coupling: two production files that changed together in at least the share cochange_min_share of the
//     commits of the less often changed one, with no reference between them in either direction and in different
//     folders. Both files must be in the dependency graph, otherwise "no reference" is not known. Tests are not in the
//     co-change table, so a file and its test never pair up here.
//   - knowledge_island: a hotspot whose top author made at least the share knowledge_island_top_share of its commits in
//     the window, and at least knowledge_island_min_commits commits. The file must have a year of observed history, at
//     its current and its earlier paths.
type detectorChange struct{}

func (detectorChange) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "detector.change", Version: "1.6.0", Type: thinker.Deterministic, Level: 2, Stage: 2,
		Frame: note.SnapshotFrame,
		Consumes: thinker.Needs("history.churn", "history.cochange", "history.ownership", "code.dependency_graph",
			"metric.value"),
		Produces: []string{"finding.candidate"},
	}
}

func (detectorChange) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	symbols, err := latestID(ctx, rc, "code.symbols")
	if err != nil {
		return nil, err
	}
	t := rc.Repo.Ranking.Thresholds
	return map[string]any{
		"thresholds": map[string]any{
			"hotspot_percentile": t.HotspotPercentile, "cochange_min_share": t.CochangeMinShare,
			"knowledge_island_top_share": t.KnowledgeIslandTopShare, "knowledge_island_min_commits": t.KnowledgeIslandMinCommits,
		},
		"cap": rc.Repo.Limits.MaxCandidatesPerDetector, "symbols": symbols,
	}, nil
}

func (detectorChange) Run(ctx context.Context, rc *thinker.Run) error {
	c, err := readChanges(ctx, rc)
	if err != nil || c == nil {
		return err
	}
	written, err := finding.Write(rc, slices.Concat(c.hotspots(), c.couplings(), c.islands()))
	if err != nil {
		return err
	}
	rc.Logf("%s: %s", rc.Frame.Label, written)
	return nil
}

// changeInput is what the detectors of detector.change read of one snapshot.
type changeInput struct {
	rc         *thinker.Run
	thresholds config.Thresholds
	metrics    *stats.Metrics

	hotspot, commits, complexity map[string]float64
	hot                          []string // the hotspots, by path

	symbolsNote *thinker.Note[kind.CodeSymbols] // nil: the snapshot has none
	symbols     kind.SymbolTable

	churnNote     *thinker.Note[kind.HistoryChurn]
	churn         kind.ChurnTable
	cochangeNote  *thinker.Note[kind.HistoryCochange]
	cochange      kind.CochangeTable
	ownershipNote *thinker.Note[kind.HistoryOwnership]
	ownership     kind.OwnershipTable
	graph         *depgraph.View
	yearAgo       string // a year before the end of the window of the ownership
}

// readChanges returns nil when an input is missing.
func readChanges(ctx context.Context, rc *thinker.Run) (*changeInput, error) {
	c := &changeInput{rc: rc, thresholds: rc.Repo.Ranking.Thresholds}
	var err error
	if c.churnNote, err = rc.One[kind.HistoryChurn](ctx, "history.churn"); err != nil {
		return nil, err
	}
	if c.cochangeNote, err = rc.One[kind.HistoryCochange](ctx, "history.cochange"); err != nil {
		return nil, err
	}
	if c.ownershipNote, err = rc.One[kind.HistoryOwnership](ctx, "history.ownership"); err != nil {
		return nil, err
	}
	graph, err := rc.One[kind.DependencyGraph](ctx, "code.dependency_graph")
	if err != nil {
		return nil, err
	}
	if c.churnNote == nil || c.cochangeNote == nil || c.ownershipNote == nil || graph == nil {
		return nil, nil
	}
	if c.churn, err = rc.Attachment[kind.ChurnTable](c.churnNote.Note); err != nil {
		return nil, err
	}
	if c.cochange, err = rc.Attachment[kind.CochangeTable](c.cochangeNote.Note); err != nil {
		return nil, err
	}
	if c.ownership, err = rc.Attachment[kind.OwnershipTable](c.ownershipNote.Note); err != nil {
		return nil, err
	}
	if c.graph, err = depgraph.Open(rc, *graph); err != nil {
		return nil, err
	}
	if c.symbolsNote, c.symbols, err = symbolsOf(ctx, rc); err != nil {
		return nil, err
	}
	until, err := isotime.Parse(c.ownershipNote.Payload.WindowTo)
	if err != nil {
		return nil, fmt.Errorf("the end of the ownership window: %w", err)
	}
	c.yearAgo = isotime.Format(until.Add(-365 * 24 * time.Hour))
	if err := c.readMetrics(ctx); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *changeInput) readMetrics(ctx context.Context) error {
	var err error
	if c.metrics, err = stats.ReadMetrics(ctx, c.rc, c.rc.Frame.Key); err != nil {
		return err
	}
	for metric, rows := range map[string]*map[string]float64{
		"file.hotspot": &c.hotspot, "file.churn_12m": &c.commits, "file.complexity": &c.complexity,
	} {
		if *rows, err = c.metrics.Rows(metric); err != nil {
			return err
		}
	}
	top := hotspot.Top(c.hotspot, c.thresholds.HotspotPercentile)
	maps.DeleteFunc(top, func(path string, _ bool) bool { return c.hotspot[path] <= 0 })
	c.hot = slices.Sorted(maps.Keys(top))
	return nil
}

func (c *changeInput) hotspots() []finding.Draft {
	if len(c.hot) == 0 {
		return nil
	}
	churnRank, complexityRank := stats.PercentileRanks(c.commits), stats.PercentileRanks(c.complexity)
	broken := make(map[string]bool)
	if c.symbolsNote != nil {
		for _, path := range c.symbolsNote.Payload.SyntaxErrorFiles {
			broken[path] = true
		}
	}
	drafts := make([]finding.Draft, 0, len(c.hot))
	for _, path := range c.hot {
		// Complexity keeps its name as a key, because other code reads it. The texts call it what it counts, functions
		// plus decision points, and the title shows the size a developer can check.
		measures := kind.HotspotMeasures{
			Commits12M: int(c.commits[path]), SizeMeasures: hotspot.Size(c.symbols, path), Complexity: int(c.complexity[path]),
			ChurnPercentile: churnRank[path], ComplexityPercentile: complexityRank[path], Hotspot: c.hotspot[path],
			SyntaxErrors: broken[path],
		}
		title := fmt.Sprintf("Hotspot %s: %s in twelve months", finding.Name(path), textutil.Count(measures.Commits12M, "commit"))
		if size := hotspot.SizeText(measures.SizeMeasures); size != "" {
			title += ", " + size
		}
		summary := fmt.Sprintf("%s, with churn at percentile %s and functions plus decision points (%d) at percentile %s among "+
			"production files", title, percentile(churnRank[path]), measures.Complexity, percentile(complexityRank[path]))
		// git log of the current path alone shows fewer commits
		if earlier := c.churn.Files[path].Commits12MEarlier; earlier != nil && *earlier != 0 {
			measures.Commits12MEarlier = *earlier
			summary += fmt.Sprintf("; %d of the commits were made at an earlier path of the file (renames are followed)", *earlier)
		}
		if measures.SyntaxErrors {
			summary += "; the parser reported syntax errors in this file, so its functions and decision points are an estimate"
		}
		drafts = append(drafts, finding.Draft{
			Key: path, Strength: []float64{c.hotspot[path]}, Summary: summary + ".", AboutFile: true,
			Finding: kind.FindingCandidate{
				Detector: kind.DetectorHotspot, Category: kind.CategoryChangeRisk, Title: title, Measures: kind.ObjectOf(measures),
				Locations: c.places(path, 3), Modules: modulesOf(c.rc, path), Files: []string{path},
			},
			Evidence: c.withSymbols(path,
				finding.Evidence{Note: c.metrics.Tables["file.hotspot"].ID, Selector: path},
				finding.Evidence{Note: c.tableID("file.churn_12m"), Selector: path},
				finding.Evidence{Note: c.tableID("file.complexity"), Selector: path},
				finding.Evidence{Note: c.churnNote.ID, Selector: path}),
		})
	}
	return drafts
}

// tableID returns the id of the note of a file table, "" without one.
func (c *changeInput) tableID(metric string) string {
	if n := c.metrics.Tables[metric]; n.Note != nil {
		return n.ID
	}
	return ""
}

func (c *changeInput) withSymbols(path string, evidence ...finding.Evidence) []finding.Evidence {
	evidence = slices.DeleteFunc(evidence, func(e finding.Evidence) bool { return e.Note == "" })
	if c.symbolsNote != nil {
		evidence = append(evidence, finding.Evidence{Note: c.symbolsNote.ID, Selector: path})
	}
	return evidence
}

// places returns the most complex functions of a file, or its first lines when it has none.
func (c *changeInput) places(path string, count int) []kind.Location {
	file := c.symbols.Files[path]
	if len(file.Functions) == 0 {
		if file.LOC == 0 {
			return nil
		}
		return []kind.Location{{Path: path, Start: 1, End: min(finding.HeadLines, file.LOC), Role: "start of the file"}}
	}
	functions := slices.SortedStableFunc(slices.Values(file.Functions), func(a, b kind.Function) int {
		return cmp.Or(cmp.Compare(b.Complexity, a.Complexity), cmp.Compare(a.Start, b.Start), cmp.Compare(a.End, b.End))
	})
	var places []kind.Location
	for _, f := range functions[:min(count, len(functions))] {
		places = append(places, kind.Location{
			Path: path, Start: f.Start, End: f.End, Role: fmt.Sprintf("function %s, complexity %d", f.Name, f.Complexity),
		})
	}
	return places
}

func (c *changeInput) couplings() []finding.Draft {
	index := make(map[string]int, len(c.graph.Production))
	for _, i := range c.graph.Production {
		index[c.graph.Files.Files[i]] = i
	}
	linked := make(map[[2]int]bool, len(c.graph.Files.Edges))
	for _, e := range c.graph.Files.Edges {
		linked[[2]int{e.Src(), e.Dst()}] = true
	}
	limit := c.cochangeNote.Payload.MaxFiles
	var drafts []finding.Draft
	for _, pair := range c.cochange.Pairs {
		a, knownA := index[pair.A]
		b, knownB := index[pair.B]
		if pair.Share < c.thresholds.CochangeMinShare || !knownA || !knownB || linked[[2]int{a, b}] || linked[[2]int{b, a}] ||
			finding.Folder(pair.A) == finding.Folder(pair.B) {
			continue
		}
		nameA, nameB := pairNames(pair.A, pair.B)
		title := fmt.Sprintf("Hidden coupling: %s and %s changed together in %d commits without a reference between them",
			nameA, nameB, pair.Shared)
		key := pair.A + "|" + pair.B
		modules := slices.Concat(modulesOf(c.rc, pair.A), modulesOf(c.rc, pair.B))
		slices.Sort(modules)
		drafts = append(drafts, finding.Draft{
			Key: key, Strength: []float64{float64(pair.Shared) * pair.Share}, Ties: []string{pair.A, pair.B}, AboutFile: true,
			Summary: fmt.Sprintf("%s; that is %s%% of the commits of the file that changed less often, counting only commits with "+
				"at most %d files.", title, textutil.Percent(pair.Share, 0), limit),
			Finding: kind.FindingCandidate{
				Detector: kind.DetectorHiddenCoupling, Category: kind.CategoryChangeRisk, Title: title,
				Measures: kind.ObjectOf(kind.HiddenCouplingMeasures{SharedCommits: pair.Shared, Share: pair.Share, MaxFilesPerCommit: limit}),
				Locations: []kind.Location{
					{Path: pair.A, Start: 1, End: 1, Role: "changes together with " + nameB},
					{Path: pair.B, Start: 1, End: 1, Role: "changes together with " + nameA},
				},
				Modules: slices.Compact(modules), Files: []string{pair.A, pair.B},
			},
			Evidence: []finding.Evidence{{Note: c.cochangeNote.ID, Selector: key}, {Note: c.graph.Note.ID}},
		})
	}
	return drafts
}

func (c *changeInput) islands() []finding.Draft {
	window := c.ownershipNote.Payload
	renames := "at this path (renames are not followed)"
	if window.FollowsRenames {
		renames = "(renames are followed)"
	}
	var drafts []finding.Draft
	for _, path := range c.hot {
		owner := c.ownership.Files[path]
		if owner.FirstChange == "" || owner.FirstChange > c.yearAgo || owner.TopShare < c.thresholds.KnowledgeIslandTopShare ||
			owner.TopCommits < c.thresholds.KnowledgeIslandMinCommits {
			continue
		}
		title := fmt.Sprintf("Knowledge island %s: %s made %d of its %d commits",
			finding.Name(path), owner.TopAuthor, owner.TopCommits, owner.Commits)
		drafts = append(drafts, finding.Draft{
			Key: path, Strength: []float64{c.hotspot[path] * owner.TopShare}, AboutFile: true, Person: owner.TopAuthor,
			Summary: fmt.Sprintf("%s from %s through %s %s, and the file is a hotspot.",
				title, textutil.Truncate(owner.FirstChange, 10), textutil.Truncate(window.WindowTo, 10), renames),
			Finding: kind.FindingCandidate{
				Detector: kind.DetectorKnowledgeIsland, Category: kind.CategoryChangeRisk, Title: title,
				Measures: kind.ObjectOf(kind.KnowledgeIslandMeasures{
					TopAuthor: owner.TopAuthor, TopShare: owner.TopShare, TopCommits: owner.TopCommits, Commits: owner.Commits,
					Authors: owner.Authors, Hotspot: c.hotspot[path],
				}),
				Locations: c.places(path, 1), Modules: modulesOf(c.rc, path), Files: []string{path},
			},
			Evidence: c.withSymbols(path, finding.Evidence{Note: c.ownershipNote.ID, Selector: path},
				finding.Evidence{Note: c.metrics.Tables["file.hotspot"].ID, Selector: path}),
		})
	}
	return drafts
}

// percentile writes a rank from 0 to 1 as a percentile. It is cut and not rounded, and the highest rank reads 99.9: no
// file is above all files.
func percentile(rank float64) string {
	return textutil.Fixed(float64(min(999, int(rank*1000)))/10, 1)
}

// pairNames returns short names of two files. With the same file name the folder is shown too.
func pairNames(a, b string) (nameA, nameB string) {
	nameA, nameB = finding.Name(a), finding.Name(b)
	if nameA != nameB {
		return nameA, nameB
	}
	return finding.Name(finding.Folder(a)) + "/" + nameA, finding.Name(finding.Folder(b)) + "/" + nameB
}
