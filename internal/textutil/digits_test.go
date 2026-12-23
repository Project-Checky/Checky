package textutil_test

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/textutil"
)

func TestASCIIDigits(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"": "", "+12.5 x": "+12.5 x", "\u0660\u0669": "09", "4\u0663": "43", "-\u0967\u0968": "-12", "\U0001d7cf\U0001d7d8": "10", "a\u00b2": "a\u00b2",
	} {
		if got := textutil.ASCIIDigits(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}
