package code

import (
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/syntax"
)

type edges map[filePair]reference

// named returns the edges of a graph note with paths in place of the indexes.
func named(graph kind.FileGraph, list []kind.FileEdge) edges {
	found := make(edges)
	for _, e := range list {
		found[filePair{graph.Files[e.Src()], graph.Files[e.Dst()]}] = reference{e[3], e.Line()}
	}
	return found
}

func checkEdges(t *testing.T, got, want edges) {
	t.Helper()
	for pair, ref := range want {
		if found, ok := got[pair]; !ok || found != ref {
			t.Errorf("%s -> %s: got %+v (found: %t), want %+v", pair.src, pair.dst, found, ok, ref)
		}
	}
}

func checkSameEdges(t *testing.T, got, want edges) {
	t.Helper()
	checkEdges(t, got, want)
	if len(got) != len(want) {
		t.Errorf("got %d edges, want %d: %+v", len(got), len(want), got)
	}
}

func TestResolveImportsOnTheShop(t *testing.T) {
	t.Parallel()
	r := play(t, shop(t), &parseTreesitter{}, resolveImports{})
	n := r.at[kind.DependencyGraph]("code.dependency_graph", "head")
	before := r.at[kind.DependencyGraph]("code.dependency_graph", "t0")
	graph := r.attachment[kind.FileGraph](n.Note)
	head := named(graph, graph.Edges)

	t.Run("summary", func(t *testing.T) {
		check(t, "summary", n.Summary, "Dependency graph of shop at head: 8 modules, 11 module edges, 20 file edges, resolution rate 100.0%")
		check(t, "edges", []int{n.Payload.FileEdges, len(head), n.Payload.TestEdges}, []int{20, 20, 2})
		check(t, "one entry per file", []int{len(graph.FileModule), len(graph.FileTest)}, []int{len(graph.Files), len(graph.Files)})
	})
	t.Run("modules", func(t *testing.T) {
		type size struct {
			group string
			files int
		}
		sizes, lines := make(map[string]size), make(map[string]int)
		for _, m := range n.Payload.Modules {
			sizes[m.Name], lines[m.Name] = size{m.Group, m.Files}, m.LOC
		}
		check(t, "names", graph.Modules, []string{
			"billing", "client-billing", "client-orders", "client-shared", "inventory", "notifications", "orders", "shared",
		})
		if len(sizes) != 8 || sizes["orders"] != (size{"server", 5}) || sizes["client-orders"] != (size{"client", 2}) { // the spec is a test
			t.Errorf("got %+v", sizes)
		}
		if lines["orders"] <= lines["shared"] || lines["shared"] == 0 {
			t.Errorf("lines %+v", lines)
		}
		for i, file := range graph.Files {
			switch file {
			case orderService:
				check(t, "module of the service", []any{graph.Modules[graph.FileModule[i]], graph.FileTest[i]}, []any{"orders", 0})
			case orderTest:
				check(t, "module of the test", []int{graph.FileModule[i], graph.FileTest[i]}, []int{-1, 1})
			}
		}
	})
	t.Run("the cycle is closed after the cutoff", func(t *testing.T) {
		checkEdges(t, head, edges{{orderService, invoiceService}: {0, 6}, {invoiceService, orderService}: {0, 4}})
		weights := func(p kind.DependencyGraph) map[string]int {
			found := make(map[string]int)
			for _, e := range p.ModuleEdges {
				found[e.Src+" "+e.Dst] = e.Weight
			}
			return found
		}
		then, now := weights(before.Payload), weights(n.Payload)
		// at t0 only orders uses billing, through its api
		check(t, "weights", []int{
			then["orders billing"], then["billing orders"], then["notifications billing"],
			now["orders billing"], now["billing orders"], now["notifications billing"],
		}, []int{1, 0, 0, 2, 2, now["notifications billing"]})
		if now["notifications billing"] == 0 {
			t.Error("notifications does not use billing at head")
		}
		for _, e := range n.Payload.ModuleEdges {
			if e.Src == "billing" && e.Dst == "orders" {
				check(t, "samples", e.Samples, []kind.FileReference{
					{SrcFile: invoiceService, DstFile: javaRoot + "/orders/domain/Order.java", Line: 3},
					{SrcFile: invoiceService, DstFile: orderService, Line: 4},
				})
			}
		}
	})
	t.Run("rules that can be wrong", func(t *testing.T) {
		checkEdges(t, head, edges{
			// import com.example.shop.orders.domain.*; and the file uses the type Order
			{javaRoot + "/inventory/service/StockService.java", javaRoot + "/orders/domain/Order.java"}: {1, 3},
			// new TaxCalculator() without an import: the line is that of the use
			{invoiceService, javaRoot + "/billing/service/TaxCalculator.java"}: {1, 11},
			{orderService, javaRoot + "/orders/domain/Order.java"}:             {0, 3},
		})
	})
	t.Run("typescript", func(t *testing.T) {
		const invoice, shared = "client/app/billing/invoice.component.ts", "client/app/shared/"
		checkEdges(t, head, edges{
			{component, shared + "index.ts"}:                 {1, 1}, // the alias "app/shared" lands on the index file
			{shared + "index.ts", shared + "api.service.ts"}: {0, 1}, // the re-export
			{component, "client/app/orders/order.model.ts"}:  {0, 2},
			{invoice, "client/app/orders/order.model.ts"}:    {0, 1},
			{invoice, shared + "api.service.ts"}:             {0, 2}, // an alias with a file behind it
		})
	})
	t.Run("edges of tests are separate", func(t *testing.T) {
		checkSameEdges(t, named(graph, graph.TestEdges), edges{{componentTest, component}: {0, 1}, {orderTest, orderService}: {0, 3}})
	})
	t.Run("resolution", func(t *testing.T) {
		for _, p := range []kind.DependencyGraph{before.Payload, n.Payload} {
			if p.Resolution.Rate != 1 || p.Resolution.Unresolved != 0 || len(p.Resolution.UnresolvedExamples) != 0 {
				t.Errorf("got %+v", p.Resolution)
			}
		}
		// external: the Spring wildcard import and JUnit. heuristic: a wildcard, an access inside a package, an index file
		check(t, "by language", n.Payload.Resolution.ByLanguage, map[string]kind.ResolutionCounts{
			"java":       {Resolved: 14, Heuristic: 2, External: 2, Rate: 1},
			"typescript": {Resolved: 5, Heuristic: 1, Rate: 1},
		})
		check(t, "total", n.Payload.Resolution.ResolutionCounts, kind.ResolutionCounts{Resolved: 19, Heuristic: 3, External: 2, Rate: 1})
	})
}

