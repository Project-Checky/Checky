package news

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

const (
	orderFile   = java + "/orders/Order.java"
	cartFile    = java + "/orders/Cart.java"
	invoiceFile = java + "/billing/Invoice.java"
	labelFile   = java + "/shipping/Label.java"
)

// place is a file with its module, "" for none.
type place struct{ path, module string }

// giveGraph puts a dependency graph on head. edges are pairs of paths, the importing file first.
func giveGraph(bench *thinkertest.Bench, modules []kind.GroupedModule, files []place, edges ...[2]string) {
	graph := kind.DependencyGraph{}
	table := kind.FileGraph{}
	for _, m := range modules {
		graph.Modules = append(graph.Modules, kind.ModuleNode{Name: m.Name, Group: m.Group, Files: 1, LOC: 10})
		table.Modules = append(table.Modules, m.Name)
	}
	for _, f := range files {
		table.Files = append(table.Files, f.path)
		table.FileModule = append(table.FileModule, slices.Index(table.Modules, f.module))
	}
	for _, e := range edges {
		table.Edges = append(table.Edges, kind.FileEdge{slices.Index(table.Files, e[0]), slices.Index(table.Files, e[1]), 1, 0})
	}
	bench.Give("head", note.Draft{
		Kind: "code.dependency_graph", Summary: "Graph at head", Subjects: aboutShop(), Payload: graph, Attachment: table,
	})
}

var importModules = []kind.GroupedModule{{Name: "billing", Group: "server"}, {Name: "orders", Group: "server"}, {Name: "shipping", Group: "server"}, {Name: "web-cart", Group: "web"}}

// giveImports: the invoice and the label import the order, the cart imports the order inside its module.
func giveImports(bench *thinkertest.Bench) {
	giveGraph(bench, importModules, []place{
		{orderFile, "orders"}, {cartFile, "orders"}, {invoiceFile, "billing"}, {labelFile, "shipping"}, {hotFile, "orders"},
		{"web/cart.ts", "web-cart"}, {"README.md", ""},
	}, [2]string{invoiceFile, orderFile}, [2]string{labelFile, orderFile}, [2]string{cartFile, orderFile}, [2]string{"web/cart.ts", cartFile})
}

func insightsOf(t *testing.T, bench *thinkertest.Bench, thinkers ...thinker.Thinker) kind.InsightsFacts {
	t.Helper()
	runAll(t, bench, append(thinkers, insightsFacts{})...)
	return only[kind.InsightsFacts](t, bench, "insights.facts").Payload
}

func refsOf(rows []kind.WideMerge) []string {
	refs := make([]string, len(rows))
	for i, row := range rows {
		refs[i] = row.Ref
	}
	return refs
}

func TestReach(t *testing.T) {
	t.Parallel()
	inside := daysBefore(t, headDate, 3)
	bench := newBench(t)
	giveImports(bench)
	giveMerges(bench,
		merge{number: 901, at: inside, files: 2, paths: []string{orderFile, "README.md"}},
		merge{number: 902, at: inside, files: 1, paths: []string{cartFile}},
		// a module that is gone at the newest snapshot is no cell, and the change is no importer of itself
		merge{number: 903, at: inside, files: 5, modules: []string{"billing", "orders", "gone"}, paths: []string{orderFile, invoiceFile}},
		merge{number: 904, at: inside, files: 1, modules: []string{}, paths: []string{"README.md"}}, // changed no module
		merge{number: 905, at: daysBefore(t, t0Date, 5), files: 9, modules: []string{"billing", "orders", "shipping"}, paths: []string{orderFile}})
	givePulls(bench, pull(901, inside, inside))
	p := insightsOf(t, bench)
	want := &kind.WidestMerges{
		Modules: importModules, SignKinds: []string{},
		Rows: []kind.WideMerge{
			{Ref: "pr:903", Title: "Change 903", Files: 5, Changed: []string{"billing", "orders"}, Uses: []string{"shipping"}, Reach: 3},
			{
				Ref: "pr:901", Title: "Change 901", URL: "https://github.com/example/shop/pull/901", Files: 2, Changed: []string{"orders"},
				Uses: []string{"billing", "shipping"}, Reach: 3,
			},
			{Ref: "pr:902", Title: "Change 902", Files: 1, Changed: []string{"orders"}, Uses: []string{"web-cart"}, Reach: 2},
		},
		Rest: kind.OtherMerges{Merges: 1, NoModule: 1},
	}
	for i := range want.Rows {
		want.Rows[i].Signs = []string{}
	}
	if diff := gocmp.Diff(want, p.Widest); diff != "" {
		t.Error(diff)
	}
	if p.Window.Changes != 4 || p.Compare != "t0" {
		t.Errorf("got %d changes against %s, want 4 against t0", p.Window.Changes, p.Compare)
	}
}

