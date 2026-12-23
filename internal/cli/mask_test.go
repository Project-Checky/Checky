package cli_test

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// masker replaces what differs from run to run: folders, times, seconds, run ids and the ids of notes that hold a time.
type masker struct {
	work   string
	known  map[string]bool
	base   span
	steps  []span            // when the commands of the case ran
	notes  map[string]string // id of a note no recorded round has -> its name in this case
	stamps map[string]string // the same for backups
}

func newMasker(work string, known map[string]bool, base span) *masker {
	return &masker{work: work, known: known, base: base, notes: make(map[string]string), stamps: make(map[string]string)}
}

var (
	stampText  = regexp.MustCompile(`\b\d{8}T\d{6}Z(?:-\d+)?`)
	timeText   = regexp.MustCompile(`\b\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ`)
	dayText    = regexp.MustCompile(`\b\d{4}-\d\d-\d\d\b`)
	runText    = regexp.MustCompile(`\br_[0-9a-f]{16}\b`)
	noteText   = regexp.MustCompile(`\bn_[0-9a-f]{16}\b`)
	fieldTexts = []struct {
		pattern *regexp.Regexp
		by      string
	}{
		{regexp.MustCompile(`("seconds": ?)[-+.\de]+`), `${1}"<seconds>"`},
		// the key of an answer covers the notes the question found, so it holds the id of the question and with it a time
		{regexp.MustCompile(`("input_key": ?)"[0-9a-f]+"`), `${1}"<key>"`},
		{regexp.MustCompile(`("export_code": ?)"[0-9a-f]+"`), `${1}"<code>"`},
		{regexp.MustCompile(`\b\d+\.\d\ds\b`), "<seconds>s"},
		{regexp.MustCompile(`(, )\d+\.\d\d s, `), "${1}<seconds> s, "},
		{regexp.MustCompile(`\bpid=\d+`), "pid=<pid>"},
	}
)

// text masks a text and gives each new note a number.
func (m *masker) text(text string) string { return m.mask(text, true) }

// name masks a path or the content of a file, where every new note is the same "<note>".
func (m *masker) name(text string) string { return m.mask(text, false) }

func (m *masker) mask(text string, numbered bool) string {
	text = strings.ReplaceAll(text, m.work, "<work>")
	text = stampText.ReplaceAllStringFunc(text, m.stamp)
	text = timeText.ReplaceAllStringFunc(text, m.time)
	today := make(map[string]bool)
	for _, s := range append(slices.Clone(m.steps), m.base) {
		if !s.from.IsZero() {
			today[s.from.UTC().Format(time.DateOnly)], today[s.to.UTC().Format(time.DateOnly)] = true, true
		}
	}
	text = dayText.ReplaceAllStringFunc(text, func(day string) string { // a time has no word boundary behind its day
		if today[day] {
			return "<today>"
		}
		return day
	})
	text = runText.ReplaceAllLiteralString(text, "<run>")
	text = noteText.ReplaceAllStringFunc(text, func(id string) string {
		switch {
		case m.known[id]:
			return id
		case !numbered:
			return "<note>"
		}
		return nameOf(m.notes, id, "note")
	})
	for _, field := range fieldTexts {
		text = field.pattern.ReplaceAllString(text, field.by)
	}
	return text
}

// nameOf returns "<what 1>" for the first id, "<what 2>" for the next one.
func nameOf(names map[string]string, id, what string) string {
	if names[id] == "" {
		names[id] = fmt.Sprintf("<%s %d>", what, len(names)+1)
	}
	return names[id]
}

func (m *masker) ofAStep(when time.Time) bool {
	return slices.ContainsFunc(m.steps, func(s span) bool { return s.holds(when) })
}

func (m *masker) time(text string) string {
	when, err := time.Parse("2006-01-02T15:04:05Z", text)
	switch {
	case err != nil:
		return text
	case m.ofAStep(when):
		return "<now>"
	case m.base.holds(when):
		return "<base>"
	}
	return text
}

