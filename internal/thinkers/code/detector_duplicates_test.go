package code

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/syntax"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const (
	invoiceReport = javaRoot + "/billing/service/InvoiceReport.java"
	stockReport   = javaRoot + "/inventory/service/StockReport.java"
)

func duplicateMeasures(t *testing.T, f kind.FindingCandidate) kind.DuplicateMeasures {
	t.Helper()
	measures, err := kind.DecodeObject[kind.DuplicateMeasures](f.Measures)
	if err != nil {
		t.Fatal(err)
	}
	return measures
}

func TestDetectorDuplicatesOnTheShop(t *testing.T) {
	t.Parallel()
	repo := shop(t)
	r := play(t, repo, &detectorDuplicates{})
	head := r.findings("head")

	t.Run("the planted copy", func(t *testing.T) {
		linesOf := func(path string) []string {
			data, err := os.ReadFile(filepath.Join(repo.Path, path))
			if err != nil {
				t.Fatal(err)
			}
			return strings.Split(string(data), "\n")
		}
		report, other := linesOf(stockReport), linesOf(invoiceReport)
		start := slices.Index(report, "        if (rows.size() > 0) {") + 1
		end := 0
		for i, line := range report {
			if line == "}" {
				end = i + 1
			}
		}
		n, ok := head[fmt.Sprintf("duplicates:%s:%d|%s:%d", invoiceReport, start, stockReport, start)]
		if !ok {
			t.Fatalf("not found among %v", slices.Collect(maps.Keys(head)))
		}
		p, m := n.Payload, duplicateMeasures(t, n.Payload)
		check(t, "category", p.Category, "change_risk")
		check(t, "files", p.Files, []string{invoiceReport, stockReport})
		check(t, "locations", p.Locations, []kind.Location{
			{Path: invoiceReport, Start: start, End: end, Role: fmt.Sprintf("same code as StockReport.java, lines %d to %d", start, end)},
			{Path: stockReport, Start: start, End: end, Role: fmt.Sprintf("same code as InvoiceReport.java, lines %d to %d", start, end)},
		})
		check(t, "lines", []int{m.Lines, m.LinesA, m.LinesB}, []int{end - start + 1, end - start + 1, end - start + 1})
		if m.Tokens <= 500 || !m.WholeLines || m.FilePairsInModulePair != 1 {
			t.Errorf("got %+v", m)
		}
		check(t, "modules", m.ModulePair, []string{"billing", "inventory"})
		check(t, "title", p.Title, fmt.Sprintf("Duplicate code: lines %d to %d of InvoiceReport.java and lines %d to %d of StockReport.java "+
			"hold the same %d tokens", start, end, start, end, m.Tokens))
		check(t, "summary", n.Summary, fmt.Sprintf("%s lines %d to %d and %s lines %d to %d hold the same %d tokens.",
			invoiceReport, start, end, stockReport, start, end, m.Tokens))
		// the line before the run differs in both files, and the lines of the run are the same
		if report[start-2] == other[start-2] || !slices.Equal(report[start-1:end], other[start-1:end]) {
			t.Error("the lines are not those of the copy")
		}
		for key := range r.findings("t0") {
			if strings.Contains(key, "Report.java") {
				t.Errorf("at t0: %s", key)
			}
		}
	})
	t.Run("one finding per pair of files counts the other runs", func(t *testing.T) {
		found := 0
		for key, n := range head {
			if !strings.Contains(key, invoiceService) || !strings.Contains(key, orderService) {
				continue
			}
			found++
			m := duplicateMeasures(t, n.Payload)
			if m.Runs < 2 || m.TokensInAllRuns <= m.Tokens || !strings.Contains(n.Summary, "; the two files share") {
				t.Errorf("got %q, %+v", n.Summary, m)
			}
		}
		check(t, "findings of the pair", found, 1)
	})
}

func TestDetectorDuplicatesSkipsLargeFiles(t *testing.T) {
	t.Parallel()
	repo := shop(t)
	repo.Ranking.Thresholds.DuplicateMaxFileBytes = 1000
	check(t, "findings", len(play(t, repo, &detectorDuplicates{}).findings("head")), 0)
}

// White space inside of a regular expression counts, so two of the three files are copies.
func TestDetectorDuplicatesKeepsRegularExpressionsWhole(t *testing.T) {
	t.Parallel()
	var assignments, afterBlocks strings.Builder
	for i := range 12 {
		fmt.Fprintf(&assignments, "const match%d = /a  b/.test(value);\n", i)
	}
	for i := range 13 {
		fmt.Fprintf(&afterBlocks, "if (ready) { observe(value%d); }\n/a  b/.test(value%d);\n", i, i)
	}
	for _, test := range []struct {
		name, text string
		tokens     int
	}{
		{"assignment", assignments.String(), 120},
		{"after a block", afterBlocks.String(), 234},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			const a, b, c = "client/app/orders/pattern-a.ts", "client/app/orders/pattern-b.ts", "client/app/orders/pattern-c.ts"
			repo := shop(t)
			repo.Ranking.Thresholds.DuplicateMinTokens = 120
			commit(t, repo.Path, "2026-10-20", map[string]string{a: test.text, b: strings.ReplaceAll(test.text, "/a  b/", "/a b/"), c: test.text})
			var found []kind.FindingCandidate
			for _, n := range play(t, repo, &detectorDuplicates{}).findings("head") {
				if strings.Contains(n.Payload.Files[0]+n.Payload.Files[1], "/pattern-") {
					found = append(found, n.Payload)
				}
			}
			if len(found) != 1 {
				t.Fatalf("%d findings", len(found))
			}
			check(t, "files", found[0].Files, []string{a, c})
			m := duplicateMeasures(t, found[0])
			check(t, "tokens", m.Tokens, test.tokens)
			check(t, "whole lines", m.WholeLines, true)
		})
	}
}

