package docscan

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// maxScanFindings is how many results of all reports become notes.
const maxScanFindings = 2000

// feedScan writes the results of third-party scanners, read from SARIF 2.1.0 files.
//
// The files are listed under sarif in the repo file. When the list is empty, the file sarif/<repo>.sarif of the data
// folder is used if it exists. No file, no notes: import.scan then reports the repository as not analysed.
type feedScan struct{}

func (feedScan) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "feed.scan", Version: "1.2.1", Type: thinker.Feeder, Level: 0, Stage: 4, Frame: note.RepoFrame,
		Sources:  []string{"scanner reports"},
		Produces: []string{"scan.finding"},
	}
}

func (feedScan) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	var files []string
	for _, file := range reportFiles(rc.Repo) {
		files = append(files, file, revisionFile(file))
	}
	hash, err := config.HashFiles(files...)
	if err != nil {
		return nil, err
	}
	return []string{hash, headOf(rc)}, nil
}

func (feedScan) Run(ctx context.Context, rc *thinker.Run) error {
	files := reportFiles(rc.Repo)
	if len(files) == 0 {
		rc.Logf("no SARIF file configured or found, nothing to feed (the repo counts as not analysed)")
		return nil
	}
	s := scan{rc: rc, head: headOf(rc), commits: make(map[string]string), trees: make(map[string]scannedTree), lines: make(map[string]int)}
	results, err := s.read(ctx, files)
	if err != nil {
		return err
	}
	s.sort(results)
	kept := results[:min(maxScanFindings, len(results))]
	for _, result := range kept {
		if err := ctx.Err(); err != nil {
			return err
		}
		draft, err := s.note(ctx, result)
		if err != nil {
			return err
		}
		if _, err := rc.Emit(draft); err != nil {
			return err
		}
	}
	rc.Logf("%d findings from %d file(s), %d dropped by the cap of %d", len(kept), len(files), len(results)-len(kept), maxScanFindings)
	return nil
}

// reportFiles returns the configured reports that exist.
func reportFiles(repo *config.Repo) []string {
	return slices.DeleteFunc(slices.Clone(repo.SARIF), func(path string) bool {
		info, err := os.Stat(path)
		return err != nil || !info.Mode().IsRegular()
	})
}

// revisionFile is the file next to a report that names the scanned commit, for a tool that does not state it.
func revisionFile(report string) string { return report + ".commit" }

func headOf(rc *thinker.Run) string {
	snapshots := rc.Snapshots()
	if len(snapshots) == 0 {
		return ""
	}
	return snapshots[len(snapshots)-1].Commit
}

// scan is one run over all reports.
type scan struct {
	rc      *thinker.Run
	head    string
	commits map[string]string      // revision as a report names it -> full hash, "" for one the clone does not hold
	trees   map[string]scannedTree // by full hash
	lines   map[string]int         // blob -> number of lines
}

type scannedTree struct {
	date  string
	blobs map[string]string // path -> blob
}

// read returns the results of all reports, each one once: two reports of one scan, or a rule that fires twice in one
// line, are one finding with the worst severity.
func (s scan) read(ctx context.Context, files []string) ([]scanResult, error) {
	type identity struct {
		commit, tool, rule, path string
		line                     lineNumber
		pkg                      string
	}
	var results []scanResult
	places := make(map[identity]int)
	clone := clonePath(s.rc.Repo.Path)
	for _, file := range files {
		found, err := readReport(file, clone)
		if err != nil {
			s.rc.Reject(note.Rejection{What: "scan.finding", Reason: fmt.Sprintf("%s: %v", filepath.Base(file), err)})
			continue
		}
		for _, result := range found {
			if err := s.resolve(ctx, result.Revision); err != nil {
				return nil, err
			}
			key := identity{s.commitOf(result), result.Tool, result.RuleID, result.Path, result.Line, result.Package}
			place, known := places[key]
			if !known {
				places[key] = len(results)
				results = append(results, result)
			} else if isWorse(result, results[place]) {
				results[place] = result
			}
		}
	}
	return results, nil
}

func isWorse(a, b scanResult) bool {
	if order := cmp.Compare(rankOf(a.Severity), rankOf(b.Severity)); order != 0 {
		return order < 0
	}
	return a.text() < b.text()
}

func readReport(file string, clone filePath) ([]scanResult, error) {
	text, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	revision, err := os.ReadFile(revisionFile(file))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return readSARIF(text, clone, textutil.TrimSpace(string(revision)))
}

var hashForm = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)

