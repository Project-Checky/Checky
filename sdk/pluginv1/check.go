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

// Features are the names a plugin can use in DescribeResponse.requires.
var Features []string

// maxDeclared is how many detectors, and how many metrics, one plugin can have. Every detector is an entry in the filter
// of the findings page, and every metric a row on the page of each module.
const maxDeclared = 10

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
	for _, feature := range d.GetRequires() {
		if !slices.Contains(Features, feature) {
			return fmt.Errorf("the plugin needs %q, which this version of Checky does not have", feature)
		}
	}
	seen, detectors, metrics := make(map[string]bool), make(map[string]bool), make(map[string]bool)
	for _, m := range d.GetThinkers() {
		if err := m.check(d.GetName()); err != nil {
			return err
		}
		if seen[m.GetId()] {
			return fmt.Errorf("two thinkers have the id %s", m.GetId())
		}
		seen[m.GetId()] = true
		for _, one := range m.GetDetectors() {
			detectors[one.GetId()] = true
		}
		for _, one := range m.GetMetrics() {
			metrics[one.GetName()] = true
		}
	}
	if len(detectors) > maxDeclared || len(metrics) > maxDeclared {
		return fmt.Errorf("the plugin has %d detectors and %d metrics, at most %d of each are possible", len(detectors), len(metrics), maxDeclared)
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
	case len(m.GetDetectors()) == 0 && len(m.GetMetrics()) == 0:
		return fmt.Errorf("%s declares neither detectors nor metrics", m.GetId())
	case len(m.GetDetectors()) > 0 && m.GetFrame() != FrameType_FRAME_TYPE_SNAPSHOT:
		// Checky ranks the findings of one commit against each other, and would never look at these
		return fmt.Errorf("%s reports findings, so it must run per snapshot", m.GetId())
	case m.GetTimeoutSeconds() < 0:
		return fmt.Errorf("%s has a negative timeout", m.GetId())
	case !slices.ContainsFunc(m.GetConsumes(), func(in *Input) bool { return !in.GetOptional() }):
		// every note needs a source, see docs/thinkers.md
		return fmt.Errorf("%s needs at least one input that is not optional", m.GetId())
	}
	for _, in := range m.GetConsumes() {
		if len(m.GetDetectors()) > 0 && in.GetKind() == "finding.candidate" || len(m.GetMetrics()) > 0 && in.GetKind() == "metric.value" {
			// it would read its own reports and run again for each of them
			return fmt.Errorf("%s reads %s and writes it too. Split it into two thinkers", m.GetId(), in.GetKind())
		}
		switch in.GetScope() {
		case InputScope_INPUT_SCOPE_UNSPECIFIED:
		case InputScope_INPUT_SCOPE_OWN_COMMITS:
			if m.GetFrame() == FrameType_FRAME_TYPE_REPO {
				return fmt.Errorf("%s: a run over the whole repository has no commits of its own to narrow %s to", m.GetId(), in.GetKind())
			}
		case InputScope_INPUT_SCOPE_HISTORY:
			if m.GetFrame() != FrameType_FRAME_TYPE_SNAPSHOT || in.GetKind() != "git.commit" {
				return fmt.Errorf("%s: the history scope is only for git.commit in a snapshot frame", m.GetId())
			}
		default:
			return fmt.Errorf("%s reads %s with an unknown scope", m.GetId(), in.GetKind())
		}
	}
	return m.checkReports(plugin)
}

func (m *Manifest) checkReports(plugin string) error {
	seen := make(map[string]bool)
	declare := func(what, name string) error {
		if seen[what+name] {
			return fmt.Errorf("%s declares the %s %s twice", m.GetId(), what, name)
		}
		seen[what+name] = true
		return owned(what, name, plugin)
	}
	for _, d := range m.GetDetectors() {
		if err := declare("detector", d.GetId()); err != nil {
			return err
		}
		if strings.TrimSpace(d.GetSingular()) == "" || strings.TrimSpace(d.GetPlural()) == "" {
			return fmt.Errorf("the detector %s needs a name in singular and plural", d.GetId())
		}
		if s := d.Severity; s != nil && !(*s >= 0 && *s <= 1) { // also refuses NaN
			return fmt.Errorf("the severity of %s must be between 0 and 1", d.GetId())
		}
	}
	for _, info := range m.GetMetrics() {
		if err := declare("metric", info.GetName()); err != nil {
			return err
		}
		if strings.TrimSpace(info.GetLabel()) == "" {
			return fmt.Errorf("the metric %s has no label", info.GetName())
		}
		if info.GetType() != MetricType_METRIC_TYPE_COUNT && info.GetType() != MetricType_METRIC_TYPE_RATIO {
			return fmt.Errorf("the metric %s must say whether it is a count or a ratio", info.GetName())
		}
		if info.GetRising() < Rising_RISING_UNSPECIFIED || info.GetRising() > Rising_RISING_BETTER {
			return fmt.Errorf("the metric %s has an unknown value for rising", info.GetName())
		}
	}
	return nil
}

// Detector returns the declaration of a detector, nil without one.
func (m *Manifest) Detector(id string) *Detector {
	for _, d := range m.GetDetectors() {
		if d.GetId() == id {
			return d
		}
	}
	return nil
}

// Metric returns the declaration of a metric, nil without one.
func (m *Manifest) Metric(name string) *MetricInfo {
	for _, info := range m.GetMetrics() {
		if info.GetName() == name {
			return info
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
func (m *Manifest) CheckFindings(found []*Finding) []error {
	out := make([]error, len(found))
	seen := make(map[string]bool)
	for i, f := range found {
		id := f.GetDetector() + ":" + f.GetKey()
		if out[i] = f.check(m); out[i] == nil && seen[id] {
			out[i] = errors.New("another finding of the detector has the same key")
		}
		seen[id] = seen[id] || out[i] == nil
	}
	return out
}

// rankMeasures are measures the ranking of Checky reads from every finding, as whole numbers.
var rankMeasures = []string{"file_edges", "heuristic_file_edges"}

func (f *Finding) check(m *Manifest) error {
	if m.Detector(f.GetDetector()) == nil {
		return fmt.Errorf("the manifest does not declare the detector %q", f.GetDetector())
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

// CheckMetric says why Checky would refuse a metric.
func (m *Manifest) CheckMetric(metric *Metric) error {
	if m.Metric(metric.GetName()) == nil {
		return fmt.Errorf("the manifest does not declare the metric %q", metric.GetName())
	}
	if strings.TrimSpace(metric.GetSummary()) == "" {
		return errors.New("the metric has no summary")
	}
	if metric.Value == nil {
		return errors.New("the metric has no value")
	}
	if !finite(metric.GetValue()) {
		return errors.New("the value is no finite number")
	}
	return nil
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
