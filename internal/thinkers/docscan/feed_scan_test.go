package docscan

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

const (
	orderService   = "server/src/main/java/com/example/shop/orders/service/OrderService.java"
	orderComponent = "client/app/orders/order.component.ts"
)

// The rules and the results of the example report. A test builds its own report from them.
const (
	sampleRules = `"tool": {"driver": {"name": "sample-scanner", "rules": [
		{"id": "CVE-2026-0001", "properties": {"security-severity": "9.8"}}, {"id": "S101", "defaultConfiguration": {"level": "error"}}, {"id": "S202"}]}}`
	cveResult = `{"ruleId": "CVE-2026-0001", "ruleIndex": 0, "level": "warning",
		"message": {"text": "Package 'log4j@1.2.17' is vulnerable to 'CVE-2026-0001'."},
		"locations": [{"physicalLocation": {"artifactLocation": {"uri": "@server/pom.xml"}}}]}`
	assertResult = `{"ruleId": "S101", "ruleIndex": 1, "message": {"text": "Assertions must not be used in production code."},
		"locations": [{"physicalLocation": {"artifactLocation": {"uri": "@` + orderService + `"}, "region": {"startLine": 12, "endLine": 14}}}]}`
	nameResult = `{"ruleId": "S202", "ruleIndex": 2, "level": "note", "message": {"text": "Prefer a shorter name."},
		"locations": [{"physicalLocation": {"artifactLocation": {"uri": "@` + orderComponent + `"}, "region": {"startLine": 3}}}]}`
)

// sarif makes a report of one run. folder stands in front of the paths of the example results.
func sarif(tool, folder string, results ...string) string {
	return `{"version": "2.1.0", "runs": [{` + tool + `, "results": [` + strings.ReplaceAll(strings.Join(results, ","), "@", folder) + `]}]}`
}

func sample(folder string) string {
	return sarif(sampleRules, folder, strings.Replace(cveResult, "log4j@", "log4j\\u0040", 1), assertResult, assertResult, nameResult)
}

// report writes a report and, when the commit is known, the file that names it.
func report(t *testing.T, text, commit string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.sarif")
	write(t, path, text)
	if commit != "" {
		write(t, revisionFile(path), commit+"\n")
	}
	return path
}

func scans(t *testing.T, bench *thinkertest.Bench) []thinker.Note[kind.ScanFinding] {
	t.Helper()
	return thinkertest.Notes[kind.ScanFinding](t, bench.Board, "scan.finding")
}

func scansByRule(t *testing.T, bench *thinkertest.Bench) map[string]thinker.Note[kind.ScanFinding] {
	t.Helper()
	notes := make(map[string]thinker.Note[kind.ScanFinding])
	for _, n := range scans(t, bench) {
		notes[n.Payload.RuleID] = n
	}
	return notes
}

func TestFindingsFromAReport(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	head := git(t, bench.Repo, "rev-parse", "HEAD")
	bench.Repo.SARIF = []string{report(t, sample(""), head)}
	if line := runOnce(t, bench, feedScan{}); line.Notes != 3 { // the repeated result counts once
		t.Errorf("got %+v", line)
	}
	found := scansByRule(t, bench)
	cve := found["CVE-2026-0001"]
	if p := cve.Payload; p.Severity != "critical" || p.Tool != "sample-scanner" || deref(p.Package) != "log4j@1.2.17" ||
		deref(p.Advisory) != "CVE-2026-0001" || deref(p.Revision) != head {
		t.Errorf("got %+v", p)
	}
	// the advisory names a path that the scanned commit does not have
	if cve.Locator != nil || !hasSubjects(cve.Note, note.About("repo", "shop")) || cve.Level != 0 ||
		cve.ValidFrom != shopFrame(t, "head").Date {
		t.Errorf("got %+v", cve.Note)
	}
	assertion := found["S101"]
	if assertion.Payload.Severity != "high" || assertion.Payload.Package != nil || // from the default level of the rule
		*assertion.Locator != (note.Locator{Commit: head, Path: orderService, Start: 12, End: 14}) {
		t.Errorf("got %+v", assertion.Note)
	}
	name := found["S202"]
	if name.Payload.Severity != "low" || name.Locator.Start != 3 || name.Summary != "sample-scanner reports S202 (low) in "+orderComponent+"." {
		t.Errorf("got %+v", name.Note)
	}
}

