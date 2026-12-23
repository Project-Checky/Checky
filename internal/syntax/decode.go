package syntax

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// decode returns the text of src. Bytes that are not UTF-8 become U+FFFD, one for each sequence that breaks off, as
// the Unicode standard recommends. The conversions of the standard library write one per byte or one per run, and the
// number matters where characters are counted or compared.
func decode(src []byte) string {
	if utf8.Valid(src) {
		return string(src)
	}
	var text strings.Builder
	for len(src) > 0 {
		r, size := utf8.DecodeRune(src)
		if r == utf8.RuneError && size == 1 {
			size = brokenLength(src)
		}
		text.WriteRune(r)
		src = src[size:]
	}
	return text.String()
}

// brokenLength returns how many bytes at the start of src are the beginning of a character that is never completed.
func brokenLength(src []byte) int {
	low, high, length := byte(0x80), byte(0xBF), 0
	switch lead := src[0]; {
	case lead >= 0xC2 && lead <= 0xDF:
		length = 2
	case lead >= 0xE0 && lead <= 0xEF:
		length = 3
	case lead >= 0xF0 && lead <= 0xF4:
		length = 4
	}
	switch src[0] { // these leads allow only a part of the second bytes
	case 0xE0:
		low = 0xA0
	case 0xED:
		high = 0x9F
	case 0xF0:
		low = 0x90
	case 0xF4:
		high = 0x8F
	}
	n := 1
	for n < length && n < len(src) && src[n] >= low && src[n] <= high {
		low, high = 0x80, 0xBF
		n++
	}
	return n
}

// runeBefore returns the character before position i of s, or -1 at the start.
func runeBefore(s string, i int) rune {
	r, size := utf8.DecodeLastRuneInString(s[:i])
	if size == 0 {
		return -1
	}
	return r
}

// runeAt returns the character at position i of s, or -1 at the end.
func runeAt(s string, i int) rune {
	r, size := utf8.DecodeRuneInString(s[i:])
	if size == 0 {
		return -1
	}
	return r
}

func startsUpper(s string) bool {
	return unicode.IsUpper(runeAt(s, 0))
}
