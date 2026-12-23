package facts

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
)

const (
	moduleWindow       = 365 * 24 * time.Hour // "twelve months", as commits_12m of history.churn
	minReviews         = 5                    // with fewer reviewed pull requests a share of thin reviews says nothing
	minShared          = 5                    // a pair of modules that changed together fewer times is chance
	maxCochangeModules = 8                    // a change across more modules is a sweep (a rename, a formatter), no coupling
	maxCochangePairs   = 200                  // the map draws the strongest ones
	moduleBugRule      = `A merged change counts as a bug fix when it has the label "bug" or "bugfix", ` +
		`or when it names an issue with the label "bug".`
)

// moduleFacts measures facts per module at a key snapshot, for the colours of the module map (docs/adr/0341). There is
// one note per key snapshot that has a dependency graph.
//
//   - The modules, their production files, their lines of code and the module edges come from the dependency graph of the
//     snapshot. Tested files come from the attachment of code.test_map (a direct import or HTTP call), files with one
//     author from that of history.ownership. A missing note gives null fields.
//   - The window is the 365 days before the date of the snapshot, as commits_12m of history.churn. The change that holds
//     the snapshot commit counts inside: its merge time can lie seconds after the commit date.
//   - A module of a change is a name in its modules that is a module of the graph. A review record counts for the modules
//     of its change.
//
// Privacy (docs/adr/0314): the review records and the ownership table name people. They are read to count; the note
// holds counts, shares and booleans only.
type moduleFacts struct{}

func (moduleFacts) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "module.facts", Version: "1.1.0", Type: thinker.Deterministic, Level: 2, Stage: 3, Frame: note.SnapshotFrame,
		// A lone commit authored after the snapshot is no input of an older snapshot: it merged after the window and is no
		// ancestor of the snapshot. A change from a pull request has no commit subject and stays an input; its new merge
		// reruns an older snapshot, which then writes the same note (docs/adr/0341).
		Consumes: slices.Concat(
			thinker.Needs("code.dependency_graph"),
			thinker.Optional("code.test_map", "history.ownership", "change.review", "github.issue"),
			[]thinker.Input{{Kind: "change", Optional: true, Scope: thinker.History}},
		),
		Produces: []string{"module.facts"},
	}
}

func (moduleFacts) Run(ctx context.Context, rc *thinker.Run) error {
	graph, err := rc.One[kind.DependencyGraph](ctx, "code.dependency_graph")
	if err != nil || graph == nil {
		return err
	}
	files, err := readModuleFiles(ctx, rc, *graph)
	if err != nil {
		return err
	}
	work, err := readModuleWork(ctx, rc, graph.Payload)
	if err != nil {
		return err
	}
	reviews, err := rc.Inputs[kind.ChangeReview](ctx, "change.review")
	if err != nil {
		return err
	}
	touched := work.countChanges()
	reviewed, err := work.countReviews(reviews)
	if err != nil {
		return err
	}
	nodes := slices.SortedFunc(slices.Values(graph.Payload.Modules), func(a, b kind.ModuleNode) int { return cmp.Compare(a.Name, b.Name) })
	payload := kind.ModuleFacts{
		Commit: rc.Frame.Commit, WindowFrom: isotime.Format(work.window.Start), WindowTo: isotime.Format(work.window.End),
		BugRule: moduleBugRule, BugsMeasured: work.bugsMeasured,
		Cochange: work.cochange(graph.Payload.ModuleEdges, touched.changes),
		Coverage: kind.ModuleFactsCoverage{
			TestMap: files.tested != nil, Ownership: files.authors != nil, ReviewRecords: reviewed.records, Issues: work.hasIssues,
		},
	}
	for _, node := range nodes {
		fact := files.fact(node)
		fact.Changes = touched.changes[node.Name]
		if work.bugsMeasured {
			fact.BugFixes = new(touched.bugFixes[node.Name])
			if node.LOC != 0 {
				fact.BugFixesPerKLOC = new(textutil.Round(float64(*fact.BugFixes*1000)/float64(node.LOC), 2))
			}
		}
		fact.ReviewPRs, fact.ThinPRs = reviewed.people[node.Name], reviewed.thin[node.Name]
		if fact.ReviewPRs >= minReviews {
			fact.ThinShare = shareOf(&fact.ThinPRs, fact.ReviewPRs)
		}
		payload.Modules = append(payload.Modules, fact)
	}
	summary := fmt.Sprintf("Facts of %d modules for the twelve months up to %s: %d merged changes, %d module pairs that change together.",
		len(nodes), isotime.Day(work.window.End), len(work.merged), len(payload.Cochange.Pairs))
	_, err = rc.Emit(rc.Draft("module.facts", summary, payload, aboutRepo(rc)), thinker.From(files.sources...))
	return err
}

