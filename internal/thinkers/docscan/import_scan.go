package docscan

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// importScan turns the results of scanners into grouped findings for the newest snapshot.
type importScan struct{}

func (importScan) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "import.scan", Version: "1.1.0", Type: thinker.Deterministic, Level: 2, Stage: 4, Frame: note.SnapshotFrame,
		Consumes: thinker.Optional("scan.finding"),
		Produces: []string{"finding.candidate"},
	}
}

// Fingerprint is false for an older snapshot, whose run writes nothing. That run is needed: when a snapshot stops being
// the newest, it replaces what the snapshot had.
func (importScan) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	if !isNewest(rc) {
		return false, nil
	}
	snapshot, err := snapshotOf(ctx, rc)
	if err != nil {
		return nil, err
	}
	return []any{true, rc.Repo.Limits.MaxCandidatesPerDetector, snapshot}, nil
}

func isNewest(rc *thinker.Run) bool {
	snapshots := rc.Snapshots()
	return len(snapshots) > 0 && rc.Frame.Key == snapshots[len(snapshots)-1].Key
}

// snapshotOf returns the id of the repo.snapshot of this frame, "" for none.
func snapshotOf(ctx context.Context, rc *thinker.Run) (string, error) {
	notes, err := rc.Board.Notes(ctx, board.Query{Kind: "repo.snapshot", Frames: []string{note.WholeRepo().Key, rc.Frame.Key}})
	if err != nil {
		return "", err
	}
	snapshots, err := thinker.AllAs[kind.RepoSnapshot](notes)
	if err != nil {
		return "", err
	}
	for _, snapshot := range slices.Backward(snapshots) {
		if snapshot.Payload.Commit == rc.Frame.Commit {
			return snapshot.ID, nil
		}
	}
	return "", nil
}

// scanGroup names the results that become one finding.
type scanGroup struct{ tool, rule, target string }

func (g scanGroup) compare(other scanGroup) int {
	return cmp.Or(cmp.Compare(g.tool, other.tool), cmp.Compare(g.rule, other.rule), cmp.Compare(g.target, other.target))
}

type scanNote = thinker.Note[kind.ScanFinding]

func (importScan) Run(ctx context.Context, rc *thinker.Run) error {
	if !isNewest(rc) {
		return nil
	}
	scans, err := rc.Inputs[kind.ScanFinding](ctx, "scan.finding")
	if err != nil {
		return err
	}
	groups := make(map[scanGroup][]scanNote)
	var stale []scanNote
	for _, scan := range scans {
		if revision := revisionOf(scan); revision != "" && revision != rc.Frame.Commit {
			stale = append(stale, scan)
			continue
		}
		p := scan.Payload
		group := scanGroup{
			tool: p.Tool, rule: cmp.Or(p.RuleID, deref(p.Advisory), "unknown rule"),
			target: cmp.Or(deref(p.Package), p.Path, rc.Repo.Name),
		}
		groups[group] = append(groups[group], scan)
	}
	reason := whyStale(stale)
	if reason != "" {
		rc.Logf("%s", reason)
	}
	if len(groups) == 0 {
		return writeNotAnalysed(ctx, rc, stale, reason)
	}
	keys := slices.SortedFunc(maps.Keys(groups), func(a, b scanGroup) int {
		return cmp.Or(-cmp.Compare(severityRank(worstSeverity(groups[a])), severityRank(worstSeverity(groups[b]))), a.compare(b))
	})
	limit := rc.Repo.Limits.MaxCandidatesPerDetector
	if len(keys) > limit {
		rc.Logf("Dropped %d candidates beyond the limit of %d.", len(keys)-limit, limit)
		keys = keys[:max(limit, 0)]
	}
	for _, key := range keys {
		if err := key.write(rc, groups[key]); err != nil {
			return err
		}
	}
	return nil
}

func revisionOf(scan scanNote) string { return deref(scan.Payload.Revision) }

func whyStale(stale []scanNote) string {
	var reasons []string
	for _, scan := range stale {
		reasons = append(reasons, fmt.Sprintf("scan of %s, not of head", revisionOf(scan)))
	}
	slices.Sort(reasons)
	return strings.Join(slices.Compact(reasons), ", ")
}