// resolve looks up the commit of a revision. Only a hash is one: a branch would name another commit tomorrow.
func (s scan) resolve(ctx context.Context, revision string) error {
	if _, known := s.commits[revision]; known || revision == "" {
		return nil
	}
	s.commits[revision] = ""
	if !hashForm.MatchString(revision) {
		return nil
	}
	commit, err := s.rc.Git.ResolveCommit(ctx, revision)
	if _, unknown := errors.AsType[*exec.ExitError](err); unknown && ctx.Err() == nil {
		return nil
	}
	s.commits[revision] = commit
	return err
}

// commitOf returns the full hash of the scanned commit, or the revision as stated when the clone does not hold it.
func (s scan) commitOf(result scanResult) string {
	return cmp.Or(s.commits[result.Revision], result.Revision)
}

// sort puts the results at the head first, because the cap must not drop them for older ones, then the worst.
func (s scan) sort(results []scanResult) {
	old := func(r scanResult) int {
		if s.head != "" && s.commits[r.Revision] == s.head {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(results, func(a, b scanResult) int {
		if order := cmp.Or(
			cmp.Compare(old(a), old(b)),
			cmp.Compare(rankOf(a.Severity), rankOf(b.Severity)),
			cmp.Compare(a.Path, b.Path),
			cmp.Compare(a.RuleID, b.RuleID),
			cmp.Compare(a.Line.value, b.Line.value),
			cmp.Compare(a.Package, b.Package),
			cmp.Compare(a.Tool, b.Tool),
			cmp.Compare(a.Revision, b.Revision),
		); order != 0 {
			return order
		}
		return cmp.Compare(a.text(), b.text())
	})
}

func (s scan) note(ctx context.Context, result scanResult) (note.Draft, error) {
	repo := s.rc.Repo.Name
	commit := s.commitOf(result)
	tree, err := s.treeOf(ctx, s.commits[result.Revision])
	if err != nil {
		return note.Draft{}, err
	}
	locator, err := s.locate(ctx, result, commit, tree)
	if err != nil {
		return note.Draft{}, err
	}
	draft := note.Draft{
		Kind: "scan.finding", ValidFrom: tree.date, Locator: locator, Subjects: []note.Subject{note.About("repo", repo)},
	}
	payload := kind.ScanFinding{
		Tool: result.Tool, Revision: optional(commit), RuleID: result.RuleID, Severity: result.Severity,
		Message: result.Message, Package: optional(result.Package), Advisory: optional(result.Advisory), CVSS: result.CVSS,
		Level: result.Level,
	}
	if locator != nil {
		draft.Subjects = []note.Subject{note.About("file", locator.Path)}
		payload.Path = locator.Path
		if locator.Start > 0 {
			payload.Line = &locator.Start
		}
	}
	about, hint := "", ""
	if result.Package != "" {
		about = " in " + result.Package
	}
	if commit == "" {
		hint = " (revision of the scan unknown)"
	} else if commit != s.head {
		hint = fmt.Sprintf(" (scan of %s, not of head)", commit)
	}
	draft.Payload = payload
	draft.Summary = fmt.Sprintf("%s reports %s (%s)%s in %s%s.", result.Tool, result.RuleID, result.Severity, about,
		cmp.Or(payload.Path, repo), hint)
	return draft, nil
}

// treeOf returns the date and the files of a scanned commit. A commit that is not known holds always and has no files.
func (s scan) treeOf(ctx context.Context, commit string) (scannedTree, error) {
	if commit == "" {
		return scannedTree{date: note.Always}, nil
	}
	if tree, known := s.trees[commit]; known {
		return tree, nil
	}
	date, err := s.rc.Git.CommitDate(ctx, commit)
	if err != nil {
		return scannedTree{}, err
	}
	files, err := s.rc.Git.Tree(ctx, commit)
	if err != nil {
		return scannedTree{}, err
	}
	tree := scannedTree{date: date, blobs: make(map[string]string, len(files))}
	for _, file := range files {
		tree.blobs[file.Path] = file.Blob
	}
	s.trees[commit] = tree
	return tree, nil
}

// locate returns the place of a result, nil when the scanned commit does not have it: a note must not point to a line
// that is not there.
func (s scan) locate(ctx context.Context, result scanResult, commit string, tree scannedTree) (*note.Locator, error) {
	blob, ok := tree.blobs[result.Path]
	if !ok {
		return nil, nil
	}
	start, end := result.Line, result.End
	if !start.stated && !end.stated {
		return &note.Locator{Commit: commit, Path: result.Path}, nil
	}
	if !end.stated {
		end = start
	}
	if start.value < 1 || end.value < start.value {
		return nil, nil
	}
	count, known := s.lines[blob]
	if !known {
		raw, err := s.rc.Git.Blob(ctx, blob)
		if err != nil {
			return nil, err
		}
		count = countLines(raw)
		s.lines[blob] = count
	}
	if end.value > count {
		return nil, nil
	}
	return &note.Locator{Commit: commit, Path: result.Path, Start: start.value, End: end.value}, nil
}
