package code

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/syntax"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/finding"
)

// detectorDuplicates finds the same code in two production files, on tokens.
//
// How a file becomes tokens is written at syntax.Tokens: comments, white space, import and package statements go (they
// repeat everywhere and are no logic). Identifiers and literals stay as they are, so only code that is the same word for
// word counts. This finds copies, not renamed variants. How the copies are found is written at commonRuns.
//
// Lines: a run is cut to whole lines on both sides when at least duplicate_min_tokens tokens remain, and it does not
// start with a line of closing brackets, which belongs to the code before it. Otherwise the copy sits inside long lines,
// and the finding names the lines the run touches (whole_lines false). The two places can differ in their number of
// lines, because comments and line breaks do not count: the finding states the tokens and both line ranges.
//
// One finding per pair of files: the longest run, with the number and size of the other runs of the pair in the
// measures. See docs/adr/0042.
//
// Files above duplicate_max_file_bytes and files that are not production source are skipped. The tokens of a blob are
// kept for the round, so a file that two snapshots share is read once.
type detectorDuplicates struct {
	mu     sync.Mutex
	tokens *tokenTable
}

func (*detectorDuplicates) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "detector.duplicates", Version: "1.2.2", Type: thinker.Deterministic, Level: 2, Stage: 2, Frame: note.SnapshotFrame,
		Consumes: thinker.Own("repo.snapshot"),
		Produces: []string{"finding.candidate"},
	}
}

func (*detectorDuplicates) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	thresholds := rc.Repo.Ranking.Thresholds
	return struct {
		MinTokens int `json:"min_tokens"`
		MaxBytes  int `json:"max_bytes"`
		Cap       int `json:"cap"`
	}{thresholds.DuplicateMinTokens, thresholds.DuplicateMaxFileBytes, rc.Repo.Limits.MaxCandidatesPerDetector}, nil
}

// EndRound drops the tokens: they are many, and a round of checky watch seldom reads code.
func (d *detectorDuplicates) EndRound() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.tokens = nil
}

// table returns the tokens of this round. A run holds on to its table, because numbers of two tables do not compare.
func (d *detectorDuplicates) table() *tokenTable {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.tokens == nil {
		d.tokens = newTokenTable()
	}
	return d.tokens
}

func (d *detectorDuplicates) Run(ctx context.Context, rc *thinker.Run) error {
	snapshot, err := rc.One[kind.RepoSnapshot](ctx, "repo.snapshot")
	if err != nil || snapshot == nil {
		return err
	}
	tree, err := rc.Attachment[kind.SnapshotFiles](snapshot.Note)
	if err != nil {
		return err
	}
	thresholds := rc.Repo.Ranking.Thresholds
	var entries []kind.SnapshotFile
	skipped := 0
	for _, entry := range tree.Files {
		switch {
		case entry.Role != config.RoleProduction || !syntax.HasTokens(deref(entry.Language)):
		case entry.Size > int64(thresholds.DuplicateMaxFileBytes):
			skipped++
		default:
			entries = append(entries, entry)
		}
	}
	read, err := readTokens(ctx, rc, d.table(), entries)
	if err != nil {
		return err
	}
	runs, err := commonRuns(ctx, read, thresholds.DuplicateMinTokens)
	if err != nil {
		return err
	}
	pairs := pairsOf(runs)
	written, err := finding.Write(rc, duplicateDrafts(entries, pairs), snapshot.ID)
	if err != nil {
		return err
	}
	tokens := 0
	for _, file := range read {
		tokens += len(file.codes)
	}
	rc.Logf("%s: %d files, %d tokens, %d skipped for their size, %d common runs in %d pairs of files, %d findings",
		rc.Frame.Label, len(entries), tokens, skipped, len(runs), len(pairs), written[kind.DetectorDuplicates])
	return nil
}

// readTokens returns the tokens of every entry.
func readTokens(ctx context.Context, rc *thinker.Run, table *tokenTable, entries []kind.SnapshotFile) ([]*tokenFile, error) {
	read := make([]*tokenFile, len(entries))
	var missing []int
	var blobs []string
	for i, entry := range entries {
		if read[i] = table.file(tokenSource{*entry.Language, entry.Blob}); read[i] == nil {
			missing, blobs = append(missing, i), append(blobs, entry.Blob)
		}
	}
	err := eachBlob(ctx, rc.Git, blobs, func(_ context.Context, _ *syntax.Parser, i int, content func() ([]byte, error)) error {
		data, err := content()
		if err != nil {
			return err
		}
		entry := entries[missing[i]]
		read[missing[i]] = table.add(tokenSource{*entry.Language, entry.Blob}, syntax.Tokens(*entry.Language, data))
		return nil
	})
	return read, err
}

// pairsOf groups sorted runs by their two files.
func pairsOf(runs []commonRun) [][]commonRun {
	var pairs [][]commonRun
	for start, end := 0, 1; start < len(runs); end++ {
		if end == len(runs) || runs[end].a != runs[start].a || runs[end].b != runs[start].b {
			pairs = append(pairs, runs[start:end])
			start = end
		}
	}
	return pairs
}

// modulePair names the modules of two files in alphabetical order, "" for a file without one.
type modulePair [2]string

func modulePairOf(a, b kind.SnapshotFile) modulePair {
	first, second := deref(a.Module), deref(b.Module)
	return modulePair{min(first, second), max(first, second)}
}

