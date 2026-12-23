package docscan

import (
	"bufio"
	"compress/gzip"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
)

// The samples hold decision records, API descriptions and scanner reports, most of them made to be odd, with what the
// first version of Checky read from them.
func TestReference(t *testing.T) {
	t.Parallel()
	path := os.Getenv("CHECKY_DOCSCAN_SAMPLES") // a larger file of the same form
	if path == "" {
		path = "testdata/samples.jsonl.gz"
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // only read
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]int)
	for lines := bufio.NewReader(unzipped); ; {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			break
		}
		var sample struct {
			Fn   string         `json:"fn"`
			Data []byte         `json:"data"`
			Path string         `json:"path"`
			Want jsontext.Value `json:"want"`
		}
		if err := json.Unmarshal(line, &sample); err != nil {
			t.Fatal(err)
		}
		seen[sample.Fn]++
		want, err := canon.Canonicalize(sample.Want)
		if err != nil {
			t.Fatal(err)
		}
		if got := read(t, sample.Fn, sample.Data, sample.Path); got != string(want) {
			t.Errorf("%s %s %.400q\n got %s\nwant %s", sample.Fn, sample.Path, sample.Data, got, want)
		}
	}
	for _, fn := range []string{"decision", "spec", "sarif"} {
		if seen[fn] < 500 {
			t.Errorf("only %d samples of %s", seen[fn], fn)
		}
	}
}

func read(t *testing.T, fn string, data []byte, path string) string {
	t.Helper()
	var result any
	switch fn {
	case "decision":
		d, err := parseDecision(string(data), path)
		if err != nil {
			return `"ERR"`
		}
		result = map[string]any{
			"title": d.title, "status": d.status, "date": optional(d.date), "context": d.context, "decision": d.decision,
			"consequences": d.consequences,
		}
	case "spec":
		spec := parseSpec(data, path)
		if spec == nil {
			return "null"
		}
		result = struct {
			Version   string              `json:"version"`
			Endpoints []kind.SpecEndpoint `json:"endpoints"`
			Lines     int                 `json:"lines"`
		}{spec.version, spec.endpoints, spec.lines}
	case "sarif":
		results, err := readSARIF(data, pathOf("/root/x"), path)
		if err != nil {
			return err.Error()
		}
		texts := make([]string, 0, len(results))
		for _, r := range results {
			texts = append(texts, r.text())
		}
		return "[" + strings.Join(texts, ",") + "]"
	}
	text, err := canon.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}
