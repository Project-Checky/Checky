package sdk_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/sdk"
	"github.com/Project-Checky/Checky/sdk/pluginv1"
	"github.com/Project-Checky/Checky/sdk/sdktest"
)

type probe struct {
	manifest sdk.Manifest
	run      func(context.Context, *sdk.Run) error
}

func (p probe) Manifest() sdk.Manifest                           { return p.manifest }
func (p probe) Run(ctx context.Context, rc *sdk.Run) error       { return p.run(ctx, rc) }
func (probe) Fingerprint(context.Context, *sdk.Run) (any, error) { return "same", nil }

func plugin(run func(context.Context, *sdk.Run) error) sdk.Plugin {
	return sdk.Plugin{Name: "acme", Thinkers: []sdk.Thinker{probe{sdk.Manifest{
		ID: "acme.probe", Version: "1", Frame: sdk.Snapshot, Consumes: []sdk.Input{sdk.Needs("code.dependency_graph")},
		Detectors: []sdk.Detector{{ID: "acme.x", Singular: "x", Plural: "xs"}},
	}, run}}}
}

func graph(attachment any) sdktest.World {
	return sdktest.World{Notes: []sdktest.Note{{ID: "g", Kind: "code.dependency_graph", Payload: map[string]int{"file_edges": 7}, Attachment: attachment}}}
}

func TestAThinkerReadsNotesAndAttachments(t *testing.T) {
	t.Parallel()
	large := strings.Repeat("x", 6<<20) // more than one message of gRPC takes by default
	report := sdktest.Run(t, plugin(func(ctx context.Context, rc *sdk.Run) error {
		for n, err := range sdk.Inputs[struct {
			Edges int `json:"file_edges"`
		}](ctx, rc, "code.dependency_graph") {
			if err != nil {
				return err
			}
			text, err := sdk.Attachment[string](ctx, rc, n.ID)
			if err != nil {
				return err
			}
			rc.Logf(ctx, "%d edges, %d bytes", n.Payload.Edges, len(text))
		}
		return nil
	}), "acme.probe", graph(large))
	if report.Err != nil || len(report.Log) != 1 || report.Log[0] != "7 edges, 6291456 bytes" {
		t.Errorf("got %v, log %v", report.Err, report.Log)
	}
}

func TestWhatCheckyRefusesComesBackWithTheReason(t *testing.T) {
	t.Parallel()
	good := sdk.Finding{Detector: "acme.x", Category: sdk.Testing, Title: "T", Summary: "S.", Files: []string{"a"}}
	foreign, sourceless, uncategorised, nameless, reserved := good, good, good, good, good
	foreign.Detector, sourceless.From, uncategorised.Category = "hotspot", []string{"nobody"}, "style"
	sourceless.Key, nameless.Files, reserved.Measures = "b", []string{""}, map[string]any{"file_edges": 2.5}
	report := sdktest.Run(t, plugin(func(ctx context.Context, rc *sdk.Run) error {
		refused, err := rc.ReportFindings(ctx, []sdk.Finding{good, foreign, sourceless, uncategorised, nameless, reserved, good})
		if len(refused) != 6 {
			t.Errorf("refused %v", refused)
		}
		if err := sdk.Refused(refused, err); !errors.Is(err, sdk.ErrRefused) || !strings.Contains(err.Error(), `"hotspot"`) {
			t.Errorf("got %v", err)
		}
		if _, err := rc.ReportFindings(ctx, nil); err == nil {
			t.Error("a second report was taken")
		}
		_, err = rc.ReportMetrics(ctx, sdk.Metric{Name: "acme.m", Summary: "S."})
		return err
	}), "acme.probe", graph(nil))
	if len(report.Findings) != 1 || report.Err == nil || !strings.Contains(report.Err.Error(), "does not declare metrics") {
		t.Errorf("got %v, %v", report.Findings, report.Err)
	}
}

func TestAPairSeesBothSnapshots(t *testing.T) {
	t.Parallel()
	seen := 0
	p := sdk.Plugin{Name: "acme", Thinkers: []sdk.Thinker{probe{sdk.Manifest{
		ID: "acme.probe", Version: "1", Frame: sdk.Pair, Consumes: []sdk.Input{sdk.Own("repo.snapshot")},
		Metrics: []sdk.MetricInfo{{Name: "acme.m", Label: "M", Type: sdk.Count}},
	}, func(ctx context.Context, rc *sdk.Run) error {
		for n, err := range sdk.Inputs[struct{ Commit string }](ctx, rc, "repo.snapshot") {
			if err != nil {
				return err
			}
			if n.Payload.Commit == rc.Frame.Commit || n.Payload.Commit == rc.Frame.CommitFrom {
				seen++
			}
		}
		return nil
	}}}}
	if report := sdktest.Run(t, p, "acme.probe", sdktest.World{}); report.Err != nil || seen != 2 {
		t.Errorf("saw %d, %v", seen, report.Err)
	}
}

