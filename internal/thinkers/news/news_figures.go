package news

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const aiMinAuthors = 3 // markers of one or two people are their habit, not a change in the team

// The states of a figure.
const (
	stateNone   = "none"
	stateSame   = "same"
	stateWatch  = "watch"
	stateBetter = "better"
)

// notMeasuredFigure is a figure without a value. hint says why.
func notMeasuredFigure(id, label, unit, hint string) kind.NewsFigure {
	return kind.NewsFigure{ID: id, Label: label, Unit: unit, State: stateNone, Hint: hint}
}

func usualState(usual *kind.Usual, unusual bool) string {
	switch {
	case usual == nil:
		return stateNone
	case unusual:
		return stateWatch
	default:
		return stateSame
	}
}

// ruleBreaks are entries with the number of rule breaks each stands for.
type ruleBreaks struct {
	entries []kind.NewsEntry
	total   int
}

func (b *ruleBreaks) add(entry kind.NewsEntry, breaks int) {
	b.entries, b.total = append(b.entries, entry), b.total+breaks
}

// rules compares every rule that was checked at both snapshots.
func (f *facts) rules(ctx context.Context) (kind.NewsFigure, []kind.NewsCandidate, error) {
	const id, label, unit = "rule_breaks", "New rule breaks", "rule breaks"
	var checks [2]map[string]thinker.Note[kind.RuleCheck]
	for i, frame := range f.ends {
		notes, err := f.rc.InputsIn[kind.RuleCheck](ctx, "rule.check", frame)
		if err != nil {
			return kind.NewsFigure{}, nil, err
		}
		checks[i] = make(map[string]thinker.Note[kind.RuleCheck], len(notes))
		for _, n := range notes {
			checks[i][n.Payload.RuleID] = n
		}
	}
	compared := slices.DeleteFunc(slices.Sorted(maps.Keys(checks[0])), func(rule string) bool {
		_, both := checks[1][rule]
		return !both
	})
	if len(compared) == 0 {
		return notMeasuredFigure(id, label, unit, "No written rules found"), nil, nil
	}
	pairs := f.brokenPairs()
	var added, gone ruleBreaks
	for _, rule := range compared {
		was, now := checks[0][rule], checks[1][rule]
		f.ruleChecks = append(f.ruleChecks, was.ID, now.ID)
		complete := was.Payload.FindingsWritten == was.Payload.ModulePairs && now.Payload.FindingsWritten == now.Payload.ModulePairs
		if !complete { // the cap cut the findings on one side: only the true numbers of the rule can be compared
			f.compareNumbers(rule, was, now, &added, &gone)
			continue
		}
		if err := f.comparePairs(rule, pairs[0][rule], pairs[1][rule], &added, &gone); err != nil {
			return kind.NewsFigure{}, nil, err
		}
	}
	checked := count(len(compared), "rule") + " checked"
	var candidates []kind.NewsCandidate
	if len(added.entries) > 0 {
		candidates = append(candidates, newCandidate(kind.NewsCandidate{
			Type: kind.NewsRuleBreak, Tier: 1, Roles: bothRoles, Unusual: true, Direction: kind.Worse, Unit: unit,
			Title: fmt.Sprintf("%s since %s", count(added.total, "new rule break"), f.then), Value: new(float64(added.total)),
			Facts: append(details(added.entries), checked), Entries: added.entries,
		}, maxEntries))
	}
	if len(gone.entries) > 0 {
		candidates = append(candidates, newCandidate(kind.NewsCandidate{
			Type: kind.NewsRuleBreak, Tier: 2, Roles: bothRoles, Unusual: true, Direction: kind.Better, Unit: unit,
			Title: fmt.Sprintf("%s of %s %s gone", count(gone.total, "rule break"), f.then, isOrAre(gone.total)),
			Value: new(float64(gone.total)), Facts: append(details(gone.entries), checked), Entries: gone.entries,
		}, maxEntries))
	}
	figure := kind.NewsFigure{ID: id, Label: label, Value: new(float64(added.total)), State: stateSame, Hint: checked}
	figure.Unit = agree(unit, figure.Value, nil)
	switch {
	case added.total > 0:
		figure.State = stateWatch
	case len(gone.entries) > 0:
		figure.State = stateBetter
	}
	return figure, candidates, nil
}

func isOrAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

const ruleKeyPrefix = "rule_violation:"

// brokenPairs returns the findings about broken rules at each of the two snapshots: rule -> "source|target" -> finding.
func (f *facts) brokenPairs() [2]map[string]map[string]thinker.Note[kind.FindingCandidate] {
	var pairs [2]map[string]map[string]thinker.Note[kind.FindingCandidate]
	for i := range pairs {
		pairs[i] = make(map[string]map[string]thinker.Note[kind.FindingCandidate])
	}
	for _, n := range f.candidates {
		side := slices.Index(f.ends[:], n.Frame)
		key, isRule := strings.CutPrefix(n.FindingKey, ruleKeyPrefix)
		if side < 0 || !isRule || n.Payload.Detector != kind.DetectorRuleViolation {
			continue
		}
		rule, pair, _ := strings.Cut(key, "|")
		if pairs[side][rule] == nil {
			pairs[side][rule] = make(map[string]thinker.Note[kind.FindingCandidate])
		}
		pairs[side][rule][pair] = n
	}
	return pairs
}

// comparePairs compares the module pairs that break a rule. Every pair is a finding at both snapshots.
func (f *facts) comparePairs(rule string, was, now map[string]thinker.Note[kind.FindingCandidate], added, gone *ruleBreaks) error {
	kept, imports := 0, 0
	for _, pair := range slices.Sorted(maps.Keys(now)) {
		edges, err := importsOf(now[pair])
		if err != nil {
			return err
		}
		if _, known := was[pair]; known {
			kept, imports = kept+1, imports+edges
			continue
		}
		added.add(brokenEntry(rule, pair, now[pair], edges), 1)
	}
	for _, pair := range slices.Sorted(maps.Keys(was)) {
		if _, still := now[pair]; still {
			continue
		}
		edges, err := importsOf(was[pair])
		if err != nil {
			return err
		}
		gone.add(brokenEntry(rule, pair, was[pair], edges), 1)
	}
	if kept > 0 {
		they := "they are"
		if imports == 1 {
			they = "it is"
		}
		f.known = append(f.known, fmt.Sprintf("%s the rule %s; %s not new", countOf(imports, "import breaks", "imports break"), rule, they))
	}
	return nil
}

func importsOf(finding thinker.Note[kind.FindingCandidate]) (int, error) {
	measures, err := kind.DecodeObject[struct {
		Edges int `json:"edges"`
	}](finding.Payload.Measures)
	return measures.Edges, err
}

func brokenEntry(rule, pair string, finding thinker.Note[kind.FindingCandidate], imports int) kind.NewsEntry {
	modules := strings.Split(pair, "|")
	detail := fmt.Sprintf("%s uses %s against the rule %s", modules[0], modules[len(modules)-1], rule)
	if imports > 0 {
		detail += " with " + count(imports, "import")
	}
	return kind.NewsEntry{Ref: "rule:" + rule, Note: &finding.ID, Title: finding.Payload.Title, Modules: modules, Detail: detail}
}

func (f *facts) compareNumbers(rule string, was, now thinker.Note[kind.RuleCheck], added, gone *ruleBreaks) {
	before, after := was.Payload.Violations, now.Payload.Violations
	moved := fmt.Sprintf("the rule %s: %s on %s, %s now", rule, number(before), f.then, number(after))
	entry := func(detail string) kind.NewsEntry {
		return kind.NewsEntry{Ref: "rule:" + rule, Note: &now.ID, Title: detail, Detail: detail}
	}
	switch {
	case after > before:
		added.add(entry(countOf(after-before, "more import breaks", "more imports break")+" "+moved), after-before)
	case after < before:
		gone.add(entry(countOf(before-after, "fewer import breaks", "fewer imports break")+" "+moved), before-after)
	}
	if after > 0 && before > 0 {
		f.known = append(f.known, fmt.Sprintf("%s the rule %s (%s on %s)",
			countOf(after, "import breaks", "imports break"), rule, number(before), f.then))
	}
}

