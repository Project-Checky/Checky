package recordedtest

import (
	"path/filepath"
	"testing"

	"github.com/Project-Checky/Checky/internal/thinker"
)

// reported is how many differences of one course of rounds a test shows.
const reported = 30

// CheckRounds plays every recorded variant of both example repositories and compares what it leaves with testdata, each
// in a test of its own. The variants run side by side, so each asks catalog for thinkers of its own: a thinker may keep
// what it prepared for the round it is in.
func CheckRounds(t *testing.T, catalog func() ([]thinker.Registered, error)) {
	t.Helper()
	for example, variants := range Variants() {
		for _, variant := range variants {
			t.Run(example+"/"+string(variant), func(t *testing.T) {
				t.Parallel()
				thinkers, err := catalog()
				if err != nil {
					t.Fatal(err)
				}
				CheckRound(t, example, variant, thinkers)
			})
		}
	}
}

// CheckRound plays one recorded variant from an empty board, on a clone of its own, and compares what it leaves with
// testdata.
func CheckRound(t *testing.T, example string, variant Variant, thinkers []thinker.Registered) {
	t.Helper()
	recorded, err := ReadGolden(example, variant)
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	if err := CloneFor(t.Context(), example, variant, folder); err != nil {
		t.Fatal(err)
	}
	played, err := Play{
		Example: example, Variant: variant, Thinkers: thinkers, Clones: folder, Board: filepath.Join(folder, "board", example+".sqlite"),
	}.Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if differences := Diff(recorded, played.Recording, played.StandIns...); len(differences) > 0 {
		t.Error(Report(differences, reported))
	}
}
