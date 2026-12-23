package syntax

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// Token is a word, a literal or an operator of a source file.
type Token struct {
	Text string
	Line int
	End  int // the last line: a text block or a template literal can span several
}

// HasTokens reports whether Tokens can read a language of the repository configuration.
func HasTokens(language string) bool {
	return language == "java" || language == "typescript"
}

// Tokens cuts a Java or TypeScript file into tokens. Comments, white space, and import and package statements go: they
// repeat everywhere and are no logic. Identifiers and literals stay as they are. Any other language has no tokens.
//
// It needs no syntax tree, so it reads a file that does not compile as well as any other.
func Tokens(language string, src []byte) []Token {
	if !HasTokens(language) {
		return nil
	}
	s := scanner{text: decode(src), line: 1, typescript: language == "typescript"}
	var tokens []Token
	for {
		word, ok := s.next()
		if !ok {
			return tokens
		}
		token := Token{Text: word, Line: s.line}
		s.line += strings.Count(word, "\n")
		token.End = s.line
		tokens = append(tokens, token)
	}
}

// scanner walks over the text of a file.
type scanner struct {
	text       string
	at         int
	line       int
	typescript bool
	slashes    slashReader // TypeScript only
}

const (
	unicodeSpace = `[\s\v\x{1c}-\x{1f}\x{85}\p{Z}]`
	// what may stand between "import" and "from", without and with the characters of words
	noWord = `[^\pL\pN_;'"\x60=()]`
	noEnd  = `[^;'"\x60=()]`
)

// The patterns of whole tokens, each for the text from the current position on.
var (
	javaImports       = regexp.MustCompile(`^[ \t]*(?:import|package)` + unicodeSpace + `[^;]*;`)
	typescriptImports = regexp.MustCompile(`^[ \t]*(?:import` + unicodeSpace + `*['"][^'"\n]*['"]` +
		`|(?:import|export)(?:` + noWord + `|` + noWord + noEnd + `*?` + noWord + `)from` +
		unicodeSpace + `*['"][^'"\n]*['"]);?`)
	number = regexp.MustCompile(`^(?:0[xX][\p{Nd}a-fA-F_]+(?:\.[\p{Nd}a-fA-F_]*)?(?:[pP][+-]?\p{Nd}[\p{Nd}_]*[fFdD]?)?[lLn]?` +
		`|0[bB][01_]+[lLn]?|0[oO][0-7_]+n?` +
		`|(?:\p{Nd}[\p{Nd}_]*(?:\.[\p{Nd}_]*)?|\.\p{Nd}[\p{Nd}_]*)(?:[eE][+-]?\p{Nd}[\p{Nd}_]*)?[fFdDlLn]?)`)
	regexLiteral = regexp.MustCompile(`^/(?:\\[^\r\n\x{2028}\x{2029}]` +
		`|\[(?:\\[^\r\n\x{2028}\x{2029}]|[^\]\\\r\n\x{2028}\x{2029}])*\]` +
		`|[^/\\\[\r\n\x{2028}\x{2029}])+/[dgimsuvy]*`)
)

var (
	operators = strings.Fields("++ -- += -= *= /= %= &= |= ^= == != <= >= && || >> << >>> >>= <<= >>>= ...")

	javaOperators       = longestFirst(operators, "->", "::")
	typescriptOperators = longestFirst(operators, "=>", "===", "!==", "**", "**=", "??", "??=", "?.", "&&=", "||=")
)

func longestFirst(common []string, more ...string) []string {
	all := slices.Concat(common, more)
	slices.SortStableFunc(all, func(a, b string) int { return len(b) - len(a) })
	return all
}

// next returns the next token and leaves line at the line it starts on.
func (s *scanner) next() (string, bool) {
	for s.at < len(s.text) {
		if skipped := s.skipped(); skipped > 0 {
			s.line += strings.Count(s.text[s.at:s.at+skipped], "\n")
			s.at += skipped
			continue
		}
		word := s.word()
		if s.typescript {
			if (word == "/" || word == "/=") && s.slashes.startsRegex() {
				word = cmp.Or(regexLiteral.FindString(s.text[s.at:]), word)
			}
			s.slashes.read(word)
		}
		s.at += len(word)
		return word, true
	}
	return "", false
}

// skipped returns the length of what is no token at the current position: an import, a comment or a space.
func (s *scanner) skipped() int {
	rest := s.text[s.at:]
	if s.at == 0 || s.text[s.at-1] == '\n' {
		if length := s.importLength(rest); length > 0 {
			return length
		}
	}
	switch {
	case strings.HasPrefix(rest, "//"):
		if end := strings.IndexByte(rest, '\n'); end >= 0 {
			return end
		}
		return len(rest)
	case strings.HasPrefix(rest, "/*"):
		if end := strings.Index(rest[2:], "*/"); end >= 0 {
			return end + 4
		}
		return 0 // never closed: two operators
	}
	if r, size := utf8.DecodeRuneInString(rest); textutil.IsSpace(r) {
		return size
	}
	return 0
}

func (s *scanner) importLength(rest string) int {
	statement, first := javaImports, "ip"
	if s.typescript {
		statement, first = typescriptImports, "ie"
	}
	// Most lines are no import. The pattern is slow next to this check.
	if start := strings.TrimLeft(rest, " \t"); start == "" || !strings.Contains(first, start[:1]) {
		return 0
	}
	return len(statement.FindString(rest))
}

// word returns the token at the current position, where no space stands.
func (s *scanner) word() string {
	rest := s.text[s.at:]
	if length := s.literalLength(rest); length > 0 {
		return rest[:length]
	}
	first, size := utf8.DecodeRuneInString(rest)
	if unicode.IsDigit(first) || first == '.' {
		if literal := number.FindString(rest); literal != "" {
			return literal
		}
	}
	if textutil.IsWord(first) || first == '$' {
		if end := strings.IndexFunc(rest, func(r rune) bool { return !textutil.IsWord(r) && r != '$' }); end >= 0 {
			return rest[:end]
		}
		return rest
	}
	known := javaOperators
	if s.typescript {
		known = typescriptOperators
	}
	for _, operator := range known {
		if strings.HasPrefix(rest, operator) {
			return operator
		}
	}
	return rest[:size]
}

// literalLength returns the length of the text literal at the start of rest, 0 when there is none or it never ends.
func (s *scanner) literalLength(rest string) int {
	switch rest[0] {
	case '"':
		if !s.typescript && strings.HasPrefix(rest, `"""`) {
			if length := quotedLength(rest, `"""`, true); length > 0 {
				return length
			}
		}
		return quotedLength(rest, `"`, false)
	case '\'':
		return quotedLength(rest, "'", false)
	case '`':
		if s.typescript {
			return quotedLength(rest, "`", true)
		}
	}
	return 0
}

func quotedLength(rest, quote string, multiline bool) int {
	for i := len(quote); i < len(rest); i++ {
		switch {
		case rest[i] == '\\':
			i++ // an escaped line break too
		case strings.HasPrefix(rest[i:], quote):
			return i + len(quote)
		case rest[i] == '\n' && !multiline:
			return 0
		}
	}
	return 0
}
