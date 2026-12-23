package facts

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

const (
	namedKinds    = 6 // more series than that are no longer told apart in a chart
	otherKind     = "other"
	minClosedBugs = 5 // a median of fewer closed bugs moves with one issue
	workBugRule   = "A merged change is a bug fix when it has the label bug or bugfix, or names an issue with the label bug."
)

// titlePrefix is one to four words of letters, maybe in back-ticks, then a colon and white space of any script. A ticket
// key such as "KAFKA-1234:" has digits and is no prefix, and a sentence with a colon later is too long.
var titlePrefix = regexp.MustCompile("^" + space + "*`?([A-Za-z][A-Za-z&/'-]*(?: [A-Za-z&/'-]+){0,3})`?:" + space)

const space = `[\s\v\x{1c}-\x{1f}\x{85}\p{Z}]`

// workFacts counts the work of the whole history per month (docs/adr/0337). The export holds a change only when another
// note points to it, so a view cannot count merges per month; this thinker sees every change and writes one note that
// the export carries whole.
//
// mix: what kind of work was merged per UTC month. When at least half of the merged changes have a title that starts
// with a prefix, a kind is such a prefix, in its most frequent spelling. Else, when at least half carry a label, the kind
// of a change is the one of its labels that most merged changes carry. Else there is no reading and every change is
// "other". The most frequent kinds are named, everything else is "other", which is always last.
//
// Bugs are not measured without a bug label on any change and without any issue note.
//
// ai: the merged changes with a visible AI marker. A change counts once, under the tool of its first marker; a marker
// without a merged change is not counted.
//
// bugs: the issues with the label "bug" that were opened and closed, the ones open at the end of the month, and the
// median days to close.
//
// Privacy (docs/adr/0314): the note holds counts only, no name, login or key of a person.
type workFacts struct{}

func (workFacts) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "work.facts", Version: "1.0.0", Type: thinker.Deterministic, Level: 3, Stage: 5, Frame: note.RepoFrame,
		Consumes: slices.Concat(thinker.Needs("change"), thinker.Optional("change.ai_signal", "github.issue")),
		Produces: []string{"work.facts"},
	}
}

func (workFacts) Run(ctx context.Context, rc *thinker.Run) error {
	all, err := rc.Inputs[kind.Change](ctx, "change")
	if err != nil {
		return err
	}
	merged := changes.ByTime(all, mergedAt)
	if len(merged) == 0 {
		rc.Logf("no merged change on the board, no note")
		return nil
	}
	issues, err := rc.Inputs[kind.GithubItem](ctx, "github.issue")
	if err != nil {
		return err
	}
	signals, err := rc.Inputs[kind.AISignal](ctx, "change.ai_signal")
	if err != nil {
		return err
	}
	bugs := slices.DeleteFunc(slices.Clone(issues), func(n thinker.Note[kind.GithubItem]) bool { return !reportsBug(n.Payload) })
	last := merged[len(merged)-1]
	months := changes.Months(merged[0].Time, last.Time)
	payload := kind.WorkFacts{
		WindowFrom: isotime.Format(merged[0].Time), WindowTo: isotime.Format(last.Time), Months: months,
		Mix: workMix(merged, months, bugs, len(issues) > 0),
	}
	// few sources on purpose: a source is exported, and the counts rest on every change of the board
	sources := []string{last.ID}
	if len(signals) > 0 {
		var lastMarker string
		payload.AI, lastMarker = aiWork(merged, months, signals)
		if lastMarker != "" {
			sources = append(sources, lastMarker)
		}
	}
	if len(issues) > 0 {
		payload.Bugs = bugBacklog(bugs, months)
		sources = append(sources, newestIssue(bugs, issues))
	}
	summary := workSummary(payload, len(merged))
	draft := rc.Draft("work.facts", summary, payload, aboutRepo(rc))
	draft.ValidFrom = payload.WindowTo
	if _, err := rc.Emit(draft, thinker.From(sources...)); err != nil {
		return err
	}
	rc.Logf("%s", summary)
	return nil
}

// newestIssue returns the id of the issue that was opened last, a bug when there is one.
func newestIssue(bugs, issues []thinker.Note[kind.GithubItem]) string {
	if len(bugs) > 0 {
		issues = bugs
	}
	return slices.MaxFunc(issues, func(a, b thinker.Note[kind.GithubItem]) int {
		return cmp.Or(cmp.Compare(a.Payload.CreatedAt, b.Payload.CreatedAt), cmp.Compare(a.ID, b.ID))
	}).ID
}

func workSummary(p kind.WorkFacts, merged int) string {
	by := "nothing"
	if p.Mix.By != nil {
		by = strings.ReplaceAll(*p.Mix.By, "_", " ")
	}
	parts := []string{countThousands(merged, "merged change"), countThousands(len(p.Mix.Kinds)-1, "named kind") + " by " + by}
	if p.AI != nil {
		marked := 0
		for _, row := range p.AI.Rows {
			marked += row.Changes
		}
		parts = append(parts, countThousands(marked, "change")+" with an AI marker")
	}
	if p.Bugs != nil {
		parts = append(parts, fmt.Sprintf("%s of %s open", textutil.Thousands(p.Bugs.OpenNow), countThousands(p.Bugs.Total, "bug")))
	}
	return fmt.Sprintf("Work over %s: %s.", countThousands(len(p.Months), "month"), strings.Join(parts, ", "))
}