func TestResolveImportsRecordsABrokenTSConfig(t *testing.T) {
	t.Parallel()
	repo := shop(t)
	commit(t, repo.Path, "2026-11-02", map[string]string{"tsconfig.json": "{ this is not JSON"})
	r := play(t, repo, &parseTreesitter{}, resolveImports{})
	check(t, "refused items", []int{r.rejected("resolve.imports", "head"), r.rejected("resolve.imports", "t0")}, []int{1, 0})
	// without the alias "app/*" the two imports through it look like packages. The relative ones still resolve
	check(t, "typescript", r.at[kind.DependencyGraph]("code.dependency_graph", "head").Payload.Resolution.ByLanguage["typescript"],
		kind.ResolutionCounts{Resolved: 4, External: 2, Rate: 1})
}

// parsed returns the files of a small repository. The module of a file is its first folder.
func parsed(t *testing.T, texts map[string]string, tests ...string) *sources {
	t.Helper()
	layout, err := config.NewLayout(kind.ModuleMap{
		Patterns:    []kind.ModulePattern{{Pattern: "{module}/**", Name: "{module}"}},
		SourceRoots: []kind.SourceRoot{{Path: "*", Role: config.RoleProduction}}, TestPatterns: tests,
		Languages: []string{"java", "typescript", "go", "php"},
	})
	if err != nil {
		t.Fatal(err)
	}
	files, parser := make(map[string]kind.FileSymbols), syntax.NewParser()
	for path, text := range texts {
		grammar, ok := syntax.GrammarOf(path)
		if !ok {
			t.Fatalf("no grammar reads %s", path)
		}
		symbols, err := parser.Symbols(t.Context(), grammar, []byte(text))
		if err != nil {
			t.Fatal(err)
		}
		symbols.Language = layout.Language(path)
		files[path] = symbols.FileSymbols
	}
	return newSources(files, layout)
}

