package code

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/syntax"
)

const (
	firstDay, secondDay, thirdDay = "2026-10-10", "2026-10-17", "2026-10-24"

	taxTest = testRoot + "/billing/TaxCalculatorTest.java"
	moved   = testRoot + "/billing/tax/TaxCalculatorTest.java"
)

// javaClass writes a class of the shop.
func javaClass(module, name string, imports []string, body, annotations string) string {
	lines := []string{"package com.example.shop." + module + ";", ""}
	for _, name := range imports {
		lines = append(lines, "import "+name+";")
	}
	lines = append(lines, "", annotations+"public class "+name+" {", strings.TrimRight(body, " \n"), "}", "")
	return strings.Join(lines, "\n")
}

// switched is the shop with four more commits. The first switches off a test in a file that exists, in a spec and in a
// new file. The second adds a base class with a marker. The third only rewrites a marker and switches off one more test.
// The last moves a file.
type switched struct {
	repo          *config.Repo
	first, second string // the first and the third commit
}

func switchedShop(t *testing.T) switched {
	t.Helper()
	const (
		places   = "    @Test\n    void places() {\n        new OrderService().place(\"a\");\n    }\n\n"
		cancel   = "        new OrderService().place(\"b\");\n"
		test     = "org.junit.jupiter.api.Test"
		disabled = "org.junit.jupiter.api.Disabled"
		service  = "com.example.shop.orders.service.OrderService"
	)
	repo := shop(t)
	spec, err := os.ReadFile(filepath.Join(repo.Path, componentTest))
	if err != nil {
		t.Fatal(err)
	}
	s := switched{repo: repo}
	s.first = commit(t, repo.Path, firstDay, map[string]string{
		orderTest: javaClass("orders", "OrderServiceTest", []string{service, test, "org.junit.Ignore"},
			places+"    @Ignore\n    @Test\n    void cancels() {\n"+cancel+"    }", ""),
		taxTest: javaClass("billing", "TaxCalculatorTest", []string{disabled, test},
			"    @Test\n    void rounds() {\n    }\n\n    @Test\n    void adds() {\n    }", "@Disabled\n"),
		componentTest: strings.ReplaceAll(string(spec), "});\n",
			"  // flaky on CI\n  it.skip('saves', () => expect(OrderComponent).toBeTruthy());\n});\n"),
	})
	// a base class that is kept from running by itself: its subclass runs the test, so nothing is switched off
	commit(t, repo.Path, firstDay, map[string]string{
		testRoot + "/inventory/StockContractTest.java": javaClass("inventory", "StockContractTest", []string{disabled, test},
			"    @Test\n    void reserves() {\n    }", "@Disabled\n"),
		testRoot + "/inventory/FastStockTest.java": "package com.example.shop.inventory;\n\nclass FastStockTest extends StockContractTest {\n}\n",
	})
	s.second = commit(t, repo.Path, secondDay, map[string]string{
		orderTest: javaClass("orders", "OrderServiceTest", []string{service, test, disabled},
			places+"    @Test\n    @Disabled(\"waits for the cancel endpoint, see #21\")\n    void cancels() {\n"+cancel+"    }\n\n"+
				"    @Disabled\n    @Test\n    void refunds() {\n"+cancel+"    }", ""),
	})
	tax, err := os.ReadFile(filepath.Join(repo.Path, taxTest))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(repo.Path, taxTest)); err != nil {
		t.Fatal(err)
	}
	commit(t, repo.Path, thirdDay, map[string]string{moved: string(tax)})
	repo.Snapshots = slices.Insert(repo.Snapshots, 1, config.Snapshot{Label: "first", Commit: s.first})
	return s
}

// withTestModules puts the test files into the module they test, as in the analysed repositories.
func withTestModules(t *testing.T, repo *config.Repo) {
	t.Helper()
	layout := repo.Layout.ModuleMap()
	layout.Patterns = append(slices.Clone(layout.Patterns), kind.ModulePattern{Pattern: testRoot + "/{module}/**", Name: "{module}", Group: "server"})
	var err error
	if repo.Layout, err = config.NewLayout(layout); err != nil {
		t.Fatal(err)
	}
}

