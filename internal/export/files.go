package export

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/note"
)

// exportedNote is a note in the export, with what the export did to it.
type exportedNote struct {
	note.Exported

	Current         bool           `json:"current"` // false: replaced, and only here because an exported note still points to it
	OmittedSources  map[string]int `json:"omitted_sources,omitzero"`
	OmittedEvidence map[string]int `json:"omitted_evidence,omitzero"`
	// PayloadOmitted marks an envelope. It is there so a chain can be followed.
	PayloadOmitted       bool     `json:"payload_omitted,omitzero"`
	PayloadFieldsOmitted []string `json:"payload_fields_omitted,omitzero"`
	AttachmentFile       string   `json:"attachment_file,omitzero"`
}

func newExportedNote(n *note.Note, r *rules, chosen *selection) (exportedNote, error) {
	out := exportedNote{
		Exported: n.Export(), Current: chosen.current.Has(n.ID), OmittedSources: chosen.omittedSources[n.ID],
		OmittedEvidence: chosen.omittedEvidence[n.ID],
	}
	if r.attaches(n) {
		out.AttachmentFile = attachmentFile(n)
	}
	if chosen.envelopes[n.ID] {
		out.Payload, out.PayloadOmitted = jsontext.Value("{}"), true
		return out, nil
	}
	fields := r.fieldsLeftOut[n.Kind]
	if len(fields) == 0 {
		return out, nil
	}
	var err error
	out.Payload, out.PayloadFieldsOmitted, err = withoutFields(n.Payload, fields)
	return out, err
}

// withoutFields returns a payload without some fields, and which of them it had.
func withoutFields(payload jsontext.Value, fields []string) (rest jsontext.Value, had []string, err error) {
	var members map[string]jsontext.Value
	if err := json.Unmarshal(payload, &members); err != nil {
		return nil, nil, fmt.Errorf("shorten a payload: %w", err)
	}
	for _, field := range fields {
		if _, found := members[field]; found {
			delete(members, field)
			had = append(had, field)
		}
	}
	rest, err = canon.Marshal(members)
	return rest, had, err
}

// attachmentFile returns the path of the attachment of a note inside the export.
func attachmentFile(n *note.Note) string {
	return "attachments/" + n.ID + ".json.gz"
}

// writeNotes writes the notes, one file per kind, their attachments and the relations.
func writeNotes(ctx context.Context, folder string, src *source, r *rules, chosen *selection) error {
	byKind := make(map[string][]*note.Note)
	for _, id := range chosen.ids() {
		n := chosen.notes[id]
		byKind[n.Kind] = append(byKind[n.Kind], n)
	}
	for _, name := range slices.Sorted(maps.Keys(byKind)) {
		if err := ctx.Err(); err != nil {
			return context.Cause(ctx)
		}
		items := make([]exportedNote, len(byKind[name]))
		for i, n := range byKind[name] {
			var err error
			if items[i], err = newExportedNote(n, r, chosen); err != nil {
				return fmt.Errorf("note %s: %w", n.ID, err)
			}
			if items[i].AttachmentFile == "" {
				continue
			}
			if err := writeAttachment(folder, src, n); err != nil {
				return err
			}
		}
		if err := writeLines(filepath.Join(folder, "notes", name+".json"), `{"kind":"`+name+`","notes":[`, items, "]}"); err != nil {
			return err
		}
	}
	return writeLines(filepath.Join(folder, "relations.json"), "[", chosen.relations, "]")
}

func writeAttachment(folder string, src *source, n *note.Note) error {
	data, err := src.Attachment(n).JSON()
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(folder, attachmentFile(n)), func(w io.Writer) error {
		// no time in the header: the same content gives the same file
		zipped, err := gzip.NewWriterLevel(w, gzip.BestCompression)
		if err != nil {
			return err
		}
		zipped.Name = n.ID + ".json"
		_, err = zipped.Write(data)
		return errors.Join(err, zipped.Close())
	})
}

// writeIndented writes one value as JSON for a reader, with sorted keys.
func writeIndented(path string, value any) error {
	data, err := indented(value)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return writeFile(path, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

func indented(value any) ([]byte, error) {
	data, err := canon.Marshal(value)
	if err != nil {
		return nil, err
	}
	text := jsontext.Value(data)
	if err := text.Indent(jsontext.WithIndent(" ")); err != nil {
		return nil, err
	}
	return append(text, '\n'), nil
}

// writeLines writes a JSON file with one item per line: small, and a diff shows which item changed.
func writeLines[T any](path, head string, items []T, tail string) error {
	return writeFile(path, func(w io.Writer) error {
		if _, err := io.WriteString(w, head+"\n"); err != nil {
			return err
		}
		for i, item := range items {
			line, err := canon.Marshal(item)
			if err != nil {
				return err
			}
			if i < len(items)-1 {
				line = append(line, ',')
			}
			if _, err := w.Write(append(line, '\n')); err != nil {
				return err
			}
		}
		if len(items) == 0 {
			tail = "\n" + tail
		}
		_, err := io.WriteString(w, tail+"\n")
		return err
	})
}

// writeFile writes a new file. It needs no replacement in one step, because nobody reads the folder yet.
func writeFile(path string, write func(io.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	buffered := bufio.NewWriter(file)
	if err := errors.Join(write(buffered), buffered.Flush(), file.Close()); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
