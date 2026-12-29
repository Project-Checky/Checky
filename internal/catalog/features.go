package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// Feature is a group of thinkers an admin can switch off. Thinkers without a feature always run.
type Feature struct {
	ID       string
	Label    string
	About    string   // one sentence for the admin
	Thinkers []string // ids
	// Endpoints of GitHub that only this feature needs. They are not fetched while it is off.
	Endpoints []string
}

// Features returns every feature, in the order they are shown.
func Features() []Feature {
	return []Feature{
		{
			ID: "drift", Label: "Architecture drift", About: "Compares the structure of two snapshots and judges the differences.",
			Thinkers: []string{"drift.diff", "drift.changepoint", "drift.cause", "classify.drift"},
		},
		{
			ID: "decisions", Label: "Architecture decisions", About: "Reads decision records and finds decisions nobody wrote down.",
			Thinkers: []string{"feed.docs", "feed.reviews", "triage.change", "adr.retro", "relate.adr"},
		},
		{
			ID: "briefing", Label: "Daily briefing and insights", About: "Writes the briefing per role and the figures of the page Insights.",
			Thinkers: []string{"news.facts", "briefing.today", "insights.facts", "change.hotspots"},
		},
		{
			ID: "judgment", Label: "Model judgments", About: "Lets models judge the top findings and group them into topics.",
			Thinkers: []string{"triage.finding", "judge.finding", "topic.cluster"},
		},
		{
			ID: "github", Label: "GitHub activity", About: "Adds pull requests, issues, CI runs and releases to the commits.",
			Thinkers: []string{"feed.github", "feed.ci", "flow.facts"},
		},
		{
			ID: "reviews", Label: "Review depth", About: "Measures how thoroughly pull requests were reviewed.",
			Thinkers: []string{"feed.pull_review", "review.depth", "detector.review"}, Endpoints: []string{"reviews"},
		},
		{
			ID: "team", Label: "Team analysis", About: "Reads review comments and shows how the team works together, never per person.",
			Thinkers: []string{"feed.discussion", "tone.comment", "team.harmony"}, Endpoints: []string{"discussions"},
		},
		{
			ID: "compare", Label: "Before and after", About: "Compares the time before and after the cutoff, and changes with and without AI markers.",
			Thinkers: []string{"signal.ai_marker", "cohort.ai", "verdict.balance", "work.facts"},
		},
		{
			ID: "tests", Label: "Test gaps", About: "Finds hotspots without tests and tests that are switched off.",
			Thinkers: []string{"test.map", "detector.untested", "detector.disabled"},
		},
		{
			ID: "api", Label: "API surface", About: "Finds the endpoints of the code and compares them with the specification.",
			Thinkers: []string{"api.surface"},
		},
		{
			ID: "scanners", Label: "Scanner reports", About: "Imports findings of other tools from SARIF files.",
			Thinkers: []string{"feed.scan", "import.scan"},
		},
		{
			ID: "modules", Label: "Module details", About: "Sums up tests, authors and bug fixes per module for the map.",
			Thinkers: []string{"module.facts"},
		},
	}
}

// UnknownError is a name in features.yaml that is no feature and no plugin.
type UnknownError struct {
	Path, Name string
	Known      []string
}

func (e *UnknownError) Error() string {
	return fmt.Sprintf("%s: there is no feature or plugin %q. There are: %s", e.Path, e.Name, strings.Join(e.Known, ", "))
}

// ReadOff returns the names in a features.yaml, or nil if the file does not exist. plugins are the names allowed besides the
// features. For an unknown name it returns the names together with an *UnknownError. Ignoring a typo in "team" would mean
// that comments are still read.
func ReadOff(path string, plugins []string) ([]string, error) {
	file, err := config.ReadYAML(path, struct {
		Off []string `json:"off"`

		Unknown map[string]any `json:",embed"`
	}{})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for name := range file.Unknown {
		return nil, fmt.Errorf("%s: unknown field %q", path, name)
	}
	known := slices.Clone(plugins)
	for _, f := range Features() {
		known = append(known, f.ID)
	}
	for _, name := range file.Off {
		if !slices.Contains(known, name) {
			return file.Off, &UnknownError{Path: path, Name: name, Known: known}
		}
	}
	return file.Off, nil
}

// State says whether a feature runs.
type State struct {
	Feature

	On     bool
	Reason string // why it is off
	Models bool   // it calls models when it is on
}

// Lost is a thinker of a plugin that cannot run, because a feature it needs is off.
type Lost struct {
	Thinker, Plugin string
	Reason          string // "needs API surface"
}

// SwitchOff removes the thinkers of the features in off. It returns the remaining thinkers, the state of every feature, and
// the plugin thinkers that can no longer run. A feature that needs one of these features is switched off as well, because
// what is left of it would run without a result.
func SwitchOff(all []thinker.Registered, off []string) (kept []thinker.Registered, states []State, lost []Lost) {
	for _, f := range Features() {
		s := State{Feature: f, On: !slices.Contains(off, f.ID)}
		if !s.On {
			s.Reason = "switched off"
		}
		s.Models = slices.ContainsFunc(all, func(t thinker.Registered) bool { return f.has(t) && t.Manifest.Type.UsesModel() })
		states = append(states, s)
	}
	for {
		kept = slices.DeleteFunc(slices.Clone(all), func(t thinker.Registered) bool {
			return slices.ContainsFunc(states, func(s State) bool { return !s.On && s.has(t) })
		})
		var starved []string
		kept, starved = thinker.DropStarved(kept)
		changed := false
		for i := range states {
			s := &states[i]
			if s.On && slices.ContainsFunc(starved, func(id string) bool { return slices.Contains(s.Thinkers, id) }) {
				s.On, s.Reason, changed = false, needs(all, kept, s.has, states), true
			}
		}
		if changed {
			continue
		}
		for _, t := range all {
			if slices.Contains(starved, t.Manifest.ID) {
				is := func(other thinker.Registered) bool { return other.Manifest.ID == t.Manifest.ID }
				lost = append(lost, Lost{Thinker: t.Manifest.ID, Plugin: t.Plugin, Reason: needs(all, kept, is, states)})
			}
		}
		return kept, states, lost
	}
}

func (f Feature) has(t thinker.Registered) bool { return slices.Contains(f.Thinkers, t.Manifest.ID) }

// needs says which switched-off features some thinkers depend on, for example "needs Review depth".
func needs(all, kept []thinker.Registered, some func(thinker.Registered) bool, states []State) string {
	written := make(map[string]bool)
	for _, t := range kept {
		for _, name := range t.Manifest.Produces {
			written[name] = true
		}
	}
	var labels []string
	for _, reader := range all {
		if !some(reader) {
			continue
		}
		for _, in := range reader.Manifest.Consumes {
			if in.Optional || written[in.Kind] {
				continue
			}
			for _, s := range states {
				writes := slices.ContainsFunc(all, func(t thinker.Registered) bool { return s.has(t) && slices.Contains(t.Manifest.Produces, in.Kind) })
				if writes && !s.On && !slices.Contains(labels, s.Label) {
					labels = append(labels, s.Label)
				}
			}
		}
	}
	return "needs " + strings.Join(labels, " and ")
}

// SkippedEndpoints returns the endpoints of GitHub that are not needed, because their features are off.
func SkippedEndpoints(states []State) []string {
	var skipped []string
	for _, s := range states {
		if !s.On {
			skipped = append(skipped, s.Endpoints...)
		}
	}
	return skipped
}
