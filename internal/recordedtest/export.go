package recordedtest

import (
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// ReadExport returns the recorded export of an example repository: the text of every file by its path below the folder
// with the exports. A file that is zipped is there unzipped. Refused and Resumed have none.
func ReadExport(example string, variant Variant) (map[string]string, error) {
	type fileRow struct {
		Path string `json:"path"`
		Text string `json:"text"`
	}
	files := make(map[string]string)
	err := eachRow(goldenFolder(example, variant), "export", func(row fileRow) error { files[row.Path] = row.Text; return nil })
	return files, err
}

// DiffExport compares the files below the folder results with a recorded export. JSON counts as a value, any other file
// as text. A lock file must only be there or not in both, and the hash of the code of the exporter may differ.
func DiffExport(recorded map[string]string, results string) ([]string, error) {
	written, err := readTree(results)
	if err != nil {
		return nil, err
	}
	var out []string
	want, got := slices.Sorted(maps.Keys(recorded)), slices.Sorted(maps.Keys(written))
	for _, path := range without(want, got) {
		out = append(out, "missing file "+path)
	}
	for _, path := range without(got, want) {
		out = append(out, "new file "+path)
	}
	for _, path := range want {
		text, found := written[path]
		if !found {
			continue
		}
		if diff := diffFile(path, recorded[path], text); diff != "" {
			out = append(out, fmt.Sprintf("file %s:\n%s", path, diff))
		}
	}
	return out, nil
}

func readTree(folder string) (map[string]string, error) {
	files := make(map[string]string)
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.HasSuffix(path, ".gz") {
			if data, err = unzip(data); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
		name, err := filepath.Rel(folder, path)
		files[filepath.ToSlash(name)] = string(data)
		return err
	})
	return files, err
}

func unzip(data []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	text, err := io.ReadAll(r)
	return text, errors.Join(err, r.Close())
}

var exportCode = regexp.MustCompile(`"export_code": ?"[^"]*"`)

// masked hides what differs by design: the hash of the exporter, and the times, for which the recording has words.
func masked(text string) string {
	text = strings.NewReplacer(firstRound, clockNames[0], secondRound, clockNames[2]).Replace(text)
	return exportCode.ReplaceAllLiteralString(text, `"export_code": "<code>"`)
}

func diffFile(path, recorded, written string) string {
	if strings.HasSuffix(path, ".lock") {
		return ""
	}
	recorded, written = masked(recorded), masked(written)
	if !strings.HasSuffix(strings.TrimSuffix(path, ".gz"), ".json") {
		if recorded == written {
			return ""
		}
		return textutil.Truncate(cmp.Diff(recorded, written), diffShown)
	}
	want, wantErr := canon.Canonicalize([]byte(recorded))
	got, gotErr := canon.Canonicalize([]byte(written))
	if err := errors.Join(wantErr, gotErr); err != nil {
		return err.Error()
	}
	if bytes.Equal(want, got) {
		return ""
	}
	return diffJSON(want, got)
}
