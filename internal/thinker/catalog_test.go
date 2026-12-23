package thinker_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// declared is a thinker that only has a manifest.
type declared thinker.Manifest

func (d declared) Manifest() thinker.Manifest            { return thinker.Manifest(d) }
func (declared) Run(context.Context, *thinker.Run) error { return nil }

func register(manifests ...thinker.Manifest) []thinker.Registered {
	var out []thinker.Registered
	for _, m := range manifests {
		if m.Version == "" {
			m.Version = "1.0.0"
		}
		if m.Type == "" {
			m.Type = thinker.Deterministic
		}
		if m.Frame == "" {
			m.Frame = note.SnapshotFrame
		}
		out = append(out, thinker.Register(declared(m), ""))
	}
	return out
}

func ids(thinkers []thinker.Registered) []string {
	var out []string
	for _, t := range thinkers {
		out = append(out, t.Manifest.ID)
	}
	return out
}

func TestOrderRefuses(t *testing.T) {
	t.Parallel()
	for reason, manifests := range map[string][]thinker.Manifest{
		"the note kinds form a cycle between: t.a, t.b": {
			{ID: "t.b", Consumes: thinker.Needs("finding.candidate"), Produces: []string{"metric.value"}},
			{ID: "t.a", Consumes: thinker.Needs("metric.value"), Produces: []string{"finding.candidate"}},
		},
		"t.a needs kind metric.value, but no thinker writes it": {{ID: "t.a", Consumes: thinker.Needs("metric.value")}},
		"thinker id t.a defined twice":                          {{ID: "t.a"}, {ID: "t.a"}},
		"t.a produces unknown kind nope":                        {{ID: "t.a", Produces: []string{"nope"}}},
		"t.a consumes unknown kind nope":                        {{ID: "t.a", Consumes: thinker.Optional("nope")}},
		"t.a: unknown type or frame":                            {{ID: "t.a", Type: "x"}},
		"t.a: scope own of repo.snapshot does not fit the frame repo": {
			{ID: "t.a", Frame: note.RepoFrame, Consumes: thinker.Own("repo.snapshot")},
		},
		"t.a: scope history of git.commit does not fit the frame pair": {
			{ID: "t.a", Frame: note.PairFrame, Consumes: []thinker.Input{{Kind: "git.commit", Optional: true, Scope: thinker.History}}},
		},
	} {
		_, err := thinker.Order(register(manifests...))
		if broken, ok := errors.AsType[*thinker.CatalogError](err); !ok || broken.Reason != reason {
			t.Errorf("got %v, want %q", err, reason)
		}
	}
}

func TestDropStarvedFollowsTheChain(t *testing.T) {
	t.Parallel()
	kept, dropped := thinker.DropStarved(register(
		thinker.Manifest{ID: "t.first", Consumes: thinker.Needs("rule"), Produces: []string{"metric.value"}},
		thinker.Manifest{ID: "t.second", Consumes: thinker.Needs("metric.value")},
		thinker.Manifest{ID: "t.free", Consumes: thinker.Optional("rule")},
	))
	if !slices.Equal(ids(kept), []string{"t.free"}) || !slices.Equal(dropped, []string{"t.first", "t.second"}) {
		t.Errorf("kept %v, dropped %v", ids(kept), dropped)
	}
}

// The order decides what a thinker sees in the first pass, so it must be the recorded one, thinker by thinker.
func TestOrderOfTheWholeCatalogue(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../testdata/shop/golden/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		Thinkers []struct {
			ID       string `json:"id"`
			Frame    string `json:"frame"`
			Consumes []struct {
				Kind     string `json:"kind"`
				Optional bool   `json:"optional"`
			} `json:"consumes"`
			Produces []string `json:"produces"`
		} `json:"thinkers"`
	}
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatal(err)
	}
	var manifests []thinker.Manifest
	var want []string
	for _, r := range recorded.Thinkers {
		m := thinker.Manifest{ID: r.ID, Frame: note.FrameType(r.Frame), Produces: r.Produces}
		for _, in := range r.Consumes {
			m.Consumes = append(m.Consumes, thinker.Input{Kind: in.Kind, Optional: in.Optional})
		}
		manifests = append(manifests, m)
		want = append(want, r.ID)
	}
	slices.SortFunc(manifests, func(a, b thinker.Manifest) int { return strings.Compare(b.ID, a.ID) })
	order, err := thinker.Order(register(manifests...))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids(order), want) {
		t.Errorf("got  %v\nwant %v", ids(order), want)
	}
}

func TestHashSourcesCoversTheCodeWithoutItsTests(t *testing.T) {
	t.Parallel()
	hash := func(own, shared, test string) string {
		t.Helper()
		sum, err := thinker.HashSources(
			thinker.Source{Package: "own", Files: fstest.MapFS{"a.go": {Data: []byte(own)}, "a_test.go": {Data: []byte(test)}}},
			thinker.Source{Package: "shared", Files: fstest.MapFS{"b.go": {Data: []byte(shared)}}},
		)
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	first := hash("one", "two", "three")
	if first != hash("one", "two", "another test") {
		t.Error("a changed test changes the hash")
	}
	for name, other := range map[string]string{"own code": hash("One", "two", ""), "shared code": hash("one", "Two", ""), "moved code": hash("onet", "wo", "")} {
		if other == first {
			t.Errorf("%s does not change the hash", name)
		}
	}
}

func TestNames(t *testing.T) {
	t.Parallel()
	for want, got := range map[string]string{
		"key": thinker.KeyFrames.String(), "all": thinker.AllFrames.String(), "on_new_input": thinker.OnNewInput.String(),
		"schedule": thinker.OnSchedule.String(), "on_question": thinker.OnQuestion.String(),
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
