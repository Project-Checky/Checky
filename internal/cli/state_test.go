package cli_test

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// state is what a case has on disk.
type state struct {
	files  map[string][]byte // by path. Empty for boards and locks, unzipped, and for "x.att/" the names in that folder
	boards map[string]boardState
	clones map[string][]string // the branches of each clone
}

type boardState struct {
	runs  map[string]runRow
	notes map[string]string // id -> kind
}

type runRow struct {
	thinker, frame, status, outputs, rejected string
	failure                                   sql.NullString
	seq                                       int
}

func (p *player) state(t *testing.T) state {
	t.Helper()
	s := state{files: make(map[string][]byte), boards: make(map[string]boardState), clones: make(map[string][]string)}
	err := filepath.WalkDir(p.work, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(p.work, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if slices.Contains([]string{"repos", "home", "bin", "config", "data/logs"}, name) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || strings.HasSuffix(name, "-wal") || strings.HasSuffix(name, "-shm") {
			return nil
		}
		return s.add(path, name)
	})
	if err != nil {
		t.Fatal(err)
	}
	clones, err := filepath.Glob(p.work + "/repos/*/.git")
	if err != nil {
		t.Fatal(err)
	}
	for _, clone := range clones {
		refs, err := exec.Command("git", "-C", clone, "for-each-ref", "--format=%(refname) %(objectname:short=12)", "refs/heads").Output()
		if err != nil {
			t.Fatal(err)
		}
		s.clones[filepath.Base(filepath.Dir(clone))] = strings.Split(strings.TrimSpace(string(refs)), "\n")
	}
	return s
}

func (s *state) add(path, name string) error {
	if folder, file, found := strings.Cut(name, ".att/"); found { // the name of an attachment is the hash of its content
		folder += ".att/"
		s.files[folder] = append(s.files[folder], file+"\n"...)
		return nil
	}
	switch filepath.Ext(name) {
	case ".lock":
		s.files[name] = nil
		return nil
	case ".sqlite":
		s.files[name] = nil
		if !strings.Contains(name, "/backup/") {
			s.boards[name] = readBoard(path)
		}
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if strings.HasSuffix(name, ".gz") {
		reader, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if data, err = io.ReadAll(reader); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	s.files[name] = data
	return nil
}

// readBoard returns the runs and notes of a board, nothing when the file is none.
func readBoard(path string) boardState {
	found := boardState{runs: make(map[string]runRow), notes: make(map[string]string)}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return boardState{}
	}
	defer func() { _ = db.Close() }()
	err = eachRow(db, "SELECT id, thinker, frame_key, status, output_ids, rejected, error, seq FROM runs", func(rows *sql.Rows) error {
		var id string
		var run runRow
		err := rows.Scan(&id, &run.thinker, &run.frame, &run.status, &run.outputs, &run.rejected, &run.failure, &run.seq)
		found.runs[id] = run
		return err
	})
	if err == nil {
		err = eachRow(db, "SELECT id, kind FROM notes", func(rows *sql.Rows) error {
			var id, kind string
			err := rows.Scan(&id, &kind)
			found.notes[id] = kind
			return err
		})
	}
	if err != nil {
		return boardState{}
	}
	return found
}

func eachRow(db *sql.DB, query string, scan func(*sql.Rows) error) error {
	rows, err := db.Query(query)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

var compactJSON = regexp.MustCompile(`"(?:error|state|phase|line|reply)":\S`)

// outcome returns what a command printed.
func (p *player) outcome(exit int, stdout, stderr string) outcome {
	// the first backup of the case is <backup 1>, wherever its id is printed first
	backups, _ := filepath.Glob(p.work + "/data/backup/*/*")
	for _, folder := range slices.SortedFunc(slices.Values(backups), func(a, b string) int { return cmp.Compare(filepath.Base(a), filepath.Base(b)) }) {
		p.text(filepath.Base(folder))
	}
	got := outcome{Exit: exit, Stdout: linesOf(p.text(stdout)), Stderr: linesOf(p.text(stderr))}
	if compactJSON.MatchString(stdout) {
		got.compact = append(got.compact, "stdout")
	}
	files, _ := filepath.Glob(p.work + "/results/*.status.json")
	for _, file := range files {
		if data, err := os.ReadFile(file); err == nil && compactJSON.Match(data) {
			got.compact = append(got.compact, filepath.Base(file))
		}
	}
	return got
}

// linesOf returns the lines. JSON stands for its line, or for the whole output, as a value.
func linesOf(text string) []any {
	if trimmed := strings.TrimSpace(text); strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var value any
		if err := json.Unmarshal([]byte(trimmed), new(any)); err == nil && decode([]byte(trimmed), &value) == nil {
			return []any{value}
		}
	}
	lines := []any{}
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, " \t\r\n")
		var value any
		if strings.HasPrefix(line, "{") && decode([]byte(line), &value) == nil {
			lines = append(lines, value)
		} else {
			lines = append(lines, line)
		}
	}
	return lines
}

