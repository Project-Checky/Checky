package code

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"sync"

	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/syntax"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// dating finds out since when the tests of one file are switched off.
//
// git blame on the marker line at the snapshot commit names the commit that last changed the line. When the test of that
// name carries a marker in the version before that commit too, the commit only rewrote the marker (@Ignore became
// @Disabled, the line moved, the file was formatted), and the search goes on from that version. The finding states the
// author date (the day in UTC) and the hash of the first commit before which the test was not switched off. Git follows
// renames of the file. A test is found again by its name and the nested classes around it, so a commit that renames the
// test and rewrites its marker, or moves the marker between the class and its methods, ends the search with a date that
// is too young.
//
// The date is a lower bound ("at least since") in three cases. The history of the clone is cut at that commit. The
// commit changed more than cochange_max_files files and has no earlier version of the file, which is how a file looks
// that such a commit moved. Or the marker line did not belong to this test in the commit Git names: it stood on another
// test, and a later commit left it to this one without touching it. Then the date is that of the newest commit that is
// known to find the test switched off.
type dating struct {
	git     *gitrepo.Repo
	parser  *syntax.Parser
	grammar syntax.Grammar
	commit  string // of the snapshot
	large   func(ctx context.Context, commit string) (bool, error)

	versions map[gitrepo.FileVersion]map[string]int // version of the file -> test name -> marker line
}

// openMarker is a marker whose date is still looked for.
type openMarker struct {
	test  *kind.DisabledTest
	line  int                // to blame
	known *gitrepo.BlameLine // the commit before which the test is known to be off already, nil at first
}

func (d *dating) date(ctx context.Context, path string, markers []syntax.Marker) ([]kind.DisabledTest, error) {
	d.versions = make(map[gitrepo.FileVersion]map[string]int)
	tests := make([]kind.DisabledTest, len(markers))
	var open []openMarker
	for i, m := range markers {
		tests[i] = kind.DisabledTest{
			Path: path, Line: m.Line, Start: m.Start, End: m.End, Marker: m.Sign, Name: m.Name, Group: m.Group, Tests: m.Tests, Text: m.Text,
		}
		open = append(open, openMarker{test: &tests[i], line: m.Line})
	}
	todo := map[gitrepo.FileVersion][]openMarker{{Commit: d.commit, Path: path}: open}
	for len(todo) > 0 { // every round reads an older version of the file, so it ends
		earlier := make(map[gitrepo.FileVersion][]openMarker)
		for version, group := range todo {
			if err := d.step(ctx, version, group, earlier); err != nil {
				return nil, err
			}
		}
		todo = earlier
	}
	return tests, nil
}

// step dates the markers of one version of the file, or puts them into earlier.
func (d *dating) step(ctx context.Context, version gitrepo.FileVersion, group []openMarker, earlier map[gitrepo.FileVersion][]openMarker) error {
	var lines []int
	for _, m := range group {
		lines = append(lines, m.line)
	}
	slices.Sort(lines)
	blamed, err := d.git.Blame(ctx, version.Commit, version.Path, slices.Compact(lines))
	if err != nil {
		return err
	}
	for _, m := range group {
		entry := blamed[m.line]
		off, err := d.markersAt(ctx, gitrepo.FileVersion{Commit: entry.SHA, Path: entry.Path})
		if err != nil {
			return err
		}
		if off[m.test.Name] != entry.Line {
			// The line is older than the switch: the commit that wrote it put it on another test, and a later commit
			// left it to this one without touching it. The date is a lower bound from the newest commit that found the
			// test off: walk the commits of the file in between once a repository shows this.
			if err := d.lowerBound(ctx, m); err != nil {
				return err
			}
			continue
		}
		if entry.Previous != nil {
			before, err := d.markersAt(ctx, *entry.Previous)
			if err != nil {
				return err
			}
			if line, ok := before[m.test.Name]; ok { // the commit only rewrote the marker
				earlier[*entry.Previous] = append(earlier[*entry.Previous], openMarker{m.test, line, &entry})
				continue
			}
		}
		atLeast := entry.Boundary
		if !atLeast && entry.Previous == nil {
			if atLeast, err = d.large(ctx, entry.SHA); err != nil {
				return err
			}
		}
		m.test.Since, m.test.Commit, m.test.AtLeast = isotime.FromUnix(entry.AuthorTime), entry.SHA, atLeast
	}
	return nil
}

func (d *dating) lowerBound(ctx context.Context, m openMarker) error {
	m.test.AtLeast = true
	if m.known != nil {
		m.test.Since, m.test.Commit = isotime.FromUnix(m.known.AuthorTime), m.known.SHA
		return nil
	}
	date, err := d.git.CommitDate(ctx, d.commit)
	m.test.Since, m.test.Commit = date, d.commit
	return err
}

// markersAt returns the line of the marker of every test that is off in a version of the file.
func (d *dating) markersAt(ctx context.Context, version gitrepo.FileVersion) (map[string]int, error) {
	if known, ok := d.versions[version]; ok {
		return known, nil
	}
	data, err := d.git.File(ctx, version.Commit, version.Path)
	if err != nil {
		return nil, err
	}
	markers, err := d.parser.SwitchedOff(ctx, d.grammar, data)
	if err != nil {
		return nil, &parseError{err}
	}
	lines := make(map[string]int, len(markers))
	for _, m := range markers {
		lines[m.Name] = m.Line
	}
	d.versions[version] = lines
	return lines, nil
}

// parseError is a failure of the parser with one version of a file. It costs that file, an error of Git the run.
type parseError struct{ err error }

func (e *parseError) Error() string { return e.err.Error() }

func (e *parseError) Unwrap() error { return e.err }

// blameProcesses is how many files are dated at the same time: git blame reads a lot of history.
const blameProcesses = 8

// dateMarkers fills in the dated tests of every file.
func dateMarkers(ctx context.Context, rc *thinker.Run, files []markedFile, odd *unreadable) error {
	large := largeCommits(rc)
	pool := syntax.NewPool(min(blameProcesses, runtime.GOMAXPROCS(0)))
	return pool.Each(ctx, len(files), func(ctx context.Context, parser *syntax.Parser, i int) (err error) {
		file := &files[i]
		d := dating{git: rc.Git, parser: parser, grammar: file.grammar, commit: rc.Frame.Commit, large: large}
		file.dated, err = d.date(ctx, file.entry.Path, file.markers)
		if _, ok := errors.AsType[*parseError](err); ok {
			return odd.add(ctx, file.entry.Path, err)
		}
		return err
	})
}

// largeCommits returns a function that tells whether a commit changed more files than cochange_max_files. It is safe
// for concurrent use and asks Git once per commit.
func largeCommits(rc *thinker.Run) func(context.Context, string) (bool, error) {
	var mu sync.Mutex
	known := make(map[string]bool)
	return func(ctx context.Context, commit string) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		if large, ok := known[commit]; ok {
			return large, nil
		}
		files, err := rc.Git.CommitFiles(ctx, commit)
		if err != nil {
			return false, err
		}
		known[commit] = len(files) > rc.Repo.Limits.CochangeMaxFiles
		return known[commit], nil
	}
}
