package recordedtest_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/catalog"
	"github.com/Project-Checky/Checky/internal/export"
	"github.com/Project-Checky/Checky/internal/llm/usage"
	"github.com/Project-Checky/Checky/internal/recordedtest"
	"github.com/Project-Checky/Checky/internal/thinker"
)

var update = flag.Bool("update", false, "record the rounds in testdata anew, see its README")

// The rounds of all variants, from an empty board, leave what is recorded.
func TestTheCatalogWritesTheRecordedRounds(t *testing.T) {
	t.Parallel()
	if *update {
		record(t)
		return
	}
	recordedtest.CheckRounds(t, catalog.All)
}

// record writes the rounds, their exports and the catalogue into testdata.
func record(t *testing.T) {
	for example, variants := range recordedtest.Variants() {
		for _, variant := range variants {
			t.Run(example+"/"+string(variant), func(t *testing.T) {
				t.Parallel()
				thinkers, err := catalog.All()
				if err != nil {
					t.Fatal(err)
				}
				folder, golden := t.TempDir(), recordedtest.GoldenFolder(example, variant)
				if err := recordedtest.CloneFor(t.Context(), example, variant, folder); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(folder, "board", example+".sqlite")
				played, err := recordedtest.Play{Example: example, Variant: variant, Thinkers: thinkers, Clones: folder, Board: path, Anew: true}.Run(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if len(played.Problems) > 0 {
					t.Fatal(played.Problems)
				}
				if err := played.Write(golden); err != nil {
					t.Fatal(err)
				}
				if variant != recordedtest.Refused && variant != recordedtest.Resumed {
					results := filepath.Join(folder, "results")
					exportTo(t, results, example, variant, folder, path)
					if err := recordedtest.WriteExport(golden, results); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
		writeCatalogue(t, filepath.Join(filepath.Dir(recordedtest.GoldenFolder(example, recordedtest.Fake)), "catalog.json"))
	}
}

func exportTo(t *testing.T, results, example string, variant recordedtest.Variant, clones, path string) {
	t.Helper()
	repo, err := recordedtest.OpenRepo(example, clones, variant == recordedtest.Round2)
	if err != nil {
		t.Fatal(err)
	}
	thinkers, err := catalog.All()
	if err != nil {
		t.Fatal(err)
	}
	spent, err := usage.FromEnv(recordedtest.Env, clones)
	if err != nil {
		t.Fatal(err)
	}
	b, err := board.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	exporter := export.New(export.Options{
		Results: results, Thinkers: thinkers, Now: recordedtest.Clock(variant), Budget: func() (any, error) { return spent.States() },
	})
	if _, err := exporter.Export(t.Context(), repo, b, nil); err != nil {
		t.Fatal(err)
	}
}

// writeCatalogue writes what checky catalog --pipeline prints.
func writeCatalogue(t *testing.T, path string) {
	t.Helper()
	all, err := catalog.All()
	if err != nil {
		t.Fatal(err)
	}
	order, err := thinker.Order(all)
	if err != nil {
		t.Fatal(err)
	}
	text, err := json.Marshal(export.CatalogueOf(order), jsontext.SpaceAfterColon(true), jsontext.SpaceAfterComma(true))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(text, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Without a thinker the recorded output goes through the runner, the gate and the board, and comes out as it was.
func TestTheRecordingPassesTheGate(t *testing.T) {
	t.Parallel()
	for _, variant := range []recordedtest.Variant{recordedtest.Round2, recordedtest.Resumed} { // they contain Fake and Refused
		t.Run(string(variant), func(t *testing.T) {
			t.Parallel()
			recordedtest.CheckRound(t, "bazaar", variant, nil)
		})
	}
}