// changes adds what is new on disk to an outcome.
func (p *player) changes(got *outcome, before, after state) {
	got.Files, got.Content = make(map[string]string), make(map[string]any)
	old, fresh := p.masked(before.files), p.masked(after.files)
	for name, path := range fresh {
		data, earlier := after.files[path], []byte(nil)
		if oldPath, there := old[name]; there {
			earlier = before.files[oldPath]
			if bytes.Equal(earlier, data) || p.digest(name, earlier) == p.digest(name, data) {
				continue
			}
		}
		got.Files[name] = p.digest(name, data)
		switch {
		case strings.HasSuffix(name, ".status.json"):
			got.Content[name] = p.status(data)
		case name == "results/index.json":
			got.Content[name] = p.value(data)
		case strings.HasSuffix(name, "review-log.jsonl"):
			added := []any{}
			for line := range bytes.Lines(data[len(earlier):]) {
				added = append(added, p.value(line))
			}
			got.Content[name] = added
		}
	}
	for name := range old {
		if _, there := fresh[name]; !there {
			got.Removed = append(got.Removed, name)
		}
	}
	slices.Sort(got.Removed)
	got.Boards = make(map[string]any)
	for path, board := range after.boards {
		if change := p.boardChange(before.boards[path], board); change != nil {
			got.Boards[p.name(path)] = change
		}
	}
	got.Clones = make(map[string][]string)
	for name, refs := range after.clones {
		if !slices.Equal(before.clones[name], refs) {
			got.Clones[name] = refs
		}
	}
}

// masked returns the paths by their masked names.
func (p *player) masked(files map[string][]byte) map[string]string {
	names := make(map[string]string, len(files))
	for _, path := range slices.Sorted(maps.Keys(files)) {
		names[p.name(path)] = path
	}
	return names
}

func (p *player) value(data []byte) any {
	var value any
	if err := decode([]byte(p.text(string(data))), &value); err != nil {
		return "no JSON: " + err.Error()
	}
	return value
}

// status returns the status file with its last events as short lines.
func (p *player) status(data []byte) any {
	fields, ok := p.value(data).(map[string]any)
	if !ok {
		return string(data)
	}
	lines := []any{}
	events, _ := fields["events"].([]any)
	for _, event := range events[max(0, len(events)-3):] {
		if e, ok := event.(map[string]any); ok {
			lines = append(lines, fmt.Sprintf("%v %v %v, %v notes", e["thinker"], e["frame"], e["status"], e["notes"]))
		}
	}
	fields["events"] = lines
	return fields
}

// boardChange returns the new or changed runs and the number of new notes per kind, nil when there are none.
func (p *player) boardChange(before, after boardState) any {
	var fresh []runRow
	for id, run := range after.runs {
		if before.runs[id] != run {
			fresh = append(fresh, run)
		}
	}
	slices.SortFunc(fresh, func(a, b runRow) int {
		return cmp.Or(cmp.Compare(a.thinker, b.thinker), cmp.Compare(a.frame, b.frame), cmp.Compare(a.seq, b.seq))
	})
	added := make(map[string]any)
	for id, kind := range after.notes {
		if _, there := before.notes[id]; !there {
			count, _ := added[kind].(int)
			added[kind] = count + 1
		}
	}
	change := make(map[string]any)
	if len(fresh) > 0 {
		change["runs"] = p.runLines(fresh)
	}
	if len(added) > 0 {
		change["notes"] = added
	}
	if len(change) == 0 {
		return nil
	}
	return change
}

func (p *player) runLines(runs []runRow) []any {
	lines := []any{}
	if len(runs) > 30 { // the output of the command names each one
		counts := make(map[string]int)
		for _, run := range runs {
			counts[run.status]++
		}
		for _, status := range slices.Sorted(maps.Keys(counts)) {
			lines = append(lines, fmt.Sprintf("%d %s", counts[status], status))
		}
		return lines
	}
	for _, run := range runs {
		line := fmt.Sprintf("%s %s %s, %d notes, %d rejected", run.thinker, run.frame, run.status, itemsIn(run.outputs), itemsIn(run.rejected))
		if first, _, _ := strings.Cut(run.failure.String, "\n"); first != "" {
			line += ", error: " + first
		}
		lines = append(lines, p.text(line))
	}
	return lines
}

func itemsIn(list string) int {
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(list), &items); err != nil {
		return -1
	}
	return len(items)
}
