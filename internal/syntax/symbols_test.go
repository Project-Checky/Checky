package syntax_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/syntax"
)

const javaSource = `package a.b.c;

import java.util.List;
import static a.b.Util.clean;
import a.b.d.*;
import static a.b.K.*;

@Service
public class Foo extends Base {
    enum Kind { A, B }

    static class Inner {
        void deep() { if (true) { } }
    }

    Foo() { }

    public int run(int v, List<Bar> bars) {
        if (v > 0 && v < 3 || v == 9) { return Helper.go(v); }
        for (Bar bar : bars) { }
        try { v++; } catch (Exception e) { v--; }
        Runnable r = new Runnable() {
            public void run() { while (true) { } }
        };
        int z = v > 1 ? Other.CONST : 3;
        switch (v) { case 1: break; case 2: break; default: break; }
        a.b.e.Qualified q = null;
        Outer.Nested n = null;
        bars.forEach(Printer::print);
        // Comment mentions Ghost
        String s = "Phantom";
        return z;
    }
}
`

const typescriptSource = `import { A } from 'app/shared';
import type { B } from './b';
export * from './x';
const lazy = () => import('./lazy.component');

export class Foo {
  field = (a: number) => (a > 1 ? 1 : 2);
  load(id: string): number {
    if (id.length > 3 && id) { return 1; }
    return id.length ?? 0;
  }
}
export interface Shape { x: string }
export type Alias = string;
function top(a: number) { while (a) { a--; } }
`

const goSource = `package orders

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

const phpSource = `<?php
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

