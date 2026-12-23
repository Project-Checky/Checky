package news

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const largeEntries = 3 // the largest changes that are named

// structureNews is one drift item as an entry. The order puts the weightier types first.
type structureNews struct {
	order int
	item  thinker.Note[kind.DriftItem]
	entry kind.NewsEntry
}

// structureCounts are the things a title about the structure counts.
type structureCounts struct {
	usages, cycles, joined, merges      int
	usagesGone, cyclesGone, left, split int
}

// structure names new dependencies and cycles between modules, and what is gone. It never names the number of references.
//
// The map of changes marks where the structure got worse (grown): the modules that are new in a cycle and the module that
// uses another one newly. The other members of a cycle that grew were in it before.
func (f *facts) structure(context.Context) ([]kind.NewsCandidate, error) {
	var worse, better []structureNews
	var n structureCounts
	for _, item := range f.drift {
		p, m := item.Payload, item.Payload.Measures
		size := count(len(p.Modules), "module")
		news := func(order int, about, detail string) structureNews {
			return structureNews{order, item, kind.NewsEntry{
				Ref: "module:" + about, Note: &item.ID, Title: p.Title, Modules: p.Modules, Detail: detail,
			}}
		}
		switch {
		case p.Type == kind.DriftCycleMerged:
			n.merges++
			f.markGrown(m.Joined, p.Modules)
			worse = append(worse, news(0, p.Modules[0], fmt.Sprintf("%d dependency cycles merged into one of %s", len(m.ModulesBefore), size)))
		case p.Type == kind.DriftCycleAdded && len(m.Joined) == 0:
			n.cycles++
			f.markGrown(p.Modules, nil)
			worse = append(worse, news(1, p.Modules[0], fmt.Sprintf("New dependency cycle between %s: %s", size, listing(p.Modules, 3))))
		case p.Type == kind.DriftCycleAdded:
			n.joined += len(m.Joined)
			f.markGrown(m.Joined, nil)
			worse = append(worse, news(2, m.Joined[0], fmt.Sprintf("%s joined a dependency cycle that now has %s", listing(m.Joined, 3), size)))
		case p.Type == kind.DriftNewUsage:
			n.usages++
			f.grown[m.Src] = true
			worse = append(worse, news(3, m.Src, fmt.Sprintf("%s uses %s now; it did not on %s", m.Src, m.Dst, f.then)))
		case p.Type == kind.DriftCycleRemoved && len(m.Left) == 0:
			n.cyclesGone++
			better = append(better, news(0, p.Modules[0], fmt.Sprintf("The dependency cycle between %s is gone", listing(p.Modules, 3))))
		case p.Type == kind.DriftCycleRemoved:
			n.left += len(m.Left)
			better = append(better, news(1, m.Left[0], listing(m.Left, 3)+" left a dependency cycle"))
		case p.Type == kind.DriftCycleSplit:
			n.split++
			better = append(better, news(2, p.Modules[0], fmt.Sprintf("A dependency cycle of %s split into %d cycles", size, len(m.ModulesAfter))))
		case p.Type == kind.DriftEdgeRemoved:
			n.usagesGone++
			better = append(better, news(3, m.Src, fmt.Sprintf("%s no longer uses %s", m.Src, m.Dst)))
		}
	}
	return slices.Concat(
		f.structureCandidate(worse, 1, kind.Worse, []string{
			part(n.usages, "new dependency between modules", "new dependencies between modules"),
			part(n.cycles, "new dependency cycle", "new dependency cycles"),
			part(n.joined, "module joined a dependency cycle", "modules joined a dependency cycle"),
			part(n.merges, "merge of dependency cycles", "merges of dependency cycles"),
		}),
		f.structureCandidate(better, 4, kind.Better, []string{
			part(n.usagesGone, "dependency between modules is gone", "dependencies between modules are gone"),
			part(n.cyclesGone, "dependency cycle is gone", "dependency cycles are gone"),
			part(n.left, "module left a dependency cycle", "modules left a dependency cycle"),
			part(n.split, "dependency cycle split", "dependency cycles split"),
		}),
	), nil
}

