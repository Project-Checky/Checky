package catalog_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/catalog"
	"github.com/Project-Checky/Checky/internal/github"
	"github.com/Project-Checky/Checky/internal/thinker"
)

func all(t *testing.T) []thinker.Registered {
	t.Helper()
	thinkers, err := catalog.All()
	if err != nil {
		t.Fatal(err)
	}
	return thinkers
}

func has(thinkers []thinker.Registered, id string) bool {
	return slices.ContainsFunc(thinkers, func(t thinker.Registered) bool { return t.Manifest.ID == id })
}

func TestEveryThinkerOfAFeatureExistsOnce(t *testing.T) {
	t.Parallel()
	thinkers, seen := all(t), make(map[string]bool)
	for _, f := range catalog.Features() {
		if f.ID == "" || f.Label == "" || !strings.HasSuffix(f.About, ".") {
			t.Errorf("%q is not described", f.ID)
		}
		for _, id := range f.Thinkers {
			if !has(thinkers, id) || seen[id] {
				t.Errorf("%s: %s does not exist or is in two features", f.ID, id)
			}
			seen[id] = true
		}
		for _, name := range f.Endpoints {
			if !slices.Contains(github.Endpoints(), name) {
				t.Errorf("%s: unknown endpoint %s", f.ID, name)
			}
		}
	}
}

// Whatever is off, the core stays whole, and what is left can be put in order.
func TestAnyFeatureCanGo(t *testing.T) {
	t.Parallel()
	thinkers := all(t)
	inFeature := make(map[string]bool)
	var every []string
	for _, f := range catalog.Features() {
		every = append(every, f.ID)
		for _, id := range f.Thinkers {
			inFeature[id] = true
		}
	}
	cases := [][]string{nil, every}
	for _, id := range every {
		cases = append(cases, []string{id})
	}
	for _, off := range cases {
		kept, states, lost := catalog.SwitchOff(thinkers, off)
		if len(lost) > 0 {
			t.Errorf("%v: lost %v", off, lost)
		}
		if _, err := thinker.Order(kept); err != nil {
			t.Errorf("%v: %v", off, err)
		}
		for _, one := range thinkers {
			if id := one.Manifest.ID; !inFeature[id] && !has(kept, id) {
				t.Errorf("%v took %s of the core along", off, id)
			}
		}
		for _, s := range states {
			for _, id := range s.Thinkers {
				if has(kept, id) != s.On {
					t.Errorf("%v: %s is %t, but %s says otherwise", off, s.ID, s.On, id)
				}
			}
			if s.On != (s.Reason == "") {
				t.Errorf("%v: %s is %t with the reason %q", off, s.ID, s.On, s.Reason)
			}
		}
	}
}

func TestTheTeamAnalysisNeedsTheReviews(t *testing.T) {
	t.Parallel()
	kept, states, _ := catalog.SwitchOff(all(t), []string{"reviews"})
	team := states[slices.IndexFunc(states, func(s catalog.State) bool { return s.ID == "team" })]
	if team.On || team.Reason != "needs Review depth" || !team.Models {
		t.Errorf("got %+v", team)
	}
	if has(kept, "tone.comment") {
		t.Error("comments are still read")
	}
	if got := catalog.SkippedEndpoints(states); !slices.Equal(got, []string{"reviews", "discussions"}) {
		t.Errorf("skipped %v", got)
	}
}

// plugin is a thinker of a plugin that reads the API surface.
type plugin struct{}

func (plugin) Manifest() thinker.Manifest {
	return thinker.Manifest{ID: "acme.x", Consumes: thinker.Needs("api.surface"), Produces: []string{"metric.value"}}
}
func (plugin) Run(context.Context, *thinker.Run) error { return nil }

func TestAPluginThatNeedsAFeatureIsNamed(t *testing.T) {
	t.Parallel()
	mine := thinker.Register(plugin{}, "")
	mine.Plugin = "acme"
	kept, _, lost := catalog.SwitchOff(append(all(t), mine), []string{"api"})
	if has(kept, "acme.x") || !slices.Equal(lost, []catalog.Lost{{Thinker: "acme.x", Plugin: "acme", Reason: "needs API surface"}}) {
		t.Errorf("lost %+v", lost)
	}
}

func TestReadOff(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "features.yaml")
	if off, err := catalog.ReadOff(path, nil); off != nil || err != nil {
		t.Errorf("without a file: %v, %v", off, err)
	}
	for text, want := range map[string]string{
		"off: [team, acme]": "", "": "", "off: [taem]": `no feature or plugin "taem"`, "of: [team]": `unknown field "of"`,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := catalog.ReadOff(path, []string{"acme"})
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v", text, err)
		}
	}
}
