package syntax_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/syntax"
)

func words(language, source string) []string {
	var found []string
	for _, token := range syntax.Tokens(language, []byte(source)) {
		found = append(found, token.Text)
	}
	return found
}

func TestTokensDropCommentsAndImportsAndKeepLines(t *testing.T) {
	const source = "package a.b;\n\nimport a.b.C;\n// a comment with \"quotes\"\n/* a block\n   comment */\n" +
		"class X {\n    String s = \"// no comment\"; // trailing\n}\n"
	equal(t, "java", syntax.Tokens("java", []byte(source)), []syntax.Token{
		{Text: "class", Line: 7, End: 7}, {Text: "X", Line: 7, End: 7}, {Text: "{", Line: 7, End: 7},
		{Text: "String", Line: 8, End: 8}, {Text: "s", Line: 8, End: 8}, {Text: "=", Line: 8, End: 8},
		{Text: `"// no comment"`, Line: 8, End: 8}, {Text: ";", Line: 8, End: 8}, {Text: "}", Line: 9, End: 9},
	})
	const typescript = "import { A,\n  B } from './a';\nexport * from './b';\nexport const c = 'x';\n"
	tokens := syntax.Tokens("typescript", []byte(typescript))
	if len(tokens) != 6 || tokens[0].Line != 4 {
		t.Errorf("typescript: %v", tokens)
	}
}

func TestOperatorsAndLiteralsAreSingleTokens(t *testing.T) {
	for language, want := range map[string][]string{
		"java": {
			"++", "--", "+=", "==", "!=", "<=", ">=", "&&", "||", "->", "::", ">>", "<<", ">>>=", "...",
			"1.20e-5F", "0x1.fp+2", "0b01_01L", `"// text"`, `'\n'`,
		},
		"typescript": {
			"=>", "===", "!==", "??=", "**=", "?.", "||=", "...", ".25e+2", "0o755n", "0x10n", "1_000n",
			`"/* text */"`, "'x'",
		},
	} {
		equal(t, language, words(language, strings.Join(want, " ")), want)
	}
	equal(t, "a comment between names", words("java", "a/**/b"), []string{"a", "b"})
	equal(t, "another language", words("go", "a b"), nil)
}

func TestLiteralOverSeveralLinesKeepsItsLastLine(t *testing.T) {
	for language, quote := range map[string]string{"java": `"""`, "typescript": "`"} {
		literal := quote + "\nimport a.b.C;\n// literal content\n" + quote
		equal(t, language, syntax.Tokens(language, []byte(literal+";")), []syntax.Token{
			{Text: literal, Line: 1, End: 4}, {Text: ";", Line: 4, End: 4},
		})
	}
}

func TestSlashDividesOrStartsARegex(t *testing.T) {
	tests := []struct{ source, regex string }{
		{`return /[a/]\//gi;`, `/[a/]\//gi`},
		{`if (ready) /[a/]\//gi.test(s);`, `/[a/]\//gi`},
		{"x = /=/; x /= 2;", "/=/"},
		{"ratio = a / b / c;", ""},
		{"ratio = get() / b / c;", ""},
		{"ratio = obj.return / b / c;", ""},
		// after "}" a regex starts only when the brace closed a block, see docs/adr/0246
		{"const r = {a: 1}.a + {b: 2} / 2 / 3;", ""},
		{"x = {a: {b: 1}} / k / 2;", ""},
		{"y = c ? {a: 1} / 2 / 3 : 0;", ""},
		{"if (a) { run(); } /x y/.test(s);", "/x y/"},
		{"function f() { return 1; }\n/x y/.test(s);", "/x y/"},
		{"class A { }\n/x y/.test(s);", "/x y/"},
		{"try { a(); } finally { b(); }\n/x y/.test(s);", "/x y/"},
	}
	for _, test := range tests {
		t.Run(test.source, func(t *testing.T) {
			var found string
			tokens := words("typescript", test.source)
			if i := slices.IndexFunc(tokens, func(w string) bool { return len(w) > 2 && w[0] == '/' }); i >= 0 {
				found = tokens[i]
			}
			equal(t, "regex", found, test.regex)
		})
	}
}
