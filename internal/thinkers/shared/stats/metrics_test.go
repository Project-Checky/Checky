package stats_test

import (
	"context"
	"maps"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/internal/vectors"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

func TestMedian(t *testing.T) {
	t.Parallel()
	for _, tt := range vectors.Read[[]struct {
		Values []float64
		Median float64
	}](t, "median") {
		if got, ok := stats.Median(tt.Values); got != tt.Median || !ok {
			t.Errorf("%v: got %v, want %v", tt.Values, got, tt.Median)
		}
	}
	if got, ok := stats.Median([]int{4, 1}); got != 2.5 || !ok {
		t.Errorf("two whole numbers: got %v, want 2.5", got)
	}
	if _, ok := stats.Median[int](nil); ok {
		t.Error("no value has a median")
	}
}

func TestRatio(t *testing.T) {
	t.Parallel()
	if got := stats.Ratio(3, 4); got == nil || *got != 0.75 {
		t.Errorf("got %v, want 0.75", got)
	}
	if got := stats.Ratio(3, 0); got != nil {
		t.Errorf("a share of nothing: got %v, want nil", *got)
	}
}

func TestReadMetrics(t *testing.T) {
	t.Parallel()
	metric := func(metric, scope string, value *float64, about note.Subject, rows map[string]float64) note.Draft {
		draft := note.Draft{
			Kind: "metric.value", Summary: metric + " of " + about.Ref, Subjects: []note.Subject{about},
			Payload: kind.MetricValue{Metric: metric, Scope: scope, Value: value},
		}
		if rows != nil {
			draft.Attachment = kind.MetricRows{Rows: rows}
		}
		return draft
	}
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	repo := note.About("repo", "shop")
	bench.Give("head",
		metric("module.loc", "module", new(12.0), note.About("module", "orders"), nil),
		metric("module.loc", "module", nil, note.About("module", "billing"), nil),
		metric("repo.files", "repo", new(3.0), repo, nil),
		metric("file.loc", "file_table", new(2.0), repo, map[string]float64{"a.ts": 1, "b.ts": 2}),
	)
	bench.Give("t0", metric("module.loc", "module", new(99.0), note.About("module", "orders"), nil))
	ran := false
	report := bench.Run(t, thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "t.reader", Type: thinker.Deterministic, Level: 2, Frame: note.SnapshotFrame, Consumes: thinker.Optional("metric.value"),
		},
		OnRun: func(ctx context.Context, rc *thinker.Run) error {
			if rc.Frame.Label != "head" {
				return nil
			}
			ran = true
			m, err := stats.ReadMetrics(ctx, rc, rc.Frame.Key)
			if err != nil {
				return err
			}
			if got := m.Values("module.loc"); !maps.Equal(got, map[string]float64{"orders": 12}) {
				t.Errorf("values: got %v", got)
			}
			if len(m.Modules["module.loc"]) != 2 || len(m.Repo) != 1 || len(m.Tables) != 1 {
				t.Errorf("got %d modules, %d repo metrics and %d tables", len(m.Modules["module.loc"]), len(m.Repo), len(m.Tables))
			}
			rows, err := m.Rows("file.loc")
			if err != nil || !maps.Equal(rows, map[string]float64{"a.ts": 1, "b.ts": 2}) {
				t.Errorf("rows: got %v, %v", rows, err)
			}
			if rows, err := m.Rows("file.reach"); err != nil || len(rows) != 0 {
				t.Errorf("rows of a missing table: got %v, %v", rows, err)
			}
			return nil
		},
	}.Thinker())
	for _, line := range report.Lines {
		if line.Status != board.Done {
			t.Errorf("%s: %s", line.Frame, line.Error)
		}
	}
	if !ran {
		t.Error("the thinker did not run on head")
	}
}