// inCycles is how many modules of a snapshot sit in a dependency cycle.
type inCycles struct {
	inside, modules int
}

// cycleSide returns the modules in a cycle at one of the two snapshots, nil when they were not measured.
func (f *facts) cycleSide(side int) *inCycles {
	inside, modules := modulesInCycle(f.metrics[side].Repo["repo.cycle_count"]), f.metrics[side].Repo["repo.modules"].Payload.Value
	if inside == nil || modules == nil {
		return nil
	}
	return &inCycles{inside: *inside, modules: int(*modules)}
}

// modulesInCycle sums up the sizes of the module cycles, nil when the metric does not state them.
func modulesInCycle(cycles thinker.Note[kind.MetricValue]) *int {
	if cycles.Payload.Details.Sizes == nil {
		return nil
	}
	total := 0
	for _, size := range cycles.Payload.Details.Sizes {
		total += size
	}
	return &total
}

// cycles is the figure about the modules in a dependency cycle at the newer snapshot, against the earlier one. line holds
// the same count at the snapshots of the last days. It is nil when the newer snapshot has no count.
func (f *facts) cycles(line []kind.LinePoint) *kind.NewsFigure {
	now, was := f.cycleSide(1), f.cycleSide(0)
	if now == nil {
		return nil
	}
	figure := kind.NewsFigure{
		ID: "modules_in_cycle", Label: "Modules in a dependency cycle", Value: new(float64(now.inside)), Of: &now.modules,
		State: stateNone, Hint: "Not measured on " + f.then,
	}
	figure.Unit = agree("modules", figure.Value, figure.Of)
	if was != nil {
		figure.Hint = fmt.Sprintf("%s of %s on %s", number(was.inside), count(was.modules, "module"), f.then)
		switch {
		case now.inside > was.inside:
			figure.State = stateWatch
		case now.inside < was.inside:
			figure.State = stateBetter
		default:
			figure.State = stateSame
		}
	}
	for _, point := range line {
		// of two snapshots of one day the later one counts
		if last := len(figure.Series) - 1; last >= 0 && figure.Series[last].Date == point.Date {
			figure.Series[last].Value = point.Value
			continue
		}
		figure.Series = append(figure.Series, kind.DayValue{Date: point.Date, Value: point.Value})
	}
	return &figure
}

// mergedChanges counts the merged changes. Many of them are no warning by themselves, so the figure is never marked.
func (f *facts) mergedChanges(context.Context) (kind.NewsFigure, []kind.NewsCandidate, error) {
	times := timesOf(f.changes)
	usual, _ := usualCount(times, f.window, first(times))
	value := float64(len(f.merged))
	return kind.NewsFigure{
		ID: "merged_changes", Label: "Merged changes", Value: &value, Unit: agree("changes", &value, nil), Usual: usual,
		State: usualState(usual, false), Series: daySeries(times, f.window.End),
		Hint: fmt.Sprintf("%s merged since %s", count(value, "change"), f.then),
	}, nil, nil
}

// newestInWindow returns the events of the window, the newest first.
func newestInWindow(f *facts, all []item) []item {
	var inside []item
	for _, n := range slices.Backward(all) {
		if f.window.Holds(n.Time) {
			inside = append(inside, n)
		}
	}
	return inside
}

