package facts

import (
	"cmp"
	"fmt"
	"slices"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// moduleNames are ten modules. m1 to m7 have no files.
var moduleNames = []string{"alpha", "beta", "gamma", "m1", "m2", "m3", "m4", "m5", "m6", "m7"}

// giveSnapshot puts a dependency graph on head in which alpha uses beta, and maybe the test map and the ownership table.
func giveSnapshot(bench *thinkertest.Bench, tests, owners bool) {
	lines := map[string]int{"alpha": 2000, "beta": 500}
	graph := kind.DependencyGraph{ModuleEdges: []kind.ModuleEdge{{Src: "alpha", Dst: "beta", Weight: 1}}}
	for _, name := range moduleNames {
		graph.Modules = append(graph.Modules, kind.ModuleNode{Name: name, Group: "server", LOC: lines[name]})
	}
	bench.Give("head", note.Draft{
		Kind: "code.dependency_graph", Summary: "Graph at head", Subjects: aboutShop(), Payload: graph,
		Attachment: kind.FileGraph{
			// at1 is a test file the graph places in alpha: no production file, so no count of alpha
			Files:      []string{"a1", "a2", "a3", "a4", "b1", "b2", "g1", "README.md", "at1"},
			FileModule: []int{0, 0, 0, 0, 1, 1, 2, -1, 0},
			FileTest:   []int{0, 0, 0, 0, 0, 0, 0, 0, 1},
			Modules:    moduleNames,
		},
	})
	if tests { // a2 has an empty list: no reference
		bench.Give("head", note.Draft{
			Kind: "code.test_map", Summary: "Tests at head", Subjects: aboutShop(),
			Payload: kind.TestMap{Tests: 2, ReferencedFiles: 2, UnreferencedFiles: 5},
			Attachment: kind.TestReferences{
				FileTests: map[string][]string{"a1": {"t1"}, "a2": {}}, HTTPTests: map[string][]string{"b1": {"t2"}},
			},
		})
	}
	if owners {
		rows := make(map[string]kind.FileOwnership)
		for path, authors := range map[string]int{"a1": 1, "a2": 2, "a3": 1, "b1": 1} {
			rows[path] = kind.FileOwnership{Authors: authors, TopAuthor: "Ada", TopShare: 1}
		}
		bench.Give("head", note.Draft{
			Kind: "history.ownership", Summary: "Owners at head", Subjects: aboutShop(),
			Payload: kind.HistoryOwnership{Files: 4}, Attachment: kind.OwnershipTable{Files: rows},
		})
	}
}

func reviewNote(review kind.ChangeReview) note.Draft {
	number := fmt.Sprint(review.PRNumber)
	review.ChangeID = "pr:" + number
	review.Author = cmp.Or(review.Author, "ada-login")
	return note.Draft{
		Kind: "change.review", Summary: "Review " + number, Subjects: []note.Subject{note.About("pr", number)}, Payload: review,
		ValidFrom: review.MergedAt,
	}
}

func moduleChange(number int, merged string, change kind.Change) note.Draft {
	change.ChangeID, change.PRNumber, change.MergedAt, change.Authors = fmt.Sprintf("pr:%d", number), &number, merged, []string{"Ada"}
	if change.Commits == nil {
		change.Commits = []string{fmt.Sprintf("%040x", number)}
	}
	return mergedNote(change)
}

func headCommit(t *testing.T) string {
	t.Helper()
	frames := thinkertest.Frames(t, "shop")
	return frames[slices.IndexFunc(frames, func(f note.Frame) bool { return f.Label == "head" })].Commit
}

func TestModuleFactsCount(t *testing.T) {
	t.Parallel()
	inside, before, after := daysBefore(t, 10), daysBefore(t, 400), daysBefore(t, -1)
	both := []string{"alpha", "beta"}
	bench := newBench(t)
	giveSnapshot(bench, true, true)
	bench.Give("repo",
		moduleChange(1, inside, kind.Change{Modules: both, Labels: []string{"Bug"}}),
		moduleChange(2, inside, kind.Change{Modules: both, IssueNumbers: []int{50}}), // names a bug report
		moduleChange(3, inside, kind.Change{Modules: both, IssueNumbers: []int{51}}), // names an issue that is no bug report
		moduleChange(4, inside, kind.Change{Modules: both}),
		moduleChange(5, inside, kind.Change{Modules: both}),
		moduleChange(6, inside, kind.Change{Modules: both}),
		moduleChange(7, inside, kind.Change{Modules: []string{"alpha"}, Labels: []string{"BugFix"}}),
		moduleChange(8, inside, kind.Change{Modules: []string{"alpha", "beta", "gamma", "gone"}}), // gone is not in the graph
		moduleChange(9, before, kind.Change{Modules: []string{"alpha"}, Labels: []string{"bug"}}),
		moduleChange(10, inside, kind.Change{Modules: moduleNames}), // ten modules: a sweep, no pair
		// the merge of the snapshot commit, later than it: inside
		moduleChange(11, after, kind.Change{Modules: []string{"gamma"}, Commits: []string{headCommit(t)}}),
		moduleChange(12, after, kind.Change{Modules: []string{"gamma"}}), // after the snapshot
		reviewNote(kind.ChangeReview{PRNumber: 7, MergedAt: inside, Thin: true, Bot: true}),
		reviewNote(kind.ChangeReview{PRNumber: 9, MergedAt: before, Thin: true}),
		issueNote(kind.GithubItem{Number: 50, Labels: []string{"BUG"}, CreatedAt: daysBefore(t, 30)}),
		issueNote(kind.GithubItem{Number: 51, Labels: []string{"feature"}, CreatedAt: daysBefore(t, 30)}),
	)
	for number := 1; number <= 6; number++ {
		bench.Give("repo", reviewNote(kind.ChangeReview{PRNumber: number, MergedAt: inside, Thin: number <= 3}))
	}
	runAll(t, bench, moduleFacts{})
	got := only[kind.ModuleFacts](t, bench, "module.facts").Payload

	empty := func(name string) kind.ModuleFact { // no file and no line, and only the sweep touched it
		return kind.ModuleFact{
			Module: name, LOC: new(0), TestedFiles: new(0), OneAuthorFiles: new(0), Changes: 1, BugFixes: new(0),
		}
	}
	want := kind.ModuleFacts{
		Commit: headCommit(t), WindowFrom: daysBefore(t, 365), WindowTo: headDate, BugRule: moduleBugRule, BugsMeasured: true,
		Modules: []kind.ModuleFact{
			{
				Module: "alpha", Files: 4, LOC: new(2000), TestedFiles: new(1), TestedShare: new(0.25), OneAuthorFiles: new(2),
				OneAuthorShare: new(0.5), Changes: 9, BugFixes: new(3), BugFixesPerKLOC: new(1.5), ReviewPRs: 6, ThinPRs: 3, ThinShare: new(0.5),
			},
			{
				Module: "beta", Files: 2, LOC: new(500), TestedFiles: new(1), TestedShare: new(0.5), OneAuthorFiles: new(1),
				OneAuthorShare: new(0.5), Changes: 8, BugFixes: new(2), BugFixesPerKLOC: new(4.0), ReviewPRs: 6, ThinPRs: 3, ThinShare: new(0.5),
			},
			// no lines (no rate), fewer than five reviewed pull requests (no share), and the merge of the snapshot
			{
				Module: "gamma", Files: 1, LOC: new(0), TestedFiles: new(0), TestedShare: new(0.0), OneAuthorFiles: new(0),
				OneAuthorShare: new(0.0), Changes: 3, BugFixes: new(0),
			},
			empty("m1"), empty("m2"), empty("m3"), empty("m4"), empty("m5"), empty("m6"), empty("m7"),
		},
		Cochange: kind.ModuleCochange{
			MinShared: 5, MaxModules: 8, Changes: 7, SkippedWide: 1,
			Pairs: []kind.ModuleCochangePair{{A: "alpha", B: "beta", Shared: 7, Share: 0.875, Depends: true}},
		},
		Coverage: kind.ModuleFactsCoverage{TestMap: true, Ownership: true, ReviewRecords: 7, Issues: true},
	}
	if diff := gocmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}
	namesNobody(t, got, "Ada", "ada-login", "ben")
}

