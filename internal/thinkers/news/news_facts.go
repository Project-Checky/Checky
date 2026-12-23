package news

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

const (
	maxEntries  = 8  // entries per candidate, as the schema states
	factEntries = 4  // entries whose sentence is also a fact of the candidate
	maxSources  = 49 // the note names fewer than 50 sources
)

// The roles a candidate can be for.
const (
	roleCTO      = "cto"
	roleEngineer = "engineer"
)

var bothRoles = []string{roleCTO, roleEngineer}

// candidateOrder is the order of the candidates of one tier.
var candidateOrder = []string{
	kind.NewsRuleBreak, kind.NewsStructure, kind.NewsLargeChange, kind.NewsAIMarker, kind.NewsBugReports, kind.NewsReview, kind.NewsTeam,
	kind.NewsDecision, kind.NewsFindings, kind.NewsEndpoints, kind.NewsHotspotChange,
}

// newsFacts measures what happened between a comparison snapshot and the newest snapshot (docs/adr/0252). There is one
// note per key pair that ends at the newest snapshot. Rules count, compare and sort here: briefing.today reads this note,
// weighs it and writes the text.
//
// There are two clocks. Facts about the code (rule breaks, structure, findings, endpoints) compare the two commits. Events
// (issues, pull requests, merged changes) carry their own time, see events.
//
// A sentence names the two ends as a reader does: the day of the earlier commit ("26 Nov 2026") and "now". The labels of
// the repo file are internal names and stay in the fields that hold them.
//
// "Usual" is the same count before the window. A window of two days or less is compared with single days: the median per
// day of the 30 UTC days before it. A longer window is compared with the span of the same length directly before it.
// Without 14 days of history, or with less history than the window is long, there is no "usual" and nothing is unusual.
//
// Left out on purpose:
//   - The number of references between modules. It counts file pairs and jumps when a file is split.
//   - Counts of findings as a state or a trend. They are capped per detector. Only single findings that are new or gone are
//     named, and only for detectors below the cap at both snapshots.
//
// Landed and Files of the note are data for two charts. No sentence is built from them, and the briefing does not send
// them to its model.
type newsFacts struct{}

func (newsFacts) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "news.facts", Version: "1.6.0", Type: thinker.Deterministic, Level: 3, Stage: 5, Frame: note.PairFrame,
		Consumes: slices.Concat(thinker.Needs("change"), thinker.Optional(
			"github.issue", "github.pull_request", "change.ai_signal", "git.commit", "rule.check", "finding.candidate",
			"finding.ranked", "metric.value", "drift.item", "adr", "team.harmony")),
		Produces: []string{"news.facts"},
	}
}

func (newsFacts) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	if !isNews(rc) {
		return false, nil
	}
	lines, err := readLines(ctx, rc)
	if err != nil {
		return nil, err
	}
	ends := pairEnds(rc.Frame)
	// the caps the detectors ran with: the same findings under another cap can be at the cap or below it
	caps, err := rc.Board.FindingCaps(ctx, ends[:])
	if err != nil {
		return nil, err
	}
	seen := make([][]any, len(lines))
	for i, line := range lines {
		var ids []string
		for _, n := range line.metrics {
			ids = append(ids, n.ID)
		}
		slices.Sort(ids)
		seen[i] = []any{line.frame.Label, line.frame.Date, ids}
	}
	return map[string]any{"labels": []string{rc.Frame.LabelFrom, rc.Frame.LabelTo}, "caps": caps, "lines": seen}, nil
}

func (newsFacts) Run(ctx context.Context, rc *thinker.Run) error {
	if !isNews(rc) {
		return nil
	}
	f, err := readFacts(ctx, rc)
	if err != nil {
		return err
	}
	return f.write(ctx)
}

// pairEnds returns the keys of the two snapshots of a pair, the earlier one first.
func pairEnds(f note.Frame) [2]string {
	return [2]string{note.SnapshotKey(f.CommitFrom), note.SnapshotKey(f.Commit)}
}

// facts is one run: the inputs sorted once, then one method per part of the payload. Index 0 of a pair is the earlier
// snapshot, 1 the newest.
type facts struct {
	*events

	rc         *thinker.Run
	then       string // the earlier end as a sentence names it. The later end is "now"
	ends       [2]string
	metrics    [2]*stats.Metrics
	ranked     [2][]thinker.Note[kind.FindingRanked]
	candidates []thinker.Note[kind.FindingCandidate]
	drift      []thinker.Note[kind.DriftItem]

	opened      []item // pull requests by the time they were opened, the oldest first
	mergedPulls []item // by the time they were merged
	issues      []item
	pullOf      map[int]item   // by number
	changeOf    map[int]change // by the number of its pull request
	hot         map[string]int // hotspot file -> rank at the newest snapshot
	paths       *changes.Paths // nil until the files of a change are asked for

	ruleChecks     []string // ids of the rule checks that were compared
	known          []string
	grown          map[string]bool // modules the map of changes marks for the structure
	reviewsFetched bool
}