func (f *facts) bugReports(context.Context) (kind.NewsFigure, []kind.NewsCandidate, error) {
	const id, label, unit = "bug_reports", "New bug reports", "issues"
	if len(f.issues) == 0 {
		return notMeasuredFigure(id, label, unit, "No issues on GitHub"), nil, nil
	}
	isBug := func(name string) bool { return strings.EqualFold(name, "bug") }
	bugs := slices.DeleteFunc(slices.Clone(f.issues), func(n item) bool { return !slices.ContainsFunc(n.Payload.Labels, isBug) })
	times := timesOf(bugs)
	usual, unusual := usualCount(times, f.window, &f.issues[0].Time)
	inside := newestInWindow(f, bugs)
	value := float64(len(inside))
	opened := fmt.Sprintf("%s with the label bug opened since %s", count(value, "issue"), f.then)
	figure := kind.NewsFigure{
		ID: id, Label: label, Value: &value, Unit: agree(unit, &value, nil), Usual: usual, State: usualState(usual, unusual),
		Series: daySeries(times, f.window.End), Hint: opened,
	}
	if len(inside) == 0 {
		return figure, nil, nil
	}
	sentences := []string{opened}
	switch {
	case usual == nil:
	case strings.HasPrefix(usual.Basis, perDayBasisStart):
		sentences = append(sentences, fmt.Sprintf("%s a day is usual (%s)", count(usual.Value, "issue"), usual.Basis))
	default:
		sentences = append(sentences, fmt.Sprintf("%s in %s", count(usual.Value, "issue"), usual.Basis))
	}
	candidate := kind.NewsCandidate{
		Type: kind.NewsBugReports, Tier: 3, Roles: bothRoles, Title: fmt.Sprintf("%s since %s", count(value, "new bug report"), f.then),
		Unusual: unusual, Value: &value, Unit: unit, Usual: usual, Facts: sentences,
	}
	for _, n := range inside {
		candidate.Entries = append(candidate.Entries, kind.NewsEntry{
			Ref: fmt.Sprintf("issue:%d", n.Payload.Number), Note: &n.ID, Title: n.Payload.Title, Date: n.Payload.CreatedAt,
			Labels: n.Payload.Labels, URL: n.Payload.URL,
		})
	}
	return figure, []kind.NewsCandidate{newCandidate(candidate, maxEntries)}, nil
}

// markedPulls returns the tools whose marker a pull request carries, sorted, by its number.
func (f *facts) markedPulls(ctx context.Context) (map[int][]string, error) {
	signals, err := f.rc.Inputs[kind.AISignal](ctx, "change.ai_signal")
	if err != nil {
		return nil, err
	}
	tools := make(map[int][]string)
	for _, signal := range signals {
		reference, isPull := strings.CutPrefix(signal.Payload.ChangeRef, "pr:")
		number, err := strconv.Atoi(reference)
		if isPull && err == nil && !slices.Contains(tools[number], signal.Payload.Tool) {
			tools[number] = append(tools[number], signal.Payload.Tool)
		}
	}
	for _, found := range tools {
		slices.Sort(found)
	}
	return tools, nil
}

// markers counts the pull requests with an AI marker by the day they were opened: the date of a signal is the merge date
// for a merged one.
func (f *facts) markers(ctx context.Context) (kind.NewsFigure, []kind.NewsCandidate, error) {
	const id, label, unit = "ai_marker_prs", "Pull requests opened with an AI marker", "pull requests"
	if len(f.opened) == 0 {
		return notMeasuredFigure(id, label, unit, "No pull requests on GitHub"), nil, nil
	}
	tools, err := f.markedPulls(ctx)
	if err != nil {
		return kind.NewsFigure{}, nil, err
	}
	marked := slices.DeleteFunc(slices.Clone(f.opened), func(n item) bool { return tools[n.Payload.Number] == nil })
	opened, times := timesOf(f.opened), timesOf(marked)
	usual, unusual := usualShare(times, opened, f.window, &opened[0])
	inside := newestInWindow(f, marked)
	value, of := float64(len(inside)), f.window.Count(opened)
	authors := make(map[string]bool)
	for _, n := range inside {
		if n.Payload.Author != "" {
			authors[n.Payload.Author] = true
		}
	}
	unusual = unusual && len(authors) >= aiMinAuthors
	carry := "carry"
	if value == 1 || of == 1 {
		carry = "carries"
	}
	share := fmt.Sprintf("%s of %s opened since %s %s an AI marker", number(value), count(of, "pull request"), f.then, carry)
	figure := kind.NewsFigure{
		ID: id, Label: label, Value: &value, Of: &of, Unit: agree(unit, &value, &of), Usual: usual, State: usualState(usual, unusual),
		Series: daySeries(times, f.window.End), Hint: share,
	}
	if len(inside) == 0 {
		return figure, nil, nil
	}
	mergedIDs := make(map[string]bool, len(f.mergedPulls))
	for _, n := range f.mergedPulls {
		mergedIDs[n.ID] = true
	}
	candidate := kind.NewsCandidate{
		Type: kind.NewsAIMarker, Tier: 3, Roles: []string{roleCTO}, Unusual: unusual, Value: &value, Of: &of, Unit: unit, Usual: usual,
		Title: fmt.Sprintf("%s of %s opened with an AI marker", number(value), count(of, "pull request")),
	}
	merged := 0
	for _, n := range inside {
		if mergedIDs[n.ID] {
			merged++
		}
		candidate.Entries = append(candidate.Entries,
			f.pullEntry(n, n.Payload.CreatedAt, "AI marker: "+strings.Join(tools[n.Payload.Number], ", ")))
	}
	are := "are"
	if merged == 1 || value == 1 {
		are = "is"
	}
	candidate.Facts = []string{
		share,
		fmt.Sprintf("%s opened the marked %s", count(len(authors), "author"), agree("pull requests", &value, nil)),
		fmt.Sprintf("%s of the %s %s merged", number(merged), count(value, "marked pull request"), are),
	}
	if usual != nil {
		candidate.Facts = append(candidate.Facts, fmt.Sprintf("In %s, %s of %s carried a marker",
			usual.Basis, number(usual.Value), count(*usual.Of, "pull request")))
	}
	return figure, []kind.NewsCandidate{newCandidate(candidate, maxEntries)}, nil
}

