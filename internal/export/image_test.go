package export

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/recordedtest"
)

// results/ in the checkout is demo data for a local dashboard. The server computes its own exports into /data/results, and
// demo data in the image would stand in their place.
func TestTheImageLeavesTheDemoExportsOut(t *testing.T) {
	t.Parallel()
	read := func(path ...string) []string {
		data, err := os.ReadFile(filepath.Join(append([]string{recordedtest.Root()}, path...)...))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Fields(string(data))
	}
	if !slices.Contains(read(".dockerignore"), "results") {
		t.Error(".dockerignore lets the folder results into the image")
	}
	if !slices.Contains(read("deploy", "Dockerfile"), "CHECKY_RESULTS_DIR=/data/results") {
		t.Error("the image does not read its exports from /data/results")
	}
}
