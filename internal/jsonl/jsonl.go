// Package jsonl reads and writes JSON lines files: the GitHub cache, the review log and the usage log.
package jsonl

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Project-Checky/Checky/internal/atomicfile"
	"github.com/Project-Checky/Checky/internal/canon"
)

// lenient reads what other programs write: a repeated name counts with its last value, broken UTF-8 is replaced.
var lenient = json.JoinOptions(jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))

// Read decodes every line of the file that holds a JSON object. A missing file has no rows, and a line that is no
// JSON object is skipped: the last line of a file somebody is writing to may be half a line. A row that is an
// object but does not fit T is an error. Read into a map or jsontext.Value to judge the rows one by one.
func Read[T any](path string) ([]T, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read rows: %w", err)
	}
	var rows []T
	number := 0
	for line := range bytes.SplitSeq(data, []byte("\n")) { // U+2028 may stand inside a string, so only this one ends a line
		number++
		if !isObject(line) {
			continue
		}
		var row T
		if err := json.Unmarshal(line, &row, lenient); err != nil {
			return nil, fmt.Errorf("read %s, line %d: %w", path, number, err)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func isObject(line []byte) bool {
	value := jsontext.Value(line)
	return value.Kind() == jsontext.KindBeginObject && value.IsValid(lenient)
}

// Write replaces the file with one line of canonical JSON per row.
func Write[T any](path string, rows []T) error {
	return atomicfile.WriteTo(path, 0o644, func(w io.Writer) error {
		for _, row := range rows {
			if err := WriteRow(w, row); err != nil {
				return err
			}
		}
		return nil
	})
}

// Append adds one row at the end of the file, in one write, so the rows of two processes do not mix.
func Append(path string, row any) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("append a row: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("append a row: %w", err)
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	return WriteRow(file, row)
}

// WriteRow writes one line of canonical JSON.
func WriteRow(w io.Writer, row any) error {
	line, err := canon.Marshal(row)
	if err != nil {
		return err
	}
	_, err = w.Write(append(line, '\n'))
	return err
}
