package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// transcript is one line of a file in testdata/cli, see its README.
type transcript struct {
	Name  string                `json:"name"`
	Base  string                `json:"base"`
	Repos map[string]repoChange `json:"repos"`
	Env   map[string]string     `json:"env"`
	GH    bool                  `json:"gh"`
	Steps []step                `json:"steps"`
}

type repoChange struct {
	From string         `json:"from"`
	Set  map[string]any `json:"set"`
	Drop []string       `json:"drop"`
}

// step is a command when it has Args, else a change to the folder.
type step struct {
	Args   []string          `json:"args"`
	Env    map[string]string `json:"env"`
	Hold   map[string]string `json:"hold"`
	When   *condition        `json:"when"`
	Signal string            `json:"signal"`
	Want   outcome           `json:"want"`
	fresh  *outcome          // what the command did when that differs and is to be recorded, see update

	Write  map[string]string `json:"write"`
	Remove []string          `json:"remove"`
	Rename []string          `json:"rename"`
	Git    []string          `json:"git"`
	Board  string            `json:"board"`
	SQL    string            `json:"sql"`
	Cache  string            `json:"cache"`
}

type condition struct {
	Stderr string         `json:"stderr"`
	Stdout string         `json:"stdout"`
	Status string         `json:"status"`
	Fields map[string]any `json:"fields"`
}

// outcome is what a command did, with everything masked that differs from run to run.
type outcome struct {
	Exit    int                 `json:"exit"`
	Stdout  []any               `json:"stdout"`
	Stderr  any                 `json:"stderr"`
	Help    map[string][]string `json:"help"`
	Files   map[string]string   `json:"files"`
	Removed []string            `json:"removed"`
	Content map[string]any      `json:"content"`
	Boards  map[string]any      `json:"boards"`
	Clones  map[string][]string `json:"clones"`

	compact []string // where JSON has no blank behind a colon
}

func TestTranscripts(t *testing.T) {
	if testing.Short() || raceDetector { // with the race detector it takes ten times as long. TestProcesses runs with it
		t.Skip("starts about 400 processes")
	}
	t.Parallel()
	files, err := filepath.Glob(testdata + "/cli/*.json")
	if err != nil || len(files) != 18 {
		t.Fatalf("got %d files in testdata/cli, want one per command and one for the program (%v)", len(files), err)
	}
	b := newBench(t)
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var recorded struct {
			Cases []transcript `json:"cases"`
		}
		if err := decode(data, &recorded); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		t.Run(strings.TrimSuffix(filepath.Base(file), ".json"), func(t *testing.T) {
			for _, spec := range recorded.Cases {
				t.Run(spec.Name, func(t *testing.T) {
					t.Parallel()
					play(t, b, spec)
				})
			}
		})
		if *update { // the cases above have ended
			record(t, file, recorded.Cases)
		}
	}
}

// decode keeps the numbers as they are written.
func decode(data []byte, into any) error {
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	return decoder.Decode(into)
}
