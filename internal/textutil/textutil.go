// Package textutil holds the text and number helpers that decide how a note, a summary and a prompt read.
//
// Lengths and cuts count runes, white space is the Unicode kind, and numbers are rounded and written the same way
// everywhere, because the texts are part of the content hash of a note.
package textutil

import (
	"strconv"
	"strings"
	"unicode"
)

// IsSpace reports whether r is white space: the Unicode spaces and the four separators U+001C to U+001F.
func IsSpace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

// IsWord reports whether r is part of a word: a letter, a number or "_", in every script. \w and \b of the regexp
// package know ASCII only.
func IsWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

// WordSet returns the words of a text that is separated by white space, for a list of words in the code.
func WordSet(words string) map[string]bool {
	set := make(map[string]bool)
	for word := range strings.FieldsSeq(words) {
		set[word] = true
	}
	return set
}

// FirstLine returns s up to its first line feed: the part of an error text that a reader sees.
func FirstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// BaseName returns a path of a repository without its folder.
func BaseName(path string) string {
	return path[strings.LastIndexByte(path, '/')+1:]
}

// Fields splits s at runs of white space.
func Fields(s string) []string {
	return strings.FieldsFunc(s, IsSpace)
}

// Collapse puts one blank in place of every run of white space and removes it at both ends.
func Collapse(s string) string {
	return strings.Join(Fields(s), " ")
}

// TrimSpace removes white space at both ends.
func TrimSpace(s string) string {
	return strings.TrimFunc(s, IsSpace)
}

// TrimRightSpace removes white space at the end.
func TrimRightSpace(s string) string {
	return strings.TrimRightFunc(s, IsSpace)
}

// TrimLeftSpace removes white space at the start.
func TrimLeftSpace(s string) string {
	return strings.TrimLeftFunc(s, IsSpace)
}

// Truncate returns the first n runes of s.
func Truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
}

// Slice returns the runes of s from start up to end. Bounds beyond the text are cut to it.
func Slice(s string, start, end int) string {
	if end <= start {
		return ""
	}
	head := Truncate(s, end)
	return head[len(Truncate(s, start)):]
}

// Short collapses white space and cuts the text to limit runes, with "..." in place of the rest.
func Short(s string, limit int) string {
	s = Collapse(s)
	cut := Truncate(s, limit)
	if cut == s {
		return s
	}
	return TrimRightSpace(Truncate(s, limit-3)) + "..."
}

// Lines splits s at every line boundary of Unicode, also at form feeds and U+2028. The boundaries are not part of
// the lines, and a boundary at the end starts no further line.
func Lines(s string) []string {
	var lines []string
	start, skip := 0, false
	for i, r := range s {
		if skip { // the line feed of "\r\n"
			skip = false
			if r == '\n' {
				start = i + 1
				continue
			}
		}
		if !isLineBreak(r) {
			continue
		}
		lines = append(lines, s[start:i])
		start = i + len(string(r))
		skip = r == '\r'
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

func isLineBreak(r rune) bool {
	switch r {
	case '\n', '\r', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
		return true
	}
	return false
}

// Listing joins names for a sentence: "a", "a and b", "a, b and c".
func Listing(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " and " + names[last]
}

// Capitalize puts the first letter in upper case and all others in lower case.
func Capitalize(s string) string {
	for i, r := range s {
		size := len(string(r))
		return string(unicode.ToTitle(r)) + strings.ToLower(s[i+size:])
	}
	return s
}

// Fold brings texts that differ only in case to the same form.
func Fold(s string) string {
	return strings.ReplaceAll(strings.ToLower(s), "\u00df", "ss")
}

// Quote puts s in single quotes, or in double quotes when it holds a single one, and escapes what does not print.
// Messages name a given value this way.
func Quote(s string) string {
	quote := '\''
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		quote = '"'
	}
	var b strings.Builder
	b.WriteRune(quote)
	for _, r := range s {
		switch {
		case r == quote || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case unicode.IsPrint(r):
			b.WriteRune(r)
		case r < 0x100:
			b.WriteString(`\x` + hex(r, 2))
		case r < 0x10000:
			b.WriteString(`\u` + hex(r, 4))
		default:
			b.WriteString(`\U` + hex(r, 8))
		}
	}
	b.WriteRune(quote)
	return b.String()
}

func hex(r rune, width int) string {
	text := strconv.FormatInt(int64(r), 16)
	return strings.Repeat("0", width-len(text)) + text
}
