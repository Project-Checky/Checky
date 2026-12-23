package history

import (
	"maps"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// The texts, the values and the sources on both example repositories.
func TestMetricChangeWritesTheRecordedRound(t *testing.T) {
	t.Parallel()
	thinkertest.Replay(t, metricChange{})
}

func TestMetricChangeRules(t *testing.T) {
	t.Parallel()
	const (
		orders = "server/src/main/java/com/example/shop/orders/Order.java"
		stock  = "server/src/main/java/com/example/shop/inventory/Stock.java"
		quiet  = "server/src/main/java/com/example/shop/inventory/Quiet.java"
		test   = "server/src/test/java/com/example/shop/orders/OrderTest.java"
	)
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	repo := note.About("repo", "shop")
	bench.Give("head",
		note.Draft{
			Kind: "code.symbols", Summary: "Symbols", Subjects: []note.Subject{repo}, Payload: kind.CodeSymbols{Files: 4},
			Attachment: kind.SymbolTable{Files: map[string]kind.FileSymbols{
				orders: {Complexity: 9, LOC: 90}, stock: {Complexity: 5, LOC: 50}, quiet: {Complexity: 100, LOC: 10}, test: {Complexity: 200},
			}},
		},
		note.Draft{
			Kind: "history.churn", Summary: "Churn", Subjects: []note.Subject{repo}, Payload: kind.HistoryChurn{},
			Attachment: kind.ChurnTable{
				Files:   map[string]kind.FileChurn{orders: {Commits: 9, Commits12M: 3}, stock: {Commits12M: 3}, test: {Commits12M: 8}},
				Modules: map[string]kind.ModuleChurn{"orders": {Commits12M: 4}},
			},
		})
	report := bench.Run(t, metricChange{})
	if len(report.Lines) != 1 || report.Lines[0].Notes != 8 {
		t.Fatalf("got %+v", report.Lines)
	}
	notes := make(map[string]thinker.Note[kind.MetricValue])
	for _, n := range thinkertest.Notes[kind.MetricValue](t, bench.Board, "metric.value") {
		key := n.Payload.Metric
		if modules := n.Refs("module"); len(modules) > 0 {
			key += " " + modules[0]
		}
		notes[key] = n
	}

	// a test has no row, a file without a commit has churn 0 and with it no hotspot, whatever its complexity
	for metric, want := range map[string]map[string]float64{
		"file.churn_12m": {orders: 3, stock: 3, quiet: 0},
		"file.hotspot":   {orders: 0.25, stock: 0, quiet: 0},
	} {
		if rows := thinkertest.Attachment[kind.MetricRows](t, bench.Board, notes[metric].Note).Rows; !maps.Equal(rows, want) {
			t.Errorf("%s: got %v, want %v", metric, rows, want)
		}
	}
	for key, want := range map[string]string{
		"file.churn_12m": "For each of the 3 production files at head: the commits that changed it in the twelve months before; " +
			"the highest is 3 for " + stock + ".",
		"module.complexity inventory": "At head, the functions plus decision points of the production files of the module inventory sum to 105.",
		"module.churn_12m orders": "At head, 4 commits of the twelve months before touched the production files of the module orders, " +
			"also at their earlier paths.",
		"module.churn_12m inventory": "At head, 0 commits of the twelve months before touched the production files of the module " +
			"inventory, also at their earlier paths.",
	} {
		if n := notes[key]; n.Note == nil || n.Summary != want {
			t.Errorf("%s: got %+v, want %q", key, n.Note, want)
		}
	}
}