func disabledTests(t *testing.T, f kind.FindingCandidate) (kind.DisabledTestsMeasures, []kind.DisabledTest) {
	t.Helper()
	measures, err := kind.DecodeObject[kind.DisabledTestsMeasures](f.Measures)
	if err != nil {
		t.Fatal(err)
	}
	details, err := kind.DecodeObject[kind.DisabledTestsDetails](f.Details)
	if err != nil {
		t.Fatal(err)
	}
	return measures, details.Tests
}

func TestDetectorDisabledWritesOneFindingPerModule(t *testing.T) {
	t.Parallel()
	s := switchedShop(t)
	withTestModules(t, s.repo)
	r := play(t, s.repo, detectorDisabled{})
	check(t, "findings at t0", len(r.findings("t0")), 0)
	head := r.findings("head")
	check(t, "findings at head", slices.Sorted(maps.Keys(head)),
		[]string{"disabled_tests:billing", "disabled_tests:client-orders", "disabled_tests:orders"})

	t.Run("orders", func(t *testing.T) {
		n := head["disabled_tests:orders"]
		check(t, "subjects", n.Subjects, []note.Subject{note.About("module", "orders"), note.About("file", orderTest)})
		check(t, "category", n.Payload.Category, "testing")
		// the later commit turned @Ignore into @Disabled on another line: the test is off since the first
		title := "2 tests switched off in orders, the oldest since " + firstDay
		check(t, "title", n.Payload.Title, title)
		check(t, "summary", n.Summary, title+". They are in 1 test file. 1 of them has no text next to the marker.")
		measures, tests := disabledTests(t, n.Payload)
		check(t, "measures", measures, kind.DisabledTestsMeasures{
			Tests: 2, Markers: 2, TestFiles: 1, WithoutText: 1, OldestSince: firstDay + "T10:00:00Z",
		})
		// the code shown starts at the marker and ends at the line that names the test
		check(t, "locations", n.Payload.Locations, []kind.Location{
			{Path: orderTest, Start: 14, End: 15, Role: fmt.Sprintf(
				"cancels: switched off since %s (%s), next to the marker: waits for the cancel endpoint, see #21", firstDay, s.first[:10])},
			{Path: orderTest, Start: 19, End: 21, Role: fmt.Sprintf(
				"refunds: switched off since %s (%s), no text next to the marker", secondDay, s.second[:10])},
		})
		var dates []string
		for _, test := range tests {
			dates = append(dates, fmt.Sprintf("%s %s %s %s %t", test.Name, test.Marker, test.Since[:10], test.Commit, test.AtLeast))
		}
		check(t, "details", dates, []string{
			"cancels @Disabled " + firstDay + " " + s.first + " false", "refunds @Disabled " + secondDay + " " + s.second + " false",
		})
		if !strings.HasSuffix(n.Payload.Action, "Start with the oldest, cancels in OrderServiceTest.java.") {
			t.Errorf("got %q", n.Payload.Action)
		}
	})
	t.Run("a class counts with its tests, and Git follows the file that moved", func(t *testing.T) {
		n := head["disabled_tests:billing"]
		check(t, "title", n.Payload.Title, "2 tests switched off in billing, the oldest since "+firstDay)
		check(t, "summary", n.Summary, n.Payload.Title+". They are in 1 test file. None has a text next to the marker.")
		measures, _ := disabledTests(t, n.Payload)
		check(t, "markers", measures.Markers, 1)
		check(t, "files", n.Payload.Files, []string{moved})
		check(t, "role", n.Payload.Locations[0].Role,
			fmt.Sprintf("TaxCalculatorTest (2 tests): switched off since %s (%s), no text next to the marker", firstDay, s.first[:10]))
	})
	t.Run("a spec", func(t *testing.T) {
		n := head["disabled_tests:client-orders"]
		check(t, "title", n.Payload.Title, "1 test switched off in client-orders, since "+firstDay)
		check(t, "summary", n.Summary, n.Payload.Title+". It has a text next to the marker.")
		check(t, "locations start at the comment above the marker", n.Payload.Locations, []kind.Location{{
			Path: componentTest, Start: 5, End: 6,
			Role: fmt.Sprintf("saves: switched off since %s (%s), next to the marker: flaky on CI", firstDay, s.first[:10]),
		}})
	})
	t.Run("one more disabled test changes the finding and not its key", func(t *testing.T) {
		before := r.findings("first")["disabled_tests:orders"]
		check(t, "title", before.Payload.Title, "1 test switched off in orders, since "+firstDay)
		_, tests := disabledTests(t, before.Payload)
		check(t, "marker", tests[0].Marker, "@Ignore")
		if before.ID == head["disabled_tests:orders"].ID {
			t.Error("the finding is the same")
		}
	})
}