func TestTheChartHasSixRows(t *testing.T) {
	t.Parallel()
	inside := daysBefore(t, headDate, 3)
	bench := newBench(t)
	giveImports(bench)
	for i := range 2 {
		giveMerges(bench, merge{number: 920 + i, at: inside, modules: []string{"billing"}, paths: []string{invoiceFile}})
	}
	giveMerges(bench, merge{number: 930, at: inside, modules: []string{}, paths: []string{"README.md"}})
	for i := range 7 {
		giveMerges(bench, merge{number: 910 + i, at: inside, files: 10 - i, modules: []string{"billing", "orders"}, paths: []string{invoiceFile}})
	}
	widest := insightsOf(t, bench).Widest
	// the same reach: the change with more file paths first
	same(t, "rows", refsOf(widest.Rows), []string{"pr:910", "pr:911", "pr:912", "pr:913", "pr:914", "pr:915"})
	if diff := gocmp.Diff(kind.OtherMerges{Merges: 4, Reaching: 3, ReachMin: new(1), ReachMax: new(2), NoModule: 1}, widest.Rest); diff != "" {
		t.Error(diff)
	}
}

func TestWarningSigns(t *testing.T) {
	t.Parallel()
	inside := daysBefore(t, headDate, 3)
	signsIn := func(widest *kind.WidestMerges) map[string][]string {
		signs := make(map[string][]string)
		for _, row := range widest.Rows {
			signs[row.Ref] = row.Signs
		}
		return signs
	}
	t.Run("the four the briefing measures", func(t *testing.T) {
		t.Parallel()
		bench := newBench(t)
		giveImports(bench)
		for i := range 30 {
			giveMerges(bench, merge{number: 600 + i, at: daysBefore(t, headDate, 5+i)})
		}
		giveMerges(bench,
			merge{number: 940, at: inside, files: 400, modules: []string{"billing", "orders"}, paths: []string{hotFile, invoiceFile}},
			merge{number: 941, at: inside, files: 4, modules: []string{"billing", "orders", "shipping"}, paths: []string{labelFile}})
		givePulls(bench, judged(pull(940, inside, inside), false), judged(pull(941, inside, inside), true))
		giveMarker(bench, 941, "claude", inside)
		widest := insightsOf(t, bench, ranking("test.findings", map[string][]finding{
			"head": {{kind.DetectorHotspot, "OrderService", hotFile, 1}},
		})).Widest
		same(t, "kinds", widest.SignKinds, []string{"large", "unapproved", "hotspot", "ai-marker"})
		signs := signsIn(widest)
		same(t, "940", signs["pr:940"], []string{"large", "unapproved", "hotspot"})
		same(t, "941", signs["pr:941"], []string{"ai-marker"})
		same(t, "600", signs["pr:600"], []string{})
	})
	t.Run("a kind that is not measured is not listed", func(t *testing.T) {
		t.Parallel()
		// fewer than 30 changes in 90 days, no approval fetched, no ranked hotspot, no marker on the board
		bench := newBench(t)
		giveImports(bench)
		giveMerges(bench, merge{number: 950, at: inside, files: 900, paths: []string{orderFile}})
		givePulls(bench, pull(950, inside, inside))
		widest := insightsOf(t, bench).Widest
		if signs := signsIn(widest)["pr:950"]; len(widest.SignKinds) != 0 || signs == nil || len(signs) != 0 {
			t.Errorf("got the kinds %v and the signs %v", widest.SignKinds, signs)
		}
	})
}

