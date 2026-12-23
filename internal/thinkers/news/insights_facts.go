package news

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
)

const (
	widestRows    = 6  // more rows than that are a table
	moduleChanges = 30 // the newest changes the page lists for one module: more than that is a search, not a list
)

// The warning signs of a merge, in the order the page lists them.
const (
	signLarge      = "large"
	signUnapproved = "unapproved"
	signHotspot    = "hotspot"
	signAIMarker   = "ai-marker"
)

var signOrder = []string{signLarge, signUnapproved, signHotspot, signAIMarker}

// insightsFacts counts the data of the charts on the page "Insights" that a view cannot count itself (docs/adr/0326). The
// export holds a part of the changes only, so this thinker sees every change and writes one note that the export carries
// whole. There is one note per key pair that ends at the newest snapshot, and its window is the one of news.facts.
//
// widest: the merged changes of the window that reach the most modules of the newest snapshot.
//   - A merge changed a module when the change names it and the module exists at the newest snapshot.
//   - A module imports a changed file when one of its production files does, by the dependency graph of the newest snapshot,
//     and the merge did not change the module itself.
//   - reach is the number of both. A merge that reaches no module gets no row.
//   - The warning signs are the four the briefing measures. A kind that could not be measured for this window is not listed.
//
// by_module: for every module the newest merged changes of the window that name it. A change that names several modules has
// one row. The page reads the number of all its changes from news.facts, which counts the same way. The rows are no sources
// of the note: a source is exported, and the export would grow by every listed change.
//
// areas: see areaChart.
//
// Privacy (docs/adr/0314, 0326): logins and names are read to count, and never written. The note holds shares, counts and
// booleans: no name, no login, no key and no hash of a person.
type insightsFacts struct{}

func (insightsFacts) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "insights.facts", Version: "1.1.0", Type: thinker.Deterministic, Level: 3, Stage: 5, Frame: note.PairFrame,
		Consumes: slices.Concat(thinker.Needs("change"), thinker.Optional(
			"github.pull_request", "git.commit", "change.ai_signal", "finding.ranked", "code.dependency_graph")),
		Produces: []string{"insights.facts"},
	}
}

func (insightsFacts) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	if !isNews(rc) {
		return false, nil
	}
	return map[string]any{"labels": []string{rc.Frame.LabelFrom, rc.Frame.LabelTo}}, nil
}

func (insightsFacts) Run(ctx context.Context, rc *thinker.Run) error {
	if !isNews(rc) {
		return nil
	}
	in, err := readInsights(ctx, rc)
	if err != nil {
		return err
	}
	widest, sources, err := in.widest(ctx)
	if err != nil {
		return err
	}
	areas, err := in.areas(ctx)
	if err != nil {
		return err
	}
	payload := kind.InsightsFacts{
		Compare: rc.Frame.LabelFrom,
		Window: kind.InsightsWindow{
			FromDay: isotime.WeekdayName(in.window.Start), ToDay: isotime.WeekdayName(in.window.End),
			EventsFrom: isotime.Format(in.window.Start), EventsTo: isotime.Format(in.window.End), Changes: len(in.merged),
		},
		Widest: widest, ByModule: in.byModule(moduleChanges), Areas: areas,
	}
	rows, areaRows := 0, 0
	if widest != nil {
		rows = len(widest.Rows)
	}
	if areas != nil {
		areaRows = len(areas.Rows)
	}
	summary := fmt.Sprintf("Chart data between %s and %s: %s, %s of the widest merges, %s with their months.", rc.Frame.LabelFrom,
		rc.Frame.LabelTo, count(len(in.merged), "merged change"), count(rows, "row"), count(areaRows, "area"))
	switch {
	case len(sources) > 0:
	case in.graph != nil:
		sources = []string{in.graph.ID}
	default:
		if sources, err = in.fallbackSource(rc); err != nil {
			return err
		}
	}
	_, err = rc.Emit(rc.Draft("insights.facts", summary, payload, aboutRepo(rc)), thinker.From(sources...))
	return err
}

// insights is one run: the inputs sorted once, then one method per chart.
type insights struct {
	*events

	rc      *thinker.Run
	pullOf  map[int]kind.GithubItem // by number
	hot     map[string]int          // hotspot files of the newest snapshot
	signals []thinker.Note[kind.AISignal]
	paths   *changes.Paths
	graph   *thinker.Note[kind.DependencyGraph] // of the newest snapshot, nil without one
	table   kind.FileGraph
}

