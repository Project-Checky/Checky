package stats

import (
	"cmp"
	"context"
	"slices"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// Metrics are the metric.value notes of one snapshot by the name of the metric.
type Metrics struct {
	Modules map[string]map[string]thinker.Note[kind.MetricValue] // metric -> module -> note
	Tables  map[string]thinker.Note[kind.MetricValue]            // the metrics per file
	Repo    map[string]thinker.Note[kind.MetricValue]

	rc *thinker.Run
}

// ReadMetrics reads the metric.value inputs of the frame with this key.
func ReadMetrics(ctx context.Context, rc *thinker.Run, frame string) (*Metrics, error) {
	notes, err := rc.InputsIn[kind.MetricValue](ctx, "metric.value", frame)
	if err != nil {
		return nil, err
	}
	m := &Metrics{
		Modules: make(map[string]map[string]thinker.Note[kind.MetricValue]),
		Tables:  make(map[string]thinker.Note[kind.MetricValue]),
		Repo:    make(map[string]thinker.Note[kind.MetricValue]),
		rc:      rc,
	}
	for _, n := range notes {
		metric := n.Payload.Metric
		switch n.Payload.Scope {
		case "module":
			if m.Modules[metric] == nil {
				m.Modules[metric] = make(map[string]thinker.Note[kind.MetricValue])
			}
			m.Modules[metric][n.Subjects[0].Ref] = n
		case "file_table":
			m.Tables[metric] = n
		case "repo":
			m.Repo[metric] = n
		}
	}
	return m, nil
}

// Values returns a metric per module. A module whose metric has no value is left out.
func (m *Metrics) Values(metric string) map[string]float64 {
	values := make(map[string]float64)
	for module, n := range m.Modules[metric] {
		if n.Payload.Value != nil {
			values[module] = *n.Payload.Value
		}
	}
	return values
}

// Rows returns a metric per file path, empty when the snapshot has no such table. The map is shared: do not change it.
func (m *Metrics) Rows(metric string) (map[string]float64, error) {
	n, found := m.Tables[metric]
	if !found {
		return nil, nil
	}
	table, err := m.rc.Attachment[kind.MetricRows](n.Note)
	return table.Rows, err
}

// Median returns the middle value, or the mean of the two in the middle. ok is false without a value.
func Median[V int | float64](values []V) (middle float64, ok bool) {
	if len(values) == 0 {
		return 0, false
	}
	ordered := slices.SortedFunc(slices.Values(values), cmp.Compare[V])
	half := len(ordered) / 2
	if len(ordered)%2 == 1 {
		return float64(ordered[half]), true
	}
	return float64(ordered[half-1]+ordered[half]) / 2, true
}

// Ratio returns part by whole, nil when whole is 0: a share of nothing is not known.
func Ratio[P, W int | float64](part P, whole W) *float64 {
	if whole == 0 {
		return nil
	}
	return new(float64(part) / float64(whole))
}
