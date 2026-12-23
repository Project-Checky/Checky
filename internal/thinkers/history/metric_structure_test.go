package history

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/depgraph"
)

// structure is what metric.structure wrote for one snapshot, by metric and module.
type structure struct {
	graph kind.DependencyGraph
	files kind.FileGraph
	id    string // of the graph note
	notes map[string]thinker.Note[kind.MetricValue]
	rows  map[string]map[string]float64
}

func (s structure) value(metric, module string) float64 {
	n := s.notes[strings.TrimSpace(metric+" "+module)]
	if n.Payload.Value == nil {
		return -1
	}
	return *n.Payload.Value
}

func structures(t *testing.T) (map[string]structure, *thinkertest.Bench) {
	t.Helper()
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	byCommit := make(map[string]string)
	for _, frame := range thinkertest.Frames(t, "shop") {
		if frame.Type == note.SnapshotFrame {
			byCommit[frame.Commit] = frame.Label
		}
	}
	for _, draft := range recordedNotes(t, "shop", "code.dependency_graph") {
		payload, ok := draft.Payload.(jsontext.Value)
		if !ok {
			t.Fatalf("payload %T", draft.Payload)
		}
		graph, err := kind.Decode[kind.DependencyGraph](payload)
		if err != nil {
			t.Fatal(err)
		}
		bench.Give(byCommit[graph.Commit], draft)
	}
	checkDone(t, bench.Run(t, metricStructure{}))
	found := make(map[string]structure)
	for _, n := range thinkertest.Notes[kind.DependencyGraph](t, bench.Board, "code.dependency_graph") {
		s := structure{
			graph: n.Payload, files: thinkertest.Attachment[kind.FileGraph](t, bench.Board, n.Note), id: n.ID,
			notes: make(map[string]thinker.Note[kind.MetricValue]), rows: make(map[string]map[string]float64),
		}
		for _, m := range thinkertest.Notes[kind.MetricValue](t, bench.Board, "metric.value") {
			if m.Payload.Commit != n.Payload.Commit {
				continue
			}
			key := strings.TrimSpace(m.Payload.Metric + " " + strings.Join(m.Refs("module"), " "))
			if _, twice := s.notes[key]; twice {
				t.Errorf("%s is written twice", key)
			}
			s.notes[key] = m
			if m.Payload.Scope == "file_table" {
				s.rows[key] = thinkertest.Attachment[kind.MetricRows](t, bench.Board, m.Note).Rows
			}
		}
		found[byCommit[n.Payload.Commit]] = s
	}
	return found, bench
}

