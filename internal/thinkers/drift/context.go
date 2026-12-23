package drift

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

const (
	maxChanges   = 5 // read per item
	maxDecisions = 5
)

// modulesOf returns the modules of an item, sorted, each once: those it is about, and those that came or went.
func modulesOf(p kind.DriftItem) []string {
	modules := slices.Clone(p.Modules)
	if p.Measures.Metric == "repo.modules" {
		modules = slices.Concat(modules, p.Measures.AddedModules, p.Measures.RemovedModules)
	}
	slices.Sort(modules)
	return slices.Compact(modules)
}

// intentions are the changes and decisions that say what the team wanted between two snapshots.
type intentions struct {
	start, end string // of the pair
	changes    []thinker.Note[kind.Change]
	decisions  []thinker.Note[kind.ADR]
	names      moduleNames
}

func readIntentions(ctx context.Context, rc *thinker.Run) (*intentions, error) {
	wanted := &intentions{start: rc.Frame.DateFrom, end: rc.Frame.Date, names: make(moduleNames)}
	var err error
	if wanted.changes, err = rc.Inputs[kind.Change](ctx, "change"); err != nil {
		return nil, err
	}
	wanted.decisions, err = rc.Inputs[kind.ADR](ctx, "adr")
	return wanted, err
}

// changesFor returns the changes merged after the first and up to the second snapshot that touch the modules of the item.
//
// A change the item names itself always counts. Order: named by the item, title or intent names a module of the item, most
// shared modules, most files, id. The first maxChanges are used.
func (w *intentions) changesFor(p kind.DriftItem) []thinker.Note[kind.Change] {
	type candidate struct {
		thinker.Note[kind.Change]

		named, speaks bool
		shared        int
	}
	modules := modulesOf(p)
	var found []candidate
	for _, change := range w.changes {
		c := candidate{Note: change, named: slices.Contains(p.Changes, change.Payload.ChangeID)}
		for _, module := range modules {
			if slices.Contains(change.Payload.Modules, module) {
				c.shared++
			}
		}
		merged := mergedAt(change)
		if !c.named && (c.shared == 0 || merged <= w.start || merged > w.end) {
			continue
		}
		c.speaks = w.names.in(change.Payload.Title+" "+change.Payload.Intent, modules)
		found = append(found, c)
	}
	slices.SortFunc(found, func(a, b candidate) int {
		return cmp.Or(trueFirst(a.named, b.named), trueFirst(a.speaks, b.speaks), cmp.Compare(b.shared, a.shared),
			cmp.Compare(b.Payload.Files, a.Payload.Files), strings.Compare(a.ID, b.ID))
	})
	var changes []thinker.Note[kind.Change]
	for _, c := range found[:min(maxChanges, len(found))] {
		changes = append(changes, c.Note)
	}
	return changes
}

func trueFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	default:
		return 1
	}
}

// decisionsFor returns the decisions in force at the end of the pair that state a decision and whose text or subject names
// a module of the item, the oldest first. Not in force: superseded, rejected, or dated later. A decision with an empty
// decision text states no goal, so it is not read.
func (w *intentions) decisionsFor(p kind.DriftItem) ([]thinker.Note[kind.ADR], error) {
	modules := modulesOf(p)
	var found []thinker.Note[kind.ADR]
	for _, n := range w.decisions {
		d := n.Payload
		if d.ADRStatus == "superseded" || d.ADRStatus == "rejected" || textutil.TrimSpace(d.Decision) == "" {
			continue
		}
		about := modelrun.Modules(n.Note)
		if !slices.ContainsFunc(modules, func(module string) bool { return slices.Contains(about, module) }) &&
			!w.names.in(strings.Join([]string{d.Title, d.Context, d.Decision, d.Consequences}, " "), modules) {
			continue
		}
		later, err := datedAfter(decidedAt(n), w.end)
		if err != nil {
			return nil, fmt.Errorf("the date of the decision %s: %w", d.ADRID, err)
		}
		if !later {
			found = append(found, n)
		}
	}
	slices.SortFunc(found, func(a, b thinker.Note[kind.ADR]) int {
		return cmp.Or(strings.Compare(decidedAt(a), decidedAt(b)), strings.Compare(a.ID, b.ID))
	})
	return found[:min(maxDecisions, len(found))], nil
}

func decidedAt(n thinker.Note[kind.ADR]) string {
	if date := n.Payload.Date; date != nil && *date != "" {
		return *date
	}
	return n.ValidFrom
}