func TestTheWindowIsTheOneOfTheNews(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveImports(bench)
	giveMerges(bench,
		merge{number: 960, at: t0Date, sha: thinkertest.Frames(t, "shop")[2].Commit, paths: []string{orderFile}},
		merge{number: 961, at: daysBefore(t, t0Date, -1), paths: []string{orderFile}},
		merge{number: 962, at: daysBefore(t, headDate, -1), paths: []string{orderFile}},
		merge{number: 963, at: headDate, sha: git(t, bench.Repo, "rev-parse", "main"), paths: []string{orderFile}})
	runAll(t, bench, newsFacts{}, insightsFacts{})
	news, mine := only[kind.NewsFacts](t, bench, "news.facts"), only[kind.InsightsFacts](t, bench, "insights.facts")
	w := news.Payload.Window
	want := kind.InsightsWindow{FromDay: w.FromDay, ToDay: w.ToDay, EventsFrom: w.EventsFrom, EventsTo: w.EventsTo, Changes: 2}
	if mine.Frame != news.Frame || w.Changes != 2 || mine.Payload.Window != want {
		t.Errorf("got %+v, want %+v", mine.Payload.Window, want)
	}
	same(t, "rows", slices.Sorted(slices.Values(refsOf(mine.Payload.Widest.Rows))), []string{"pr:961", "pr:963"})
	var kinds []string
	for _, source := range related(t, bench, mine.ID, note.DerivedFrom) {
		kinds = append(kinds, source.Kind)
	}
	same(t, "sources", sortedSet(kinds), []string{"change", "code.dependency_graph"})
}

func TestInsightsWithoutTheGraph(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveMerges(bench, merge{number: 970, at: daysBefore(t, headDate, 3), paths: []string{orderFile}})
	if p := insightsOf(t, bench); p.Widest != nil || p.Areas != nil || p.Window.Changes != 1 {
		t.Errorf("got %+v", p)
	}
}

func TestInsightsNameNobody(t *testing.T) {
	t.Parallel()
	inside := daysBefore(t, headDate, 3)
	bench := newBench(t)
	giveImports(bench)
	giveMerges(bench, merge{number: 980, at: inside, paths: []string{orderFile}, authors: []string{"Ada"}})
	givePulls(bench, by(judged(pull(980, inside, inside), false), "grace-hopper"))
	p := insightsOf(t, bench)
	same(t, "signs", p.Widest.Rows[0].Signs, []string{"unapproved"})
	namesNobody(t, p, "grace", "hopper", "ada", "author", "login")
}

// listed returns the rows the page lists for a module: the first rows that name it.
func listed(list kind.ChangesByModule, module string) []string {
	var refs []string
	for _, row := range list.Rows {
		if slices.Contains(row.Modules, module) && len(refs) < list.PerModule {
			refs = append(refs, row.Ref)
		}
	}
	return refs
}

func TestAModuleListsItsNewestChanges(t *testing.T) {
	t.Parallel()
	in := &insights{events: &events{}, pullOf: map[int]kind.GithubItem{701: pull(701, headDate, headDate)}}
	for i, modules := range [][]string{ // the oldest first
		{"orders"},
		// the third newest of orders, and the second newest of billing: it has a row for billing
		{"orders", "billing"}, {"orders"}, {"billing", "orders"}, {}, {"orders"},
	} {
		number := 706 - i
		in.merged = append(in.merged, change{Time: at(t, daysBefore(t, headDate, 6-i)), Note: thinker.Note[kind.Change]{Payload: kind.Change{
			ChangeID: fmt.Sprintf("pr:%d", number), Title: fmt.Sprintf("Change %d", number), PRNumber: &number, Modules: modules,
		}}})
	}
	list := in.byModule(2)
	if diff := gocmp.Diff(kind.ChangesByModule{PerModule: 2, Rows: []kind.MergedChange{
		{Ref: "pr:701", Title: "Change 701", URL: "https://github.com/example/shop/pull/701", Day: "2026-10-04", Modules: []string{"orders"}},
		{Ref: "pr:703", Title: "Change 703", Day: "2026-10-02", Modules: []string{"billing", "orders"}},
		{Ref: "pr:705", Title: "Change 705", Day: "2026-09-30", Modules: []string{"billing", "orders"}},
	}}, list); diff != "" {
		t.Error(diff)
	}
	same(t, "orders", listed(list, "orders"), []string{"pr:701", "pr:703"})
	same(t, "billing", listed(list, "billing"), []string{"pr:703", "pr:705"})
	same(t, "a module nobody changed", listed(list, "shipping"), nil)
}

