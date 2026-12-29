// Command todo is an example of a Checky plugin. It counts the open TODO comments in the production files of every
// analysed commit, and reports the files with many of them.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/sdk"
)

func main() { sdk.Serve(plugin) }

var plugin = sdk.Plugin{Name: "todo", New: func(config json.RawMessage) ([]sdk.Thinker, error) {
	s := settings{Words: []string{"TODO", "FIXME"}, Many: 5}
	if config != nil {
		if err := json.Unmarshal(config, &s); err != nil {
			return nil, err
		}
	}
	if len(s.Words) == 0 || slices.Contains(s.Words, "") {
		return nil, errors.New("words must name at least one word, and none of them empty")
	}
	return []sdk.Thinker{comments{s}}, nil
}}

type settings struct {
	Words []string `json:"words"` // that mark open work
	Many  int      `json:"many"`  // from how many a file is a finding
}

type comments struct{ settings }

func (comments) Manifest() sdk.Manifest {
	return sdk.Manifest{
		ID: "todo.comments", Version: "1.0.0", Frame: sdk.Snapshot,
		Consumes:  []sdk.Input{sdk.Own("repo.snapshot")},
		Detectors: []sdk.Detector{{ID: "todo.many", Singular: "file with much open work", Plural: "files with much open work"}},
		Metrics:   []sdk.MetricInfo{{Name: "todo.lines", Label: "Lines that mark open work", Unit: "lines", Type: sdk.Count, Rising: sdk.Worse}},
	}
}

func (c comments) Run(ctx context.Context, rc *sdk.Run) error {
	tree, err := rc.Tree(ctx)
	if err != nil {
		return err
	}
	var paths []string
	moduleOf := make(map[string]string)
	perModule := make(map[string]int)
	for _, f := range tree {
		if f.Role == sdk.Production && f.Module != "" {
			paths = append(paths, f.Path)
			moduleOf[f.Path] = f.Module
			perModule[f.Module] = 0
		}
	}

	var found []sdk.Finding
	for f, err := range rc.Files(ctx, paths...) {
		if err != nil {
			return err
		}
		if f.Unreadable != "" {
			rc.Logf(ctx, "%s is left out: %s", f.Path, f.Unreadable)
			continue
		}
		lines := c.marked(f.Data)
		perModule[moduleOf[f.Path]] += len(lines)
		if len(lines) < c.Many {
			continue
		}
		finding := sdk.Finding{
			Detector: "todo.many", Category: sdk.ChangeRisk, Title: "Much open work in one file", Strength: float64(len(lines)),
			Summary: fmt.Sprintf("%s has %d lines that mark open work.", f.Path, len(lines)),
			Files:   []string{f.Path}, Measures: map[string]any{"lines": len(lines)},
		}
		for _, line := range lines[:min(5, len(lines))] {
			finding.Locations = append(finding.Locations, sdk.Location{Path: f.Path, Start: line, End: line})
		}
		found = append(found, finding)
	}
	if err := sdk.Refused(rc.ReportFindings(ctx, found)); err != nil {
		return err
	}

	var metrics []sdk.Metric
	for _, module := range slices.Sorted(maps.Keys(perModule)) { // the order of a map must not reach a report
		metrics = append(metrics, sdk.Metric{
			Name: "todo.lines", Module: module, Value: float64(perModule[module]),
			Summary: fmt.Sprintf("At %s, the module %s has %d lines that mark open work.", rc.Frame.Label, module, perModule[module]),
		})
	}
	return sdk.Refused(rc.ReportMetrics(ctx, metrics...))
}

// marked returns the numbers of the lines with one of the words.
func (c comments) marked(text []byte) []int {
	var out []int
	number := 0
	for line := range bytes.Lines(text) {
		number++
		if slices.ContainsFunc(c.Words, func(word string) bool { return bytes.Contains(line, []byte(word)) }) {
			out = append(out, number)
		}
	}
	return out
}
