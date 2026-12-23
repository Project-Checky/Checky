package code

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/syntax"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/finding"
)

const (
	shownMarkers  = 10  // shown as code per finding, the oldest first
	listedMarkers = 200 // in the details of a finding, the oldest first; the measures count all of them
)

// detectorDisabled finds tests that are switched off at a snapshot, per module, and since when.
//
// What counts as switched off, read from the test files of the snapshot with the parser:
//
//   - Java: @Disabled or @Ignore on a test method counts as one test. A test method carries @Test, another annotation
//     whose name ends in Test (@ParameterizedTest, @RepeatedTest), @TestFactory or @TestTemplate. A method with the
//     marker and without such an annotation counts too when nothing in the file calls it: its @Test gave way to the
//     marker. One that the file calls is a helper and does not count, and neither does a method that sets up or cleans
//     up (@BeforeEach, @AfterAll and their kin). On a class the marker counts the test methods inside that carry no
//     marker of their own. A class without a test method in the file (it inherits its tests) counts as one.
//   - Java, switched off by design and not counted: a method with @Override (it takes an inherited test out for one
//     subclass), a test without a statement in its body (there is nothing to enable), and a class that another test file
//     extends (the marker keeps the base class from running by itself, and the subclasses inherit its tests and run
//     them).
//   - TypeScript: it.skip, test.skip, xit and xtest with a title and a body count as one test, also in the form
//     it.skip.each(table)(title, body). describe.skip, xdescribe and the Playwright group test.describe.skip count the
//     tests inside that carry no marker of their own, and one when no test is found inside.
//
// Not counted, because the test still runs under a condition or was never switched off: assumeTrue and other
// assumptions, @EnabledIf..., @DisabledIf..., @DisabledOnOs and the other conditional annotations, @Tag, a quarantine
// such as @Flaky, it.skipIf, the Playwright forms test.skip(condition, reason) and test.skip() inside a test,
// test.fixme, it.todo, and a marker inside a comment.
//
// Not seen: JavaScript files (parse.treesitter has no grammar for them, TypeScript only), a skipped test whose title is
// no string (it.skip(name, body)) and it.concurrent.skip. "The file calls it" means the name stands before a bracket a
// second time, so a second method of that name, or the name in a comment, turns a test without @Test into a helper.
//
// Since when is written at dating.
//
// The text next to the marker is the text in the annotation. Without one it is what the line and block comments say that
// stand right above the test or between its annotations and its name (in TypeScript: right above the call). Without
// these it is the paragraphs of a Javadoc block right above that speak of the switch (a word that starts with disabl,
// ignor, skip or enabl): the other paragraphs say what the test does. The lines shown as code start at a comment above
// the marker. Whether a text is a reason is for the reader: "TODO: enable or remove the test" is a text too, and so is a
// headline comment that happens to stand there.
//
// One finding per module, with the key disabled_tests:<module>, so one more disabled test changes the finding and not
// its key. The module is the first subject, so rank.score reads reach and activity from the module tables of the module
// the tests belong to. Test files outside every module share one finding about these files, which has no reach and no
// activity. See docs/adr/0321.
type detectorDisabled struct{}

func (detectorDisabled) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "detector.disabled", Version: "1.1.0", Type: thinker.Deterministic, Level: 2, Stage: 4, Frame: note.SnapshotFrame,
		Consumes: thinker.Own("repo.snapshot"),
		Produces: []string{"finding.candidate"},
	}
}

// Fingerprint holds where the history of the clone starts: the dates come from it, and it is no note.
func (detectorDisabled) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	roots, err := rc.Git.Roots(ctx, rc.Frame.Commit)
	if err != nil {
		return nil, err
	}
	return struct {
		Cap           int      `json:"cap"`
		MaxFiles      int      `json:"max_files"`
		HistoryStarts []string `json:"history_starts"`
	}{rc.Repo.Limits.MaxCandidatesPerDetector, rc.Repo.Limits.CochangeMaxFiles, roots}, nil
}

