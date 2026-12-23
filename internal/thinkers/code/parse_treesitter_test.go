package code

import (
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/syntax"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func TestParseTreesitterReadsEverySnapshot(t *testing.T) {
	t.Parallel()
	r := play(t, shop(t), &parseTreesitter{})
	head, t0 := r.at[kind.CodeSymbols]("code.symbols", "head"), r.at[kind.CodeSymbols]("code.symbols", "t0")
	p := head.Payload
	check(t, "counts at head", []int{p.Files, p.Parsed, p.Failed, p.SyntaxErrors}, []int{21, 21, 0, 0})
	check(t, "files by language and role", []int{p.ByLanguage["java"].Files, p.ByLanguage["typescript"].Files, p.ByRole["test"].Files}, []int{15, 6, 2})
	check(t, "files at t0", t0.Payload.Parsed, 19)

	// derived from its own snapshot only, although both snapshots are notes of the repo frame
	var snapshot string
	for _, n := range thinkertest.Notes[kind.RepoSnapshot](t, r.board, "repo.snapshot") {
		if n.Payload.Label == "head" {
			snapshot = n.ID
		}
	}
	relations, err := r.board.Outgoing(t.Context(), head.ID, board.RelationQuery{Type: note.DerivedFrom})
	if err != nil {
		t.Fatal(err)
	}
	if len(relations) != 1 || relations[0].Dst != snapshot {
		t.Errorf("derived from %+v, want %s", relations, snapshot)
	}

	files := r.attachment[kind.SymbolTable](head.Note).Files
	if _, ok := files["README.md"]; ok {
		t.Error("README.md is no source file")
	}
	if _, ok := files[componentTest]; !ok {
		t.Error("the spec is missing")
	}
	t.Run("java", func(t *testing.T) {
		now, before := files[orderService], r.attachment[kind.SymbolTable](t0.Note).Files[orderService]
		check(t, "language and package", []string{now.Language, now.Package}, []string{"java", "com.example.shop.orders.service"})
		check(t, "number of functions", []int{len(before.Functions), len(now.Functions)}, []int{10, 18})
		// a pricing method with n branches: 1 + n * (if + &&) + for + if
		sum, complexity := 0, make(map[string]int)
		for _, function := range now.Functions {
			sum += function.Complexity
			complexity[function.Name] = function.Complexity
		}
		check(t, "complexity", []int{complexity["price0"], complexity["price1"], complexity["price2"], complexity["price3"], complexity["place"]},
			[]int{9, 11, 13, 15, 1})
		if now.Complexity != sum || sum <= before.Complexity || now.LOC <= before.LOC {
			t.Errorf("complexity %d of %d, before %d; %d lines, before %d", now.Complexity, sum, before.Complexity, now.LOC, before.LOC)
		}
		check(t, "types", now.Types, []kind.TypeDecl{{Name: "OrderService", Qualified: "OrderService", Kind: "class", Start: 8, End: now.Types[0].End}})
		imports := make(map[string]int)
		for _, imp := range now.Imports {
			imports[imp.Name[strings.LastIndexByte(imp.Name, '.')+1:]] = imp.Line
		}
		check(t, "imports", imports, map[string]int{"Order": 3, "BillingApi": 4, "Strings": 5, "InvoiceService": 6})
		lines, _ := namedLines(now)
		check(t, "use of InvoiceService", lines["InvoiceService"], 11)
	})
	t.Run("typescript", func(t *testing.T) {
		file := files[component]
		check(t, "language", file.Language, "typescript")
		check(t, "imports", []string{file.Imports[0].Name, file.Imports[1].Name}, []string{"app/shared", "./order.model"})
		check(t, "functions", []kind.Function{
			{Name: file.Functions[0].Name, Complexity: file.Functions[0].Complexity},
			{Name: file.Functions[1].Name, Complexity: file.Functions[1].Complexity},
		}, []kind.Function{{Name: "constructor", Complexity: 1}, {Name: "load", Complexity: 2}})
		check(t, "kind of the re-export", files["client/app/shared/index.ts"].Imports[0].Kind, "export")
	})
}

func TestParseTreesitterRecordsAFileItCannotRead(t *testing.T) {
	t.Parallel()
	repo := shop(t)
	bench := thinkertest.NewBench(t, repo)
	commit := git(t, repo.Path, "2026-01-01", "rev-parse", "HEAD")
	language := new("java")
	bench.Give("head", note.Draft{
		Kind: "repo.snapshot", Summary: "Tree", Subjects: []note.Subject{note.About("repo", "shop")}, Locator: &note.Locator{Commit: commit},
		Payload: kind.RepoSnapshot{Label: "head", Commit: commit, Date: "2026-11-01T00:00:00Z", Files: 2},
		Attachment: kind.SnapshotFiles{Files: []kind.SnapshotFile{
			{Path: "Lost.java", Blob: strings.Repeat("0", 40), Language: language, Role: "production"},
			{Path: "Order.java", Blob: git(t, repo.Path, "2026-01-01", "rev-parse", "HEAD:"+orderService), Language: language, Role: "production"},
		}},
	})
	report := bench.Run(t, &parseTreesitter{})
	found := thinkertest.Notes[kind.CodeSymbols](t, bench.Board, "code.symbols")
	if len(found) != 1 {
		t.Fatalf("%d notes, %+v", len(found), report.Lines)
	}
	check(t, "read and failed", []int{found[0].Payload.Files, found[0].Payload.Parsed, found[0].Payload.Failed}, []int{2, 1, 1})
	for _, line := range report.Lines {
		if line.Frame == "head" {
			check(t, "refused items", line.Rejected, 1)
		}
	}
}

func TestSymbolCacheParsesABlobOnce(t *testing.T) {
	t.Parallel()
	folder := newClone(t)
	commit(t, folder, "2026-01-01", map[string]string{"A.java": "class A {}\n", "B.java": "class B {}\n", "C.java": "class C {}\n"})
	repo := openGit(t, folder)
	sourceOf := func(name string) source {
		return source{syntax.Java, git(t, folder, "2026-01-01", "rev-parse", "HEAD:"+name)}
	}
	a, b, c := sourceOf("A.java"), sourceOf("B.java"), sourceOf("C.java")

	var cache symbolCache
	first, err := cache.read(t.Context(), repo, []source{a, b, a})
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 || first[a].symbols.Types[0].Name != "A" {
		t.Errorf("got %+v", first)
	}
	second, err := cache.read(t.Context(), repo, []source{a, c})
	if err != nil {
		t.Fatal(err)
	}
	if second[a].symbols != first[a].symbols {
		t.Error("a kept file was parsed again")
	}

	cache.endRound()
	cache.endRound() // an idle round
	if _, err := cache.read(t.Context(), repo, []source{b}); err != nil {
		t.Fatal(err)
	}
	cache.endRound()
	if _, missing := cache.kept([]source{a, b, c}); len(missing) != 2 {
		t.Errorf("a round that used one file leaves %d of 3 to parse", len(missing))
	}
}