func readInsights(ctx context.Context, rc *thinker.Run) (*insights, error) {
	e, err := readEvents(ctx, rc)
	if err != nil {
		return nil, err
	}
	in := &insights{events: e, rc: rc, pullOf: make(map[int]kind.GithubItem, len(e.pulls))}
	for _, pull := range e.pulls {
		in.pullOf[pull.Payload.Number] = pull.Payload
	}
	newest := pairEnds(rc.Frame)[1]
	ranked, err := rc.InputsIn[kind.FindingRanked](ctx, "finding.ranked", newest)
	if err != nil {
		return nil, err
	}
	in.hot = hotspotRanks(ranked)
	if in.signals, err = rc.Inputs[kind.AISignal](ctx, "change.ai_signal"); err != nil {
		return nil, err
	}
	graphs, err := rc.InputsIn[kind.DependencyGraph](ctx, "code.dependency_graph", newest)
	if err != nil || len(graphs) == 0 {
		return in, err
	}
	in.graph = &graphs[0]
	in.table, err = rc.Attachment[kind.FileGraph](in.graph.Note)
	return in, err
}

// pull returns the pull request of a change, nil when the board has none.
func (in *insights) pull(c kind.Change) *kind.GithubItem {
	if c.PRNumber == nil {
		return nil
	}
	if pull, found := in.pullOf[*c.PRNumber]; found {
		return &pull
	}
	return nil
}

func (in *insights) url(c kind.Change) string {
	if pull := in.pull(c); pull != nil {
		return pull.URL
	}
	return ""
}

func (in *insights) pathsOf(ctx context.Context, c kind.Change) ([]string, error) {
	if in.paths == nil {
		paths, err := changes.NewPaths(ctx, in.rc)
		if err != nil {
			return nil, err
		}
		in.paths = paths
	}
	return in.paths.Of(ctx, c)
}

// signReader says which warning signs a change carries.
type signReader struct {
	measured map[string]bool
	largeCut int
	marked   map[string]bool // the change_refs with a marker
}

func (in *insights) signs() signReader {
	s := signReader{marked: make(map[string]bool, len(in.signals))}
	var hasCut bool
	s.largeCut, hasCut = in.largeCut()
	for _, signal := range in.signals {
		s.marked[signal.Payload.ChangeRef] = true
	}
	judged := slices.ContainsFunc(in.pulls, func(n thinker.Note[kind.GithubItem]) bool {
		return n.Payload.Approved != nil && textOf(n.Payload.MergedAt) != ""
	})
	s.measured = map[string]bool{
		signLarge: hasCut, signUnapproved: judged, signHotspot: len(in.hot) > 0, signAIMarker: len(in.signals) > 0,
	}
	return s
}

func inSignOrder(signs map[string]bool) []string {
	return slices.DeleteFunc(slices.Clone(signOrder), func(sign string) bool { return !signs[sign] })
}

func (in *insights) signsOf(ctx context.Context, s signReader, c kind.Change) ([]string, error) {
	paths, err := in.pathsOf(ctx, c)
	if err != nil {
		return nil, err
	}
	pull := in.pull(c)
	return inSignOrder(map[string]bool{
		signLarge:      s.measured[signLarge] && c.Files >= s.largeCut,
		signUnapproved: pull != nil && pull.Approved != nil && !*pull.Approved,
		signHotspot:    slices.ContainsFunc(paths, func(path string) bool { _, hot := in.hot[path]; return hot }),
		signAIMarker: s.marked[c.ChangeID] ||
			slices.ContainsFunc(c.Commits, func(sha string) bool { return s.marked["commit:"+sha[:min(len(sha), 12)]] }),
	}), nil
}

// reachedModules are the modules a merged change reaches.
type reachedModules struct {
	change        change
	changed, uses []string
}

func (r reachedModules) reach() int { return len(r.changed) + len(r.uses) }

