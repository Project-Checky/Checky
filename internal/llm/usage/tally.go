package usage

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/Project-Checky/Checky/internal/llm/internal/loose"
)

// tally holds the sums of a log, read up to offset. Every request checks the limits with the log locked: reading the
// whole log each time would make the requests of all processes wait for each other, longer with every line. A tally
// reads only the lines that came since (docs/adr/0336). Its zero value has read nothing.
type tally struct {
	offset  int64
	total   map[string]float64 // provider to cost
	byDay   map[dayOf]float64
	counted map[string]line // reservation to the line that counts for it, by the rule of Log.Entries
}

type dayOf struct{ day, provider string }

type line struct {
	of   dayOf
	cost float64
}

// read takes the complete lines written since the last read. A log that got shorter is read again from the start.
func (t *tally) read(path string) (err error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		t.reset()
		return nil
	}
	if err != nil {
		return fmt.Errorf("usage log: %w", err)
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("usage log: %w", err)
	}
	if t.total == nil || info.Size() < t.offset {
		t.reset()
	}
	data, err := io.ReadAll(io.NewSectionReader(file, t.offset, info.Size()-t.offset))
	if err != nil {
		return fmt.Errorf("usage log: %w", err)
	}
	// a line without its end is still being written: it is read next time
	data = data[:bytes.LastIndexByte(data, '\n')+1]
	entries, err := parseRows[Entry](data)
	if err != nil {
		return fmt.Errorf("usage log %s: %w", path, err)
	}
	for _, entry := range entries {
		t.take(entry)
	}
	t.offset += int64(len(data))
	return nil
}

func (t *tally) reset() {
	*t = tally{total: map[string]float64{}, byDay: map[dayOf]float64{}, counted: map[string]line{}}
}

func (t *tally) take(entry Entry) {
	day := entry.Timestamp[:min(len("2006-01-02"), len(entry.Timestamp))]
	taken := line{of: dayOf{day, entry.Provider}, cost: entry.CostUSD}
	if entry.Reservation != "" {
		if earlier, ok := t.counted[entry.Reservation]; ok {
			if entry.Status == StatusAbandoned {
				return
			}
			t.add(earlier.of, -earlier.cost)
		}
		t.counted[entry.Reservation] = taken
	}
	t.add(taken.of, taken.cost)
}

func (t *tally) add(of dayOf, cost float64) {
	t.total[of.provider] += cost
	t.byDay[of] += cost
}

// readRows returns the rows of a file. A missing file has none.
func readRows[T any](path string) ([]T, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("usage log: %w", err)
	}
	rows, err := parseRows[T](data)
	if err != nil {
		return nil, fmt.Errorf("usage log %s: %w", path, err)
	}
	return rows, nil
}

// parseRows skips a line that is no JSON object: another process may be writing it. An object that is no row is an
// error, because spending that is not counted would let requests cross the limit.
func parseRows[T any](data []byte) ([]T, error) {
	var rows []T
	for text := range bytes.SplitSeq(data, []byte("\n")) {
		value, err := loose.Clean(text)
		if err != nil || value.Kind() != jsontext.KindBeginObject {
			continue
		}
		var row T
		if err := json.Unmarshal(value, &row); err != nil {
			return nil, fmt.Errorf("line %q: %w", text, err)
		}
		rows = append(rows, row)
	}
	return rows, nil
}