func TestDetectorDisabledOutsideOfModules(t *testing.T) {
	t.Parallel()
	head := play(t, switchedShop(t).repo, detectorDisabled{}).findings("head")
	check(t, "findings", slices.Sorted(maps.Keys(head)), []string{"disabled_tests:(no module)", "disabled_tests:client-orders"})
	n := head["disabled_tests:(no module)"]
	check(t, "title", n.Payload.Title, "4 tests switched off in test files outside every module, the oldest since "+firstDay)
	check(t, "subjects", n.Subjects, []note.Subject{note.About("file", moved), note.About("file", orderTest)})
	measures, _ := disabledTests(t, n.Payload)
	check(t, "modules and test files", []int{len(n.Payload.Modules), measures.TestFiles}, []int{0, 2})
}

func TestDetectorDisabledStatesALowerBound(t *testing.T) {
	t.Parallel()
	t.Run("a large commit brings the file", func(t *testing.T) {
		t.Parallel()
		// the first commit changed three files: with a limit of two, a file without an earlier version may have moved
		s := switchedShop(t)
		withTestModules(t, s.repo)
		s.repo.Limits.CochangeMaxFiles = 2
		head := play(t, s.repo, detectorDisabled{}).findings("head")
		billing := head["disabled_tests:billing"].Payload
		check(t, "title", billing.Title, "2 tests switched off in billing, the oldest at least since "+firstDay)
		measures, _ := disabledTests(t, billing)
		check(t, "lower bound", measures.OldestIsLowerBound, true)
		if !strings.HasPrefix(billing.Locations[0].Role, "TaxCalculatorTest (2 tests): switched off at least since") {
			t.Errorf("got %q", billing.Locations[0].Role)
		}
		// the order test existed before that commit: its date stays exact
		measures, _ = disabledTests(t, head["disabled_tests:orders"].Payload)
		check(t, "exact", measures.OldestIsLowerBound, false)
	})
	t.Run("the history of the clone is cut", func(t *testing.T) {
		t.Parallel()
		s := switchedShop(t)
		shallow := filepath.Join(t.TempDir(), "shallow")
		// the clone holds the last two commits: what the first of them holds may be older than its history
		git(t, s.repo.Path, firstDay, "clone", "-q", "--depth", "2", "file://"+s.repo.Path, shallow)
		s.repo.Path, s.repo.Snapshots, s.repo.Compare = shallow, []config.Snapshot{{Label: "head", Ref: "main"}}, nil
		n := play(t, s.repo, detectorDisabled{}).findings("head")["disabled_tests:(no module)"]
		check(t, "title", n.Payload.Title, "4 tests switched off in test files outside every module, the oldest at least since "+secondDay)
		_, tests := disabledTests(t, n.Payload)
		var dates []string
		for _, test := range tests {
			dates = append(dates, fmt.Sprintf("%s %s %t", test.Name, test.Since[:10], test.AtLeast))
		}
		check(t, "dates", dates, []string{
			"TaxCalculatorTest " + secondDay + " true", "cancels " + secondDay + " true", "refunds " + secondDay + " true",
		})
	})
}