// duplicateDrafts makes one finding per pair of files.
func duplicateDrafts(entries []kind.SnapshotFile, pairs [][]commonRun) []finding.Draft {
	filePairs, tokens := make(map[modulePair]int), make(map[modulePair]int)
	for _, runs := range pairs {
		modules := modulePairOf(entries[runs[0].a], entries[runs[0].b])
		filePairs[modules]++
		tokens[modules] += tokensOf(runs)
	}
	var drafts []finding.Draft
	for _, runs := range pairs {
		a, b := entries[runs[0].a], entries[runs[0].b]
		modules := modulePairOf(a, b)
		longest := slices.MaxFunc(runs, func(x, y commonRun) int {
			return cmp.Or(cmp.Compare(x.tokens, y.tokens), cmp.Compare(y.startA, x.startA), cmp.Compare(y.startB, x.startB))
		})
		draft := duplicateDraft(a.Path, b.Path, longest, len(runs))
		linesA, linesB := longest.endA-longest.startA+1, longest.endB-longest.startB+1
		draft.Finding.Measures = kind.ObjectOf(kind.DuplicateMeasures{
			Tokens: longest.tokens, Lines: min(linesA, linesB), LinesA: linesA, LinesB: linesB, WholeLines: longest.wholeLines,
			Runs: len(runs), TokensInAllRuns: tokensOf(runs), ModulePair: modules[:],
			FilePairsInModulePair: filePairs[modules], TokensInModulePair: tokens[modules],
		})
		draft.Finding.Modules = slices.DeleteFunc(slices.Compact(slices.Clone(modules[:])), func(name string) bool { return name == "" })
		drafts = append(drafts, draft)
	}
	return drafts
}

func tokensOf(runs []commonRun) int {
	sum := 0
	for _, run := range runs {
		sum += run.tokens
	}
	return sum
}

// duplicateDraft writes the texts and places of the longest run of a pair of files.
func duplicateDraft(pathA, pathB string, run commonRun, runs int) finding.Draft {
	nameA, nameB := finding.Name(pathA), finding.Name(pathB)
	if nameA == nameB {
		nameA, nameB = pathA, pathB
	}
	more := ""
	if runs > 1 {
		more = fmt.Sprintf("; the two files share %d such runs", runs)
	}
	var title, summary string
	if run.wholeLines {
		title = fmt.Sprintf("Duplicate code: lines %d to %d of %s and lines %d to %d of %s hold the same %d tokens",
			run.startA, run.endA, nameA, run.startB, run.endB, nameB, run.tokens)
		summary = fmt.Sprintf("%s lines %d to %d and %s lines %d to %d hold the same %d tokens%s.",
			pathA, run.startA, run.endA, pathB, run.startB, run.endB, run.tokens, more)
	} else {
		title = fmt.Sprintf("Duplicate code: %d tokens of %s (line %d) are also in %s (line %d)", run.tokens, nameA, run.startA, nameB, run.startB)
		summary = fmt.Sprintf("%s and %s share a run of %d tokens that starts inside line %d of the first and line %d of the second file%s.",
			pathA, pathB, run.tokens, run.startA, run.startB, more)
	}
	return finding.Draft{
		Key: fmt.Sprintf("%s:%d|%s:%d", pathA, run.startA, pathB, run.startB), Strength: []float64{float64(run.tokens)},
		Ties: []string{pathA, pathB}, Summary: summary, AboutFile: true,
		Finding: kind.FindingCandidate{
			Detector: kind.DetectorDuplicates, Category: kind.CategoryChangeRisk, Title: title, Files: []string{pathA, pathB},
			Locations: []kind.Location{
				{Path: pathA, Start: run.startA, End: run.endA, Role: fmt.Sprintf("same code as %s, lines %d to %d", nameB, run.startB, run.endB)},
				{Path: pathB, Start: run.startB, End: run.endB, Role: fmt.Sprintf("same code as %s, lines %d to %d", nameA, run.startA, run.endA)},
			},
		},
	}
}

// tokenFile is a file as numbers. Equal words have equal numbers.
type tokenFile struct {
	codes []uint32
	first []int32 // the line of every token
	last  []int32 // its last line: a text block or a template literal can span several
}

// startsLine reports whether a line starts at this token. A token behind the end of a literal over several lines is on
// that line but does not start it.
func (f *tokenFile) startsLine(i int) bool {
	return i < len(f.codes) && (i == 0 || f.first[i] != f.last[i-1])
}

// endsAt reports whether a line, or the file, ends in front of this position.
func (f *tokenFile) endsAt(i int) bool { return i == len(f.codes) || f.startsLine(i) }

type tokenSource struct{ language, blob string }

// tokenTable numbers the words of all files of a round and keeps the files.
type tokenTable struct {
	mu    sync.Mutex
	words map[string]uint32
	files map[tokenSource]*tokenFile
}

// closingWords do not start a run: a line of them belongs to the code before it. Their numbers are the first ones.
var closingWords = []string{"}", ")", "]", ";", ","}

func newTokenTable() *tokenTable {
	t := &tokenTable{words: make(map[string]uint32), files: make(map[tokenSource]*tokenFile)}
	for i, word := range closingWords {
		t.words[word] = uint32(i)
	}
	return t
}

func isClosing(code uint32) bool { return int(code) < len(closingWords) }

// file returns a kept file, or nil.
func (t *tokenTable) file(source tokenSource) *tokenFile {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.files[source]
}

func (t *tokenTable) add(source tokenSource, tokens []syntax.Token) *tokenFile {
	file := &tokenFile{codes: make([]uint32, len(tokens)), first: make([]int32, len(tokens)), last: make([]int32, len(tokens))}
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, token := range tokens {
		code, ok := t.words[token.Text]
		if !ok {
			code = uint32(len(t.words))
			t.words[strings.Clone(token.Text)] = code // the text of a token holds on to the text of its whole file
		}
		file.codes[i], file.first[i], file.last[i] = code, int32(token.Line), int32(token.End)
	}
	t.files[source] = file
	return file
}
