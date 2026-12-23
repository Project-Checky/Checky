package docscan

import (
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

const invoiceService = "server/src/main/java/com/example/shop/billing/service/InvoiceService.java"

// importBench is a bench whose snapshots have their repo.snapshot notes, the source of a finding that says no scan was
// read.
func importBench(t *testing.T) *thinkertest.Bench {
	t.Helper()
	bench := shopBench(t)
	for _, label := range []string{"t0", "head"} {
		frame := shopFrame(t, label)
		bench.Give("repo", note.Draft{
			Kind: "repo.snapshot", Summary: "File tree at " + label, Subjects: []note.Subject{note.About("repo", "shop")},
			Payload: kind.RepoSnapshot{Label: label, Commit: frame.Commit, Date: frame.Date}, ValidFrom: frame.Date,
			Locator: &note.Locator{Commit: frame.Commit},
		})
	}
	return bench
}

func shopFrame(t *testing.T, label string) note.Frame {
	t.Helper()
	frames := thinkertest.Frames(t, "shop")
	i := slices.IndexFunc(frames, func(f note.Frame) bool { return f.Label == label })
	if i < 0 {
		t.Fatalf("no frame %s", label)
	}
	return frames[i]
}

// snapshots is a thinker that does nothing but ask for repo.snapshot notes, so the bench writes the given ones.
func snapshots() thinker.Thinker {
	return thinkertest.Fake{Manifest: thinker.Manifest{
		ID: "test.reader", Type: thinker.Deterministic, Level: 2, Frame: note.RepoFrame,
		Consumes: thinker.Needs("repo.snapshot"), Produces: []string{"topic"},
	}}.Thinker()
}

func findings(t *testing.T, bench *thinkertest.Bench) []thinker.Note[kind.FindingCandidate] {
	t.Helper()
	return thinkertest.Notes[kind.FindingCandidate](t, bench.Board, "finding.candidate")
}

func onlyFinding(t *testing.T, bench *thinkertest.Bench) thinker.Note[kind.FindingCandidate] {
	t.Helper()
	found := findings(t, bench)
	if len(found) != 1 {
		t.Fatalf("got %d findings, want one", len(found))
	}
	return found[0]
}

func targetsOf(t *testing.T, bench *thinkertest.Bench, id string, typ note.RelationType) []*note.Note {
	t.Helper()
	relations, err := bench.Board.Outgoing(t.Context(), id, board.RelationQuery{Type: typ})
	if err != nil {
		t.Fatal(err)
	}
	var targets []*note.Note
	for _, relation := range relations {
		n, err := bench.Board.Get(t.Context(), relation.Dst)
		if err != nil || n == nil {
			t.Fatalf("no note %s: %v", relation.Dst, err)
		}
		targets = append(targets, n)
	}
	return targets
}

func TestNoScannerResultIsMarkedNotAnalysed(t *testing.T) {
	t.Parallel()
	bench := importBench(t)
	bench.Run(t, snapshots(), importScan{})
	head := shopFrame(t, "head")
	finding := onlyFinding(t, bench)
	p := finding.Payload
	if finding.Frame != head.Key || finding.FindingKey != "scanner:not_analysed" || p.Title != "Security scan: not analysed" ||
		p.AnalysisStatus != kind.NotAnalysed || len(p.Locations) != 0 || !hasSubjects(finding.Note, note.About("repo", "shop")) ||
		!strings.Contains(finding.Summary, "No scanner result was imported") {
		t.Errorf("got %+v", finding.Note)
	}
	sources := targetsOf(t, bench, finding.ID, note.DerivedFrom)
	if len(sources) != 1 {
		t.Fatalf("got %d sources", len(sources))
	}
	if snapshot, err := note.PayloadOf[kind.RepoSnapshot](sources[0]); err != nil || snapshot.Commit != head.Commit {
		t.Errorf("got %+v, %v", snapshot, err)
	}
}

// scanDraft is a result at a commit. A result without a place has the line 0.
func scanDraft(frame note.Frame, tool, rule, severity, path string, line int, pkg, advisory string) note.Draft {
	draft := note.Draft{
		Kind: "scan.finding", Summary: tool + " reported " + rule + advisory + " in line " + string(rune('0'+line)) + ".",
		Subjects: []note.Subject{note.About("repo", "shop")}, ValidFrom: frame.Date,
	}
	payload := kind.ScanFinding{
		Tool: tool, RuleID: rule, Severity: severity, Message: "Fixture result", Revision: &frame.Commit,
		Package: optional(pkg), Advisory: optional(advisory),
	}
	if line > 0 {
		payload.Path, payload.Line = path, &line
		draft.Subjects = []note.Subject{note.About("file", path)}
		draft.Locator = &note.Locator{Commit: frame.Commit, Path: path, Start: line, End: line}
	}
	draft.Payload = payload
	return draft
}

func TestResultsAreGroupedCappedAndLinked(t *testing.T) {
	t.Parallel()
	bench := importBench(t)
	bench.Repo.Limits.MaxCandidatesPerDetector = 2
	bench.Run(t, snapshots(), importScan{})
	before, head := shopFrame(t, "t0"), shopFrame(t, "head")
	bench.Give("repo",
		scanDraft(head, "Semgrep", "Check-input", "warning", invoiceService, 8, "", ""),
		scanDraft(head, "Semgrep", "Check-input", "error", invoiceService, 9, "", ""),
		scanDraft(head, "Semgrep", "Unverified", "note", "", 0, "", ""),
		scanDraft(head, "Trivy", "", "critical", "", 0, "sample", "CVE-fixture"),
		scanDraft(head, "Semgrep", "Lower", "note", orderService, 1, "", ""),
		scanDraft(before, "Semgrep", "Stale", "critical", invoiceService, 1, "", ""),
	)
	lines := logged(bench)
	bench.Run(t, snapshots(), importScan{})
	notes := make(map[string]thinker.Note[kind.FindingCandidate])
	for _, n := range findings(t, bench) {
		notes[n.FindingKey] = n
		if n.Frame != head.Key {
			t.Errorf("got the frame %s", n.Frame)
		}
	}
	semgrep, trivy := notes["scanner:Semgrep|Check-input|"+invoiceService], notes["scanner:Trivy|CVE-fixture|sample"]
	if len(notes) != 2 || semgrep.Note == nil || trivy.Note == nil {
		t.Fatalf("got %+v", notes)
	}
	for _, tt := range []struct {
		finding thinker.Note[kind.FindingCandidate]
		want    kind.ScannerMeasures
		places  []kind.Location
	}{
		{semgrep, kind.ScannerMeasures{Severity: "error", Occurrences: 2}, []kind.Location{
			{Path: invoiceService, Start: 8, End: 8, Role: "scanner result"}, {Path: invoiceService, Start: 9, End: 9, Role: "scanner result"},
		}},
		{trivy, kind.ScannerMeasures{Severity: "critical", Occurrences: 1}, nil},
	} {
		measures, err := kind.DecodeObject[kind.ScannerMeasures](tt.finding.Payload.Measures)
		if err != nil || measures != tt.want || !slices.Equal(tt.finding.Payload.Locations, tt.places) {
			t.Errorf("got %+v, %v", tt.finding.Note, err)
		}
		evidence := targetsOf(t, bench, tt.finding.ID, note.Evidence)
		if len(evidence) != tt.want.Occurrences || slices.ContainsFunc(evidence, func(n *note.Note) bool { return n.Kind != "scan.finding" }) {
			t.Errorf("%s: got %d notes as evidence", tt.finding.FindingKey, len(evidence))
		}
	}
	if !hasSubjects(semgrep.Note, note.About("file", invoiceService), note.About("module", "billing")) {
		t.Errorf("got %v", semgrep.Subjects)
	}
	if !anyContains(*lines, "Dropped 2 candidates") {
		t.Errorf("got %q", *lines)
	}
}

func TestAFormerHeadIsNoLongerAnalysed(t *testing.T) {
	t.Parallel()
	bench := importBench(t)
	all, compare := bench.Repo.Snapshots, bench.Repo.Compare
	bench.Repo.Snapshots, bench.Repo.Compare = all[:1], nil
	bench.Run(t, snapshots(), importScan{})
	former := onlyFinding(t, bench)
	bench.Repo.Snapshots, bench.Repo.Compare = all, compare
	bench.Run(t, snapshots(), importScan{})
	if newest := onlyFinding(t, bench); newest.Frame == former.Frame {
		t.Errorf("the finding is still in the frame %s", newest.Frame)
	}
}

func TestAnOldReportExplainsWhyTheHeadWasNotAnalysed(t *testing.T) {
	t.Parallel()
	bench := importBench(t)
	old := git(t, bench.Repo, "rev-parse", "HEAD^")
	bench.Repo.SARIF = []string{report(t, sample(""), old)}
	head := bench.Repo.Snapshots[1:]
	bench.Repo.Compare, bench.Repo.Snapshots = nil, []config.Snapshot{{Label: "head", Commit: old}}
	bench.Run(t, snapshots(), feedScan{}, importScan{})
	if !slices.ContainsFunc(findings(t, bench), func(n thinker.Note[kind.FindingCandidate]) bool { return n.Payload.ScanRevision.Or("") == old }) {
		t.Errorf("got %+v", findings(t, bench))
	}
	bench.Repo.Snapshots = head
	bench.Run(t, snapshots(), feedScan{}, importScan{})
	finding := onlyFinding(t, bench)
	why := "scan of " + old + ", not of head"
	if finding.Payload.AnalysisStatus != kind.NotAnalysed || !strings.Contains(finding.Summary, why) || deref(finding.Payload.Reason) != why {
		t.Errorf("got %+v", finding.Note)
	}
	for _, scan := range scans(t, bench) {
		if deref(scan.Payload.Revision) != old || (scan.Locator != nil && scan.Locator.Commit != old) {
			t.Errorf("got %+v", scan.Note)
		}
	}
}

func TestAnUnknownRevisionIsImportedButNeverLinksCode(t *testing.T) {
	t.Parallel()
	bench := importBench(t)
	file := report(t, sample(""), "")
	bench.Repo.SARIF = []string{file}
	bench.Run(t, snapshots(), feedScan{}, importScan{})
	found, results := findings(t, bench), scans(t, bench)
	if len(found) != 3 || len(results) != 3 {
		t.Fatalf("got %d findings of %d results", len(found), len(results))
	}
	const hint = "revision of the scan unknown"
	for _, n := range results {
		if !strings.Contains(n.Summary, hint) || n.Locator != nil {
			t.Errorf("got %+v", n.Note)
		}
	}
	for _, n := range found {
		if !strings.Contains(n.Summary, hint) || len(n.Payload.Locations) != 0 || !hasSubjects(n.Note, note.About("repo", "shop")) {
			t.Errorf("got %+v", n.Note)
		}
	}
	write(t, revisionFile(file), git(t, bench.Repo, "rev-parse", "HEAD"))
	bench.Run(t, snapshots(), feedScan{}, importScan{})
	if !slices.ContainsFunc(findings(t, bench), func(n thinker.Note[kind.FindingCandidate]) bool { return len(n.Payload.Locations) > 0 }) {
		t.Error("no finding names a place")
	}
}

func TestOldErrorsDoNotFillTheCapBeforeAWarningAtTheHead(t *testing.T) {
	t.Parallel()
	bench := importBench(t)
	head := git(t, bench.Repo, "rev-parse", "HEAD")
	const noTool = `"tool": {}`
	bench.Repo.SARIF = []string{
		report(t, sarif(noTool, "", rulesOnly("old-", "error", maxScanFindings)...), git(t, bench.Repo, "rev-parse", "HEAD^")),
		report(t, sarif(noTool, "", `{"ruleId": "at-head", "level": "warning"}`), head[:12]),
	}
	bench.Run(t, snapshots(), feedScan{}, importScan{})
	if got := len(scans(t, bench)); got != maxScanFindings {
		t.Errorf("got %d results", got)
	}
	finding := onlyFinding(t, bench)
	if finding.FindingKey != "scanner:unknown|at-head|shop" || finding.Payload.ScanRevision.Or("") != head {
		t.Errorf("got %+v", finding.Note)
	}
	evidence := targetsOf(t, bench, finding.ID, note.Evidence)
	if len(evidence) != 1 {
		t.Fatalf("got %d notes as evidence", len(evidence))
	}
	if scan, err := note.PayloadOf[kind.ScanFinding](evidence[0]); err != nil || scan.RuleID != "at-head" {
		t.Errorf("got %+v, %v", scan, err)
	}
}