// widest returns the rows of the chart and the ids of the notes they rest on. It is nil without the dependency graph of the
// newest snapshot: then there are no modules to draw.
func (in *insights) widest(ctx context.Context) (*kind.WidestMerges, []string, error) {
	if in.graph == nil || in.graph.Attachment == "" {
		return nil, nil, nil
	}
	chart := &kind.WidestMerges{Modules: groupedModules(in.graph.Payload.Modules)}
	reached, err := in.reached(ctx)
	if err != nil {
		return nil, nil, err
	}
	slices.SortFunc(reached, func(a, b reachedModules) int {
		return cmp.Or(cmp.Compare(b.reach(), a.reach()), cmp.Compare(b.change.Payload.Files, a.change.Payload.Files),
			cmp.Compare(a.change.Payload.ChangeID, b.change.Payload.ChangeID))
	})
	wide := reached
	if none := slices.IndexFunc(reached, func(r reachedModules) bool { return r.reach() == 0 }); none >= 0 {
		wide = reached[:none]
	}
	shown, rest := wide[:min(widestRows, len(wide))], wide[min(widestRows, len(wide)):]
	signs := in.signs()
	chart.SignKinds = inSignOrder(signs.measured)
	sources := []string{in.graph.ID}
	for _, r := range shown {
		p := r.change.Payload
		carried, err := in.signsOf(ctx, signs, p)
		if err != nil {
			return nil, nil, err
		}
		chart.Rows = append(chart.Rows, kind.WideMerge{
			Ref: p.ChangeID, Title: p.Title, URL: in.url(p), Files: p.Files, Changed: r.changed, Uses: r.uses, Reach: r.reach(), Signs: carried,
		})
		sources = append(sources, r.change.ID)
	}
	chart.Rest = kind.OtherMerges{Merges: len(reached) - len(shown), Reaching: len(rest), NoModule: len(reached) - len(wide)}
	if len(rest) > 0 {
		chart.Rest.ReachMin, chart.Rest.ReachMax = new(rest[len(rest)-1].reach()), new(rest[0].reach())
	}
	return chart, sources, nil
}

// groupedModules returns the modules group by group, in the order of the first module of each group, then by name.
func groupedModules(nodes []kind.ModuleNode) []kind.GroupedModule {
	var groups []string
	modules := make([]kind.GroupedModule, len(nodes))
	for i, node := range nodes {
		modules[i] = kind.GroupedModule{Name: node.Name, Group: node.Group}
		if !slices.Contains(groups, node.Group) {
			groups = append(groups, node.Group)
		}
	}
	slices.SortFunc(modules, func(a, b kind.GroupedModule) int {
		return cmp.Or(cmp.Compare(slices.Index(groups, a.Group), slices.Index(groups, b.Group)), cmp.Compare(a.Name, b.Name))
	})
	return modules
}

// reached returns the modules each merged change of the window reaches.
func (in *insights) reached(ctx context.Context) ([]reachedModules, error) {
	known := make(map[string]bool)
	for _, node := range in.graph.Payload.Modules {
		known[node.Name] = true
	}
	importers := make(map[string][]string) // path -> the modules with a production file that imports it
	for _, edge := range in.table.Edges {
		owner := in.table.FileModule[edge.Src()]
		if owner < 0 {
			continue
		}
		path, module := in.table.Files[edge.Dst()], in.table.Modules[owner]
		if !slices.Contains(importers[path], module) {
			importers[path] = append(importers[path], module)
		}
	}
	reached := make([]reachedModules, len(in.merged))
	for i, n := range in.merged {
		changed := slices.DeleteFunc(sortedSet(n.Payload.Modules), func(module string) bool { return !known[module] })
		paths, err := in.pathsOf(ctx, n.Payload)
		if err != nil {
			return nil, err
		}
		var uses []string
		for _, path := range paths {
			uses = append(uses, importers[path]...)
		}
		uses = slices.DeleteFunc(sortedSet(uses), func(module string) bool { return slices.Contains(changed, module) })
		reached[i] = reachedModules{change: n, changed: changed, uses: uses}
	}
	return reached, nil
}

func sortedSet(names []string) []string {
	return slices.Compact(slices.Sorted(slices.Values(names)))
}

// byModule returns the merged changes of the window a reader can list for one module: for every module the newest ones that
// name it, each change once, the newest first.
func (in *insights) byModule(perModule int) kind.ChangesByModule {
	list := kind.ChangesByModule{PerModule: perModule}
	seen := make(map[string]int) // module -> the newer changes that name it
	for _, n := range slices.Backward(in.merged) {
		p := n.Payload
		modules := sortedSet(p.Modules)
		if slices.ContainsFunc(modules, func(module string) bool { return seen[module] < perModule }) {
			list.Rows = append(list.Rows, kind.MergedChange{
				Ref: p.ChangeID, Title: p.Title, URL: in.url(p), Day: isotime.Day(n.Time), Modules: modules,
			})
		}
		for _, module := range modules {
			seen[module]++
		}
	}
	return list
}