func countThousands(n int, noun string) string {
	return textutil.Thousands(n) + " " + textutil.Plural(n, noun, noun+"s")
}

type mergedChange = changes.Dated[kind.Change]

// workMix counts the merged changes per month and kind.
func workMix(merged []mergedChange, months []string, bugs []thinker.Note[kind.GithubItem], hasIssues bool) kind.WorkMix {
	reading := readKinds(merged)
	named := mostFrequent(reading.kinds)
	named = named[:min(namedKinds, len(named))]
	mix := kind.WorkMix{
		By: reading.by, Kinds: append(slices.Clone(named), otherKind), BugRule: workBugRule, BugsMeasured: hasIssues, Rule: reading.rule,
	}
	if reading.by != nil {
		mix.Rule += fmt.Sprintf(" The %d most frequent are named, the rest is other.", len(named))
	}
	bugIssues := make(map[int]bool, len(bugs))
	for _, bug := range bugs {
		bugIssues[bug.Payload.Number] = true
	}
	for _, n := range merged {
		mix.BugsMeasured = mix.BugsMeasured || hasBugLabel(n.Payload)
	}
	rows := make(map[string]*kind.MixMonth, len(months))
	mix.Rows = make([]kind.MixMonth, len(months))
	for i, month := range months {
		row := &mix.Rows[i]
		row.Month, row.Counts = month, make(map[string]int, len(mix.Kinds))
		for _, name := range mix.Kinds {
			row.Counts[name] = 0
		}
		if mix.BugsMeasured {
			row.BugFixes = new(0)
		}
		rows[month] = row
	}
	for i, n := range merged {
		row := rows[isotime.Month(n.Time)]
		row.Changes++
		if name := reading.kinds[i]; slices.Contains(named, name) {
			row.Counts[name]++
		} else {
			row.Counts[otherKind]++
		}
		isFix := hasBugLabel(n.Payload) ||
			slices.ContainsFunc(n.Payload.IssueNumbers, func(number int) bool { return bugIssues[number] })
		if mix.BugsMeasured && isFix {
			*row.BugFixes++
		}
	}
	return mix
}

// kindReading says how the kind of a change was read.
type kindReading struct {
	by    *string
	rule  string
	kinds []string // per merged change, "" for none
}

func readKinds(merged []mergedChange) kindReading {
	total := len(merged)
	prefixes := make([]string, total)
	withPrefix, labelled := 0, 0
	for i, n := range merged {
		if prefixes[i] = prefixOf(n.Payload.Title); prefixes[i] != "" {
			withPrefix++
		}
		if len(n.Payload.Labels) > 0 {
			labelled++
		}
	}
	switch {
	case 2*withPrefix >= total:
		kinds := oneSpelling(prefixes)
		return kindReading{by: new("title_prefix"), kinds: kinds, rule: fmt.Sprintf(
			"A kind is the words before the colon at the start of the title, such as %q; %s of %s merged changes have one.",
			mostFrequent(kinds)[0], textutil.Thousands(withPrefix), textutil.Thousands(total))}
	case 2*labelled >= total:
		return kindReading{by: new("label"), kinds: commonLabels(merged), rule: fmt.Sprintf(
			"A kind is the label of a change that most merged changes carry; %s of %s merged changes have a label.",
			textutil.Thousands(labelled), textutil.Thousands(total))}
	default:
		return kindReading{
			kinds: make([]string, total),
			rule:  "Fewer than half of the merged changes have a title prefix or a label, so no kind is read.",
		}
	}
}

// prefixOf returns the words before the colon at the start of a title, or "".
func prefixOf(title string) string {
	match := titlePrefix.FindStringSubmatch(title)
	if match == nil {
		return ""
	}
	return match[1]
}

// oneSpelling replaces prefixes that differ only in case by their most frequent spelling.
func oneSpelling(prefixes []string) []string {
	spellings := make(map[string][]string)
	for _, prefix := range prefixes {
		if prefix != "" {
			key := textutil.Fold(prefix)
			spellings[key] = append(spellings[key], prefix)
		}
	}
	shown := make(map[string]string, len(spellings))
	for key, found := range spellings {
		shown[key] = mostFrequent(found)[0]
	}
	kinds := make([]string, len(prefixes))
	for i, prefix := range prefixes {
		kinds[i] = shown[textutil.Fold(prefix)]
	}
	return kinds
}

// commonLabels returns for each change the one of its labels that most changes carry.
func commonLabels(merged []mergedChange) []string {
	carried := make(map[string]int)
	for _, n := range merged {
		for _, label := range slices.Compact(slices.Sorted(slices.Values(n.Payload.Labels))) {
			carried[label]++
		}
	}
	kinds := make([]string, len(merged))
	for i, n := range merged {
		if labels := n.Payload.Labels; len(labels) > 0 {
			kinds[i] = slices.MinFunc(labels, byFrequency(carried))
		}
	}
	return kinds
}

