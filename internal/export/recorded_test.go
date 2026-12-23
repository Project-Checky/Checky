package export

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/llm/usage"
	"github.com/Project-Checky/Checky/internal/recordedtest"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// described is a thinker that only the catalogue knows. It never runs.
type described struct{ manifest thinker.Manifest }

func (d described) Manifest() thinker.Manifest              { return d.manifest }
func (d described) Run(context.Context, *thinker.Run) error { return nil }

// recordedCatalogue returns the recorded output of checky catalog --pipeline.
func recordedCatalogue(tb testing.TB) Catalogue {
	tb.Helper()
	data, err := os.ReadFile(filepath.Join(recordedtest.Root(), "testdata", "shop", "golden", "catalog.json"))
	if err != nil {
		tb.Fatal(err)
	}
	var c Catalogue
	if err := json.Unmarshal(data, &c); err != nil {
		tb.Fatal(err)
	}
	return c
}

// recordedThinkers returns the catalogue of the recorded rounds, sorted by id.
func recordedThinkers(tb testing.TB) []thinker.Registered {
	tb.Helper()
	c := recordedCatalogue(tb)
	var out []thinker.Registered
	for _, t := range c.Thinkers {
		m := thinker.Manifest{ID: t.ID, Version: t.Version, Type: t.Type, Level: t.Level, Frame: t.Frame, Produces: t.Produces}
		if t.Detail == thinker.AllFrames.String() {
			m.Detail = thinker.AllFrames
		}
		if t.ModelUse != nil {
			m.ModelUse = *t.ModelUse
		}
		for _, in := range t.Consumes {
			m.Consumes = append(m.Consumes, thinker.Input{Kind: in.Kind, Optional: in.Optional})
		}
		for _, s := range c.Sources {
			if slices.Contains(s.Thinkers, t.ID) && s.Name != thinker.ExternalWriters()[0].Source {
				m.Sources = append(m.Sources, s.Name)
			}
		}
		out = append(out, thinker.Register(described{m}, "recorded"))
	}
	slices.SortFunc(out, func(a, b thinker.Registered) int { return cmp.Compare(a.Manifest.ID, b.Manifest.ID) })
	return out
}

// newTestExporter returns an exporter into a new folder, with an empty usage log.
func newTestExporter(tb testing.TB, thinkers []thinker.Registered, now func() time.Time) *Exporter {
	tb.Helper()
	folder := tb.TempDir()
	spent, err := usage.FromEnv(recordedtest.Env, folder)
	if err != nil {
		tb.Fatal(err)
	}
	return New(Options{
		Results: filepath.Join(folder, "results"), Thinkers: thinkers, Now: now,
		Budget: func() (any, error) { return spent.States() },
	})
}
