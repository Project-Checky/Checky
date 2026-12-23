package jsonl_test

import (
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/jsonl"
)

type row struct {
	Number int     `json:"number"`
	Title  string  `json:"title"`
	Closed *string `json:"closed"`
}

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rows.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRead(t *testing.T) {
	t.Parallel()
	closed := "now"
	for _, tt := range []struct {
		name, content string
		want          []row
	}{
		{"empty file", "", nil},
		{"rows", "{\"number\":1,\"title\":\"a\"}\n{\"number\":2,\"closed\":\"now\",\"other\":[1]}\n",
			[]row{{Number: 1, Title: "a"}, {Number: 2, Closed: &closed}}},
		{"broken and foreign lines are skipped", "{\"number\":1}\nnot json\n[1]\n5\n\n{\"number\":2}\n{\"number\":3", []row{{Number: 1}, {Number: 2}}},
		{"line ends of Windows", "{\"number\":1}\r\n{\"number\":2}\r\n", []row{{Number: 1}, {Number: 2}}},
		{"line separator inside a string", "{\"title\":\"a\u2028b\"}\n", []row{{Title: "a\u2028b"}}},
		{"the last of a repeated name counts", "{\"number\":1,\"number\":2}\n", []row{{Number: 2}}},
		{"a name in another case is another name", "{\"Number\":1}\n", []row{{}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := jsonl.Read[row](write(t, tt.content))
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestReadMissingAndUnfitting(t *testing.T) {
	t.Parallel()
	if got, err := jsonl.Read[row](filepath.Join(t.TempDir(), "none.jsonl")); got != nil || err != nil {
		t.Errorf("missing file: %v, %v", got, err)
	}
	path := write(t, "{\"number\":\"one\"}\n")
	if _, err := jsonl.Read[row](path); err == nil {
		t.Error("a text in place of a number: want an error")
	}
	raw, err := jsonl.Read[jsontext.Value](path)
	if err != nil || len(raw) != 1 || string(raw[0]) != `{"number":"one"}` {
		t.Errorf("raw rows: %s, %v", raw, err)
	}
}

func TestWriteAndAppend(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "new", "rows.jsonl")
	if err := jsonl.Append(path, row{Number: 1, Title: "<a>"}); err != nil {
		t.Fatal(err)
	}
	if err := jsonl.Append(path, map[string]any{"number": 2}); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Errorf("got %s, %v, want %s", got, err, want)
		}
	}
	check("{\"closed\":null,\"number\":1,\"title\":\"<a>\"}\n{\"number\":2}\n")
	if err := jsonl.Write(path, []row{{Number: 3}}); err != nil {
		t.Fatal(err)
	}
	check("{\"closed\":null,\"number\":3,\"title\":\"\"}\n")
	if err := jsonl.Write(path, []row(nil)); err != nil {
		t.Fatal(err)
	}
	check("")
}