func resolveJava(t *testing.T, texts map[string]string, tests ...string) (edges, kind.Resolution) {
	t.Helper()
	graph := newFileGraph()
	newJavaResolver(parsed(t, texts, tests...)).resolve(graph)
	return graph.edges, graph.resolution()
}

func TestJavaImports(t *testing.T) {
	t.Parallel()
	const target = "m1/a/Target.java"
	dup := map[string]string{
		"m1/a/Dup.java":  "package a;\npublic class Dup {}\n",
		"m2/a/Dup.java":  "package a;\npublic class Dup {}\n",
		"m2/b/Near.java": "package b;\nimport a.Dup;\nclass Near { Dup d; }\n",
		"m3/c/Far.java":  "package c;\nimport a.Dup;\nclass Far { Dup d; }\n",
	}
	bench := map[string]string{
		"m/a/Bench.java":   "package a;\nimport t.Channel;\nclass Bench { Channel c; }\n",
		"m/t/Channel.java": "package t;\npublic class Channel {}\n",
	}
	twoChannels := map[string]string{"n/t/Channel.java": "package t;\npublic class Channel {}\n"}
	farBench := map[string]string{"o/b/Far.java": "package b;\nimport t.Channel;\nclass Far { Channel c; }\n"}
	for path, text := range bench {
		twoChannels[path] = text
	}
	for path, text := range twoChannels {
		farBench[path] = text
	}
	for _, test := range []struct {
		name      string
		files     map[string]string
		tests     []string
		want      edges
		counts    kind.ResolutionCounts
		ambiguous int
		examples  []kind.UnresolvedImport
	}{
		{
			// a.Missing points into a package of the repository and stays open. org.lib and a.gen are not in it
			name: "static, nested and unknown imports",
			files: map[string]string{
				"m1/a/Util.java": "package a;\npublic class Util { public static class Inner {} public static void f() {} }\n",
				"m2/b/User.java": "package b;\nimport static a.Util.f;\nimport a.Util.Inner;\nimport static a.Util.*;\n" +
					"import a.Missing;\nimport org.lib.Thing;\nimport a.gen.Proto;\nclass User { Inner i; }\n",
			},
			want:     edges{{"m2/b/User.java", "m1/a/Util.java"}: {0, 2}}, // one edge per pair of files, the first line
			counts:   kind.ResolutionCounts{Resolved: 3, Unresolved: 1, External: 2, Rate: 0.75},
			examples: []kind.UnresolvedImport{{File: "m2/b/User.java", Line: 5, Name: "a.Missing"}},
		},
		{
			name: "a split import cites the line of the type name",
			files: map[string]string{
				"m/a/Keys.java":      "package a;\npublic class Keys { public static final int LIMIT = 1; }\n",
				"m/a/deep/Name.java": "package a.deep;\npublic class Name {}\n",
				"m/b/User.java":      "package b;\nimport a.deep\n    .Name;\nimport static a.Keys\n    .LIMIT;\nclass User {}\n",
			},
			want:   edges{{"m/b/User.java", "m/a/deep/Name.java"}: {0, 3}, {"m/b/User.java", "m/a/Keys.java"}: {0, 4}},
			counts: kind.ResolutionCounts{Resolved: 2, Rate: 1},
		},
		{
			name: "of two files with the type the same module wins, else the choice stays open", files: dup,
			want:   edges{{"m2/b/Near.java", "m2/a/Dup.java"}: {0, 2}},
			counts: kind.ResolutionCounts{Resolved: 1, Unresolved: 1, Rate: 0.5}, ambiguous: 1,
			examples: []kind.UnresolvedImport{{File: "m3/c/Far.java", Line: 2, Name: "a.Dup"}},
		},
		{
			name: "of two files with the type production code takes the production file", files: dup, tests: []string{"m2/a/Dup.java"},
			want:   edges{{"m2/b/Near.java", "m1/a/Dup.java"}: {0, 2}, {"m3/c/Far.java", "m1/a/Dup.java"}: {0, 2}},
			counts: kind.ResolutionCounts{Resolved: 2, Rate: 1},
		},
		{
			name: "production code never resolves to a test file", tests: []string{"m/a/Fixture.java"},
			files: map[string]string{
				"m/a/Prod.java":    "package a;\nclass Prod { Helper h; Fixture f; }\n",
				"m/a/Helper.java":  "package a;\nclass Helper {}\n",
				"m/a/Fixture.java": "package a;\nclass Fixture { Prod p; }\n",
			},
			want:   edges{{"m/a/Prod.java", "m/a/Helper.java"}: {1, 2}, {"m/a/Fixture.java", "m/a/Prod.java"}: {1, 2}},
			counts: kind.ResolutionCounts{Heuristic: 2, Rate: 1},
		},
		{
			name: "a type of test code alone is open but not ambiguous", files: bench, tests: []string{"m/t/Channel.java"},
			counts:   kind.ResolutionCounts{Unresolved: 1},
			examples: []kind.UnresolvedImport{{File: "m/a/Bench.java", Line: 2, Name: "t.Channel"}},
		},
		{
			name: "two types of test code leave production code none", files: twoChannels, tests: []string{"*/t/Channel.java"},
			counts:   kind.ResolutionCounts{Unresolved: 1},
			examples: []kind.UnresolvedImport{{File: "m/a/Bench.java", Line: 2, Name: "t.Channel"}},
		},
		{
			name: "two types of test code are a choice for a test", files: farBench, tests: []string{"*/t/Channel.java", "o/b/Far.java"},
			counts: kind.ResolutionCounts{Unresolved: 2}, ambiguous: 1,
			examples: []kind.UnresolvedImport{{File: "m/a/Bench.java", Line: 2, Name: "t.Channel"}, {File: "o/b/Far.java", Line: 2, Name: "t.Channel"}},
		},
		{
			// a use in code keeps the edge, and so does an import that nothing names: only the comment case is dropped
			name: "an import that only a comment uses is no edge",
			files: map[string]string{
				target:           "package a;\npublic class Target { public void run() {} }\n",
				"m2/b/Doc.java":  "package b;\nimport a.Target;\n/** See {@link Target#run()}. */\nclass Doc {}\n",
				"m2/b/Line.java": "package b;\nimport a.Target;\n// Target does the work\nclass Line {}\n",
				"m2/b/Both.java": "package b;\nimport a.Target;\n/** Wraps a {@link Target}. */\nclass Both { Target t; }\n",
				"m2/b/Dead.java": "package b;\nimport a.Target;\nclass Dead {}\n",
			},
			want:   edges{{"m2/b/Both.java", target}: {0, 2}, {"m2/b/Dead.java", target}: {0, 2}},
			counts: kind.ResolutionCounts{Resolved: 2, CommentOnly: 2, Rate: 1},
		},
		{
			name: "a wildcard import without a use stays open",
			files: map[string]string{
				"m/a/One.java": "package a;\npublic class One {}\n",
				"m/b/Two.java": "package b;\nimport a.*;\nimport java.util.*;\nclass Two { List<String> x; }\n",
			},
			counts:   kind.ResolutionCounts{Unresolved: 1, External: 1},
			examples: []kind.UnresolvedImport{{File: "m/b/Two.java", Line: 2, Name: "a.*"}},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got, resolution := resolveJava(t, test.files, test.tests...)
			checkSameEdges(t, got, test.want)
			check(t, "counts", resolution.ByLanguage["java"], test.counts)
			check(t, "total", resolution.ResolutionCounts, test.counts)
			check(t, "ambiguous", resolution.Ambiguous, test.ambiguous)
			check(t, "examples", resolution.UnresolvedExamples, test.examples)
		})
	}
}