func TestTheListOfAModuleHasAsManyChangesAsTheNewsCount(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveImports(bench)
	giveMerges(bench,
		merge{number: 711, at: daysBefore(t, headDate, 1), modules: []string{"orders", "billing"}, paths: []string{orderFile, invoiceFile}},
		merge{number: 712, at: daysBefore(t, headDate, 2), paths: []string{cartFile}},
		merge{number: 713, at: daysBefore(t, headDate, 3), modules: []string{"shipping"}, paths: []string{labelFile}},
		merge{number: 714, at: headDate, sha: git(t, bench.Repo, "rev-parse", "main"), paths: []string{orderFile}},
		merge{number: 715, at: t0Date, sha: thinkertest.Frames(t, "shop")[2].Commit, paths: []string{orderFile}})
	giveLOC(bench, map[string]float64{"billing": 5, "orders": 7, "shipping": 3, "web-cart": 2})
	runAll(t, bench, newsFacts{}, insightsFacts{})
	mine := only[kind.InsightsFacts](t, bench, "insights.facts")
	want := map[string]int{"billing": 1, "orders": 3, "shipping": 1, "web-cart": 0}
	for _, landed := range only[kind.NewsFacts](t, bench, "news.facts").Payload.Landed {
		if got := len(listed(mine.Payload.ByModule, landed.Module)); landed.Changes != want[landed.Module] || got != want[landed.Module] {
			t.Errorf("%s: the news count %d and the list has %d, want %d", landed.Module, landed.Changes, got, want[landed.Module])
		}
	}
	// the rows are no sources: the export would hold every listed change
	if sources := related(t, bench, mine.ID, note.DerivedFrom); len(sources) > 1+widestRows {
		t.Errorf("got %d sources", len(sources))
	}
}

const (
	ada = "adalove"
	ben = "benedikt"
	cy  = "cyrille"
)

// giveAreas puts a graph on head in which the server and the web part of orders are one area.
func giveAreas(bench *thinkertest.Bench) {
	giveGraph(bench, []kind.GroupedModule{
		{Name: "billing", Group: "server"}, {Name: "orders", Group: "server"}, {Name: "shipping", Group: "server"}, {Name: "web-orders", Group: "web"},
	}, []place{
		{orderFile, "orders"}, {cartFile, "orders"}, {invoiceFile, "billing"}, {labelFile, "shipping"}, {"web/orders.ts", "web-orders"},
		{"web/list.ts", "web-orders"}, {"README.md", ""},
	})
}

// givePeople puts merged pull requests of one author on one day on the board, numbered from start.
func givePeople(bench *thinkertest.Bench, start int, date, author string, times int, modules ...string) {
	date += "T10:00:00Z"
	for number := start; number < start+times; number++ {
		giveMerges(bench, merge{number: number, at: date, modules: modules})
		p := by(pull(number, date, date), author)
		if author == "renovate" {
			p.AuthorType = kind.AuthorBot
		}
		givePulls(bench, p)
	}
}

func giveHistory(bench *thinkertest.Bench) {
	giveAreas(bench)
	givePeople(bench, 100, "2026-06-10", ben, 3, "orders")
	givePeople(bench, 110, "2026-06-11", cy, 1, "orders")
	givePeople(bench, 120, "2026-08-10", ben, 2, "orders")
	givePeople(bench, 130, "2026-09-10", ada, 3, "orders")
	givePeople(bench, 140, "2026-09-11", ben, 1, "orders")
	givePeople(bench, 150, "2026-09-12", ada, 1, "web-orders") // the web part counts for the same area
	givePeople(bench, 160, "2026-09-13", "renovate", 4, "orders")
	givePeople(bench, 170, "2026-09-14", cy, 3, "billing", "gone")
	givePeople(bench, 180, "2026-11-01", ben, 5, "orders") // after the newest commit: it counts with the next commit
	giveMerges(bench, merge{
		number: 190, at: "2026-09-12T10:00:00Z", modules: []string{"billing"}, authors: []string{"Dora Explorer", "Somebody Else"}, direct: true,
	})
}

func TestAreas(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveHistory(bench)
	none := kind.AreaCell{}
	want := &kind.AreaChart{
		Months: []string{"2026-06", "2026-07", "2026-08", "2026-09", "2026-10"}, RecentFrom: "2026-07", MinMonthMerges: 3, BusyMerges: 20,
		// the busiest area first; shipping has no merge and no row
		Rows: []kind.AreaRow{
			// June: one person made 3 of 4 merges, and is not the top author of the recent months. August has two merges, too few for
			// a share. September: 4 of 5 merges, by the top author of the months since July.
			{Area: "orders", Merges: 11, Cells: []kind.AreaCell{
				{Merges: 4, Share: new(0.75)}, none, {Merges: 2}, {Merges: 5, Share: new(0.8), Same: true}, none,
			}},
			// a change without a pull request counts for its first author
			{Area: "billing", Merges: 4, Cells: []kind.AreaCell{none, none, none, {Merges: 4, Share: new(0.75), Same: true}, none}},
		},
		// no area has 20 merges since July, and the repository has no CODEOWNERS file
	}
	if diff := gocmp.Diff(want, insightsOf(t, bench).Areas); diff != "" {
		t.Error(diff)
	}
}

