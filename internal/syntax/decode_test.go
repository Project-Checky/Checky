package syntax

import "testing"

func TestDecode(t *testing.T) {
	for source, want := range map[string]string{
		"caf\u00e9":              "caf\u00e9",
		"caf\xe9\xe9.":           "caf\uFFFD\uFFFD.",
		"\xe2\x82 x":             "\uFFFD x", // a character that breaks off counts once
		"\xf0\x9f\x98":           "\uFFFD",
		"\xe0\x80\x80":           "\uFFFD\uFFFD\uFFFD", // no character starts like this
		"\xed\xa0\x80":           "\uFFFD\uFFFD\uFFFD", // a surrogate
		"\xf4\x90\x80\x80\xc3(":  "\uFFFD\uFFFD\uFFFD\uFFFD\uFFFD(",
		"\xc0\xaf\xff\u20ac\x80": "\uFFFD\uFFFD\uFFFD\u20ac\uFFFD",
	} {
		if got := decode([]byte(source)); got != want {
			t.Errorf("decode(%q) = %q, want %q", source, got, want)
		}
	}
}