// markGrown marks modules for the map of changes, or the others when there are none.
func (f *facts) markGrown(modules, others []string) {
	if len(modules) == 0 {
		modules = others
	}
	for _, module := range modules {
		f.grown[module] = true
	}
}

// part is a count for the title, "" for none.
func part(n int, singular, plural string) string {
	if n == 0 {
		return ""
	}
	return countOf(n, singular, plural)
}

// structureCandidate has no value: the title counts dependencies and modules, and one number for all of them would be a
// third.
func (f *facts) structureCandidate(found []structureNews, tier int, direction string, parts []string) []kind.NewsCandidate {
	if len(found) == 0 {
		return nil
	}
	slices.SortFunc(found, func(a, b structureNews) int {
		return cmp.Or(cmp.Compare(a.order, b.order), cmp.Compare(b.item.Payload.Magnitude, a.item.Payload.Magnitude),
			cmp.Compare(a.item.Payload.Title, b.item.Payload.Title), cmp.Compare(a.item.ID, b.item.ID))
	})
	entries := make([]kind.NewsEntry, len(found))
	for i, n := range found {
		entries[i] = n.entry
	}
	parts = slices.DeleteFunc(parts, func(text string) bool { return text == "" })
	return []kind.NewsCandidate{newCandidate(kind.NewsCandidate{
		Type: kind.NewsStructure, Tier: tier, Roles: bothRoles, Title: fmt.Sprintf("Since %s: %s", f.then, textutil.Listing(parts)),
		Unusual: tier == 1, Direction: direction, Facts: details(entries), Entries: entries,
	}, maxEntries)}
}

// largeChanges names the changes with far more files than usual. One change is the unit of the Engineer. The CTO meets a
// large change when it went in without an approval: the candidate "review" lists such merges, the largest first
// (docs/adr/0333).
//
// The size of a change counts paths without rename detection, so it can be above the number GitHub shows.
func (f *facts) largeChanges(ctx context.Context) ([]kind.NewsCandidate, error) {
	cut, ok := f.largeCut()
	if !ok {
		return nil, nil
	}
	large := slices.DeleteFunc(slices.Clone(f.merged), func(n change) bool { return n.Payload.Files < cut })
	if len(large) == 0 {
		return nil, nil
	}
	slices.SortFunc(large, func(a, b change) int {
		return cmp.Or(cmp.Compare(b.Payload.Files, a.Payload.Files), cmp.Compare(a.Payload.ChangeID, b.Payload.ChangeID))
	})
	candidate := kind.NewsCandidate{
		Type: kind.NewsLargeChange, Tier: 2, Roles: []string{roleEngineer}, Unusual: true, Value: new(float64(len(large))), Unit: "changes",
		Title: fmt.Sprintf("%s touched %s or more; %.0f of 100 changes of the last %.0f days touched fewer",
			count(len(large), "merged change"), count(cut, "file path"), math.Round(largePercentile*100), inDays(largeHistory)),
	}
	for i, n := range large {
		if i >= largeEntries { // counted, not named
			candidate.Entries = append(candidate.Entries, f.changeEntry(n, ""))
			continue
		}
		size, err := f.sizeOf(ctx, n.Payload)
		if err != nil {
			return nil, err
		}
		candidate.Entries = append(candidate.Entries, f.changeEntry(n, size))
		_, sha, _ := strings.Cut(n.Payload.ChangeID, ":")
		name := "Commit " + sha
		if number := n.Payload.PRNumber; number != nil && *number != 0 {
			name = fmt.Sprintf("Pull request #%d", *number)
		}
		candidate.Facts = append(candidate.Facts, name+" changed "+size)
	}
	candidate.Facts = append(candidate.Facts, "A renamed file counts as two file paths")
	return []kind.NewsCandidate{newCandidate(candidate, largeEntries)}, nil
}

func (f *facts) sizeOf(ctx context.Context, c kind.Change) (string, error) {
	text := fmt.Sprintf("%s in %s", count(c.Files, "file path"), count(len(c.Modules), "module"))
	if len(f.hot) == 0 {
		return text, nil
	}
	touched, err := f.hotspotsOf(ctx, c)
	return fmt.Sprintf("%s; touched %s of the %s", text, number(len(touched)), count(len(f.hot), "ranked hotspot file")), err
}