func shareOf(part *int, whole int) *float64 {
	if part == nil || whole == 0 {
		return nil
	}
	return new(textutil.Round(float64(*part)/float64(whole), 3))
}

// moduleFiles is what the attachments say about the production files of the modules.
type moduleFiles struct {
	byModule map[string][]string // nil: the graph has no file list
	tested   map[string]bool     // files with a test reference, nil without a test map
	authors  map[string]kind.FileOwnership
	sources  []string
}

func readModuleFiles(ctx context.Context, rc *thinker.Run, graph thinker.Note[kind.DependencyGraph]) (moduleFiles, error) {
	files := moduleFiles{sources: []string{graph.ID}}
	table, err := rc.Attachment[kind.FileGraph](graph.Note)
	if err != nil {
		return files, err
	}
	files.byModule = productionFiles(table)
	testMap, err := rc.One[kind.TestMap](ctx, "code.test_map")
	if err != nil {
		return files, err
	}
	if testMap != nil {
		files.sources = append(files.sources, testMap.ID)
		if testMap.Attachment != "" {
			tests, err := rc.Attachment[kind.TestReferences](testMap.Note)
			if err != nil {
				return files, err
			}
			files.tested = make(map[string]bool)
			for _, references := range []map[string][]string{tests.FileTests, tests.HTTPTests} {
				for path, by := range references {
					if len(by) > 0 {
						files.tested[path] = true
					}
				}
			}
		}
	}
	ownership, err := rc.One[kind.HistoryOwnership](ctx, "history.ownership")
	if err != nil || ownership == nil {
		return files, err
	}
	files.sources = append(files.sources, ownership.ID)
	if ownership.Attachment == "" {
		return files, nil
	}
	owners, err := rc.Attachment[kind.OwnershipTable](ownership.Note)
	files.authors = owners.Files
	if files.authors == nil {
		files.authors = map[string]kind.FileOwnership{}
	}
	return files, err
}

// productionFiles returns the files per module, nil for a graph without a file list. The graph places test files in
// modules too; they are left out, as in the number of files of a module node.
func productionFiles(table kind.FileGraph) map[string][]string {
	if table.Files == nil {
		return nil
	}
	files := make(map[string][]string)
	for i, path := range table.Files[:min(len(table.Files), len(table.FileModule))] {
		isTest := i < len(table.FileTest) && table.FileTest[i] != 0
		if module := table.FileModule[i]; module >= 0 && !isTest {
			files[table.Modules[module]] = append(files[table.Modules[module]], path)
		}
	}
	return files
}

// fact returns the facts about the files of a module.
func (f moduleFiles) fact(node kind.ModuleNode) kind.ModuleFact {
	fact := kind.ModuleFact{Module: node.Name, Files: node.Files, LOC: &node.LOC}
	if f.byModule == nil {
		return fact
	}
	paths := f.byModule[node.Name]
	fact.Files = len(paths)
	if f.tested != nil {
		fact.TestedFiles = countWhere(paths, func(path string) bool { return f.tested[path] })
		fact.TestedShare = shareOf(fact.TestedFiles, fact.Files)
	}
	if f.authors != nil {
		fact.OneAuthorFiles = countWhere(paths, func(path string) bool { return f.authors[path].Authors == 1 })
		fact.OneAuthorShare = shareOf(fact.OneAuthorFiles, fact.Files)
	}
	return fact
}

func countWhere[T any](items []T, holds func(T) bool) *int {
	count := 0
	for _, item := range items {
		if holds(item) {
			count++
		}
	}
	return &count
}

// moduleWork holds the changes of the window.
type moduleWork struct {
	window       changes.Window
	known        map[string]bool     // the modules of the graph
	modulesOf    map[string][]string // change id -> modules of the graph it touched, sorted. Of every change
	merged       []kind.Change       // in the window
	mergedIDs    map[string]bool
	bugIssues    map[int]bool
	hasIssues    bool
	bugsMeasured bool
}