const phpOrder = `<?php
namespace Shop\Orders;

use Shop\Billing\Invoice;
use Shop\Util\{Strings, Clock as C};
use function Shop\helper;

final class Order extends Base implements Countable {
    use Logs;
    public function total(int $a): ?Money {
        if ($a > 1 && $a < 3) { return new Money(); }
        foreach ($this->lines as $line) { }
        return \Shop\Tax\Rate::of(Strings::trim($a)) ?? Sibling::ONE;
    }
    abstract public function open();
}
`

func TestPHPNamesResolveLikeJava(t *testing.T) {
	t.Parallel()
	graph := newFileGraph()
	newPHPResolver(parsed(t, map[string]string{
		"src/Orders/Order.php":    phpOrder,
		"src/Orders/Money.php":    "<?php\nnamespace Shop\\Orders;\nclass Money {}\n",
		"src/Billing/Invoice.php": "<?php\nnamespace Shop\\Billing;\nclass Invoice {}\n",
		"src/Util/Strings.php":    "<?php\nnamespace Shop\\Util;\nclass Strings {}\n",
		"src/Tax/Rate.php":        "<?php\nnamespace Shop\\Tax;\nclass Rate {}\n",
		"src/Shop.php":            "<?php\nnamespace Shop;\nuse Shop\\Pcre\\Preg;\nclass Shop { function f() { throw new \\RuntimeException(); } }\n",
		"src/legacy.php":          "<?php\nclass Legacy {}\n",
	})).resolve(graph)
	checkSameEdges(t, graph.edges, edges{
		{"src/Orders/Order.php", "src/Billing/Invoice.php"}: {0, 4},
		{"src/Orders/Order.php", "src/Util/Strings.php"}:    {0, 5},
		{"src/Orders/Order.php", "src/Tax/Rate.php"}:        {0, 13}, // a name written in full
		{"src/Orders/Order.php", "src/Orders/Money.php"}:    {1, 10}, // the same namespace, no use clause
	})
	// Shop\Util\Clock points into a namespace of the repository and has no file. Shop\Pcre is a library that shares the
	// first segment with the repository, \RuntimeException is built in
	check(t, "counts", graph.resolution().ByLanguage["php"], kind.ResolutionCounts{Resolved: 3, Heuristic: 1, Unresolved: 1, External: 2, Rate: 0.8})
}

