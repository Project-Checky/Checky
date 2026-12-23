package roundtest

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/Project-Checky/Checky/internal/note"
)

// Manifest is the part of the manifest of an export that the tests read.
type Manifest struct {
	Demo      bool `json:"demo"`
	Snapshots []struct {
		Label  string `json:"label"`
		Commit string `json:"commit"`
	} `json:"snapshots"`
	Rounds []struct {
		ID     string `json:"id"`
		Source string `json:"source"`
	} `json:"rounds"`
	Backups []struct {
		ID string `json:"id"`
	} `json:"backups"`
	Reviews struct {
		Pending int     `json:"pending"`
		Since   *string `json:"since"`
	} `json:"reviews"`
}

// Head returns the commit of the snapshot head.
func (m Manifest) Head() string {
	for _, s := range m.Snapshots {
		if s.Label == "head" {
			return s.Commit
		}
	}
	return ""
}

// Exported returns the path of a file of the export.
func (s *Shop) Exported(name string) string {
	return filepath.Join(s.Setup.Dirs.Results, s.Repo.Name, name)
}

// Manifest reads the manifest of the export.
func (s *Shop) Manifest(tb testing.TB) Manifest {
	tb.Helper()
	return readJSON[Manifest](tb, s.Exported("manifest.json"))
}

// ExportedNote is a note of an export.
type ExportedNote struct {
	note.Exported

	Current bool `json:"current"`
}

// ExportedNotes reads the notes of a kind from the export.
func (s *Shop) ExportedNotes(tb testing.TB, kind string) []ExportedNote {
	tb.Helper()
	return readJSON[struct {
		Notes []ExportedNote `json:"notes"`
	}](tb, s.Exported("notes/"+kind+".json")).Notes
}

func readJSON[T any](tb testing.TB, path string) (value T) {
	tb.Helper()
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &value)
	}
	if err != nil {
		tb.Fatal(err)
	}
	return value
}
