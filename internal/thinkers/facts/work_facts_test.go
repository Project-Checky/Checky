package facts

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func TestTitlePrefix(t *testing.T) {
	t.Parallel()
	for title, want := range map[string]string{
		"`Programming exercises`: Fix the editor":      "Programming exercises",
		"Development: Update dependencies":             "Development",
		"KAFKA-1234: Fix the log cleaner":              "",
		"This one fixes the crash in the editor: done": "",
		"feat(dashboard): add a page":                  "",
		"Fix the crash":                                "",
		"\u00a0Docs:\u2003wide blanks":                 "Docs",
	} {
		if got := prefixOf(title); got != want {
			t.Errorf("%q: got %q, want %q", title, got, want)
		}
	}
}

func workChange(number int, merged, title string, change kind.Change) note.Draft {
	change.Title, change.Files, change.Modules = cmp.Or(title, "Change"), 1, []string{"orders"}
	return moduleChange(number, merged, change)
}

func bug(number int, created, closed string, labels ...string) note.Draft {
	if labels == nil {
		labels = []string{"bug"}
	}
	issue := kind.GithubItem{Number: number, CreatedAt: created, State: "open", Labels: labels}
	if closed != "" {
		issue.State, issue.ClosedAt = "closed", &closed
	}
	return issueNote(issue)
}

func marker(ref, tool, date string) note.Draft {
	return note.Draft{
		Kind: "change.ai_signal", Summary: "Marker on " + ref, Subjects: aboutShop(), ValidFrom: date,
		Payload: kind.AISignal{ChangeRef: ref, Tool: tool, Source: "commit_trailer", Marker: tool, Date: date},
	}
}

func workOf(t *testing.T, drafts ...note.Draft) kind.WorkFacts {
	t.Helper()
	bench := newBench(t)
	bench.Give("repo", drafts...)
	runAll(t, bench, workFacts{})
	return only[kind.WorkFacts](t, bench, "work.facts").Payload
}

func TestWorkByTitlePrefix(t *testing.T) {
	t.Parallel()
	// Development 8 times, Exam mode 7 times, ... Plagiarism once: eight prefixes, six are named
	names := []string{"Development", "Exam mode", "Quiz", "Iris", "Lectures", "Assessment", "Tutorial", "Plagiarism"}
	var drafts []note.Draft
	number := 100
	for rank, name := range names {
		for range len(names) - rank {
			drafts = append(drafts, workChange(number, "2023-01-15T10:00:00Z", fmt.Sprintf("%#q: Change %d", name, number), kind.Change{}))
			number++
		}
	}
	drafts = append(drafts,
		workChange(900, "2023-03-02T10:00:00Z", "development: lower case counts with Development", kind.Change{}),
		workChange(901, "2023-03-03T10:00:00Z", "No prefix here", kind.Change{}))
	got := workOf(t, drafts...)
	kinds := []string{"Development", "Exam mode", "Quiz", "Iris", "Lectures", "Assessment", "other"}
	counts := func(numbers ...int) map[string]int {
		out := make(map[string]int)
		for i, name := range kinds {
			out[name] = numbers[i]
		}
		return out
	}
	want := kind.WorkFacts{
		WindowFrom: "2023-01-15T10:00:00Z", WindowTo: "2023-03-03T10:00:00Z", Months: []string{"2023-01", "2023-02", "2023-03"},
		Mix: kind.WorkMix{
			By: new("title_prefix"), Kinds: kinds, BugRule: workBugRule,
			Rule: "A kind is the words before the colon at the start of the title, such as \"Development\"; 37 of 38 merged changes have " +
				"one. The 6 most frequent are named, the rest is other.",
			// no bug label and no issue: bugs are not measured
			Rows: []kind.MixMonth{
				{Month: "2023-01", Changes: 36, Counts: counts(8, 7, 6, 5, 4, 3, 3)},
				{Month: "2023-02", Counts: counts(0, 0, 0, 0, 0, 0, 0)},
				{Month: "2023-03", Changes: 2, Counts: counts(1, 0, 0, 0, 0, 0, 1)},
			},
		},
	}
	if diff := gocmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}
}