const goOrder = `package orders

import (
    "fmt"
    billing "example.com/shop/billing"
    _ "example.com/shop/side"
)

const Limit = 3

type Order struct{ invoice billing.Invoice }

func (o *Order) Total(a int) error {
    if a > 1 && a < Limit {
        return nil
    }
    for i := range a {
        switch i {
        case 1:
        }
    }
    return billing.Charge(helper(a))
}
`

func TestGoImports(t *testing.T) {
	t.Parallel()
	t.Run("the file that declares the used name", func(t *testing.T) {
		t.Parallel()
		graph := newFileGraph()
		newGoResolver(parsed(t, map[string]string{
			"orders/order.go":      goOrder,
			"orders/helper.go":     "package orders\nfunc helper(a int) int { return a }\n",
			"orders/order_test.go": "package orders\nfunc helper(a int) int { return 0 }\nfunc TestTotal() { var o Order; _ = o }\n",
			"billing/invoice.go":   "package billing\ntype Invoice struct{}\n",
			"billing/charge.go":    "package billing\nfunc Charge(a int) error { return nil }\n",
			"billing/unused.go":    "package billing\nfunc Refund() {}\n",
			"side/side.go":         "package side\nfunc init() {}\n",
			"side/other.go":        "package side\nfunc Unused() {}\n",
		}, "**/*_test.go"), map[string]string{"example.com/shop": ""}).resolve(graph)
		checkSameEdges(t, graph.edges, edges{
			{"orders/order.go", "billing/charge.go"}:    {0, 22},
			{"orders/order.go", "billing/invoice.go"}:   {0, 11},
			{"orders/order.go", "orders/helper.go"}:     {1, 22}, // a name of the own package needs no import
			{"orders/order.go", "side/side.go"}:         {0, 6},  // a blank import runs the init functions
			{"orders/order_test.go", "orders/order.go"}: {1, 3},
		})
		check(t, "counts", graph.resolution().ByLanguage["go"], kind.ResolutionCounts{Resolved: 2, External: 1, Heuristic: 2, Rate: 1})
	})
	t.Run("a module in a folder", func(t *testing.T) {
		t.Parallel()
		graph := newFileGraph()
		newGoResolver(parsed(t, map[string]string{
			"tools/cmd/main.go": "package main\nimport \"example.com/tools/lib\"\nfunc main() { lib.Run() }\n",
			"tools/lib/run.go":  "package lib\nfunc Run() {}\n",
		}), map[string]string{"example.com/tools": "tools"}).resolve(graph)
		checkSameEdges(t, graph.edges, edges{{"tools/cmd/main.go", "tools/lib/run.go"}: {0, 3}})
	})
}