func TestWhatNoManifestMayDeclare(t *testing.T) {
	t.Parallel()
	const repo, snapshot = pluginv1.FrameType_FRAME_TYPE_REPO, pluginv1.FrameType_FRAME_TYPE_SNAPSHOT
	change := []*pluginv1.Input{{Kind: "change"}}
	detector := []*pluginv1.Detector{{Id: "acme.d", Singular: "d", Plural: "ds"}}
	metric := []*pluginv1.MetricInfo{{Name: "acme.m", Label: "M", Type: pluginv1.MetricType_METRIC_TYPE_COUNT}}
	tooSevere := 1.5
	for reason, m := range map[string]*pluginv1.Manifest{
		"per snapshot":      {Frame: repo, Detectors: detector, Consumes: change},
		"writes it too":     {Frame: snapshot, Metrics: metric, Consumes: []*pluginv1.Input{{Kind: "metric.value"}}},
		"not optional":      {Frame: snapshot, Metrics: metric, Consumes: []*pluginv1.Input{{Kind: "change", Optional: true}}},
		"neither detectors": {Frame: snapshot, Consumes: change},
		"twice":             {Frame: snapshot, Metrics: append(metric, metric...), Consumes: change},
		"count or a ratio":  {Frame: snapshot, Metrics: []*pluginv1.MetricInfo{{Name: "acme.m", Label: "M"}}, Consumes: change},
		"between 0 and 1":   {Frame: snapshot, Detectors: []*pluginv1.Detector{{Id: "acme.d", Singular: "d", Plural: "ds", Severity: &tooSevere}}, Consumes: change},
		`must be "acme."`:   {Frame: snapshot, Detectors: []*pluginv1.Detector{{Id: "hotspot", Singular: "d", Plural: "ds"}}, Consumes: change},
		"history scope": {Frame: snapshot, Metrics: metric, Consumes: []*pluginv1.Input{
			{Kind: "change", Scope: pluginv1.InputScope_INPUT_SCOPE_HISTORY},
		}},
	} {
		m.Id, m.Version = "acme.x", "1"
		err := (&pluginv1.DescribeResponse{Name: "acme", Thinkers: []*pluginv1.Manifest{m}}).Check()
		if err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("%s: got %v", reason, err)
		}
	}
}

func TestAFeatureThisVersionLacksIsRefused(t *testing.T) {
	t.Parallel()
	d := &pluginv1.DescribeResponse{Name: "acme", Requires: []string{"models"}, Thinkers: []*pluginv1.Manifest{{Id: "acme.x"}}}
	if err := d.Check(); err == nil || !strings.Contains(err.Error(), `needs "models"`) {
		t.Errorf("got %v", err)
	}
}

func TestAMetricWithoutAValueIsNotZero(t *testing.T) {
	t.Parallel()
	m := &pluginv1.Manifest{Metrics: []*pluginv1.MetricInfo{{Name: "acme.m"}}}
	zero := 0.0
	if err := m.CheckMetric(&pluginv1.Metric{Name: "acme.m", Summary: "S.", Value: &zero}); err != nil {
		t.Error(err)
	}
	if err := m.CheckMetric(&pluginv1.Metric{Name: "acme.m", Summary: "S."}); err == nil {
		t.Error("a missing value was taken")
	}
}

func TestAPluginCannotFloodThePages(t *testing.T) {
	t.Parallel()
	metrics := func(from, to int) (out []*pluginv1.MetricInfo) {
		for i := from; i < to; i++ {
			out = append(out, &pluginv1.MetricInfo{Name: fmt.Sprintf("acme.m%d", i), Label: "M", Type: pluginv1.MetricType_METRIC_TYPE_COUNT})
		}
		return out
	}
	check := func(first, second []*pluginv1.MetricInfo) error {
		thinker := func(id string, metrics []*pluginv1.MetricInfo) *pluginv1.Manifest {
			return &pluginv1.Manifest{
				Id: id, Version: "1", Frame: pluginv1.FrameType_FRAME_TYPE_REPO, Metrics: metrics, Consumes: []*pluginv1.Input{{Kind: "change"}},
			}
		}
		return (&pluginv1.DescribeResponse{Name: "acme", Thinkers: []*pluginv1.Manifest{thinker("acme.a", first), thinker("acme.b", second)}}).Check()
	}
	if err := check(metrics(0, 6), metrics(2, 10)); err != nil { // ten, some of them in both thinkers
		t.Error(err)
	}
	if err := check(metrics(0, 6), metrics(6, 11)); err == nil || !strings.Contains(err.Error(), "limit is 10") {
		t.Errorf("got %v", err)
	}
}

func TestAPanicIsAnError(t *testing.T) {
	t.Parallel()
	report := sdktest.Run(t, plugin(func(context.Context, *sdk.Run) error { panic("no idea") }), "acme.probe", graph(nil))
	if report.Err == nil || !strings.Contains(report.Err.Error(), "panic: no idea") {
		t.Errorf("got %v", report.Err)
	}
}

func TestNewGetsTheConfiguration(t *testing.T) {
	t.Parallel()
	p := plugin(func(context.Context, *sdk.Run) error { return nil })
	thinkers, got := p.Thinkers, ""
	p.New = func(config json.RawMessage) ([]sdk.Thinker, error) {
		got = string(config)
		return thinkers, nil
	}
	w := graph(nil)
	w.Config = map[string]int{"a": 1}
	sdktest.Run(t, p, "acme.probe", w)
	if got != `{"a":1}` {
		t.Errorf("got %s", got)
	}
}