func symbolsOf(t *testing.T, grammar syntax.Grammar, source string) *syntax.Symbols {
	t.Helper()
	symbols, err := syntax.NewParser().Symbols(t.Context(), grammar, []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	return symbols
}

func equal[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if diff := cmp.Diff(want, got, cmp.AllowUnexported(kind.Optional[string]{})); diff != "" {
		t.Errorf("%s (-want +got):\n%s", what, diff)
	}
}

func complexities(symbols *syntax.Symbols) map[string]int {
	found := make(map[string]int)
	for _, function := range symbols.Functions {
		found[function.Name] = function.Complexity
	}
	return found
}

func importNames(symbols *syntax.Symbols) []string {
	var names []string
	for _, imp := range symbols.Imports {
		names = append(names, imp.Name)
	}
	return names
}

func refLines(symbols *syntax.Symbols) map[string]int {
	found := make(map[string]int)
	for _, ref := range symbols.Refs {
		found[ref.Name] = ref.Line
	}
	return found
}

func TestGrammarOf(t *testing.T) {
	for path, want := range map[string]syntax.Grammar{
		"a/B.java": syntax.Java, "a.b/c.TS": syntax.TypeScript, "c.tsx": syntax.TSX, "d_test.go": syntax.Go,
		"e.php": syntax.PHP, "f.js": "", "Makefile": "", "java/f": "",
	} {
		if got, ok := syntax.GrammarOf(path); got != want || ok != (want != "") {
			t.Errorf("GrammarOf(%q) = %q, %v", path, got, ok)
		}
	}
}

func TestJavaFile(t *testing.T) {
	symbols := symbolsOf(t, syntax.Java, javaSource)
	if symbols.Package != "a.b.c" || symbols.SyntaxError {
		t.Errorf("package %q, syntax error %v", symbols.Package, symbols.SyntaxError)
	}
	equal(t, "imports", symbols.Imports, []kind.Import{
		{Name: "java.util.List", Line: 3},
		{Name: "a.b.Util.clean", Line: 4, Static: true},
		{Name: "a.b.d", Line: 5, Wildcard: true},
		{Name: "a.b.K", Line: 6, Static: true, Wildcard: true},
	})
	equal(t, "types", symbols.Types, []kind.TypeDecl{
		{Name: "Foo", Qualified: "Foo", Kind: "class", Start: 8, End: 34},
		{Name: "Kind", Qualified: "Foo.Kind", Kind: "enum", Start: 10, End: 10},
		{Name: "Inner", Qualified: "Foo.Inner", Kind: "class", Start: 12, End: 14},
	})
	equal(t, "functions", symbols.Functions, []kind.Function{
		{Name: "deep", Start: 13, End: 13, Complexity: 2},
		{Name: "Foo", Start: 16, End: 16, Complexity: 1},
		// 1 + if + && + || + for + catch + ternary + 2 cases. The while belongs to the inner run().
		{Name: "run", Start: 18, End: 33, Complexity: 9},
		{Name: "run", Start: 23, End: 23, Complexity: 2},
	})
	if want := len(symbols.Functions) + 10; symbols.Complexity != want {
		t.Errorf("complexity of the file %d, want %d", symbols.Complexity, want)
	}
	// Not among them: the tail of a qualified name (Qualified, Nested), and names in comments and strings.
	equal(t, "refs", refLines(symbols), map[string]int{
		"Service": 8, "Base": 9, "List": 18, "Bar": 18, "Helper": 19, "Exception": 21, "Runnable": 22, "Other": 25,
		"Outer": 28, "Printer": 29, "String": 31,
	})
}

func TestJavaImportThatOnlyACommentNames(t *testing.T) {
	const source = "package b;\nimport a.Linked;\nimport a.Used;\nimport a.Dead;\nimport a.lower;\n" +
		"import static a.Keys.Linked;\nimport a.*;\n" +
		"/** See {@link Linked#run()}, {@link Used} and lower. */\nclass Doc { Used u; }\n"
	tests := []struct {
		name, source string
		want         []string
	}{
		{"a link", source, []string{"a.Linked"}},
		{"a syntax error may hide a use", source + "class {", nil},
		{
			"an annotation inside the type is a use",
			"package b;\nimport a.Outer;\n/** {@link Outer} */\nclass C { @Outer.Marker int x; @Outer.Named(1) int y; }\n", nil,
		},
		{
			"the full name in code is a use",
			"package b;\nimport a.Linked;\n/** {@link Linked} */\nclass C { a.Linked x; Object y = new a . Linked(); }\n", nil,
		},
		{
			"the full name of another type is none",
			"package b;\nimport a.Linked;\n/** {@link Linked} */\nclass C { c.Linked x; String s = \"Linked\"; }\n",
			[]string{"a.Linked"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var marked []string
			for _, imp := range symbolsOf(t, syntax.Java, test.source).Imports {
				if imp.CommentOnly {
					marked = append(marked, imp.Name)
				}
			}
			equal(t, "marked", marked, test.want)
		})
	}
}

func TestSplitJavaImportCarriesTheLineOfEachSegment(t *testing.T) {
	const source = "package p;\nimport a.very.long.pkg\n    .Name;\nimport static a.b.Keys\n    .LIMIT;\nimport a.b.Short;\nclass C {}\n"
	equal(t, "imports", symbolsOf(t, syntax.Java, source).Imports, []kind.Import{
		{Name: "a.very.long.pkg.Name", Line: 2, Lines: []int{2, 2, 2, 2, 3}},
		{Name: "a.b.Keys.LIMIT", Line: 4, Static: true, Lines: []int{4, 4, 4, 5}},
		{Name: "a.b.Short", Line: 6},
	})
}

func TestJavaTypeParameterIsNoReference(t *testing.T) {
	symbols := symbolsOf(t, syntax.Java, "package a.b;\n\npublic class Box<Item> {\n    Item value;\n    Other other;\n}\n")
	equal(t, "of a class", refLines(symbols), map[string]int{"Other": 5})
	// The parameter of a method hides the name only inside that method.
	symbols = symbolsOf(t, syntax.Java, "package a.b;\n\npublic class Box {\n    Item concrete;\n    <Item> void consume(Item p) {}\n}\n")
	equal(t, "of a method", refLines(symbols), map[string]int{"Item": 4})
}

func TestBrokenFileIsStillRead(t *testing.T) {
	symbols := symbolsOf(t, syntax.Java, "package p;\nimport p.q.R;\nclass Broken { void a( { if (x) { } }\n")
	if !symbols.SyntaxError || symbols.Package != "p" {
		t.Errorf("package %q, syntax error %v", symbols.Package, symbols.SyntaxError)
	}
	equal(t, "imports", importNames(symbols), []string{"p.q.R"})
}

func TestTypeScriptFile(t *testing.T) {
	symbols := symbolsOf(t, syntax.TypeScript, typescriptSource)
	equal(t, "imports", symbols.Imports, []kind.Import{
		{Name: "app/shared", Line: 1, Kind: "import"},
		{Name: "./b", Line: 2, Kind: "import"},
		{Name: "./x", Line: 3, Kind: "export"},
		{Name: "./lazy.component", Line: 4, Kind: "dynamic"},
	})
	var types []string
	for _, decl := range symbols.Types {
		types = append(types, decl.Kind+" "+decl.Name)
	}
	equal(t, "types", types, []string{"class Foo", "interface Shape", "type Alias"})
	equal(t, "functions", complexities(symbols), map[string]int{"lazy": 1, "field": 2, "load": 4, "top": 2})

	jsx := symbolsOf(t, syntax.TSX, "export const View = () => <div>{items.length ? <b/> : null}</div>;\n")
	equal(t, "functions with JSX", jsx.Functions, []kind.Function{{Name: "View", Start: 1, End: 1, Complexity: 2}})
}

func TestTypeScriptImportInsideAType(t *testing.T) {
	const source = "type A = import('./a').B;\nconst b = await original<typeof import('./b')>();\n"
	symbols := symbolsOf(t, syntax.TypeScript, source)
	equal(t, "imports", symbols.Imports, []kind.Import{
		{Name: "./a", Line: 1, Kind: "dynamic"}, {Name: "./b", Line: 2, Kind: "dynamic"},
	})
	if symbols.SyntaxError {
		t.Error("a type argument with an import is no syntax error")
	}
}

func TestGoFile(t *testing.T) {
	symbols := symbolsOf(t, syntax.Go, goSource)
	if symbols.Package != "orders" || symbols.SyntaxError {
		t.Errorf("package %q, syntax error %v", symbols.Package, symbols.SyntaxError)
	}
	equal(t, "imports", symbols.Imports, []kind.Import{
		{Name: "fmt", Line: 4, Alias: kind.Null[string]()},
		{Name: "example.com/shop/billing", Line: 5, Alias: kind.Some("billing")},
		{Name: "example.com/shop/side", Line: 6, Alias: kind.Some("_")},
	})
	equal(t, "names", symbols.Names, []string{"Limit", "Order"})             // a method is no name of the package
	equal(t, "functions", complexities(symbols), map[string]int{"Total": 5}) // 1 + if + && + for + case
	refs := refLines(symbols)
	for _, name := range []string{"billing.Invoice", "billing.Charge", "helper", "Order"} {
		if refs[name] == 0 {
			t.Errorf("no ref %s", name)
		}
	}
	if refs["Invoice"] != 0 {
		t.Error("the type of billing.Invoice is no name of this package")
	}
}

func TestGoFileWithoutALineBreakAtTheEnd(t *testing.T) {
	symbols := symbolsOf(t, syntax.Go, "package a\n\nvar Version = build.Version")
	equal(t, "names", symbols.Names, []string{"Version"})
	equal(t, "refs", refLines(symbols), map[string]int{"build.Version": 3})
	if symbols.SyntaxError {
		t.Error("Go accepts the file")
	}
}

func TestPHPFile(t *testing.T) {
	symbols := symbolsOf(t, syntax.PHP, phpSource)
	if symbols.Package != "Shop.Orders" || symbols.SyntaxError {
		t.Errorf("package %q, syntax error %v", symbols.Package, symbols.SyntaxError)
	}
	// A group, an alias and a name written in full are imports. "use function" is left out.
	equal(t, "imports", importNames(symbols), []string{
		"Shop.Billing.Invoice", "Shop.Util.Clock", "Shop.Util.Strings", "Shop.Tax.Rate",
	})
	equal(t, "functions", complexities(symbols), map[string]int{"total": 5, "open": 1}) // 1 + if + && + foreach + ??
	refs := refLines(symbols)
	for _, name := range []string{"Base", "Countable", "Logs", "Money", "Sibling", "Strings"} {
		if refs[name] == 0 {
			t.Errorf("no ref %s", name)
		}
	}
}

func TestSymbolsDoNotDependOnEarlierFiles(t *testing.T) {
	parser := syntax.NewParser()
	first := symbolsOf(t, syntax.Java, javaSource)
	for _, before := range []string{"class {", javaSource, ""} {
		if _, err := parser.Symbols(t.Context(), syntax.Java, []byte(before)); err != nil {
			t.Fatal(err)
		}
		again, err := parser.Symbols(t.Context(), syntax.Java, []byte(javaSource))
		if err != nil {
			t.Fatal(err)
		}
		equal(t, "after another file", again.Refs, first.Refs)
	}
}