// mostFrequent returns the names that occur, the most frequent first, by name at the same number. "" is no name.
func mostFrequent(names []string) []string {
	counts := make(map[string]int)
	for _, name := range names {
		if name != "" {
			counts[name]++
		}
	}
	return slices.SortedFunc(maps.Keys(counts), byFrequency(counts))
}

func byFrequency(counts map[string]int) func(a, b string) int {
	return func(a, b string) int { return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(a, b)) }
}

// aiWork counts the changes with a marker, and returns the id of the marker of the newest of them.
func aiWork(merged []mergedChange, months []string, signals []thinker.Note[kind.AISignal]) (work *kind.AIWork, lastMarker string) {
	first := firstMarkers(merged, signals)
	tools := make([]string, 0, len(first))
	for _, marker := range first {
		tools = append(tools, marker.Payload.Tool)
	}
	work = &kind.AIWork{Tools: mostFrequent(tools), Rows: make([]kind.AIMonth, len(months))}
	rows := make(map[string]*kind.AIMonth, len(months))
	for i, month := range months {
		row := &work.Rows[i]
		row.Month, row.ByTool = month, make(map[string]int, len(work.Tools))
		for _, tool := range work.Tools {
			row.ByTool[tool] = 0
		}
		rows[month] = row
	}
	for i, n := range merged {
		row := rows[isotime.Month(n.Time)]
		row.Of++
		marker, marked := first[i]
		if !marked {
			continue
		}
		if work.First == nil {
			work.First = new(isotime.Day(n.Time))
		}
		row.Changes++
		row.ByTool[marker.Payload.Tool]++
		lastMarker = marker.ID
	}
	return work, lastMarker
}

// firstMarkers returns the first marker of every marked change, by the index of the change.
func firstMarkers(merged []mergedChange, signals []thinker.Note[kind.AISignal]) map[int]thinker.Note[kind.AISignal] {
	changeOf := make(map[string]int) // change_ref -> index
	refer := func(ref string, index int) {
		if _, taken := changeOf[ref]; !taken {
			changeOf[ref] = index
		}
	}
	for i, n := range merged {
		refer(n.Payload.ChangeID, i)
		for _, sha := range n.Payload.Commits {
			refer(commitRef(sha), i)
		}
	}
	signals = slices.SortedFunc(slices.Values(signals), func(a, b thinker.Note[kind.AISignal]) int {
		return cmp.Or(
			cmp.Compare(cmp.Or(a.Payload.Date, "9999"), cmp.Or(b.Payload.Date, "9999")),
			cmp.Compare(a.Payload.Tool, b.Payload.Tool), cmp.Compare(a.ID, b.ID))
	})
	first := make(map[int]thinker.Note[kind.AISignal])
	for _, signal := range signals {
		index, known := changeOf[signal.Payload.ChangeRef]
		if _, marked := first[index]; known && !marked {
			first[index] = signal
		}
	}
	return first
}

// commitRef is how a marker names a commit.
func commitRef(sha string) string { return "commit:" + sha[:min(len(sha), 12)] }

func bugBacklog(bugs []thinker.Note[kind.GithubItem], months []string) *kind.BugBacklog {
	type span struct {
		opened, closed time.Time // closed is zero for an open bug
	}
	backlog := &kind.BugBacklog{Label: "bug", Total: len(bugs), Rows: make([]kind.BugMonth, len(months))}
	rows := make(map[string]*kind.BugMonth, len(months))
	for i, month := range months {
		backlog.Rows[i].Month = month
		rows[month] = &backlog.Rows[i]
	}
	var spans []span
	daysToClose := make(map[string][]float64)
	for _, n := range bugs {
		opened, openedErr := isotime.Parse(n.Payload.CreatedAt)
		var closed time.Time
		if at := n.Payload.ClosedAt; at != nil {
			closed, _ = isotime.Parse(*at) // zero when it cannot be read: closed at an unknown time, if the state says so
		}
		isClosed := !closed.IsZero() || strings.EqualFold(n.Payload.State, "closed")
		if !isClosed {
			backlog.OpenNow++
		}
		if openedErr != nil || (isClosed && closed.IsZero()) {
			continue
		}
		spans = append(spans, span{opened, closed})
		if row := rows[isotime.Month(opened)]; row != nil {
			row.Opened++
		}
		if month := isotime.Month(closed); rows[month] != nil {
			rows[month].Closed++
			daysToClose[month] = append(daysToClose[month], days(closed.Sub(opened)))
		}
	}
	for i := range backlog.Rows {
		row := &backlog.Rows[i]
		start, err := isotime.Parse(row.Month + "-01")
		if err != nil {
			continue // months are written by isotime
		}
		end := start.AddDate(0, 1, 0)
		row.OpenEnd = *countWhere(spans, func(s span) bool {
			return s.opened.Before(end) && (s.closed.IsZero() || !s.closed.Before(end))
		})
		if row.Closed >= minClosedBugs {
			median, ok := stats.Median(daysToClose[row.Month])
			row.MedianDaysToClose = rounded(median, ok, 1)
		}
	}
	return backlog
}