func resolveTypeScript(t *testing.T, texts map[string]string, tsconfig string, settings kind.TypeScript, others ...string) (edges, kind.Resolution) {
	t.Helper()
	options, err := parseTSConfig(tsconfig)
	if err != nil {
		t.Fatal(err)
	}
	tree := make(map[string]bool)
	for path := range texts {
		tree[path] = true
	}
	for _, path := range others {
		tree[path] = true
	}
	graph := newFileGraph()
	newTypeScriptResolver(parsed(t, texts), tree, settings, options).resolve(graph)
	return graph.edges, graph.resolution()
}

func TestTypeScriptImports(t *testing.T) {
	t.Parallel()
	t.Run("every class of import", func(t *testing.T) {
		t.Parallel()
		got, resolution := resolveTypeScript(t, map[string]string{
			"src/app/a/a.ts": strings.Join([]string{
				"import { B } from 'app/b/b';", "import { I } from 'app/c';", "import x from 'lodash';", "import { U } from '@ui/kit/button';",
				"import data from './data.json';", "import { G } from 'app/gen/api';", "import { M } from './missing';",
				"import { T } from 'app/c/index';", "",
			}, "\n"),
			"src/app/b/b.ts":     "export const B = 1;\n",
			"src/app/c/index.ts": "export const I = 1;\n",
		}, `{"compilerOptions": {"paths": {"app/*": ["./src/app/*"], "@ui/kit/*": ["./packages/kit/dist/*"]}}}`,
			kind.TypeScript{TSConfig: "tsconfig.json"}, "src/app/a/data.json", "src/app/gen/api.ts")
		checkSameEdges(t, got, edges{{"src/app/a/a.ts", "src/app/b/b.ts"}: {0, 1}, {"src/app/a/a.ts", "src/app/c/index.ts"}: {0, 8}})
		// resolved: b and the index file named in full. heuristic: the folder that lands on its index file. external:
		// lodash. excluded: the JSON file and the generated file. unresolved: the alias into a built folder and the
		// relative import without a file
		check(t, "counts", resolution.ByLanguage["typescript"],
			kind.ResolutionCounts{Resolved: 2, Heuristic: 1, External: 1, Excluded: 2, Unresolved: 2, Rate: 0.6})
		check(t, "examples", resolution.UnresolvedExamples, []kind.UnresolvedImport{
			{File: "src/app/a/a.ts", Line: 4, Name: "@ui/kit/button"}, {File: "src/app/a/a.ts", Line: 7, Name: "./missing"},
		})
	})
	t.Run("base url and an alias written by hand", func(t *testing.T) {
		t.Parallel()
		const button = "packages/kit/src/lib/button/index.ts"
		got, resolution := resolveTypeScript(t, map[string]string{
			"web/app/a.ts": "import { B } from 'app/b';\nimport { K } from '@ui/kit/button';\nimport r from 'rxjs';\n",
			"web/app/b.ts": "export const B = 1;\n",
			button:         "export const K = 1;\n",
		}, `{"compilerOptions": {"baseUrl": "./web"}}`,
			kind.TypeScript{TSConfig: "tsconfig.json", Aliases: map[string]string{"@ui/kit/*": "packages/kit/src/lib/*"}})
		checkSameEdges(t, got, edges{{"web/app/a.ts", "web/app/b.ts"}: {0, 1}, {"web/app/a.ts", button}: {1, 2}})
		check(t, "counts", resolution.ResolutionCounts, kind.ResolutionCounts{Resolved: 1, Heuristic: 1, External: 1, Rate: 1})
	})
}

