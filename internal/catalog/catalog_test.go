package catalog

import (
	"encoding/json/v2"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/thinker"
)

const (
	module = "github.com/Project-Checky/Checky/"
	root   = "../.."
)

func all(t *testing.T) []thinker.Registered {
	t.Helper()
	list, err := All()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestTheManifestsFitTogether(t *testing.T) {
	t.Parallel()
	kept, _ := thinker.DropStarved(all(t))
	if _, err := thinker.Order(kept); err != nil {
		t.Error(err)
	}
	for _, r := range all(t) {
		if len(r.Manifest.Consumes) == 0 && len(r.Manifest.Sources) == 0 {
			t.Errorf("%s reads no note and does not name what it reads instead", r.Manifest.ID)
		}
		if r.Manifest.Type.UsesModel() != (r.Manifest.ModelUse != "") {
			t.Errorf("%s: only a thinker with a model says what the model does", r.Manifest.ID)
		}
	}
}

// entry is a thinker in testdata/shop/golden/catalog.json, the output of checky catalog --pipeline.
type entry struct {
	ID       string    `json:"id"`
	Type     string    `json:"type"`
	Level    int       `json:"level"`
	Frame    string    `json:"frame"`
	Detail   string    `json:"detail"`
	Version  string    `json:"version"`
	Consumes []consume `json:"consumes"`
	Produces []string  `json:"produces"`
	ModelUse *string   `json:"model_use"`
}

type consume struct {
	Kind     string `json:"kind"`
	Optional bool   `json:"optional"`
}

func TestTheManifestsAreTheRecordedOnes(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join(root, "testdata", "shop", "golden", "catalog.json"))
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		Thinkers []entry `json:"thinkers"`
	}
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatal(err)
	}
	for _, r := range all(t) {
		m := r.Manifest
		got := entry{
			ID: m.ID, Type: string(m.Type), Level: m.Level, Frame: string(m.Frame), Detail: m.Detail.String(), Version: m.Version,
			Consumes: []consume{}, Produces: append([]string{}, m.Produces...),
		}
		for _, in := range m.Consumes {
			got.Consumes = append(got.Consumes, consume{in.Kind, in.Optional})
		}
		if m.ModelUse != "" {
			got.ModelUse = &m.ModelUse
		}
		i := slices.IndexFunc(recorded.Thinkers, func(e entry) bool { return e.ID == m.ID })
		if i < 0 {
			t.Errorf("%s is not recorded", m.ID)
			continue
		}
		if diff := cmp.Diff(recorded.Thinkers[i], got); diff != "" {
			t.Errorf("%s (- recorded, + now):\n%s", m.ID, diff)
		}
	}
}

// TestSourcesCoverTheCodeOfTheThinkers keeps the promise that changed code runs a thinker again: the sources of a topic
// must be its own package and every shared library it uses, directly or through another one.
func TestSourcesCoverTheCodeOfTheThinkers(t *testing.T) {
	t.Parallel()
	for _, topic := range topics {
		sources := topic.sources()
		var stated []string
		for _, source := range sources {
			stated = append(stated, source.Package)
			checkFiles(t, source)
		}
		want := used(t, sources[0].Package)
		slices.Sort(stated)
		if diff := cmp.Diff(want, stated); diff != "" {
			t.Errorf("sources of %s (- used, + stated):\n%s", sources[0].Package, diff)
		}
	}
}

// checkFiles makes sure that a source holds the files of the package it names.
func checkFiles(t *testing.T, source thinker.Source) {
	t.Helper()
	names, err := fs.Glob(source.Files, "*.go")
	if err != nil {
		t.Fatal(err)
	}
	onDisk, err := filepath.Glob(filepath.Join(root, source.Package, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range onDisk {
		onDisk[i] = filepath.Base(onDisk[i])
	}
	if !slices.Equal(names, onDisk) {
		t.Errorf("the source of %s holds %v, the folder %v", source.Package, names, onDisk)
	}
}

// used returns a package and the packages with code of thinkers it imports, sorted.
func used(t *testing.T, start string) []string {
	t.Helper()
	found := []string{start}
	for i := 0; i < len(found); i++ {
		files, err := filepath.Glob(filepath.Join(root, found[i], "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, spec := range parsed.Imports {
				name, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					t.Fatal(err)
				}
				name = strings.TrimPrefix(name, module)
				isPart := name == "internal/syntax" || path.Dir(name) == "internal/thinkers" || strings.HasPrefix(name, "internal/thinkers/shared/")
				if isPart && !slices.Contains(found, name) {
					found = append(found, name)
				}
			}
		}
	}
	slices.Sort(found)
	return found
}
