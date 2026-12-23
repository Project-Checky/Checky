package canon_test

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/Project-Checky/Checky/internal/canon"
)

func TestMarshal(t *testing.T) {
	t.Parallel()
	type inner struct {
		Zeta  int      `json:"zeta"`
		Alpha []string `json:"alpha"`
	}
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"null", nil, `null`},
		{"keys of a map are sorted", map[string]int{"b": 1, "a": 2, "B": 3}, `{"B":3,"a":2,"b":1}`},
		{"keys of a struct are sorted, a nil slice is a list", inner{Zeta: 1}, `{"alpha":[],"zeta":1}`},
		{"a nil map is an object", map[string]any{"m": map[string]int(nil)}, `{"m":{}}`},
		{"a nil pointer is null", map[string]any{"p": (*int)(nil)}, `{"p":null}`},
		{"no HTML escaping", "<a> & b", `"<a> & b"`},
		{"line separators", "a\u2028b\u2029", `"a\u2028b\u2029"`},
		{"control characters", "\x00\b\f\n\r\t\x1f\x7f", `"\u0000\b\f\n\r\t\u001f` + "\x7f" + `"`},
		{"quotes", `"\/`, `"\"\\/"`},
		{"text beyond ASCII", "Prüfung 🎉", `"Prüfung 🎉"`},
		{"invalid UTF-8 is replaced", "a\xffb", "\"a\ufffdb\""},
		{"a float without a fraction", 10.0, `10`},
		{"small float", 1e-7, `1e-7`},
		{"border of the exponent", []float64{1e-6, 1e20, 1e21, 0.1, -2.5}, `[0.000001,100000000000000000000,1e+21,0.1,-2.5]`},
		{"negative zero", math.Copysign(0, -1), `-0`},
		{"raw text is normalised", json.RawMessage(` { "b" : 1.0, "a" : "\u00e9\u002f", "c": [ 1e2, {} ] } `), `{"a":"é/","b":1,"c":[100,{}]}`},
		{"a large whole number keeps its digits", json.RawMessage(`12345678901234567890123`), `12345678901234567890123`},
		{"nested objects", map[string]any{"b": map[string]any{"y": 1, "x": []any{map[string]any{"d": 1, "c": true}}}, "a": nil},
			`{"a":null,"b":{"x":[{"c":true,"d":1}],"y":1}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := canon.Marshal(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
			again, err := canon.Canonicalize(got)
			if err != nil || string(again) != tt.want {
				t.Errorf("not stable: %s, %v", again, err)
			}
		})
	}
}

// The text of plain values is the text of encoding/json, which the reference data was written with.
func TestMarshalAgreesWithEncodingJSON(t *testing.T) {
	t.Parallel()
	for _, x := range []float64{0.1 + 0.2, 1.0 / 3, 5e-324, math.MaxFloat64, 123456789.125, 1e-5, 1e-9, 6.02e23, 0.000001234} {
		want, err := json.Marshal(x)
		if err != nil {
			t.Fatal(err)
		}
		got, err := canon.Marshal(map[string]any{"x": x})
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != `{"x":`+string(want)+`}` {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestMarshalErrors(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]any{
		"NaN":          math.NaN(),
		"infinity":     []float64{math.Inf(1)},
		"channel":      make(chan int),
		"broken raw":   json.RawMessage(`{"a":`),
		"repeated key": json.RawMessage(`{"a":1,"a":2}`),
	} {
		if got, err := canon.Marshal(in); err == nil {
			t.Errorf("%s: got %s, want an error", name, got)
		}
	}
	if _, err := canon.Canonicalize([]byte(`{} {}`)); err == nil {
		t.Error("two values: want an error")
	}
}

func TestHash(t *testing.T) {
	t.Parallel()
	a, err := canon.Hash(map[string]any{"a": 1, "b": "x"}, 16)
	if err != nil {
		t.Fatal(err)
	}
	// sha256 of {"a":1,"b":"x"}
	if want := canon.HashBytes([]byte(`{"a":1,"b":"x"}`), 16); a != want || len(a) != 16 {
		t.Errorf("got %s, want %s", a, want)
	}
	if got := canon.HashBytes(nil, 8); got != "e3b0c442" {
		t.Errorf("hash of nothing: %s", got)
	}
}

func BenchmarkMarshal(b *testing.B) {
	rows := make(map[string]any)
	for i := range 2000 {
		rows[canon.HashBytes([]byte{byte(i), byte(i >> 8)}, 12)] = map[string]any{"commits": i, "share": float64(i) / 7, "name": "src/main/java"}
	}
	for b.Loop() {
		if _, err := canon.Marshal(rows); err != nil {
			b.Fatal(err)
		}
	}
}
