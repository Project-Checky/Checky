package round_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/catalog"
	"github.com/Project-Checky/Checky/internal/round/roundtest"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// without switches features off, as the command line does.
func without(shop *roundtest.Shop, off ...string) {
	shop.Setup.Thinkers = func() ([]thinker.Registered, error) {
		all, err := catalog.All()
		kept, _, _ := catalog.SwitchOff(all, off)
		return kept, err
	}
}

// Nothing reads module.facts, so without the feature no thinker has new input.
func TestARoundAfterASwitchWritesTheExport(t *testing.T) {
	t.Parallel()
	shop := roundtest.New(t)
	shop.Round(t)
	exported := func() bool {
		_, err := os.Stat(filepath.Join(shop.Setup.Dirs.Results, "shop", "notes", "module.facts.json"))
		return err == nil
	}
	if !exported() {
		t.Fatal("the export has no module.facts to lose")
	}
	without(shop, "modules")
	// an export between the switch and the round already names the new catalogue
	exporter, err := shop.Setup.Exporter()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exporter.Export(t.Context(), shop.Repo, shop.Read(t), nil); err != nil {
		t.Fatal(err)
	}
	if !shop.Round(t) || exported() {
		t.Error("module.facts is still exported")
	}
	if shop.Round(t) {
		t.Error("the round after that exported again")
	}
}

func TestAWaitingVerdictDoesNotKeepASwitchedOffFeature(t *testing.T) {
	t.Parallel()
	shop := roundtest.New(t)
	shop.Round(t)
	giveVerdict(t, shop)
	shop.Round(t)
	if waiting(t, shop) != 1 {
		t.Fatal("no verdict waits")
	}
	without(shop, "scanners")
	shop.Round(t)
	count := func(kindName string) int {
		notes, err := shop.Read(t).Notes(t.Context(), board.Query{Kind: kindName})
		if err != nil {
			t.Fatal(err)
		}
		return len(notes)
	}
	if found, ranked := count("finding.candidate"), count("finding.ranked"); found == 0 || found != ranked {
		t.Errorf("%d findings, %d of them ranked", found, ranked)
	}
}
