package export

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/recordedtest"
)

// playedRound is the board of a recorded course of rounds. Its runs come from stand-ins that hand in the recorded output.
type playedRound struct {
	repo  *config.Repo
	board *board.Board
}

// playRound plays a variant below folder.
func playRound(ctx context.Context, example string, variant recordedtest.Variant, folder string) (playedRound, error) {
	if err := recordedtest.CloneFor(ctx, example, variant, folder); err != nil {
		return playedRound{}, err
	}
	repo, err := recordedtest.OpenRepo(example, folder, variant == recordedtest.Round2)
	if err != nil {
		return playedRound{}, err
	}
	path := filepath.Join(folder, "board", example+".sqlite")
	if _, err := (recordedtest.Play{Example: example, Variant: variant, Clones: folder, Board: path}).Run(ctx); err != nil {
		return playedRound{}, err
	}
	b, err := board.Open(ctx, path)
	return playedRound{repo: repo, board: b}, err
}

// playedFolder holds what the tests share. TestMain removes it.
var playedFolder string

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	var err error
	if playedFolder, err = os.MkdirTemp("", "checky-export-"); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(playedFolder) }()
	return m.Run()
}

// playOnce plays the round of an example once for all tests, which only read its board.
var playOnce = map[string]func() (playedRound, error){
	"shop": sync.OnceValues(func() (playedRound, error) {
		return playRound(context.Background(), "shop", recordedtest.Fake, filepath.Join(playedFolder, "shop"))
	}),
	"bazaar": sync.OnceValues(func() (playedRound, error) {
		return playRound(context.Background(), "bazaar", recordedtest.Fake, filepath.Join(playedFolder, "bazaar"))
	}),
}

// The export of every recorded variant holds the same files with the same values.
func TestTheExportIsTheRecordedOne(t *testing.T) {
	t.Parallel()
	for example, variants := range recordedtest.Variants() {
		for _, variant := range variants {
			if variant == recordedtest.Refused || variant == recordedtest.Resumed {
				continue // no export is recorded
			}
			t.Run(example+"/"+string(variant), func(t *testing.T) {
				t.Parallel()
				folder := t.TempDir()
				played, err := playRound(t.Context(), example, variant, folder)
				if err != nil {
					t.Fatal(err)
				}
				defer closeBoard(t, played.board)
				e := newTestExporter(t, recordedThinkers(t), recordedtest.Clock(variant))
				if _, err := e.Export(t.Context(), played.repo, played.board, nil); err != nil {
					t.Fatal(err)
				}
				recorded, err := recordedtest.ReadExport(example, variant)
				if err != nil {
					t.Fatal(err)
				}
				if variant != recordedtest.Off {
					// A stand-in asks no model, so its run names none, and it may run once more than the thinker
					// did. TestRuns covers these parts.
					path := filepath.Join(example, manifestFile)
					recorded[path] = withoutRuns(t, []byte(recorded[path]))
					written := filepath.Join(e.Results, path)
					if err := os.WriteFile(written, []byte(withoutRuns(t, readFile(t, written))), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				differences, err := recordedtest.DiffExport(recorded, e.Results)
				if err != nil {
					t.Fatal(err)
				}
				if len(differences) > 0 {
					t.Error(recordedtest.Report(differences, 10))
				}
			})
		}
	}
}

func withoutRuns(t *testing.T, text []byte) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(text, &m); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"runs", "usage", "usage_analysis"} {
		if _, found := m[key]; !found {
			t.Errorf("the manifest has no %s", key)
		}
		delete(m, key)
	}
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func closeBoard(t *testing.T, b *board.Board) {
	t.Helper()
	if err := b.Close(); err != nil {
		t.Error(err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readJSON[T any](t *testing.T, path string) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(readFile(t, path), &value); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return value
}

func TestTheCatalogueIsTheRecordedOne(t *testing.T) {
	t.Parallel()
	e := newTestExporter(t, recordedThinkers(t), nil)
	got, err := e.catalogue()
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(recordedCatalogue(t))
	if err != nil {
		t.Fatal(err)
	}
	shown, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(shown, want) {
		t.Errorf("got %s\nwant %s", shown, want)
	}
	for _, s := range got.Sources {
		if s.Name == "question of a user" && !slices.Equal(s.Thinkers, []string{"answer.agent"}) { // a command writes it
			t.Errorf("%s is read by %v", s.Name, s.Thinkers)
		}
	}
}