// decisions names the drafts nobody has confirmed, those with the highest confidence first, then the newest.
func (f *facts) decisions(ctx context.Context) ([]kind.NewsCandidate, error) {
	drafts, err := f.rc.Inputs[kind.ADR](ctx, "adr")
	if err != nil {
		return nil, err
	}
	drafts = slices.DeleteFunc(drafts, func(n thinker.Note[kind.ADR]) bool {
		return n.Payload.ADRStatus != kind.ADRProposed || n.Payload.Origin != kind.OriginDerived
	})
	if len(drafts) == 0 {
		return nil, nil
	}
	confidence := func(n thinker.Note[kind.ADR]) float64 {
		if n.Confidence == nil {
			return -1
		}
		return *n.Confidence
	}
	slices.SortStableFunc(drafts, func(a, b thinker.Note[kind.ADR]) int {
		return cmp.Or(cmp.Compare(confidence(b), confidence(a)), cmp.Compare(textOf(b.Payload.Date), textOf(a.Payload.Date)))
	})
	candidate := kind.NewsCandidate{
		Type: kind.NewsDecision, Tier: 4, Roles: bothRoles, Value: new(float64(len(drafts))), Unit: "drafts",
		Title: fmt.Sprintf("%s derived from the changes and %s not confirmed",
			countOf(len(drafts), "decision was", "decisions were"), isOrAre(len(drafts))),
	}
	for i, n := range drafts {
		date := textOf(n.Payload.Date)
		candidate.Entries = append(candidate.Entries,
			kind.NewsEntry{Ref: "adr:" + n.Payload.ADRID, Note: &n.ID, Title: n.Payload.Title, Date: date})
		if i >= factEntries {
			continue
		}
		of := ""
		if date != "" {
			of = " of " + textutil.Truncate(date, 10)
		}
		candidate.Facts = append(candidate.Facts, fmt.Sprintf("Draft%s: %s", of, n.Payload.Title))
	}
	return []kind.NewsCandidate{newCandidate(candidate, maxEntries)}, nil
}

// team says how the team reviews and talks, for the CTO, who asks what to raise with the team (docs/adr/0329).
//
// One entry per theme of team.harmony that carries a flag, in the words of that note: no sentence is written here. It is a
// standing item and no news: the themes compare calendar quarters, not the two ends of this window. It has no direction,
// since no signal behind it has an agreed good one, so it sets no mood.
//
// No entry names the note. That note changes with every merged pull request (it counts the running quarter too), and an
// entry that named it would make this note new each time, so briefing.today would ask its model again without anything to
// say.
func (f *facts) team(ctx context.Context) ([]kind.NewsCandidate, error) {
	notes, err := f.rc.Inputs[kind.TeamHarmony](ctx, "team.harmony")
	if err != nil || len(notes) == 0 {
		return nil, err
	}
	harmony := notes[0].Payload
	quarter := ""
	for _, signal := range harmony.Signals {
		quarter = cmp.Or(quarter, textOf(signal.Latest.Quarter))
	}
	candidate := kind.NewsCandidate{
		Type: kind.NewsTeam, Tier: 4, Roles: []string{roleCTO},
		Title: fmt.Sprintf("How the team worked together in %s: %s", quarter, harmony.Headline),
	}
	for _, theme := range harmony.Themes {
		if theme.Flag != kind.FlagLook && theme.Flag != kind.FlagGood {
			continue
		}
		candidate.Entries = append(candidate.Entries, kind.NewsEntry{
			Ref: "team:" + theme.ID, Title: theme.Label + ": " + theme.Reading, Detail: theme.Sentence, Flag: theme.Flag, Question: &theme.Question,
		})
		candidate.Facts = append(candidate.Facts, theme.Sentence)
	}
	if len(candidate.Entries) == 0 || quarter == "" {
		return nil, nil
	}
	return []kind.NewsCandidate{newCandidate(candidate, maxEntries)}, nil
}

// endpointTypes are the drift items about endpoints, in the order of the entries.
var endpointTypes = []string{kind.DriftAPIAdded, kind.DriftAPIRemoved, kind.DriftAPIChanged}

