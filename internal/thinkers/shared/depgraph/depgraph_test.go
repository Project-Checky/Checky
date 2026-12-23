package depgraph

import (
	"context"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/internal/vectors"
)

// TestView compares random graphs with what networkx says about them.
func TestView(t *testing.T) {
	t.Parallel()
	for i, want := range vectors.Read[[]struct {
		Payload    kind.DependencyGraph
		Attachment kind.FileGraph
		ModuleOf   map[string]string `json:"module_of"`
		Between    []struct {
			Src, Dst string
			Edges    []Edge
		}
		ModuleCycles [][]string `json:"module_cycles"`
		FileCycles   [][]int    `json:"file_cycles"`
		Reach        map[string]int
	}](t, "graphs") {
		v := New(thinker.Note[kind.DependencyGraph]{Payload: want.Payload}, want.Attachment)
		between := make(map[Pair][]Edge)
		for _, row := range want.Between {
			between[Pair{row.Src, row.Dst}] = row.Edges
		}
		for _, part := range []struct {
			name      string
			want, got any
		}{
			{"modules of files", want.ModuleOf, v.ModuleOf()},
			{"between", between, v.Between()},
			{"module cycles", want.ModuleCycles, v.ModuleCycles()},
			{"file cycles", want.FileCycles, v.FileCycles()},
			{"reach", want.Reach, v.Reach()},
		} {
			if diff := cmp.Diff(part.want, part.got, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("graph %d, %s (- want, + got):\n%s", i, part.name, diff)
			}
		}
	}
}

func TestEdgesAndWeights(t *testing.T) {
	t.Parallel()
	v := New(
		thinker.Note[kind.DependencyGraph]{Payload: kind.DependencyGraph{ModuleEdges: []kind.ModuleEdge{{Src: "m", Dst: "n", Weight: 2}}}},
		kind.FileGraph{Files: []string{"a", "b"}, FileModule: []int{0, -1}, FileTest: []int{0, 0}, Modules: []string{"m"}, Edges: []kind.FileEdge{{1, 0, 7, 1}, {0, 1, 3, 0}}},
	)
	edges := v.Edges()
	if diff := cmp.Diff([]Edge{{"b", "a", 7, true}, {"a", "b", 3, false}}, edges); diff != "" {
		t.Errorf("edges (- want, + got):\n%s", diff)
	}
	if got := Heuristics(edges); got != 1 {
		t.Errorf("got %d heuristic edges, want 1", got)
	}
	if diff := cmp.Diff(map[Pair]int{{"m", "n"}: 2}, v.Weights()); diff != "" {
		t.Errorf("weights (- want, + got):\n%s", diff)
	}
	if got := (Pair{"m", "n"}).Selector(); got != "m->n" {
		t.Errorf("got the selector %q", got)
	}
	if v.Module(1) != "" {
		t.Errorf("a file without a module is in %q", v.Module(1))
	}
}

// TestALargeGraph has more files than any repository so far, one of them a chain that a recursive walk would not survive.
func TestALargeGraph(t *testing.T) {
	t.Parallel()
	const files = 20_000
	random := rand.New(rand.NewPCG(1, 2))
	links := func(yield func(src, dst int) bool) {
		for i := range files - 1 {
			if !yield(i, i+1) {
				return
			}
		}
		for range 5 * files {
			src := random.IntN(files - 1)
			if !yield(src, src+1+random.IntN(files-1-src)) {
				return
			}
		}
	}
	started := time.Now()
	reach := Reach(files, links)
	for i, got := range reach {
		if got != i {
			t.Fatalf("file %d: %d files reach it, want %d", i, got, i)
		}
	}
	if cycles := Cycles(links); len(cycles) != 0 {
		t.Errorf("got %d cycles, want none", len(cycles))
	}
	t.Logf("took %s", time.Since(started))
}

func TestOpenReadsTheAttachment(t *testing.T) {
	t.Parallel()
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	bench.Give("head", note.Draft{
		Kind: "code.dependency_graph", Summary: "A graph.", Subjects: []note.Subject{note.About("repo", "shop")},
		Payload:    kind.DependencyGraph{Commit: "c", Modules: []kind.ModuleNode{{Name: "m"}}},
		Attachment: kind.FileGraph{Files: []string{"a", "b"}, FileModule: []int{0, 0}, FileTest: []int{0, 1}, Modules: []string{"m"}},
	})
	opened := false
	report := bench.Run(t, thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "t.reader", Type: thinker.Deterministic, Level: 2, Frame: note.SnapshotFrame, Consumes: thinker.Optional("code.dependency_graph"),
		},
		OnRun: func(ctx context.Context, rc *thinker.Run) error {
			graph, err := rc.One[kind.DependencyGraph](ctx, "code.dependency_graph")
			if err != nil || graph == nil {
				return err
			}
			v, err := Open(rc, *graph)
			if err != nil {
				return err
			}
			opened = true
			if diff := cmp.Diff(map[string]string{"a": "m"}, v.ModuleOf()); diff != "" {
				t.Errorf("production files (- want, + got):\n%s", diff)
			}
			return nil
		},
	}.Thinker())
	if !opened {
		t.Errorf("no graph was opened: %+v", report.Lines)
	}
}
