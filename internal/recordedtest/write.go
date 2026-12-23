package recordedtest

import (
	"bytes"
	"compress/gzip"
	"encoding/json/v2"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/canon"
)

// GoldenFolder returns where testdata records a variant of an example repository.
func GoldenFolder(example string, variant Variant) string { return goldenFolder(example, variant) }

// Write replaces the recording in a folder, except for the export. It is for a change that is meant to alter what the
// thinkers write. ReadGolden reads the files again.
func (rec *Recording) Write(folder string) error {
	files := map[string][]any{
		"frames": anys(rec.Frames), "requests": anys(rec.Requests), "notes": rec.noteRows(), "runs": rec.runRows(),
		"current": rec.outputRows(), "relations": rec.relationRows(),
	}
	if variant := Variant(filepath.Base(folder)); variant != Refused && variant != Resumed { // those of Fake count for them too
		files["attachments"] = rec.attachmentRows()
	}
	for name, rows := range files {
		if err := writeRows(folder, name, rows); err != nil {
			return err
		}
	}
	return nil
}

// WriteExport replaces the recorded export in a folder with the files below the folder results.
func WriteExport(folder, results string) error {
	files, err := readTree(results)
	if err != nil {
		return err
	}
	var rows []any
	for _, path := range slices.Sorted(maps.Keys(files)) {
		rows = append(rows, map[string]string{"path": path, "text": masked(files[path])})
	}
	return writeRows(folder, "export", rows)
}

func anys[T any](items []T) []any {
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item
	}
	return out
}

func (rec *Recording) noteRows() []any {
	var rows []any
	for _, id := range slices.Sorted(maps.Keys(rec.Notes)) {
		n := rec.Notes[id]
		rows = append(rows, map[string]any{
			"id": n.ID, "kind": n.Kind, "schema_version": n.SchemaVersion, "level": n.Level, "summary": n.Summary, "subject": n.Subjects,
			"time_model": n.TimeModel, "valid_from": n.ValidFrom, "valid_to": orNull(n.ValidTo), "status": n.Status,
			"confidence": n.Confidence, "payload": n.Payload, "locator": n.Locator, "finding_key": orNull(n.FindingKey),
			"frame": n.Frame, "thinker": n.Thinker, "attachment_hash": orNull(n.Attachment),
		})
	}
	return rows
}

func (rec *Recording) attachmentRows() []any {
	var rows []any
	for _, hash := range slices.Sorted(maps.Keys(rec.Attachments)) {
		rows = append(rows, map[string]any{"hash": hash, "attachment": rec.Attachments[hash]})
	}
	return rows
}

// sorted returns the runs by thinker and frame, each in its order.
func (rec *Recording) sorted() []Run {
	runs := slices.Clone(rec.Runs)
	slices.SortStableFunc(runs, func(a, b Run) int {
		return strings.Compare(a.Thinker+" "+a.Frame.Key, b.Thinker+" "+b.Frame.Key)
	})
	return runs
}

func (rec *Recording) runRows() []any {
	var rows []any
	for _, r := range rec.sorted() {
		problem, _, _ := strings.Cut(r.Error, "\n")
		rows = append(rows, runRow{
			Thinker: r.Thinker, Frame: r.Frame.Key, Label: r.Frame.Label, Seq: r.Seq, Status: r.Status, Version: r.Version, Type: r.Type,
			Inputs: r.InputCount, Outputs: r.Outputs, Rejected: r.Rejected, Current: r.Current, Model: orNull(r.Model),
			Models: orNull(r.Models), Error: orNull(problem), Started: masked(r.StartedAt),
		})
	}
	return rows
}

func (rec *Recording) outputRows() []any {
	var rows []any
	for _, r := range rec.sorted() {
		if r.Current {
			rows = append(rows, map[string]any{"thinker": r.Thinker, "frame": r.Frame.Key, "ids": slices.Sorted(slices.Values(r.OutputIDs))})
		}
	}
	return rows
}

func (rec *Recording) relationRows() []any {
	type place struct{ src, dst, typ, selector string }
	stated := make(map[place]map[string]any)
	for _, r := range rec.sorted() {
		for _, rel := range r.Relations {
			at := place{rel.Src, rel.Dst, string(rel.Type), rel.Selector}
			if stated[at] == nil {
				stated[at] = map[string]any{
					"from": rel.Src, "to": rel.Dst, "type": rel.Type, "selector": rel.Selector, "confidence": rel.Confidence, "stated_by": [][2]string(nil),
				}
			}
			by, _ := stated[at]["stated_by"].([][2]string)
			stated[at]["stated_by"] = append(by, [2]string{r.Thinker, r.Frame.Key})
		}
	}
	var rows []any
	for _, at := range slices.SortedFunc(maps.Keys(stated), func(a, b place) int {
		return slices.Compare([]string{a.src, a.dst, a.typ, a.selector}, []string{b.src, b.dst, b.typ, b.selector})
	}) {
		rows = append(rows, stated[at])
	}
	return rows
}

func orNull(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

func writeRows(folder, name string, rows []any) error {
	var zipped bytes.Buffer
	out, err := gzip.NewWriterLevel(&zipped, gzip.BestCompression)
	if err != nil {
		return err
	}
	for _, row := range rows {
		line, err := canon.Marshal(row)
		if _, isRequest := row.(Request); isRequest {
			line, err = json.Marshal(row) // the model reads the keys of a schema in the order sent
		}
		if err != nil {
			return fmt.Errorf("record %s: %w", name, err)
		}
		if _, err := out.Write(append(line, '\n')); err != nil {
			return fmt.Errorf("record %s: %w", name, err)
		}
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("record %s: %w", name, err)
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, name+goldenSuffix), zipped.Bytes(), 0o644)
}
