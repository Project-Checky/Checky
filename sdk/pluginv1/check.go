package pluginv1

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
)

// The checks here run in Checky and in package sdktest alike, so a test of a plugin refuses what Checky refuses.

var (
	pluginName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	partOfName = regexp.MustCompile(`^[a-z0-9_-]+(\.[a-z0-9_-]+)*$`)
)

// Categories are the categories of a finding.
var Categories = []string{"architecture", "change_risk", "testing", "security"}

// Check says what is wrong with the description of a plugin, apart from what only the installation knows.
func (d *DescribeResponse) Check() error {
	if !pluginName.MatchString(d.GetName()) {
		return fmt.Errorf("the plugin name %q must be lower case letters, digits, _ and -, starting with a letter", d.GetName())
	}
	if len(d.GetThinkers()) == 0 {
		return errors.New("the plugin has no thinkers")
	}
	seen := make(map[string]bool)
	for _, m := range d.GetThinkers() {
		if err := m.check(d.GetName()); err != nil {
			return err
		}
		if seen[m.GetId()] {
			return fmt.Errorf("two thinkers have the id %s", m.GetId())
		}
		seen[m.GetId()] = true
	}
	return nil
}

func (m *Manifest) check(plugin string) error {
	if err := owned("thinker id", m.GetId(), plugin); err != nil {
		return err
	}
	switch {
	case m.GetVersion() == "":
		return fmt.Errorf("%s has no version", m.GetId())
	case m.GetFrame() < FrameType_FRAME_TYPE_REPO || m.GetFrame() > FrameType_FRAME_TYPE_PAIR:
		return fmt.Errorf("%s has no frame", m.GetId())
	case !m.GetFindings() && !m.GetMetrics():
		return fmt.Errorf("%s states neither findings nor metrics", m.GetId())
	case m.GetFindings() && m.GetFrame() != FrameType_FRAME_TYPE_SNAPSHOT:
		// Checky ranks the findings of one commit against each other, and would never look at these
		return fmt.Errorf("%s reports findings, so it must run per snapshot", m.GetId())
	case m.GetTimeoutSeconds() < 0:
		return fmt.Errorf("%s has a negative timeout", m.GetId())
	case !slices.ContainsFunc(m.GetConsumes(), func(in *Input) bool { return !in.GetOptional() }):
		// every note needs a source, see docs/thinkers.md
		return fmt.Errorf("%s needs at least one input that is not optional", m.GetId())
	}
	for _, in := range m.GetConsumes() {
		if m.GetFindings() && in.GetKind() == "finding.candidate" || m.GetMetrics() && in.GetKind() == "metric.value" {
			// it would read its own reports and run again for each of them
			return fmt.Errorf("%s reads %s and writes it too. Split it into two thinkers", m.GetId(), in.GetKind())
		}
		if in.GetOwnCommits() && m.GetFrame() == FrameType_FRAME_TYPE_REPO {
			return fmt.Errorf("%s: a run over the whole repository has no commits of its own to narrow %s to", m.GetId(), in.GetKind())
		}
	}
	return nil
}

func owned(what, name, plugin string) error {
	rest, found := strings.CutPrefix(name, plugin+".")
	if !found || !partOfName.MatchString(rest) {
		return fmt.Errorf("the %s %q must be %q and then lower case letters, digits, dots, _ and -", what, name, plugin+".")
	}
	return nil
}

// CheckFindings says for each finding of a report why Checky would refuse it, nil for a good one.
func CheckFindings(plugin string, found []*Finding) []error {
	out := make([]error, len(found))
	seen := make(map[string]bool)
	for i, f := range found {
		id := f.GetDetector() + ":" + f.GetKey()
		if out[i] = f.check(plugin); out[i] == nil && seen[id] {
			out[i] = errors.New("another finding of the detector has the same key")
		}
		seen[id] = seen[id] || out[i] == nil
	}
	return out
}

// rankMeasures are measures the ranking of Checky reads from every finding, as whole numbers.
var rankMeasures = []string{"file_edges", "heuristic_file_edges"}

func (f *Finding) check(plugin string) error {
	if err := owned("detector", f.GetDetector(), plugin); err != nil {
		return err
	}
	switch {
	case strings.TrimSpace(f.GetKey()) == "":
		return errors.New("the finding has no key")
	case strings.TrimSpace(f.GetTitle()) == "":
		return errors.New("the finding has no title")
	case strings.TrimSpace(f.GetSummary()) == "":
		return errors.New("the finding has no summary")
	case !slices.Contains(Categories, f.GetCategory()):
		return fmt.Errorf("the category %q is none of %s", f.GetCategory(), strings.Join(Categories, ", "))
	case !finite(f.GetStrength()):
		return errors.New("the strength is no finite number")
	case len(f.GetFiles()) == 0:
		return errors.New("the finding names no file")
	case slices.ContainsFunc(f.GetFiles(), func(path string) bool { return strings.TrimSpace(path) == "" }):
		return errors.New("a file of the finding has no name")
	}
	if raw := f.GetMeasuresJson(); len(raw) > 0 {
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
			return errors.New("the measures are no JSON object")
		}
		for _, name := range rankMeasures {
			if _, stated := fields[name]; stated {
				return fmt.Errorf("the measure %s is one of Checky itself, take another name", name)
			}
		}
	}
	return nil
}

// Check says why Checky would refuse a metric.
func (m *Metric) Check(plugin string) error {
	if err := owned("metric", m.GetName(), plugin); err != nil {
		return err
	}
	if strings.TrimSpace(m.GetSummary()) == "" {
		return errors.New("the metric has no summary")
	}
	if !finite(m.GetValue()) {
		return errors.New("the value is no finite number")
	}
	return nil
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