func TestWorkKinds(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		changes []note.Draft
		by      string
		kinds   []string
		counts  []map[string]int
		rule    string
	}{
		{
			name: "the rule names the most frequent prefix",
			changes: []note.Draft{
				workChange(1, "2024-05-01T10:00:00Z", "MINOR: one", kind.Change{}),
				workChange(2, "2024-05-02T10:00:00Z", "MINOR: two", kind.Change{}),
				workChange(3, "2024-05-03T10:00:00Z", "Docs: three", kind.Change{}),
			},
			by: "title_prefix", kinds: []string{"MINOR", "Docs", "other"}, rule: `such as "MINOR"`,
			counts: []map[string]int{{"MINOR": 2, "Docs": 1, "other": 0}},
		},
		{
			name: "server is carried by two changes, so the first one counts as server",
			changes: []note.Draft{
				workChange(1, "2024-05-01T10:00:00Z", "", kind.Change{Labels: []string{"client", "server"}}),
				workChange(2, "2024-05-02T10:00:00Z", "", kind.Change{Labels: []string{"server"}}),
				workChange(3, "2024-05-03T10:00:00Z", "", kind.Change{}),
			},
			by: "label", kinds: []string{"server", "other"}, rule: "2 of 3 merged changes have a label",
			counts: []map[string]int{{"server": 2, "other": 1}},
		},
		{
			name: "no reading",
			changes: []note.Draft{
				workChange(1, "2024-05-01T10:00:00Z", "", kind.Change{}), workChange(2, "2024-06-01T10:00:00Z", "", kind.Change{}),
			},
			kinds: []string{"other"}, rule: "so no kind is read.", counts: []map[string]int{{"other": 1}, {"other": 1}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mix := workOf(t, tt.changes...).Mix
			by := ""
			if mix.By != nil {
				by = *mix.By
			}
			if by != tt.by || !slices.Equal(mix.Kinds, tt.kinds) || !strings.Contains(mix.Rule, tt.rule) {
				t.Errorf("got %q, %v and %q", by, mix.Kinds, mix.Rule)
			}
			var counts []map[string]int
			for _, row := range mix.Rows {
				counts = append(counts, row.Counts)
			}
			if diff := gocmp.Diff(tt.counts, counts); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestWorkBugFixes(t *testing.T) {
	t.Parallel()
	mix := workOf(t,
		workChange(1, "2024-05-01T10:00:00Z", "Fix: one", kind.Change{Labels: []string{"BugFix"}}),
		workChange(2, "2024-05-02T10:00:00Z", "Fix: two", kind.Change{IssueNumbers: []int{50}}),
		workChange(3, "2024-05-03T10:00:00Z", "Feature: three", kind.Change{IssueNumbers: []int{51}}),
		workChange(4, "2024-05-04T10:00:00Z", "Feature: four", kind.Change{}),
		bug(50, "2024-04-01T10:00:00Z", "2024-05-02T10:00:00Z"),
		bug(51, "2024-04-01T10:00:00Z", "", "feature"),
	).Mix
	if fixes := mix.Rows[0].BugFixes; !mix.BugsMeasured || fixes == nil || *fixes != 2 {
		t.Errorf("got measured %v and %v bug fixes, want 2", mix.BugsMeasured, fixes)
	}
}

func TestWorkCountsAChangeOnceUnderItsFirstMarker(t *testing.T) {
	t.Parallel()
	sha := strings.Repeat("ab", 20)
	got := workOf(t,
		workChange(1, "2026-01-10T10:00:00Z", "", kind.Change{Commits: []string{sha}}),
		workChange(2, "2026-01-11T10:00:00Z", "", kind.Change{}),
		workChange(3, "2026-03-01T10:00:00Z", "", kind.Change{}),
		marker("commit:"+sha[:12], "copilot", "2026-01-09T10:00:00Z"),
		marker("pr:1", "claude", "2026-01-10T10:00:00Z"),
		marker("pr:3", "claude", "2026-03-01T10:00:00Z"),
		marker("pr:99", "claude", "2026-03-01T10:00:00Z"), // no merged change: not counted
	).AI
	want := &kind.AIWork{
		Tools: []string{"claude", "copilot"}, First: new("2026-01-10"), // one change each: by name
		Rows: []kind.AIMonth{
			{Month: "2026-01", Changes: 1, Of: 2, ByTool: map[string]int{"claude": 0, "copilot": 1}},
			{Month: "2026-02", ByTool: map[string]int{"claude": 0, "copilot": 0}},
			{Month: "2026-03", Changes: 1, Of: 1, ByTool: map[string]int{"claude": 1, "copilot": 0}},
		},
	}
	if diff := gocmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}
}

func TestBugBacklog(t *testing.T) {
	t.Parallel()
	drafts := []note.Draft{
		workChange(1, "2024-01-01T10:00:00Z", "", kind.Change{}), workChange(2, "2024-03-31T10:00:00Z", "", kind.Change{}),
		bug(20, "2024-02-01T00:00:00Z", "2024-03-01T00:00:00Z"), bug(21, "2024-02-02T00:00:00Z", ""),
		bug(22, "2024-02-03T00:00:00Z", "", "feature"),
	}
	for i := range 5 { // closed after 36 to 40 days
		drafts = append(drafts, bug(10+i, "2024-01-05T00:00:00Z", fmt.Sprintf("2024-02-%dT00:00:00Z", 10+i)))
	}
	got := workOf(t, drafts...)
	want := &kind.BugBacklog{
		Label: "bug", Total: 7, OpenNow: 1,
		Rows: []kind.BugMonth{
			{Month: "2024-01", Opened: 5, OpenEnd: 5},
			{Month: "2024-02", Opened: 2, Closed: 5, OpenEnd: 2, MedianDaysToClose: new(38.0)},
			{Month: "2024-03", Closed: 1, OpenEnd: 1},
		},
	}
	if diff := gocmp.Diff(want, got.Bugs); diff != "" || !got.Mix.BugsMeasured {
		t.Errorf("bugs measured: %v\n%s", got.Mix.BugsMeasured, diff)
	}
}

func TestWorkWithoutAMergedChange(t *testing.T) {
	t.Parallel()
	bench := newBench(t)
	bench.Give("repo", bug(1, "2024-04-01T10:00:00Z", ""))
	runAll(t, bench, workFacts{})
	if notes := thinkertest.Notes[kind.WorkFacts](t, bench.Board, "work.facts"); len(notes) > 0 {
		t.Errorf("got %d notes, want none", len(notes))
	}
}

func TestWorkNamesNoPerson(t *testing.T) {
	t.Parallel()
	namesNobody(t, workOf(t,
		workChange(1, "2024-05-01T10:00:00Z", "Fix: one", kind.Change{}), bug(1, "2024-04-01T10:00:00Z", ""),
		marker("pr:1", "claude", "2024-05-01T10:00:00Z"),
	), "Ada", "ben")
}