func readModuleWork(ctx context.Context, rc *thinker.Run, graph kind.DependencyGraph) (*moduleWork, error) {
	end, err := isotime.Parse(rc.Frame.Date)
	if err != nil {
		return nil, err
	}
	w := &moduleWork{
		window: changes.Window{Start: end.Add(-moduleWindow), End: end}, known: make(map[string]bool),
		modulesOf: make(map[string][]string), mergedIDs: make(map[string]bool), bugIssues: make(map[int]bool),
	}
	for _, module := range graph.Modules {
		w.known[module.Name] = true
	}
	all, err := rc.Inputs[kind.Change](ctx, "change")
	if err != nil {
		return nil, err
	}
	for _, n := range all {
		change := n.Payload
		w.modulesOf[change.ChangeID] = w.knownModules(change.Modules)
		w.bugsMeasured = w.bugsMeasured || hasBugLabel(change)
		inside, err := w.inside(change.MergedAt)
		if err != nil {
			return nil, err
		}
		if inside || slices.Contains(change.Commits, rc.Frame.Commit) {
			w.merged = append(w.merged, change)
			w.mergedIDs[change.ChangeID] = true
		}
	}
	issues, err := rc.Inputs[kind.GithubItem](ctx, "github.issue")
	if err != nil {
		return nil, err
	}
	w.hasIssues = len(issues) > 0
	w.bugsMeasured = w.bugsMeasured || w.hasIssues
	for _, issue := range issues {
		if reportsBug(issue.Payload) {
			w.bugIssues[issue.Payload.Number] = true
		}
	}
	return w, nil
}

func (w *moduleWork) inside(merged string) (bool, error) {
	if merged == "" {
		return false, nil
	}
	t, err := isotime.Parse(merged)
	return err == nil && w.window.Holds(t), err
}

func (w *moduleWork) knownModules(names []string) []string {
	known := slices.DeleteFunc(slices.Sorted(slices.Values(names)), func(name string) bool { return !w.known[name] })
	return slices.Compact(known)
}

func (w *moduleWork) isBugFix(change kind.Change) bool {
	return hasBugLabel(change) || slices.ContainsFunc(change.IssueNumbers, func(n int) bool { return w.bugIssues[n] })
}

// changeCounts are counts per module.
type changeCounts struct {
	changes, bugFixes map[string]int
}

func (w *moduleWork) countChanges() changeCounts {
	counts := changeCounts{changes: make(map[string]int), bugFixes: make(map[string]int)}
	for _, change := range w.merged {
		isFix := w.isBugFix(change)
		for _, module := range w.modulesOf[change.ChangeID] {
			counts.changes[module]++
			if isFix {
				counts.bugFixes[module]++
			}
		}
	}
	return counts
}

// reviewCounts are the review records of the window, and per module the pull requests of people and the thin ones.
type reviewCounts struct {
	records      int
	people, thin map[string]int
}

func (w *moduleWork) countReviews(reviews []thinker.Note[kind.ChangeReview]) (reviewCounts, error) {
	counts := reviewCounts{people: make(map[string]int), thin: make(map[string]int)}
	for _, n := range reviews {
		review := n.Payload
		if !w.mergedIDs[review.ChangeID] {
			inside, err := w.inside(review.MergedAt)
			if err != nil {
				return counts, err
			}
			if !inside {
				continue
			}
		}
		counts.records++
		if review.Bot {
			continue
		}
		touched, found := w.modulesOf[review.ChangeID]
		if !found {
			touched = w.knownModules(review.Modules)
		}
		for _, module := range touched {
			counts.people[module]++
			if review.Thin {
				counts.thin[module]++
			}
		}
	}
	return counts, nil
}

// cochange counts the pairs of modules that changed together. changed is the number of changes per module.
func (w *moduleWork) cochange(edges []kind.ModuleEdge, changed map[string]int) kind.ModuleCochange {
	type pair struct{ a, b string }
	depends := make(map[pair]bool)
	for _, edge := range edges {
		depends[pair{min(edge.Src, edge.Dst), max(edge.Src, edge.Dst)}] = true
	}
	out := kind.ModuleCochange{MinShared: minShared, MaxModules: maxCochangeModules}
	shared := make(map[pair]int)
	for _, change := range w.merged {
		touched := w.modulesOf[change.ChangeID]
		switch {
		case len(touched) > maxCochangeModules:
			out.SkippedWide++
			continue
		case len(touched) >= 2:
			out.Changes++
		}
		for i, a := range touched {
			for _, b := range touched[i+1:] {
				shared[pair{a, b}]++
			}
		}
	}
	strong := slices.Collect(maps.Keys(shared))
	strong = slices.DeleteFunc(strong, func(p pair) bool { return shared[p] < minShared })
	slices.SortFunc(strong, func(x, y pair) int {
		return cmp.Or(cmp.Compare(shared[y], shared[x]), cmp.Compare(x.a, y.a), cmp.Compare(x.b, y.b))
	})
	for _, p := range strong[:min(maxCochangePairs, len(strong))] {
		out.Pairs = append(out.Pairs, kind.ModuleCochangePair{
			A: p.a, B: p.b, Shared: shared[p], Depends: depends[p],
			Share: textutil.Round(float64(shared[p])/float64(min(changed[p.a], changed[p.b])), 3),
		})
	}
	return out
}