// datedAfter reports whether a date is after the end. A date without a time counts for its whole day, so only the days are
// compared then. Without an end nothing is after it.
func datedAfter(date, end string) (bool, error) {
	if end == "" {
		return false, nil
	}
	if len(date) <= len("2006-01-02") || len(end) <= len("2006-01-02") {
		return day(date) > day(end), nil
	}
	at, err := isotime.Parse(date)
	if err != nil {
		return false, err
	}
	last, err := isotime.Parse(end)
	return at.After(last), err
}

// moduleNames finds module names in texts. It keeps the pattern of every module it was asked for.
type moduleNames map[string]*regexp.Regexp

// in reports whether the text names one of the modules as a whole word, in any case. A hyphen is part of a word:
// client-orders does not name orders.
func (m moduleNames) in(text string, modules []string) bool {
	return slices.ContainsFunc(modules, func(module string) bool {
		pattern := m[module]
		if pattern == nil {
			pattern = regexp.MustCompile("(?i)" + regexp.QuoteMeta(module))
			m[module] = pattern
		}
		for from := 0; from <= len(text); {
			at := pattern.FindStringIndex(text[from:])
			if at == nil {
				return false
			}
			start, end := from+at[0], from+at[1]
			before, _ := utf8.DecodeLastRuneInString(text[:start])
			after, size := utf8.DecodeRuneInString(text[end:])
			if (start == 0 || !inWord(before)) && (size == 0 || !inWord(after)) {
				return true
			}
			_, step := utf8.DecodeRuneInString(text[start:])
			from = start + max(1, step)
		}
		return false
	})
}

func inWord(r rune) bool { return r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

// seriesPoint is the value of a metric at one snapshot, null when it has none there.
type seriesPoint struct {
	Label string   `json:"label"`
	Date  string   `json:"date"`
	Value *float64 `json:"value"`
}

// metricSeries returns, for every item about a metric, its values at the snapshots from the first to the second one of the
// pair, also the light ones in between: they show when the metric moved.
func metricSeries(ctx context.Context, rc *thinker.Run, items []thinker.Note[kind.DriftItem]) (map[string][]seriesPoint, error) {
	type measure struct {
		metric string
		about  note.Subject
	}
	measures := make(map[string]measure) // id of the item -> what it is about
	var about []note.Subject
	for _, item := range items {
		if metric := item.Payload.Measures.Metric; item.Payload.Type == kind.DriftMetricDelta && metric != "" {
			subject := item.Subjects[0]
			measures[item.ID] = measure{metric, subject}
			if !slices.Contains(about, subject) {
				about = append(about, subject)
			}
		}
	}
	if len(measures) == 0 {
		return nil, nil
	}
	snapshots, err := snapshotsOfPair(rc)
	if err != nil {
		return nil, err
	}
	keys := make([]string, len(snapshots))
	for i, snapshot := range snapshots {
		keys[i] = snapshot.Key
	}
	type place struct {
		measure
		frame string
	}
	values := make(map[place]*float64)
	for _, subject := range about {
		notes, err := rc.Board.Notes(ctx, board.Query{Kind: "metric.value", Frames: keys, Subject: &subject})
		if err != nil {
			return nil, err
		}
		metrics, err := thinker.AllAs[kind.MetricValue](notes)
		if err != nil {
			return nil, err
		}
		for _, n := range metrics {
			if isDefined(n) {
				values[place{measure{n.Payload.Metric, subject}, n.Frame}] = n.Payload.Value
			}
		}
	}
	series := make(map[string][]seriesPoint, len(measures))
	for id, m := range measures {
		points := make([]seriesPoint, len(snapshots))
		for i, snapshot := range snapshots {
			points[i] = seriesPoint{snapshot.Label, snapshot.Date, values[place{m, snapshot.Key}]}
		}
		series[id] = points
	}
	return series, nil
}

// snapshotsOfPair returns the snapshots from the first to the second one of the pair. The label counts too, because two
// snapshots can be the same commit.
func snapshotsOfPair(rc *thinker.Run) ([]note.Frame, error) {
	snapshots := rc.Snapshots()
	index := func(commit, label string) int {
		return slices.IndexFunc(snapshots, func(f note.Frame) bool { return f.Commit == commit && f.Label == label })
	}
	start, end := index(rc.Frame.CommitFrom, rc.Frame.LabelFrom), index(rc.Frame.Commit, rc.Frame.LabelTo)
	if start < 0 || end < 0 {
		return nil, fmt.Errorf("the snapshots of %s are no snapshots of the round", rc.Frame.Label)
	}
	return snapshots[min(start, end+1) : end+1], nil
}