func TestTypeScriptLookup(t *testing.T) {
	t.Parallel()
	const api = "pkg/src/api.ts"
	src := parsed(t, map[string]string{"a/use.ts": "", api: ""})
	tree := map[string]bool{"a/use.ts": true, api: true}
	for _, test := range []struct {
		name     string
		tsconfig string
		aliases  map[string]string
		spec     string
		want     target
	}{
		{"an alias of the build", `{"compilerOptions": {"paths": {"@pkg/ui": ["pkg/src/api.ts"]}}}`, nil, "@pkg/ui", target{resolved, api}},
		{"an alias written by hand can be wrong", `{}`, map[string]string{"@pkg/ui": api}, "@pkg/ui", target{heuristic, api}},
		{"by hand wins over the build", `{"compilerOptions": {"paths": {"@pkg/ui": ["gone.ts"]}}}`, map[string]string{"@pkg/ui": api}, "@pkg/ui", target{heuristic, api}},
		{
			"of two patterns with the same prefix the first of the file counts",
			`{"compilerOptions": {"paths": {"@pkg*i": ["gone.ts"], "@pkg*": ["pkg/src/api.ts"]}}}`, nil, "@pkg/ui", target{what: unresolved},
		},
		{"the name of a compiled file", `{}`, nil, "../pkg/src/api.js", target{resolved, api}},
		{"a package", `{}`, nil, "lodash", target{what: external}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			options, err := parseTSConfig(test.tsconfig)
			if err != nil {
				t.Fatal(err)
			}
			r := newTypeScriptResolver(src, tree, kind.TypeScript{Aliases: test.aliases}, options)
			if got := r.lookup("a/use.ts", test.spec); got != test.want {
				t.Errorf("got %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestStripJSONComments(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, text, want string }{
		{
			"comments and trailing commas",
			"{\n  // a comment with \"quotes\"\n  \"compilerOptions\": {\n    /* block */\n    \"paths\": {\"app/*\": [\"./src/app/*\"],},\n" +
				"    \"url\": \"http://x/y\", // not a comment inside the string\n  },\n}\n",
			"{\n  \n  \"compilerOptions\": {\n    \n    \"paths\": {\"app/*\": [\"./src/app/*\"]},\n    \"url\": \"http://x/y\" \n  }\n}\n",
		},
		{"an escaped quote", `{"a": "\" // text"}`, `{"a": "\" // text"}`},
		{"a comment that does not end", `{} /* open`, `{} `},
		{"a comment that ends at once", `{}/**/[]/*/`, `{}[]`},
		{"a string that does not end", `{"a`, `{"a`},
		{"a string that ends in a backslash", `{"a\`, `{"a\`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			check(t, "text", stripJSONComments(test.text), test.want)
		})
	}
}

func TestParseTSConfig(t *testing.T) {
	t.Parallel()
	if _, err := parseTSConfig("{ this is not JSON"); err == nil {
		t.Error("a broken file is no error")
	}
	options, err := parseTSConfig(`{"compilerOptions": {"baseUrl": "web", "strict": true, "paths": {"b": ["1"], "a": ["2", "3"]}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if *options.baseURL != "web" || len(options.paths) != 2 || options.paths[0].pattern != "b" || len(options.paths[1].targets) != 2 {
		t.Errorf("got %+v", options)
	}
	for _, text := range []string{`{}`, `{"compilerOptions": null}`, `{"compilerOptions": []}`, `{"compilerOptions": {"paths": null, "baseUrl": null}}`} {
		if options, err := parseTSConfig(text); err != nil || options.baseURL != nil || options.paths != nil {
			t.Errorf("%s: got %+v, %v", text, options, err)
		}
	}
}