func TestMetricStructureOfTheExample(t *testing.T) {
	t.Parallel()
	all, bench := structures(t)
	head, before := all["head"], all["t0"]

	t.Run("every named metric once", func(t *testing.T) {
		for label, s := range map[string]structure{"t0": before, "head": head} {
			for _, metric := range []string{
				"module.fan_in", "module.fan_out", "module.instability", "module.loc", "module.files", "module.in_cycle",
			} {
				for _, module := range s.graph.Modules {
					n := s.notes[metric+" "+module.Name]
					if n.Note == nil || n.Payload.Scope != "module" || n.Level != 2 || !strings.Contains(n.Summary, label) {
						t.Errorf("%s %s of %s: %+v", label, metric, module.Name, n)
					}
				}
			}
			for _, metric := range []string{
				"repo.modules", "repo.module_edges", "repo.cross_module_refs", "repo.cycle_count", "repo.file_cycle_count",
				"repo.resolution_rate", "repo.files", "repo.loc",
			} {
				n := s.notes[metric]
				if n.Note == nil || n.Payload.Scope != "repo" || !slices.Equal(n.Subjects, []note.Subject{note.About("repo", "shop")}) {
					t.Errorf("%s %s: %+v", label, metric, n)
				}
			}
			for _, metric := range []string{"file.fan_in", "file.reach"} {
				equal(t, metric, s.notes[metric].Payload.Scope, "file_table")
				equal(t, metric, s.value(metric, ""), float64(len(s.rows[metric])))
				for path := range s.rows[metric] {
					if strings.Contains(path, "/test/") || strings.HasSuffix(path, ".spec.ts") {
						t.Errorf("%s has the test %s", metric, path)
					}
				}
			}
		}
		equalLists(t, "sources", sourcesOfNote(t, bench.Board, head.notes["repo.modules"].ID), []string{head.id})
	})
	t.Run("modules follow the graph", func(t *testing.T) {
		equal(t, "fan_in at t0", before.value("module.fan_in", "billing"), 1)
		equal(t, "fan_out at t0", before.value("module.fan_out", "billing"), 1)
		equal(t, "fan_in", head.value("module.fan_in", "billing"), 2)
		equal(t, "fan_out", head.value("module.fan_out", "billing"), 2)
		instability := head.notes["module.instability billing"]
		equal(t, "instability", *instability.Payload.Value, 0.5)
		d := instability.Payload.Details
		if *d.Ca != 2 || *d.Ce != 2 || !*d.Defined || !strings.Contains(instability.Summary, "instability 0.50") {
			t.Errorf("instability %+v", instability)
		}
		// shared is used by many modules and uses none: fully stable
		equal(t, "instability of shared", head.value("module.instability", "shared"), 0)
		equal(t, "fan_out of shared", head.value("module.fan_out", "shared"), 0)
		for _, module := range head.graph.Modules {
			equal(t, "loc", head.value("module.loc", module.Name), float64(module.LOC))
			equal(t, "files", head.value("module.files", module.Name), float64(module.Files))
		}
	})
	t.Run("the planted cycle shows at head only", func(t *testing.T) {
		for want, s := range map[float64]structure{0: before, 1: head} {
			equal(t, "module cycles", s.value("repo.cycle_count", ""), want)
			equal(t, "file cycles", s.value("repo.file_cycle_count", ""), want)
			equal(t, "orders", s.value("module.in_cycle", "orders"), want)
			equal(t, "billing", s.value("module.in_cycle", "billing"), want)
			equal(t, "inventory", s.value("module.in_cycle", "inventory"), 0)
		}
		if n := head.notes["module.in_cycle orders"]; !strings.Contains(n.Summary, "cycle of 2 modules") {
			t.Errorf("summary %q", n.Summary)
		}
	})
	t.Run("the repository follows the graph", func(t *testing.T) {
		files, loc, refs := 0, 0, 0
		for _, module := range head.graph.Modules {
			files, loc = files+module.Files, loc+module.LOC
		}
		for _, edge := range head.graph.ModuleEdges {
			refs += edge.Weight
		}
		for metric, want := range map[string]float64{
			"repo.modules": 8, "repo.module_edges": 11, "repo.cross_module_refs": float64(refs),
			"repo.resolution_rate": head.graph.Resolution.Rate, "repo.files": float64(files), "repo.loc": float64(loc),
		} {
			equal(t, metric, head.value(metric, ""), want)
		}
	})
	t.Run("reach counts direct and indirect users", func(t *testing.T) {
		users, direct := make(map[string]map[string]bool), make(map[string]float64)
		for _, edge := range head.files.Edges {
			src, dst := head.files.Files[edge.Src()], head.files.Files[edge.Dst()]
			if users[dst] == nil {
				users[dst] = make(map[string]bool)
			}
			users[dst][src] = true
		}
		for path := range head.rows["file.reach"] {
			direct[path] = float64(len(users[path]))
			seen, todo := map[string]bool{}, []string{path}
			for len(todo) > 0 {
				last := todo[len(todo)-1]
				todo = todo[:len(todo)-1]
				for user := range users[last] {
					if user != path && !seen[user] {
						seen[user] = true
						todo = append(todo, user)
					}
				}
			}
			equal(t, "reach of "+path, head.rows["file.reach"][path], float64(len(seen)))
		}
		equalMaps(t, "fan_in", head.rows["file.fan_in"], direct)
		reach, fanIn := head.rows["file.reach"], head.rows["file.fan_in"]
		if reach[order] <= fanIn[order] || fanIn[order] < 5 {
			t.Errorf("order: reach %v, fan_in %v", reach[order], fanIn[order])
		}
		if text := java + "/shared/util/Strings.java"; reach[text] != fanIn[text] || reach[text] == 0 {
			t.Errorf("strings: reach %v, fan_in %v", reach[text], fanIn[text])
		}
	})
}

func TestReachMergesCycles(t *testing.T) {
	t.Parallel()
	// 3 -> 0 -> 1 <-> 2, and 4 stands alone
	edges := map[int][]int{3: {0}, 0: {1}, 1: {2}, 2: {1}}
	reach := depgraph.Reach(5, func(yield func(int, int) bool) {
		for _, src := range slices.Sorted(maps.Keys(edges)) {
			for _, dst := range edges[src] {
				if !yield(src, dst) {
					return
				}
			}
		}
	})
	equalLists(t, "reach", reach, []int{1, 3, 3, 0, 0})
}

func TestMetricStructureWithoutADependency(t *testing.T) {
	t.Parallel()
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	bench.Give("head", note.Draft{
		Kind: "code.dependency_graph", Summary: "A graph", Subjects: []note.Subject{note.About("repo", "shop")},
		Payload:    kind.DependencyGraph{Modules: []kind.ModuleNode{{Name: "alone", Files: 1, LOC: 3}}},
		Attachment: kind.FileGraph{},
	})
	checkDone(t, bench.Run(t, metricStructure{}))
	for _, n := range thinkertest.Notes[kind.MetricValue](t, bench.Board, "metric.value") {
		if n.Payload.Metric == "module.instability" {
			equal(t, "value", *n.Payload.Value, 0)
			equal(t, "defined", *n.Payload.Details.Defined, false)
			equal(t, "summary", n.Summary, "At head, the module alone has no dependency in either direction, so its instability is not "+
				"defined and stored as 0.")
		}
	}
}