func TestModuleFactsWithoutAnInput(t *testing.T) {
	t.Parallel()
	inside := daysBefore(t, 10)
	bench := newBench(t)
	giveSnapshot(bench, false, false)
	bench.Give("repo",
		moduleChange(1, inside, kind.Change{Modules: []string{"alpha", "beta"}}),
		moduleChange(2, inside, kind.Change{Modules: []string{"alpha"}}))
	runAll(t, bench, moduleFacts{})
	got := only[kind.ModuleFacts](t, bench, "module.facts").Payload
	if diff := gocmp.Diff(kind.ModuleFact{Module: "alpha", Files: 4, LOC: new(2000), Changes: 2}, got.Modules[0]); diff != "" {
		t.Error(diff)
	}
	if got.BugsMeasured || got.Coverage != (kind.ModuleFactsCoverage{}) {
		t.Errorf("got bugs measured %v and %+v", got.BugsMeasured, got.Coverage)
	}
	if len(got.Cochange.Pairs) != 0 || got.Cochange.Changes != 1 {
		t.Errorf("got %+v", got.Cochange)
	}
}

// A label on any change measures bugs, also when the board has no issue and the change lies before the window.
func TestModuleFactsMeasureBugsByLabel(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	giveSnapshot(bench, true, true)
	bench.Give("repo",
		moduleChange(1, daysBefore(t, 400), kind.Change{Modules: []string{"beta"}, Labels: []string{"bug"}}),
		moduleChange(2, daysBefore(t, 10), kind.Change{Modules: []string{"alpha"}}))
	runAll(t, bench, moduleFacts{})
	got := only[kind.ModuleFacts](t, bench, "module.facts").Payload
	if fixes := got.Modules[0].BugFixes; !got.BugsMeasured || fixes == nil || *fixes != 0 {
		t.Errorf("got bugs measured %v and %v bug fixes of alpha, want true and 0", got.BugsMeasured, fixes)
	}
}
