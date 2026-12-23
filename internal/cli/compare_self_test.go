package cli_test

import (
	"encoding/json"
	"testing"
)

// TestCompare makes sure that the comparison of the transcripts sees what a caller of checky would.
func TestCompare(t *testing.T) {
	t.Parallel()
	recorded := func() outcome {
		return outcome{
			Exit:   1,
			Stdout: []any{"models: off", map[string]any{"error": nil, "cost": json.Number("3.0")}},
			Stderr: []any{"shop: round failed: ValueError: x"},
			Files:  map[string]string{"results/shop/manifest.json": "a", "results/shop.status.json": "b"},
			Content: map[string]any{
				"results/shop.status.json": map[string]any{"state": "failed", "error": "ValueError", "interval": nil, "ran": json.Number("2")},
			},
			Boards: map[string]any{"data/boards/shop.sqlite": map[string]any{"notes": map[string]any{"adr": json.Number("1")}}},
		}
	}
	for name, tt := range map[string]struct {
		change func(*outcome)
		want   int
	}{
		"nothing": {change: func(*outcome) {}},
		"what the recorded version words in another way": {change: func(o *outcome) {
			o.Stderr = []any{"shop: round failed: something"}
			o.Stdout[1] = map[string]any{"error": nil, "cost": json.Number("3")}
			o.Files["results/shop.status.json"] = "c"
			o.Content["results/shop.status.json"] = map[string]any{"state": "failed", "error": "other", "ran": json.Number("2"), "step": json.Number("0")}
		}},
		"exit code":     {func(o *outcome) { o.Exit = 0 }, 1},
		"a line":        {func(o *outcome) { o.Stdout[0] = "models: fake" }, 1},
		"a JSON value":  {func(o *outcome) { o.Stdout[1] = map[string]any{"error": "", "cost": json.Number("3")} }, 1},
		"compact JSON":  {func(o *outcome) { o.compact = []string{"stdout"} }, 1},
		"stderr":        {func(o *outcome) { o.Stderr = []any{} }, 1},
		"a file":        {func(o *outcome) { o.Files["results/shop/manifest.json"] = "z" }, 1},
		"no file":       {func(o *outcome) { delete(o.Files, "results/shop/manifest.json") }, 1},
		"one file more": {func(o *outcome) { o.Files["x"] = "y" }, 1},
		"the status file": {func(o *outcome) {
			o.Content["results/shop.status.json"] = map[string]any{"state": "idle", "ran": json.Number("2")}
		}, 1},
		"a note on the board": {func(o *outcome) { o.Boards = nil }, 1},
		"a branch":            {func(o *outcome) { o.Clones = map[string][]string{"shop": {"main 1"}} }, 1},
		"a removed file":      {func(o *outcome) { o.Removed = []string{"x"} }, 1},
	} {
		t.Run(name, func(t *testing.T) {
			got := recorded()
			tt.change(&got)
			if found := compare(recorded(), got); len(found) != tt.want {
				t.Errorf("got %d differences, want %d: %v", len(found), tt.want, found)
			}
		})
	}
	usage := outcome{Exit: 2, Stderr: map[string]any{"error": "Invalid value for --title: the title is empty"}}
	if found := compare(usage, outcome{Exit: 2, Stderr: []any{"Error: the title is long"}}); len(found) != 1 {
		t.Errorf("another refusal gives %v", found)
	}
	help := outcome{Help: map[string][]string{"options": {"--json"}, "arguments": {"repo"}}}
	if found := compare(help, outcome{Stdout: []any{"  --yaml  as YAML"}}); len(found) != 3 {
		t.Errorf("another help gives %v", found)
	}
}