func readFacts(ctx context.Context, rc *thinker.Run) (*facts, error) {
	e, err := readEvents(ctx, rc)
	if err != nil {
		return nil, err
	}
	f := &facts{
		events: e, rc: rc, then: isotime.DayName(e.window.Start), ends: pairEnds(rc.Frame), pullOf: make(map[int]item),
		changeOf: make(map[int]change), grown: make(map[string]bool),
	}
	for i, frame := range f.ends {
		if f.metrics[i], err = stats.ReadMetrics(ctx, rc, frame); err != nil {
			return nil, err
		}
		if f.ranked[i], err = rc.InputsIn[kind.FindingRanked](ctx, "finding.ranked", frame); err != nil {
			return nil, err
		}
	}
	if f.candidates, err = rc.Inputs[kind.FindingCandidate](ctx, "finding.candidate"); err != nil {
		return nil, err
	}
	if f.drift, err = rc.InputsIn[kind.DriftItem](ctx, "drift.item", rc.Frame.Key); err != nil {
		return nil, err
	}
	issues, err := rc.Inputs[kind.GithubItem](ctx, "github.issue")
	if err != nil {
		return nil, err
	}
	created := func(n kind.GithubItem) string { return n.CreatedAt }
	f.issues = changes.UpTo(issues, created, e.window.End, nil)
	f.opened = changes.UpTo(e.pulls, created, e.window.End, nil)
	f.mergedPulls = changes.UpTo(e.pulls, func(n kind.GithubItem) string { return textOf(n.MergedAt) }, e.window.End, e.at)
	for _, n := range f.opened {
		f.pullOf[n.Payload.Number] = n
	}
	for _, n := range e.changes {
		if number := n.Payload.PRNumber; number != nil && *number != 0 {
			f.changeOf[*number] = n
		}
	}
	f.hot = hotspotRanks(f.ranked[1])
	return f, nil
}

func (f *facts) write(ctx context.Context) error {
	var figures []kind.NewsFigure
	var candidates []kind.NewsCandidate
	for _, part := range []func(context.Context) (kind.NewsFigure, []kind.NewsCandidate, error){
		f.rules, f.mergedChanges, f.bugReports, f.markers, f.reviews,
	} {
		figure, found, err := part(ctx)
		if err != nil {
			return err
		}
		figures, candidates = append(figures, figure), append(candidates, found...)
	}
	for _, part := range []func(context.Context) ([]kind.NewsCandidate, error){
		f.structure, f.largeChanges, f.team, f.decisions, f.findings, f.endpoints, f.hotspotChanges,
	} {
		found, err := part(ctx)
		if err != nil {
			return err
		}
		candidates = append(candidates, found...)
	}
	slices.SortStableFunc(candidates, func(a, b kind.NewsCandidate) int {
		return cmp.Or(cmp.Compare(a.Tier, b.Tier),
			cmp.Compare(slices.Index(candidateOrder, a.Type), slices.Index(candidateOrder, b.Type)))
	})
	breaks := figures[0].Value
	lines, err := f.lines(ctx)
	if err != nil {
		return err
	}
	if breaks == nil || *breaks == 0 { // the first card shows the modules in a cycle then (docs/adr/0346)
		if cycles := f.cycles(lines[lineCycles]); cycles != nil {
			figures[0] = *cycles
		}
	}
	chart, err := f.chartFiles(ctx)
	if err != nil {
		return err
	}
	payload := kind.NewsFacts{
		Compare: f.rc.Frame.LabelFrom, Window: f.newsWindow(), Figures: figures, Candidates: candidates, Lines: lines,
		Coverage: f.coverage(), Known: slices.Concat(f.standing(), f.known), Landed: f.landed(candidates), Files: chart,
	}
	broken := "no written rules"
	if breaks != nil {
		broken = count(*breaks, "new rule break")
	}
	summary := fmt.Sprintf("Facts between %s and %s: %s, %s, %s.", f.rc.Frame.LabelFrom, f.rc.Frame.LabelTo,
		count(len(f.merged), "merged change"), broken, count(len(candidates), "candidate"))
	sources, err := f.sources(candidates)
	if err != nil {
		return err
	}
	_, err = f.rc.Emit(f.rc.Draft("news.facts", summary, payload, aboutRepo(f.rc)), thinker.From(sources...))
	return err
}

