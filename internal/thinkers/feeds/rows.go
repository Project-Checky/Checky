package feeds

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/Project-Checky/Checky/internal/jsonl"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// lenient takes the last value of a name that stands in a row twice, as the reader of the lines does.
var lenient = jsontext.AllowDuplicateNames(true)

// whole is a field that should hold a whole number. Any other value, also 3.0, reads as if the field were not there:
// a count that nobody can read must not cost the row.
type whole struct {
	value int
	ok    bool
}

// UnmarshalJSONFrom reads any JSON value.
func (w *whole) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(string(raw))
	*w = whole{value: n, ok: err == nil}
	return nil
}

// numberedRow is a row of a cache file about one pull request or issue.
type numberedRow struct {
	number int
	text   jsontext.Value
}

// readNumbered returns the rows of a cache file that state a number, sorted by it. Of several rows with one number the
// last one counts.
func readNumbered(path string) ([]numberedRow, error) {
	rows, err := jsonl.Read[jsontext.Value](path)
	if err != nil {
		return nil, err
	}
	byNumber := make(map[int]jsontext.Value, len(rows))
	for _, row := range rows {
		var id struct {
			Number whole `json:"number"`
		}
		if err := json.Unmarshal(row, &id, lenient); err == nil && id.Number.ok {
			byNumber[id.Number.value] = row
		}
	}
	out := make([]numberedRow, 0, len(byNumber))
	for _, number := range slices.Sorted(maps.Keys(byNumber)) {
		out = append(out, numberedRow{number, byNumber[number]})
	}
	return out, nil
}

// anyExists reports whether the folder holds at least one of the files.
func anyExists(folder string, names ...string) bool {
	return slices.ContainsFunc(names, func(name string) bool {
		_, err := os.Stat(filepath.Join(folder, name))
		return !errors.Is(err, fs.ErrNotExist)
	})
}

// inFolder returns the paths of files in a folder.
func inFolder(folder string, names ...string) []string {
	paths := make([]string, 0, len(names))
	for _, name := range names {
		paths = append(paths, filepath.Join(folder, name))
	}
	return paths
}

// refuse puts a row that gives no note on record.
func refuse(rc *thinker.Run, kindName, reason string) {
	rc.Reject(note.Rejection{What: kindName, Reason: reason})
}

// optional returns nil for an empty text.
func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}