// dated returns since when the tests of a file are off at the head of a clone, by name.
func dated(t *testing.T, folder, path string) map[string]kind.DisabledTest {
	t.Helper()
	repo, parser := openGit(t, folder), syntax.NewParser()
	head := git(t, folder, "2026-01-01", "rev-parse", "HEAD")
	data, err := repo.File(t.Context(), head, path)
	if err != nil {
		t.Fatal(err)
	}
	markers, err := parser.SwitchedOff(t.Context(), syntax.Java, data)
	if err != nil {
		t.Fatal(err)
	}
	d := dating{
		git: repo, parser: parser, grammar: syntax.Java, commit: head,
		large: func(context.Context, string) (bool, error) { return false, nil },
	}
	tests, err := d.date(t.Context(), path, markers)
	if err != nil {
		t.Fatal(err)
	}
	found := make(map[string]kind.DisabledTest)
	for _, test := range tests {
		found[test.Name] = test
	}
	return found
}

// aTest is a test method with lines in front of its annotation.
func aTest(name, marker string) string {
	return marker + "  @Test\n  void " + name + "() {\n    run();\n  }\n\n"
}

func TestDating(t *testing.T) {
	t.Parallel()
	const off = "  @Disabled\n"
	class := func(tests ...string) string { return "class ATest {\n" + strings.Join(tests, "") + "}\n" }
	nested := func(first, second string) string {
		return class("  @Nested class X {\n"+aTest("a", first)+"  }\n", "  @Nested class Y {\n"+aTest("a", second)+"  }\n")
	}
	type since struct {
		day     string
		atLeast bool
	}
	for _, test := range []struct {
		name     string
		versions []string // one commit each on the first days of January
		want     map[string]since
	}{
		{
			// The third commit deletes the test a, which was off, and lets its marker stand above b. Git says the line
			// is from the second day, when b still ran. The finding does not take that day.
			"a marker line that another test left behind gives a lower bound",
			[]string{class(aTest("a", ""), aTest("b", "")), class(aTest("a", off), aTest("b", "")), class(aTest("b", off))},
			map[string]since{"b": {"2026-01-03", true}},
		},
		{
			"a test of the same name in another nested class keeps its own date",
			[]string{nested("", ""), nested(off, ""), nested(off, "  @Disabled(\"y\")\n")},
			map[string]since{"X.a": {"2026-01-02", false}, "Y.a": {"2026-01-03", false}},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			const path = "src/test/java/ATest.java"
			folder := newClone(t)
			for i, text := range test.versions {
				commit(t, folder, fmt.Sprintf("2026-01-%02d", i+1), map[string]string{path: text})
			}
			got := make(map[string]since)
			for name, found := range dated(t, folder, path) {
				got[name] = since{found.Since[:10], found.AtLeast}
			}
			if !maps.Equal(got, test.want) {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestDatingFollowsAFileWhoseEarlierPathHoldsAQuote(t *testing.T) {
	t.Parallel()
	const old, now = `src/test/java/old dir/A "q" Test.java`, "src/test/java/ATest.java"
	text := "class ATest {\n" + aTest("a", "  @Ignore\n")
	for i := range 8 {
		text += aTest(fmt.Sprintf("t%d", i), "")
	}
	text += "}\n"
	folder := newClone(t)
	first := commit(t, folder, "2026-01-01", map[string]string{old: text})
	if err := os.Remove(filepath.Join(folder, old)); err != nil {
		t.Fatal(err)
	}
	commit(t, folder, "2026-01-02", map[string]string{now: strings.ReplaceAll(text, "@Ignore", "@Disabled")})
	found := dated(t, folder, now)
	if a := found["a"]; len(found) != 1 || a.Since != "2026-01-01T10:00:00Z" || a.Commit != first || a.AtLeast {
		t.Errorf("got %+v", found)
	}
}

func TestExtendedClasses(t *testing.T) {
	t.Parallel()
	got := extendedClasses([]byte("class A extends B {}\nclass C<T extends a.b.D> extends\n\t E<T> {}\nxextends extends F\nextends"))
	check(t, "names", got, []string{"B", "D", "E", "F"})
}
