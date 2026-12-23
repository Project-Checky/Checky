package textutil

import (
	"strings"
	"unicode"
)

// ASCIIDigits writes the decimal digits of every script as 0 to 9, which is what strconv reads. Everything else stays.
func ASCIIDigits(text string) string {
	return strings.Map(func(r rune) rune {
		if r <= unicode.MaxASCII || !unicode.IsDigit(r) {
			return r
		}
		first := r
		for unicode.IsDigit(first - 1) {
			first-- // the ten digits of a script follow each other, and so do scripts
		}
		return '0' + (r-first)%10
	}, text)
}
