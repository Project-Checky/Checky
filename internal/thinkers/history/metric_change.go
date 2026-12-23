package history

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

// metricChange measures functions plus decision points, and churn, per file and per module at one snapshot.
//
// Per file, as tables over the production files: complexity and loc as parse.treesitter counts them, churn_12m
// (commits in the 365 days before the snapshot) and hotspot. A file that did not change in that time has churn 0.
//
// The metrics file.complexity and module.complexity keep their names. What they count is the functions of a file plus
// its decision points, and every text says so: the number follows the lines of the file and has no effect of its own
// at equal size (docs/adr/0322).
//
// The hotspot value is the percentile rank of churn_12m times that of complexity, 0 to 1. The rank of a value is the
// share of the other files with a smaller one, so a file without a commit has the hotspot value 0, however many
// functions and decision points it has.
//
// Per module: complexity (the sum over its production files) and churn_12m (commits that touched a production file of
// the module, also at an earlier path of the file, each commit once).
type metricChange struct{}

func (metricChange) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "metric.change", Version: "1.1.0", Type: thinker.Deterministic, Level: 2, Stage: 2,
		Frame: note.SnapshotFrame, Detail: thinker.AllFrames,
		Consumes: thinker.Needs("history.churn", "code.symbols"),
		Produces: []string{"metric.value"},
	}
}

const complexityUnit = "functions plus decision points"

func (metricChange) Run(ctx context.Context, rc *thinker.Run) error {
	churnNote, err := rc.One[kind.HistoryChurn](ctx, "history.churn")
	if err != nil {
		return err
	}
	symbolsNote, err := rc.One[kind.CodeSymbols](ctx, "code.symbols")
	if err != nil {
		return err
	}
	if churnNote == nil || symbolsNote == nil {
		return nil
	}
	churn, err := rc.Attachment[kind.ChurnTable](churnNote.Note)
	if err != nil {
		return err
	}
	symbols, err := rc.Attachment[kind.SymbolTable](symbolsNote.Note)
	if err != nil {
		return err
	}
	w := metricWriter{rc: rc, sources: thinker.From(churnNote.ID, symbolsNote.ID)}
	files := measureFiles(symbols, churn, rc.Repo.Layout)
	if err := w.writeTables(files); err != nil {
		return err
	}
	if err := w.writeModules(files, churn.Modules); err != nil {
		return err
	}
	hot := 0
	for _, value := range files.hotspot {
		if value > 0 {
			hot++
		}
	}
	rc.Logf("%s: %d production files, %d with a hotspot value above 0", rc.Frame.Label, len(files.hotspot), hot)
	return nil
}

// fileMetrics are the values of every production file by path.
type fileMetrics struct {
	complexity, loc, churn, hotspot map[string]float64
	modules                         map[string]float64 // module -> complexity of its files
}

func measureFiles(symbols kind.SymbolTable, churn kind.ChurnTable, layout *config.Layout) fileMetrics {
	m := fileMetrics{
		complexity: make(map[string]float64), loc: make(map[string]float64), churn: make(map[string]float64),
		hotspot: make(map[string]float64), modules: make(map[string]float64),
	}
	for path, file := range symbols.Files {
		if layout.Role(path) != config.RoleProduction {
			continue
		}
		m.complexity[path] = float64(file.Complexity)
		m.loc[path] = float64(file.LOC)
		m.churn[path] = float64(churn.Files[path].Commits12M)
		if module, _ := layout.Module(path); module != "" {
			m.modules[module] += float64(file.Complexity)
		}
	}
	churnRank, complexityRank := stats.PercentileRanks(m.churn), stats.PercentileRanks(m.complexity)
	for path := range m.churn {
		m.hotspot[path] = textutil.Round(churnRank[path]*complexityRank[path], 4)
	}
	return m
}

// metricWriter emits the notes of one snapshot.
type metricWriter struct {
	rc      *thinker.Run
	sources thinker.EmitOption
}

func (w metricWriter) writeTables(files fileMetrics) error {
	for _, table := range []struct {
		metric, unit, what string
		rows               map[string]float64
		show               func(float64) string
	}{
		{"file.complexity", complexityUnit, "its functions plus decision points", files.complexity, textutil.Number},
		{"file.loc", "lines", "its lines of code without blank lines", files.loc, textutil.Number},
		{"file.churn_12m", "commits", "the commits that changed it in the twelve months before", files.churn, textutil.Number},
		{"file.hotspot", "", "its hotspot value, the percentile of its churn times the percentile of its functions plus decision points",
			files.hotspot, textutil.Float},
	} {
		best := ""
		if top := highest(table.rows); top != "" {
			best = fmt.Sprintf("; the highest is %s for %s", table.show(table.rows[top]), top)
		}
		count := len(table.rows)
		draft := w.draft(
			fmt.Sprintf("For each of the %d production files at %s: %s%s.", count, w.rc.Frame.Label, table.what, best),
			kind.MetricValue{Metric: table.metric, Scope: "file_table", Value: new(float64(count)), Unit: table.unit},
			note.About("repo", w.rc.Repo.Name),
		)
		draft.Attachment = kind.MetricRows{Rows: table.rows}
		if _, err := w.rc.Emit(draft, w.sources); err != nil {
			return err
		}
	}
	return nil
}

func (w metricWriter) writeModules(files fileMetrics, churn map[string]kind.ModuleChurn) error {
	label := w.rc.Frame.Label
	for _, module := range slices.Sorted(maps.Keys(files.modules)) {
		complexity, commits := files.modules[module], churn[module].Commits12M
		about := note.About("module", module)
		for _, draft := range []note.Draft{
			w.draft(
				fmt.Sprintf("At %s, the functions plus decision points of the production files of the module %s sum to %s.",
					label, module, textutil.Number(complexity)),
				kind.MetricValue{Metric: "module.complexity", Scope: "module", Value: &complexity, Unit: complexityUnit}, about),
			w.draft(
				fmt.Sprintf("At %s, %d commits of the twelve months before touched the production files of the module %s, also at "+
					"their earlier paths.", label, commits, module),
				kind.MetricValue{Metric: "module.churn_12m", Scope: "module", Value: new(float64(commits)), Unit: "commits"}, about),
		} {
			if _, err := w.rc.Emit(draft, w.sources); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w metricWriter) draft(summary string, value kind.MetricValue, about note.Subject) note.Draft {
	value.Commit = w.rc.Frame.Commit
	return w.rc.Draft("metric.value", summary, value, about)
}

// highest returns the path with the highest value, the first by name of several, or "" for an empty table.
func highest(rows map[string]float64) string {
	if len(rows) == 0 {
		return ""
	}
	return slices.MinFunc(slices.Collect(maps.Keys(rows)), func(a, b string) int {
		return cmp.Or(cmp.Compare(rows[b], rows[a]), cmp.Compare(a, b))
	})
}