// tokenized reads files with one table, in their order.
func tokenized(language string, texts ...string) []*tokenFile {
	table := newTokenTable()
	var files []*tokenFile
	for i, text := range texts {
		files = append(files, table.add(tokenSource{language, fmt.Sprint(i)}, syntax.Tokens(language, []byte(text))))
	}
	return files
}

func runsOf(t *testing.T, files []*tokenFile, size int) []commonRun {
	t.Helper()
	runs, err := commonRuns(t.Context(), files, size)
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func statements(n int) string {
	var text strings.Builder
	for i := range n {
		fmt.Fprintf(&text, "int value%d = compute(%d, \"value\");\n", i, i)
	}
	return text.String()
}

func TestCommonRuns(t *testing.T) {
	t.Parallel()
	shared := statements(30)
	tokens := len(syntax.Tokens("java", []byte(shared)))
	var pieces []string
	for i := range 40 {
		pieces = append(pieces, fmt.Sprintf("int value%d = compute(%d);", i, i))
	}
	longLine := strings.Join(pieces, " ")
	increments := func(expression string) string {
		var text strings.Builder
		for i := range 20 {
			fmt.Fprintf(&text, "v%d = %s;\n", i, expression)
		}
		return text.String()
	}
	javaBlock := "\"\"\"\nimport a.b.C;\n// literal content\n\"\"\""
	template := "`\nimport a.b.C;\n// literal content\n`"
	cut := []string{"class A {\n" + shared + "}\n", "class B {\nint other = 1;\n" + shared + "void more() {}\n}\n"}
	for _, test := range []struct {
		name, language string
		texts          []string
		size           int
		want           []commonRun
	}{
		{
			"a run is cut to whole lines", "java", cut, 60,
			[]commonRun{{a: 0, b: 1, tokens: tokens, startA: 2, endA: 31, startB: 3, endB: 32, wholeLines: true}},
		},
		{"a run below the minimum", "java", cut, tokens + 1, nil},
		{
			"a run inside of one long line keeps its lines", "java",
			[]string{"class A { void first() { " + longLine + " } }\n", "class B {\n  void second() { " + longLine + " } }\n"}, 60,
			// "() {" in front of the statements and "} }" behind them are part of the run
			[]commonRun{{a: 0, b: 1, tokens: 40*8 + 5, startA: 1, endA: 1, startB: 2, endB: 2}},
		},
		{"++ belongs to its operand", "java", []string{increments("a++ + b"), increments("a + ++b")}, 120, nil},
		{
			"a text block ends on its last line", "java", []string{"A = " + javaBlock + ";\n", "B = " + javaBlock + ";\n"}, 3,
			[]commonRun{{a: 0, b: 1, tokens: 3, startA: 1, endA: 4, startB: 1, endB: 4}},
		},
		{
			"a template literal ends on its last line", "typescript", []string{"A = " + template + ";\n", "B = " + template + ";\n"}, 3,
			[]commonRun{{a: 0, b: 1, tokens: 3, startA: 1, endA: 4, startB: 1, endB: 4}},
		},
		{"no file", "java", nil, 60, nil},
		{"empty files", "java", []string{"", "// nothing\n"}, 60, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := runsOf(t, tokenized(test.language, test.texts...), test.size); !slices.Equal(got, test.want) {
				t.Errorf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestABlockCopiedManyTimesCostsOnePairPerFile(t *testing.T) {
	t.Parallel()
	var texts []string
	for i := range 12 {
		texts = append(texts, fmt.Sprintf("class F%d {\n%s}\n", i, statements(30)))
	}
	files := tokenized("java", texts...)
	runs := runsOf(t, files, 60)
	partners := make(map[int]map[int]bool)
	for _, run := range runs {
		if partners[run.b] == nil {
			partners[run.b] = make(map[int]bool)
		}
		partners[run.b][run.a] = true
	}
	if len(partners) != 11 {
		t.Errorf("%d files have a partner, want 11", len(partners))
	}
	for file, others := range partners {
		if len(others) != 1 {
			t.Errorf("file %d has %d partners, want 1 and not all before it", file, len(others))
		}
	}
	if again := runsOf(t, files, 60); !slices.Equal(runs, again) {
		t.Error("a second search finds other runs")
	}
}

func TestTokenFileKnowsWhereALineStarts(t *testing.T) {
	t.Parallel()
	file := tokenized("java", "package a.b;\n\nimport a.b.C;\nclass X {\n    String s = \"// no comment\"; // trailing\n}\n")[0]
	var starts, lines []int
	for i := range file.codes {
		if file.startsLine(i) {
			starts, lines = append(starts, i), append(lines, int(file.first[i]))
		}
	}
	check(t, "tokens", len(file.codes), 9) // class X { / String s = "..." ; / }
	check(t, "starts", starts, []int{0, 3, 8})
	check(t, "lines", lines, []int{4, 5, 6})
	again := tokenized("java", "class X {\nString s = \"// no comment\";\n}\n")[0]
	check(t, "numbers without the comments and imports", again.codes, file.codes)
}

func TestAPanicWhileFilesAreComparedIsAnError(t *testing.T) {
	t.Parallel()
	files := tokenized("java", "int a = 1; int b = 2;", "int a = 1; int b = 2;")
	files[1].first = nil // no input does this, it stands for a mistake in the comparison
	runs, err := commonRuns(t.Context(), files, 4)
	if _, ok := errors.AsType[*thinker.PanicError](err); !ok {
		t.Errorf("got %v, %v", runs, err)
	}
}