func (f *facts) endpoints(context.Context) ([]kind.NewsCandidate, error) {
	items := slices.DeleteFunc(slices.Clone(f.drift), func(n thinker.Note[kind.DriftItem]) bool {
		return !slices.Contains(endpointTypes, n.Payload.Type)
	})
	if len(items) == 0 {
		return nil, nil
	}
	slices.SortFunc(items, func(a, b thinker.Note[kind.DriftItem]) int {
		return cmp.Or(cmp.Compare(slices.Index(endpointTypes, a.Payload.Type), slices.Index(endpointTypes, b.Payload.Type)),
			cmp.Compare(a.Payload.Title, b.Payload.Title), cmp.Compare(a.ID, b.ID))
	})
	candidate := kind.NewsCandidate{
		Type: kind.NewsEndpoints, Tier: 3, Roles: []string{roleEngineer}, Unusual: true, Value: new(float64(len(items))), Unit: "endpoints",
	}
	perType := make(map[string]int)
	for i, n := range items {
		m := n.Payload.Measures
		perType[n.Payload.Type]++
		detail := ""
		if handler := textOf(m.Handler); handler != "" {
			detail = fmt.Sprintf("Handler %s in %s", handler, m.File)
		}
		candidate.Entries = append(candidate.Entries, kind.NewsEntry{
			Ref: fmt.Sprintf("endpoint:%s %s", m.Method, m.Path), Note: &n.ID, Title: n.Payload.Title, Modules: n.Payload.Modules, Detail: detail,
		})
		if i < factEntries {
			candidate.Facts = append(candidate.Facts, n.Payload.Title)
		}
	}
	candidate.Title = fmt.Sprintf("%s added, %s removed and %s moved since %s", count(perType[kind.DriftAPIAdded], "endpoint"),
		number(perType[kind.DriftAPIRemoved]), number(perType[kind.DriftAPIChanged]), f.then)
	return []kind.NewsCandidate{newCandidate(candidate, maxEntries)}, nil
}

// hotspotChanges names the merged changes that touched a hotspot file, those with the most such files first, then the
// newest.
func (f *facts) hotspotChanges(ctx context.Context) ([]kind.NewsCandidate, error) {
	if len(f.hot) == 0 {
		return nil, nil
	}
	type touching struct {
		change change
		paths  []string
	}
	var touched []touching
	perFile := make(map[string]int)
	for _, n := range slices.Backward(f.merged) {
		paths, err := f.hotspotsOf(ctx, n.Payload)
		if err != nil {
			return nil, err
		}
		if len(paths) > 0 {
			touched = append(touched, touching{n, paths})
		}
		for _, path := range paths {
			perFile[path]++
		}
	}
	if len(touched) == 0 {
		return nil, nil
	}
	slices.SortStableFunc(touched, func(a, b touching) int { return cmp.Compare(len(b.paths), len(a.paths)) })
	merged := len(f.merged)
	candidate := kind.NewsCandidate{
		Type: kind.NewsHotspotChange, Tier: 3, Roles: []string{roleEngineer}, Unusual: true, Value: new(float64(len(touched))), Of: &merged,
		Unit: "changes", Title: fmt.Sprintf("%s of %s touched a hotspot file", number(len(touched)), count(merged, "merged change")),
		// the ranking is cut per detector, so the number of its files is no state of the repository
		Facts: []string{"Hotspot files are the " +
			countOf(len(f.hot), "file of a ranked hotspot finding", "files of the ranked hotspot findings")},
	}
	for _, t := range touched {
		names := make([]string, len(t.paths))
		for i, path := range t.paths {
			names[i] = textutil.BaseName(path)
		}
		candidate.Entries = append(candidate.Entries,
			f.changeEntry(t.change, fmt.Sprintf("Touched %s: %s", count(len(names), "hotspot file"), listing(names, 3))))
	}
	top := slices.SortedFunc(maps.Keys(perFile), func(a, b string) int {
		return cmp.Or(cmp.Compare(perFile[b], perFile[a]), cmp.Compare(a, b))
	})
	for _, path := range top[:min(factEntries, len(top))] {
		candidate.Facts = append(candidate.Facts, fmt.Sprintf("%s touched %s", count(perFile[path], "change"), textutil.BaseName(path)))
	}
	return []kind.NewsCandidate{newCandidate(candidate, maxEntries)}, nil
}