func (detectorDisabled) Run(ctx context.Context, rc *thinker.Run) error {
	snapshot, err := rc.One[kind.RepoSnapshot](ctx, "repo.snapshot")
	if err != nil || snapshot == nil {
		return err
	}
	tree, err := rc.Attachment[kind.SnapshotFiles](snapshot.Note)
	if err != nil {
		return err
	}
	var odd unreadable
	marked, err := findMarkers(ctx, rc, tree.Files, &odd)
	if err != nil {
		return err
	}
	if err := dateMarkers(ctx, rc, marked, &odd); err != nil {
		return err
	}
	odd.report(rc, "finding.candidate")

	byModule := make(map[string][]kind.DisabledTest)
	total := 0
	for _, file := range marked {
		module := deref(file.entry.Module)
		for _, test := range file.dated {
			byModule[module] = append(byModule[module], test)
			total += test.Tests
		}
	}
	var drafts []finding.Draft
	for _, module := range slices.Sorted(maps.Keys(byModule)) {
		drafts = append(drafts, disabledDraft(module, byModule[module]))
	}
	written, err := finding.Write(rc, drafts, snapshot.ID)
	if err != nil {
		return err
	}
	rc.Logf("%s: %d tests switched off, %d findings", rc.Frame.Label, total, written[kind.DetectorDisabledTests])
	return nil
}

// markedFile is a test file with markers that switch tests off.
type markedFile struct {
	entry   kind.SnapshotFile
	grammar syntax.Grammar
	markers []syntax.Marker
	dated   []kind.DisabledTest
}

