package loose_test

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/llm/internal/loose"
)

func TestClean(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ in, want string }{
		{" {\"b\": 1.50, \"a\": [1, 2]}\n", `{"b": 1.50, "a": [1, 2]}`}, // clean already: as it is
		{`{"a":{"x":1}, "b":2, "a":{"y":2}}`, `{"a":{"y":2},"b":2}`},    // the last value at the first place
		{`[{"a":1,"\u0061":"b"}, null]`, `[{"a":"b"},null]`},
		{"{\"a\":\"\xff\"}", "{\"a\":\"\ufffd\"}"},
		{"\"\xff\"", "\"\ufffd\""},
		{"5", "5"},
	} {
		got, err := loose.Clean([]byte(tt.in))
		if err != nil || string(got) != tt.want {
			t.Errorf("%s: got %s, %v, want %s", tt.in, got, err, tt.want)
		}
	}
	for _, bad := range []string{"", "{", "{} {}", `{"a":1,"a":}`, "NaN", "yes"} {
		if got, err := loose.Clean([]byte(bad)); err == nil {
			t.Errorf("%q: got %s", bad, got)
		}
	}
}