// reviews counts the pull requests merged without an approval, among those whose reviews were fetched.
func (f *facts) reviews(context.Context) (kind.NewsFigure, []kind.NewsCandidate, error) {
	const id, label, unit = "unapproved_merges", "Merged without an approval", "pull requests"
	judged := slices.DeleteFunc(slices.Clone(f.mergedPulls), func(n item) bool { return n.Payload.Approved == nil })
	f.reviewsFetched = len(judged) > 0
	if len(judged) == 0 {
		return notMeasuredFigure(id, label, unit, "Reviews are not fetched"), nil, nil
	}
	without := slices.DeleteFunc(slices.Clone(judged), func(n item) bool { return *n.Payload.Approved })
	merged, times := timesOf(judged), timesOf(without)
	usual, unusual := usualShare(times, merged, f.window, &merged[0])
	files := func(pull item) int { return f.changeOf[pull.Payload.Number].Payload.Files }
	inside := newestInWindow(f, without)
	slices.SortFunc(inside, func(a, b item) int { // the largest change first
		return cmp.Or(cmp.Compare(files(b), files(a)), cmp.Compare(a.Payload.Number, b.Payload.Number))
	})
	value, of := float64(len(inside)), f.window.Count(merged)
	// the fetch reads approvals for the last weeks only: the sentence names the days that were judged
	since := f.window.Start
	if merged[0].After(since) {
		since = merged[0]
	}
	share := fmt.Sprintf("%s of %s merged since %s had no approval before the merge",
		number(value), count(of, "pull request"), isotime.DayName(since))
	figure := kind.NewsFigure{
		ID: id, Label: label, Value: &value, Of: &of, Unit: agree(unit, &value, &of), Usual: usual, State: usualState(usual, unusual),
		Series: daySeries(times, f.window.End), Hint: share,
	}
	if len(inside) == 0 {
		return figure, nil, nil
	}
	candidate := kind.NewsCandidate{
		Type: kind.NewsReview, Tier: 3, Roles: []string{roleCTO}, Unusual: unusual, Value: &value, Of: &of, Unit: unit, Usual: usual,
		Title: fmt.Sprintf("%s of %s merged without an approval", number(value), count(of, "pull request")), Facts: []string{share},
	}
	if usual != nil {
		candidate.Facts = append(candidate.Facts, fmt.Sprintf("In %s, %s of %s had none",
			usual.Basis, number(usual.Value), count(*usual.Of, "pull request")))
	}
	for _, n := range inside {
		detail := label
		if changed := files(n); changed > 0 {
			detail += fmt.Sprintf("; %s changed", count(changed, "file path"))
		}
		candidate.Entries = append(candidate.Entries, f.pullEntry(n, textOf(n.Payload.MergedAt), detail))
	}
	return figure, []kind.NewsCandidate{newCandidate(candidate, maxEntries)}, nil
}