func writeNotAnalysed(ctx context.Context, rc *thinker.Run, stale []scanNote, reason string) error {
	snapshot, err := snapshotOf(ctx, rc)
	if err != nil {
		return err
	}
	if snapshot == "" {
		rc.Logf("No snapshot note is available as a source for the scan status.")
		return nil
	}
	summary, title := "No scanner result was imported for this snapshot", "Security scan: not analysed"
	if reason != "" {
		summary += " (" + reason + ")"
		title += " for head (" + reason + ")"
	}
	draft := rc.Draft("finding.candidate", summary+".", kind.FindingCandidate{
		Commit: rc.Frame.Commit, Detector: kind.DetectorScanner, Category: kind.CategorySecurity, Title: title,
		AnalysisStatus: kind.NotAnalysed, Reason: &reason,
	}, note.About("repo", rc.Repo.Name))
	draft.FindingKey = "scanner:not_analysed"
	_, err = rc.Emit(draft, thinker.From(snapshot), thinker.From(thinker.IDs(stale)...))
	return err
}

// severityRank orders the words of scanners, 0 for one nobody knows.
func severityRank(word string) int {
	switch word {
	case "critical":
		return 5
	case "high", "error":
		return 4
	case "medium", "moderate", "warning":
		return 3
	case "low", "note":
		return 2
	case "info", "informational":
		return 1
	}
	return 0
}

func worstSeverity(scans []scanNote) string {
	worst := ""
	for _, scan := range scans {
		word := strings.ToLower(textutil.TrimSpace(scan.Payload.Severity))
		if cmp.Or(cmp.Compare(severityRank(word), severityRank(worst)), cmp.Compare(word, worst)) > 0 {
			worst = word
		}
	}
	return worst
}

func (g scanGroup) write(rc *thinker.Run, scans []scanNote) error {
	files, modules := make(map[string]bool), make(map[string]bool)
	var locations []kind.Location
	unknownRevision := false
	for _, scan := range scans {
		if revisionOf(scan) == "" {
			unknownRevision = true
			continue // without a commit nobody can say what stands in that line
		}
		if scan.Locator == nil {
			continue
		}
		files[scan.Locator.Path] = true
		if module, _ := rc.Repo.Layout.Module(scan.Locator.Path); module != "" {
			modules[module] = true
		}
		if scan.Locator.Start > 0 {
			locations = append(locations, kind.Location{
				Path: scan.Locator.Path, Start: scan.Locator.Start, End: scan.Locator.End, Role: "scanner result",
			})
		}
	}
	slices.SortFunc(locations, func(a, b kind.Location) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Start, b.Start), cmp.Compare(a.End, b.End))
	})
	payload := kind.FindingCandidate{
		Commit: rc.Frame.Commit, Detector: kind.DetectorScanner, Category: kind.CategorySecurity,
		Title: fmt.Sprintf("%s: %s in %s", g.tool, g.rule, g.target), AnalysisStatus: kind.Analysed,
		Measures: kind.ObjectOf(kind.ScannerMeasures{Severity: worstSeverity(scans), Occurrences: len(scans)}),
		Files:    slices.Sorted(maps.Keys(files)), Modules: slices.Sorted(maps.Keys(modules)),
		Locations: slices.Compact(locations), ScanRevision: kind.Some(rc.Frame.Commit),
	}
	if unknownRevision {
		payload.Title += " (revision of the scan unknown)"
		payload.ScanRevision = kind.Null[string]()
	}
	var about []note.Subject
	for _, file := range payload.Files {
		about = append(about, note.About("file", file))
	}
	for _, module := range payload.Modules {
		about = append(about, note.About("module", module))
	}
	if len(about) == 0 {
		about = append(about, note.About("repo", rc.Repo.Name))
	}
	draft := rc.Draft("finding.candidate", payload.Title+".", payload, about...)
	draft.FindingKey = fmt.Sprintf("scanner:%s|%s|%s", g.tool, g.rule, g.target)
	n, err := rc.Emit(draft, thinker.From(thinker.IDs(scans)...))
	if err != nil || n == nil {
		return err
	}
	for _, scan := range scans {
		rc.Relate(note.Relation{Src: n.ID, Dst: scan.ID, Type: note.Evidence})
	}
	return nil
}