func TestAbsolutePathsBecomeRelativeToTheRepo(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	clone, err := filepath.EvalSymlinks(bench.Repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	bench.Repo.SARIF = []string{report(t, sample("file://"+clone+"/"), git(t, bench.Repo, "rev-parse", "HEAD"))}
	runOnce(t, bench, feedScan{})
	var paths []string
	for _, n := range scans(t, bench) {
		paths = append(paths, n.Payload.Path)
	}
	slices.Sort(paths)
	if !slices.Equal(paths, []string{"", orderComponent, orderService}) {
		t.Errorf("got %q", paths)
	}
}

func rulesOnly(prefix, level string, count int) []string {
	results := make([]string, 0, count)
	for i := range count {
		results = append(results, fmt.Sprintf(`{"ruleId": "%s%04d", "level": "%s", "message": {"text": "m"}, "locations": `+
			`[{"physicalLocation": {"artifactLocation": {"uri": "f%d.txt"}}}]}`, prefix, i, level, i))
	}
	return results
}

const plainTool = `"tool": {"driver": {"name": "t"}}`

func TestTheCapKeepsTheWorstAndReportsTheRest(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	bench.Repo.SARIF = []string{report(t, sarif(plainTool, "", append(rulesOnly("N", "note", 2000), rulesOnly("E", "error", 5)...)...), "")}
	lines := logged(bench)
	runOnce(t, bench, feedScan{})
	kept := scansByRule(t, bench)
	if len(kept) != maxScanFindings {
		t.Errorf("got %d findings", len(kept))
	}
	for _, rule := range []string{"E0000", "E0001", "E0002", "E0003", "E0004"} {
		if kept[rule].Note == nil {
			t.Errorf("%s was dropped", rule)
		}
	}
	if !anyContains(*lines, "2000 findings", "5 dropped") {
		t.Errorf("got %q", *lines)
	}
}

func TestFullAndShortRevisionsOfTheHeadAreOne(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	head := git(t, bench.Repo, "rev-parse", "HEAD")
	errs := rulesOnly("E", "error", 1000)
	warning := `{"ruleId": "W0001", "level": "warning", "message": {"text": "warning"}}`
	bench.Repo.SARIF = []string{
		report(t, sarif(plainTool, "", errs...), head), report(t, sarif(plainTool, "", append(errs, warning)...), head[:12]),
	}
	lines := logged(bench)
	runOnce(t, bench, feedScan{})
	kept := scansByRule(t, bench)
	if len(kept) != 1001 || kept["W0001"].Note == nil || !anyContains(*lines, "1001 findings", "0 dropped") {
		t.Errorf("got %d findings and %q", len(kept), *lines)
	}
	for rule, n := range kept {
		if deref(n.Payload.Revision) != head {
			t.Errorf("%s: got the revision %v", rule, n.Payload.Revision)
		}
	}
}

func TestNoReportEmitsNothing(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	lines := logged(bench)
	if line := runOnce(t, bench, feedScan{}); line.Notes != 0 || !anyContains(*lines, "nothing to feed") {
		t.Errorf("got %+v and %q", line, *lines)
	}
}

// The repo file names no report, so the one in the data folder counts.
func TestTheDefaultReportOfTheDataFolder(t *testing.T) {
	t.Parallel()
	repo := thinkertest.Repo(t, "shop")
	path := filepath.Join(t.TempDir(), "sarif", "shop.sarif")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	write(t, path, sample(""))
	repo.SARIF = []string{path}
	bench := thinkertest.NewBench(t, repo)
	if line := runOnce(t, bench, feedScan{}); line.Notes != 3 {
		t.Errorf("got %+v", line)
	}
}

func TestABrokenReportIsRecorded(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	bench.Repo.SARIF = []string{report(t, "{not json", ""), report(t, "[]", ""), report(t, sample(""), "")}
	if line := runOnce(t, bench, feedScan{}); line.Notes != 3 || line.Rejected != 2 {
		t.Errorf("got %+v", line)
	}
}

func TestCommitAndSourceRootOfTheReportWinOverTheFileBesideIt(t *testing.T) {
	t.Parallel()
	for name, mapped := range map[string]string{"mapped": `, "mappedTo": {"uriBaseId": "%SRCROOT%"}`, "not mapped": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bench := shopBench(t)
			old := git(t, bench.Repo, "rev-parse", "HEAD^")
			result := strings.Replace(strings.Replace(assertResult, "OrderService", "%4FrderService", 1), `"uri":`, `"uriBaseId": "%SRCROOT%", "uri":`, 1)
			tool := sampleRules + `, "versionControlProvenance": [{"revisionId": "` + old + `", "repositoryUri": "https://example.com/shop"` + mapped + `}],
				"originalUriBaseIds": {"%SRCROOT%": {"uri": "file:///another/scan%20checkout/"}}`
			bench.Repo.SARIF = []string{report(t, sarif(tool, "", result), git(t, bench.Repo, "rev-parse", "HEAD"))}
			runOnce(t, bench, feedScan{})
			found := scans(t, bench)
			if len(found) != 1 || deref(found[0].Payload.Revision) != old || found[0].Locator == nil ||
				*found[0].Locator != (note.Locator{Commit: old, Path: orderService, Start: 12, End: 14}) ||
				!strings.Contains(found[0].Summary, "scan of "+old+", not of head") {
				t.Errorf("got %+v", found)
			}
		})
	}
}

