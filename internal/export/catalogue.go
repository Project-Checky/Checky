package export

import (
	"cmp"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// Catalogue is what a view draws the pipeline from, so a new thinker needs no change of the view (docs/adr/0294). It is
// part of the manifest and the output of checky catalog --pipeline.
type Catalogue struct {
	Thinkers []CatalogueThinker `json:"thinkers"` // in run order, whether they ran or not
	Levels   []CatalogueLevel   `json:"levels"`
	Sources  []CatalogueSource  `json:"sources"`
}

// CatalogueThinker is a thinker: what it reads and writes and, for a model thinker, what the model does there.
type CatalogueThinker struct {
	ID       string           `json:"id"`
	Type     thinker.Type     `json:"type"`
	Level    int              `json:"level"`
	Frame    note.FrameType   `json:"frame"`
	Detail   string           `json:"detail"`
	Version  string           `json:"version"`
	Consumes []CatalogueInput `json:"consumes"`
	Produces []string         `json:"produces"`
	ModelUse *string          `json:"model_use"`
	Plugin   string           `json:"plugin,omitzero"` // the plugin it comes from
}

// CatalogueInput is a kind a thinker consumes.
type CatalogueInput struct {
	Kind     string `json:"kind"`
	Optional bool   `json:"optional"`
}

// CatalogueLevel is a level of evidence with its name.
type CatalogueLevel struct {
	Level int    `json:"level"`
	Name  string `json:"name"`
}

// CatalogueSource is a first input of the pipeline: what a thinker without input kinds reads, or what a command writes,
// such as a question.
type CatalogueSource struct {
	Name     string   `json:"name"`
	Thinkers []string `json:"thinkers"` // that read it, in run order
}

var levelNames = map[int]string{0: "observation", 1: "model", 2: "signal", 3: "insight", 4: "topic"}

// CatalogueOf describes thinkers that are in run order, see thinker.Order.
func CatalogueOf(order []thinker.Registered) Catalogue {
	c := Catalogue{Sources: firstInputs(order)}
	levels := make(map[int]bool)
	for _, t := range order {
		m := t.Manifest
		levels[m.Level] = true
		shown := CatalogueThinker{
			ID: m.ID, Type: m.Type, Level: m.Level, Frame: m.Frame, Detail: m.Detail.String(), Version: m.Version,
			Produces: m.Produces, ModelUse: orNull(m.ModelUse), Plugin: t.Plugin,
		}
		for _, in := range m.Consumes {
			shown.Consumes = append(shown.Consumes, CatalogueInput{Kind: in.Kind, Optional: in.Optional})
		}
		c.Thinkers = append(c.Thinkers, shown)
	}
	for _, level := range slices.Sorted(maps.Keys(levels)) {
		c.Levels = append(c.Levels, CatalogueLevel{Level: level, Name: levelNames[level]})
	}
	return c
}

func firstInputs(order []thinker.Registered) []CatalogueSource {
	readers := make(map[string][]string)
	for _, t := range order {
		for _, name := range t.Manifest.Sources {
			readers[name] = append(readers[name], t.Manifest.ID)
		}
	}
	for _, writer := range thinker.ExternalWriters() {
		for _, t := range order {
			if slices.ContainsFunc(t.Manifest.Consumes, func(in thinker.Input) bool { return slices.Contains(writer.Produces, in.Kind) }) {
				readers[writer.Source] = append(readers[writer.Source], t.Manifest.ID)
			}
		}
	}
	var out []CatalogueSource
	for _, name := range slices.Sorted(maps.Keys(readers)) {
		out = append(out, CatalogueSource{Name: name, Thinkers: readers[name]})
	}
	return out
}

// catalogue describes the thinkers that have a writer for every input they need.
func (e *Exporter) catalogue() (Catalogue, error) {
	kept, _ := thinker.DropStarved(e.Thinkers)
	order, err := thinker.Order(kept)
	if err != nil {
		return Catalogue{}, err
	}
	return CatalogueOf(order), nil
}

// idleThinker is a thinker that never ran on a board.
type idleThinker struct {
	Thinker string         `json:"thinker"`
	Type    thinker.Type   `json:"type"`
	Frame   note.FrameType `json:"frame"`
	Missing []missingKind  `json:"missing"`
}

// missingKind is a needed kind without a note, with the thinkers that write it.
type missingKind struct {
	Kind    string       `json:"kind"`
	Writers []kindWriter `json:"writers"`
}

type kindWriter struct {
	Thinker string `json:"thinker"`
	Ran     bool   `json:"ran"`
}

// idleThinkers returns the recorded thinkers of the last round that never ran, so a view can say why one has nothing:
// "no rule is stated for this repository", not only that it is missing (docs/adr/0246). A thinker that ran once and then
// lost its input has a run with that error, and the Runs page shows it.
func idleThinkers(thinkers []thinker.Registered, recorded []string, ran set, kindsOnBoard map[string]int) []idleThinker {
	catalog := slices.SortedFunc(slices.Values(thinkers), func(a, b thinker.Registered) int {
		return cmp.Compare(a.Manifest.ID, b.Manifest.ID)
	})
	var idle []idleThinker
	for _, t := range catalog {
		m := t.Manifest
		if ran[m.ID] || !slices.Contains(recorded, m.ID) {
			continue
		}
		one := idleThinker{Thinker: m.ID, Type: m.Type, Frame: m.Frame}
		for _, in := range m.Consumes {
			if in.Optional || kindsOnBoard[in.Kind] > 0 {
				continue
			}
			missing := missingKind{Kind: in.Kind}
			for _, other := range catalog {
				if slices.Contains(other.Manifest.Produces, in.Kind) {
					missing.Writers = append(missing.Writers, kindWriter{Thinker: other.Manifest.ID, Ran: ran[other.Manifest.ID]})
				}
			}
			one.Missing = append(one.Missing, missing)
		}
		idle = append(idle, one)
	}
	return idle
}