func (f *facts) newsWindow() kind.NewsWindow {
	frame, w := f.rc.Frame, f.window
	return kind.NewsWindow{
		FromLabel: frame.LabelFrom, ToLabel: frame.LabelTo, FromDay: isotime.WeekdayName(w.Start), ToDay: isotime.WeekdayName(w.End),
		FromCommit: frame.CommitFrom, ToCommit: frame.Commit, FromDate: frame.DateFrom, ToDate: frame.Date,
		EventsFrom: isotime.Format(w.Start), EventsTo: isotime.Format(w.End), Days: textutil.Round(inDays(w.Length()), 1),
		Changes: len(f.merged),
	}
}

// sources are the rule checks, then the notes of the entries: the first entry of every candidate, then the second.
func (f *facts) sources(candidates []kind.NewsCandidate) ([]string, error) {
	named := slices.Clone(f.ruleChecks)
	for position := range maxEntries {
		for _, c := range candidates {
			if position < len(c.Entries) && c.Entries[position].Note != nil {
				named = append(named, *c.Entries[position].Note)
			}
		}
	}
	var sources []string
	for _, id := range named {
		if len(sources) < maxSources && !slices.Contains(sources, id) {
			sources = append(sources, id)
		}
	}
	if len(sources) > 0 {
		return sources, nil
	}
	return f.fallbackSource(f.rc)
}

// fallbackSource is what a note about a quiet span rests on: the last change, or the first one after it.
func (e *events) fallbackSource(rc *thinker.Run) ([]string, error) {
	if len(e.changes) > 0 {
		return []string{e.changes[len(e.changes)-1].ID}, nil
	}
	ids, err := rc.InputIDs("change")
	return ids[:min(1, len(ids))], err
}

// pathsOf returns the files of a change, from its commits.
func (f *facts) pathsOf(ctx context.Context, c kind.Change) ([]string, error) {
	if f.paths == nil {
		paths, err := changes.NewPaths(ctx, f.rc)
		if err != nil {
			return nil, err
		}
		f.paths = paths
	}
	return f.paths.Of(ctx, c)
}

// hotspotsOf returns the hotspot files a change touched, sorted.
func (f *facts) hotspotsOf(ctx context.Context, c kind.Change) ([]string, error) {
	paths, err := f.pathsOf(ctx, c)
	if err != nil {
		return nil, err
	}
	var hit []string
	for _, path := range paths {
		if _, hot := f.hot[path]; hot {
			hit = append(hit, path)
		}
	}
	return hit, nil
}

func (f *facts) changeEntry(c change, detail string) kind.NewsEntry {
	p := c.Payload
	entry := kind.NewsEntry{
		Ref: p.ChangeID, Note: &c.ID, Title: p.Title, Date: p.MergedAt, Labels: p.Labels, Modules: p.Modules, Files: &p.Files, Detail: detail,
	}
	if p.PRNumber != nil {
		if pull, found := f.pullOf[*p.PRNumber]; found {
			entry.URL = pull.Payload.URL
		}
	}
	return entry
}

func (f *facts) pullEntry(pull item, date, detail string) kind.NewsEntry {
	p := pull.Payload
	entry := kind.NewsEntry{
		Ref: fmt.Sprintf("pr:%d", p.Number), Note: &pull.ID, Title: p.Title, Date: date, Labels: p.Labels, URL: p.URL, Detail: detail,
	}
	if c, found := f.changeOf[p.Number]; found {
		entry.Modules, entry.Files = c.Payload.Modules, &c.Payload.Files
	}
	return entry
}

// newCandidate completes a candidate: the unit that agrees with its number, the modules of all its entries, and the
// first entries of them.
func newCandidate(c kind.NewsCandidate, shown int) kind.NewsCandidate {
	c.Direction = cmp.Or(c.Direction, kind.Neutral)
	c.Unit = agree(c.Unit, c.Value, c.Of)
	for _, entry := range c.Entries {
		c.Modules = append(c.Modules, entry.Modules...)
	}
	slices.Sort(c.Modules)
	c.Modules = slices.Compact(c.Modules)
	c.More = max(0, len(c.Entries)-shown)
	c.Entries = c.Entries[:min(shown, len(c.Entries))]
	return c
}

// details returns the sentences of the first entries.
func details(entries []kind.NewsEntry) []string {
	var sentences []string
	for _, entry := range entries[:min(factEntries, len(entries))] {
		sentences = append(sentences, entry.Detail)
	}
	return sentences
}