func (m *masker) stamp(text string) string {
	when, err := time.Parse("20060102T150405Z", text[:16])
	if err != nil || !m.ofAStep(when) {
		return text
	}
	return nameOf(m.stamps, text, "backup")
}

// digest returns 12 digits of the hash of the masked content of a file, "" for an empty one. JSON counts as a value.
func (m *masker) digest(name string, data []byte) string {
	if len(data) == 0 {
		return ""
	}
	text := m.name(string(data))
	if strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".json.gz") {
		var value any
		if err := decode([]byte(text), &value); err != nil {
			return "no JSON: " + err.Error()
		}
		if strings.HasSuffix(name, "/manifest.json") {
			hideFailures(value)
		}
		text = canonical(value)
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:12]
}

// hideFailures takes the error texts of failed runs out of a manifest: the recorded version words them in another way.
func hideFailures(manifest any) {
	fields, _ := manifest.(map[string]any)
	runs, _ := fields["runs"].([]any)
	for _, run := range runs {
		if run, ok := run.(map[string]any); ok && run["status"] == "failed" && run["error"] != nil {
			run["error"] = "<error>"
		}
	}
}

// canonical returns the JSON text the digests in testdata/cli are made of: sorted keys, indented by one blank, 3.0 as 3,
// and a list that names a new note sorted, because its order can come from an id that holds a time.
func canonical(value any) string {
	return writeJSON(value, ",\n", ": ", 0)
}

// writeJSON puts comma between two items. One with a line break indents.
func writeJSON(value any, comma, colon string, depth int) string {
	open, end := "", ""
	if strings.HasSuffix(comma, "\n") {
		open, end = "\n"+strings.Repeat(" ", depth+1), "\n"+strings.Repeat(" ", depth)
	}
	between := strings.TrimSuffix(comma, "\n") + open
	switch value := value.(type) {
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(value)
	case string:
		quoted, _ := jsontext.AppendQuote(nil, value)
		return string(quoted)
	case json.Number:
		return number(string(value))
	case []any:
		if len(value) == 0 {
			return "[]"
		}
		if slices.ContainsFunc(value, namesNewNote) {
			value = slices.SortedStableFunc(slices.Values(value), func(a, b any) int {
				return cmp.Compare(writeJSON(a, ", ", ": ", 0), writeJSON(b, ", ", ": ", 0))
			})
		}
		items := make([]string, len(value))
		for i, item := range value {
			items[i] = writeJSON(item, comma, colon, depth+1)
		}
		return "[" + open + strings.Join(items, between) + end + "]"
	case map[string]any:
		if len(value) == 0 {
			return "{}"
		}
		items := make([]string, 0, len(value))
		for _, key := range slices.Sorted(maps.Keys(value)) {
			quoted, _ := jsontext.AppendQuote(nil, key)
			items = append(items, string(quoted)+colon+writeJSON(value[key], comma, colon, depth+1))
		}
		return "{" + open + strings.Join(items, between) + end + "}"
	}
	panic(fmt.Sprintf("%T is no JSON value", value))
}

func namesNewNote(item any) bool {
	switch item := item.(type) {
	case string:
		return strings.Contains(item, "<note")
	case map[string]any:
		return slices.ContainsFunc([]string{"id", "from", "to", "src", "dst"}, func(key string) bool {
			id, _ := item[key].(string)
			return strings.Contains(id, "<note")
		})
	}
	return false
}

// number returns a number as the digests have it: a fraction in its shortest form, with an exponent below 0.0001 and from
// 1e16 on.
func number(text string) string {
	if !strings.ContainsAny(text, ".eE") {
		return text
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return text
	}
	if value == float64(int64(value)) {
		return strconv.FormatInt(int64(value), 10)
	}
	if size := max(value, -value); size >= 1e-4 && size < 1e16 {
		return strconv.FormatFloat(value, 'f', -1, 64)
	}
	return strconv.FormatFloat(value, 'e', -1, 64)
}