func TestSameTop(t *testing.T) {
	t.Parallel()
	september := func(merges map[string]map[person]int) *areaChart {
		chart := &areaChart{months: []string{"2026-08", "2026-09"}, busy: 4, merges: make(map[string]map[string]map[person]int)}
		for area, counted := range merges {
			chart.merges[area] = map[string]map[person]int{"2026-09": counted}
		}
		return chart
	}
	for _, tt := range []struct {
		name  string
		chart *areaChart
		want  *kind.AreaShare
	}{
		{"one person leads two of three busy areas", september(map[string]map[person]int{
			"orders": {ada: 4, ben: 3}, "shipping": {ada: 5, ben: 2}, "billing": {cy: 3, ben: 1}, "small": {ada: 3},
		}), &kind.AreaShare{Areas: 2, Of: 3}},
		{"a tie has no top author", september(map[string]map[person]int{"orders": {ada: 2, ben: 2, cy: 1}}), &kind.AreaShare{Of: 1}},
		{"no busy area", september(map[string]map[person]int{"orders": {ada: 3}}), nil},
	} {
		if diff := gocmp.Diff(tt.want, tt.chart.sameTop()); diff != "" {
			t.Errorf("%s:\n%s", tt.name, diff)
		}
	}
	tied := september(map[string]map[person]int{"orders": {ada: 2, ben: 2}}).draw([]string{"orders"}, nil)
	if diff := gocmp.Diff([]kind.AreaCell{{}, {Merges: 4, Share: new(0.5)}}, tied.Rows[0].Cells); diff != "" {
		t.Errorf("a tie has a dot:\n%s", diff)
	}
}

func TestCodeownersOfAreas(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	commitFiles(t, bench.Repo, map[string]string{".github/CODEOWNERS": fmt.Sprintf(
		"* @AdaLove\n/%s/billing/ @example/billing-team\n/%s/shipping/ @adalove @benedikt\n", java, java)})
	giveHistory(bench)
	givePeople(bench, 400, "2026-09-20", ben, 3, "shipping")
	runAll(t, bench, insightsFacts{})
	n := only[kind.InsightsFacts](t, bench, "insights.facts")
	areas := n.Payload.Areas
	owners := make(map[string]string)
	for _, row := range areas.Rows {
		owners[row.Area] = textOf(row.Owner)
	}
	if diff := gocmp.Diff(map[string]string{"orders": "one person", "billing": "team", "shipping": "team"}, owners); diff != "" {
		t.Error(diff)
	}
	// orders: the one owner is its top author. shipping names its top author too, but beside a second owner
	if want := (kind.AreaShare{Areas: 1, Of: 3}); areas.OwnerIsTop == nil || *areas.OwnerIsTop != want {
		t.Errorf("got %+v, want %+v", areas.OwnerIsTop, want)
	}
	namesNobody(t, n.Export(), ada, ben, cy, "dora", "explorer", "somebody", "renovate", "billing-team", "login", "author_key")
}

func TestNoAreasOfFewerThanThreePeople(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveAreas(bench)
	givePeople(bench, 500, "2026-09-10", ada, 4, "orders")
	givePeople(bench, 510, "2026-09-11", ben, 4, "orders")
	if p := insightsOf(t, bench); p.Areas != nil || p.Widest == nil {
		t.Errorf("got the areas %+v and the widest merges %v", p.Areas, p.Widest)
	}
}

func TestOwnerRules(t *testing.T) {
	t.Parallel()
	const text = "# comment\n* @all\n*.md @docs  # trailing\n/src/app/ @app\ndocs/* @flat\nsrc/**/gen @gen\n/build\n"
	for _, tt := range []struct{ text, path, want string }{
		{text, "lib/a.py", "@all"}, {text, "deep/in/README.md", "@docs"}, {text, "src/app/x/y.ts", "@app"},
		{text, "other/src/app/y.ts", "@all"}, {text, "docs/a.txt", "@flat"}, {text, "docs/sub/a.txt", "@all"},
		{text, "src/a/b/gen/x.ts", "@gen"},
		{text, "build/out.js", ""}, // a rule without owners takes the owners away
		{"/docs/ @docs\n", "a.py", ""}, {"file?.(go) @a @b\n", "x/file1.(go)", "@a @b"},
	} {
		rules, err := readOwnerRules(tt.text)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(ownersOf(tt.path, rules), " "); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.path, got, tt.want)
		}
	}
}