// findMarkers returns the test files with a marker, in the order of the snapshot.
func findMarkers(ctx context.Context, rc *thinker.Run, tree []kind.SnapshotFile, odd *unreadable) ([]markedFile, error) {
	var tests []markedFile
	var blobs []string
	for _, entry := range tree {
		grammar, ok := syntax.GrammarOf(entry.Path)
		if ok && entry.Role == config.RoleTest && deref(entry.Language) != "" {
			tests = append(tests, markedFile{entry: entry, grammar: grammar})
			blobs = append(blobs, entry.Blob)
		}
	}
	extended := make([][]string, len(tests))
	err := eachBlob(ctx, rc.Git, blobs, func(ctx context.Context, parser *syntax.Parser, i int, read func() ([]byte, error)) error {
		data, err := read()
		if err != nil {
			return err
		}
		if tests[i].grammar == syntax.Java {
			extended[i] = extendedClasses(data)
		}
		if tests[i].markers, err = parser.SwitchedOff(ctx, tests[i].grammar, data); err != nil {
			return odd.add(ctx, tests[i].entry.Path, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	baseClasses := make(map[string]bool)
	for _, names := range extended {
		for _, name := range names {
			baseClasses[name] = true
		}
	}
	for i := range tests {
		if tests[i].grammar != syntax.Java {
			continue
		}
		// The marker on a class that test files extend keeps the base class from running by itself. The subclasses
		// inherit its tests and run them, so it switches nothing off.
		tests[i].markers = slices.DeleteFunc(tests[i].markers, func(m syntax.Marker) bool {
			return m.Group && baseClasses[m.Name[strings.LastIndexByte(m.Name, '.')+1:]]
		})
	}
	return slices.DeleteFunc(tests, func(file markedFile) bool { return len(file.markers) == 0 }), nil
}

var superclass = regexp.MustCompile(`^extends[\s\v]+(?:\w+\.)*(\w+)`)

// extendedClasses returns the names behind "extends" in a Java file, without their packages.
func extendedClasses(data []byte) []string {
	var names []string
	// a plain search for the word is many times faster than a pattern that starts with a word boundary
	for at := 0; ; {
		next := bytes.Index(data[at:], []byte("extends"))
		if next < 0 {
			return names
		}
		at += next
		if at == 0 || !isWordByte(data[at-1]) {
			if match := superclass.FindSubmatchIndex(data[at:]); match != nil {
				names = append(names, string(data[at+match[2]:at+match[3]]))
				at += match[1]
				continue
			}
		}
		at += len("extends")
	}
}

func isWordByte(b byte) bool {
	return b == '_' || '0' <= b && b <= '9' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z'
}

// disabledDraft makes the finding of one module, "" for the test files outside every module.
func disabledDraft(module string, found []kind.DisabledTest) finding.Draft {
	slices.SortStableFunc(found, func(a, b kind.DisabledTest) int {
		return cmp.Or(cmp.Compare(a.Since, b.Since), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line))
	})
	oldest := found[0]
	tests, withoutText, atLeast := 0, 0, false
	perFile := make(map[string]int)
	for _, test := range found {
		tests += test.Tests
		perFile[test.Path] += test.Tests
		if test.Text == "" {
			withoutText += test.Tests
		}
		// one marker with a lower bound can hide an older date than the oldest exact one
		atLeast = atLeast || test.AtLeast
	}
	paths := slices.SortedFunc(maps.Keys(perFile), func(a, b string) int {
		return cmp.Or(cmp.Compare(perFile[b], perFile[a]), cmp.Compare(a, b))
	})
	first := ""
	if tests > 1 {
		first = "the oldest "
	}
	title := fmt.Sprintf("%s switched off in %s, %s%s",
		textutil.Count(tests, "test"), cmp.Or(module, "test files outside every module"), first, sinceText(oldest, atLeast))
	draft := finding.Draft{
		Key: cmp.Or(module, "(no module)"), Strength: []float64{float64(tests)},
		Summary: fmt.Sprintf("%s. %s", title, textNote(tests, withoutText, len(paths))), AboutFile: module == "",
		Finding: kind.FindingCandidate{
			Detector: kind.DetectorDisabledTests, Category: kind.CategoryTesting, Title: title,
			// stated without a model, so the page can show a next step for every such finding
			Action: fmt.Sprintf("Decide for each test: enable it again, delete it, or write next to the marker why it stays off. "+
				"Start with the oldest, %s in %s.", oldest.Name, finding.Name(oldest.Path)),
			Measures: kind.ObjectOf(kind.DisabledTestsMeasures{
				Tests: tests, Markers: len(found), TestFiles: len(paths), WithoutText: withoutText, OldestSince: oldest.Since,
				OldestIsLowerBound: atLeast,
			}),
			Files:   paths,
			Details: kind.ObjectOf(kind.DisabledTestsDetails{Tests: found[:min(len(found), listedMarkers)]}),
		},
	}
	if module != "" {
		draft.Finding.Modules = []string{module}
	}
	for _, test := range found[:min(len(found), shownMarkers)] {
		draft.Finding.Locations = append(draft.Finding.Locations, kind.Location{Path: test.Path, Start: test.Start, End: test.End, Role: roleText(test)})
	}
	return draft
}

// textNote says how many of the tests have a text next to their marker.
func textNote(tests, withoutText, testFiles int) string {
	if tests == 1 {
		if withoutText > 0 {
			return "It has no text next to the marker."
		}
		return "It has a text next to the marker."
	}
	var share string
	switch withoutText {
	case 0:
		share = "Each has a"
	case tests:
		share = "None has a"
	default:
		share = fmt.Sprintf("%d of them %s no", withoutText, textutil.Plural(withoutText, "has", "have"))
	}
	return fmt.Sprintf("They are in %s. %s text next to the marker.", textutil.Count(testFiles, "test file"), share)
}

func sinceText(test kind.DisabledTest, atLeast bool) string {
	since := "since " + textutil.Truncate(test.Since, len("2006-01-02"))
	if atLeast {
		return "at least " + since
	}
	return since
}

func roleText(test kind.DisabledTest) string {
	name := test.Name
	if test.Tests > 1 {
		name += fmt.Sprintf(" (%d tests)", test.Tests)
	}
	text := "no text next to the marker"
	if test.Text != "" {
		text = "next to the marker: " + test.Text
	}
	return fmt.Sprintf("%s: switched off %s (%s), %s", name, sinceText(test, test.AtLeast), textutil.Truncate(test.Commit, 10), text)
}