func TestAnInvalidRangeAndAForeignPathStayAtRepoLevel(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	bench.Repo.SARIF = []string{report(t, sarif(sampleRules, "", strings.Replace(assertResult, "14", "100000", 1),
		strings.Replace(nameResult, "@", "file:///foreign/", 1)), git(t, bench.Repo, "rev-parse", "HEAD"))}
	runOnce(t, bench, feedScan{})
	found := scans(t, bench)
	if len(found) != 2 {
		t.Fatalf("got %d findings", len(found))
	}
	for _, n := range found {
		if n.Locator != nil || !hasSubjects(n.Note, note.About("repo", "shop")) || n.Payload.Path != "" || n.Payload.Line != nil {
			t.Errorf("got %+v", n.Note)
		}
	}
}

func TestRulesByIDAndResultsThatPass(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	bench.Repo.SARIF = []string{report(t, sarif(sampleRules, "", strings.Replace(cveResult, `"ruleIndex": 0, `, "", 1),
		`{"ruleId": "explicit-pass", "kind": "pass", "level": "error"}`, `{"ruleId": "na", "kind": "notApplicable"}`,
		`{"ruleId": "implicit-info", "kind": "informational"}`, `{"ruleId": "explicit-info", "kind": "informational", "level": "note"}`), "")}
	runOnce(t, bench, feedScan{})
	found := scansByRule(t, bench)
	if len(found) != 2 || found["CVE-2026-0001"].Payload.Severity != "critical" || found["explicit-info"].Payload.Severity != "low" {
		t.Errorf("got %+v", found)
	}
}

func TestOfEqualResultsTheWorstCountsInAnyOrder(t *testing.T) {
	t.Parallel()
	results := make([]string, 0, 3)
	for _, r := range [][2]string{{"low", "A"}, {"high", "Z"}, {"high", "B"}} {
		results = append(results, `{"ruleId": "R", "properties": {"severity": "`+r[0]+`"}, "message": {"text": "`+r[1]+`"}}`)
	}
	reversed := slices.Clone(results)
	slices.Reverse(reversed)
	var ids []string
	for _, order := range [][]string{results, reversed} {
		bench := shopBench(t)
		bench.Repo.SARIF = []string{report(t, sarif(plainTool, "", order...), "")}
		runOnce(t, bench, feedScan{})
		found := scans(t, bench)
		if len(found) != 1 || found[0].Payload.Severity != "high" || found[0].Payload.Message != "B" {
			t.Fatalf("got %+v", found)
		}
		ids = append(ids, found[0].ID)
	}
	if ids[0] != ids[1] {
		t.Errorf("got the notes %q", ids)
	}
}
