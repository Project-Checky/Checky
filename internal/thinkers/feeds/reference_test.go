package feeds

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"testing"

	"github.com/Project-Checky/Checky/internal/canon"
)

// The samples are random mixes of what stands in comments and commit messages, with what the first version of Checky
// read from them.
func TestReference(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/texts.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples []struct {
		Fn   string         `json:"fn"`
		Text string         `json:"text"`
		Want jsontext.Value `json:"want"`
	}
	if err := json.Unmarshal(data, &samples); err != nil {
		t.Fatal(err)
	}
	if len(samples) < 1000 {
		t.Fatalf("only %d samples", len(samples))
	}
	for _, sample := range samples {
		var result any
		switch sample.Fn {
		case "comment":
			words := withoutCode(sample.Text)
			positive, negative := countSigns(words)
			text := anonymous(words)
			result = []any{text, []int{positive, negative}, canBeJudged(text)}
		case "trailers":
			result = trailers(sample.Text)
		case "pr":
			result = pullRequestOf(sample.Text)
		default:
			t.Fatalf("unknown function %s", sample.Fn)
		}
		got, err := canon.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		if want, err := canon.Canonicalize(sample.Want); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s %q\n got %s\nwant %s, %v", sample.Fn, sample.Text, got, want, err)
		}
	}
}
