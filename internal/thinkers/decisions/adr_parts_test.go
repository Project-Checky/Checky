package decisions

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/evidence"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

func pastChangeOf(t *testing.T, change kind.Change) pastChange {
	t.Helper()
	c, err := newPastChange(thinker.Note[kind.Change]{Note: &note.Note{ID: "n_" + change.ChangeID, ValidFrom: change.MergedAt}, Payload: change})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestBatchesKeepTheChangesOfOneModuleAndOfOneIssueTogether(t *testing.T) {
	t.Parallel()
	change := func(number int, date, module string, issues ...int) pastChange {
		return pastChangeOf(t, kind.Change{
			ChangeID: fmt.Sprintf("pr:%d", number), Title: "T", MergedAt: date + "T10:00:00Z", Modules: []string{module}, IssueNumbers: issues,
		})
	}
	modules := func(batch []pastChange) []string {
		var names []string
		for _, c := range batch {
			names = append(names, c.Payload.Modules[0])
		}
		return names
	}
	var old []pastChange
	for i := 1; i < 26; i++ {
		old = append(old, change(i, fmt.Sprintf("2023-02-%02d", i), []string{"atlas", "exam"}[i%2]))
	}
	cut := batches(append([]pastChange{change(40, "2025-05-01", "core")}, old...))
	// the oldest quarter first. Twelve and thirteen changes do not fit one batch, and no module is split to fill one
	want := [][]string{slices.Repeat([]string{"atlas"}, 12), slices.Repeat([]string{"exam"}, 13), {"core"}}
	if len(cut) != len(want) {
		t.Fatalf("got %d batches", len(cut))
	}
	for i, batch := range cut {
		if !slices.Equal(modules(batch), want[i]) {
			t.Errorf("batch %d: got %v", i, modules(batch))
		}
	}
	// what is left after the first batch of a quarter is cut the same way by a later run
	for i, batch := range batches(slices.Concat(cut[1], cut[2])) {
		if !slices.EqualFunc(batch, cut[i+1], func(a, b pastChange) bool { return a.ID == b.ID }) {
			t.Errorf("batch %d is cut in another way later", i+1)
		}
	}

	// a module with twenty changes or more fills batches of its own, and what is left shares one with the next
	many := slices.Clone(old[:2])
	for i := 100; i < 125; i++ {
		many = append(many, change(i, fmt.Sprintf("2023-03-%02d", i%28+1), "atlas"))
	}
	if got := batches(many); len(got) != 2 || len(got[0]) != 20 || len(got[1]) != 7 {
		t.Errorf("got %d batches", len(got))
	}
	// changes that link the same issue stand together, also across modules and through a chain of issues
	linked := batches([]pastChange{
		change(1, "2023-02-01", "atlas", 7), change(2, "2023-02-02", "exam", 7, 8), change(3, "2023-02-03", "core"), change(4, "2023-02-04", "quiz", 8),
	})
	if len(linked) != 1 || !slices.Equal(modules(linked[0]), []string{"atlas", "exam", "quiz", "core"}) {
		t.Errorf("got %d batches, %v", len(linked), modules(linked[0]))
	}
	if got := batches(nil); got != nil {
		t.Errorf("got %v", got)
	}
}

func TestQuarterOf(t *testing.T) {
	t.Parallel()
	for date, want := range map[string]string{
		"2025-04-07T10:00:00Z": "2025-Q2", "2025-03-31T23:59:59-08:00": "2025-Q1", "2025-12-01": "2025-Q4", "": "", "soon": "", "2025-13-01": "",
	} {
		if got, err := quarterOf(date); got != want || (err != nil) != (want == "") {
			t.Errorf("%q: got %q, %v", date, got, err)
		}
	}
}

func TestTheTextOfAPullRequestIsCleanedBeforeItIsCut(t *testing.T) {
	t.Parallel()
	body := "### Checklist\r\n#### General\r\n" + strings.Repeat("- [x] I followed the guidelines of the project.\r\n", 100) +
		"<!-- say why -->\r\n### Motivation and Context\r\nDirect calls made releases slow.\r\n\r\n" +
		"### Steps for Testing\r\n1. Log in.\r\n#### Exam mode\r\n2. Start an exam.\r\n" +
		"### Latest state\r\nWe chose the event bus.\r\n### Screenshots\r\n![x](y.png)\r\n"
	// the board holds the first 4000 characters as "body" and what follows as "body_rest"
	got := readable(kind.GithubItem{Body: body[:4000], BodyRest: body[4000:]})
	if want := "### Motivation and Context\nDirect calls made releases slow.\n### Latest state\nWe chose the event bus."; got != want {
		t.Errorf("got %q", got)
	}
	if got := len(readable(kind.GithubItem{Body: strings.Repeat("word ", 2000)})); got != maxText {
		t.Errorf("got %d characters", got)
	}
}

func TestSignalsAreMeasuredFromTheStepAChangeWasMergedIn(t *testing.T) {
	t.Parallel()
	frame := note.Frame{
		Type: note.PairFrame, Key: "pair:a..b", Label: "t0..head", Commit: "b", Date: "2025-06-30T00:00:00Z", CommitFrom: "a", DateFrom: "2025-04-01T00:00:00Z",
	}
	usage := thinker.Note[kind.DriftItem]{Payload: kind.DriftItem{
		Type: kind.DriftNewUsage, Measures: kind.DriftMeasures{Src: "billing", Dst: "orders"},
		Locations: []kind.Location{{Path: "src/billing/Invoice.java", Start: 3, End: 3}},
	}}
	var commits []thinker.Note[commitPaths]
	for sha, path := range map[string]string{"c1": "src/billing/Invoice.java", "c2": "pom.xml", "c3": "docs/readme.md"} {
		commits = append(commits, thinker.Note[commitPaths]{Payload: mustDecode[commitPaths](t, fmt.Sprintf(`{"sha":%q,"files":[{"path":%q}]}`, sha, path))})
	}
	s := newSignals([]note.Frame{frame}, map[string][]thinker.Note[kind.DriftItem]{"pair:a..b": {usage}}, commits)
	const inside, before = "2025-05-01T10:00:00Z", "2024-01-01T10:00:00Z"
	for _, tt := range []struct {
		name, commit, date string
		modules            []string
		moved              *bool
		build              bool
	}{
		{"the file with the new import", "c1", inside, nil, new(true), false},
		{"both ends of the new edge", "c3", inside, []string{"billing", "orders"}, new(true), false},
		{"one end and a build file", "c2", inside, []string{"billing"}, new(false), true},
		{"no step: nothing to compare", "c1", before, nil, nil, false},
	} {
		got := s.of(pastChangeOf(t, kind.Change{ChangeID: "pr:1", Commits: []string{tt.commit}, MergedAt: tt.date, Modules: tt.modules}))
		if (got.MovedGraph == nil) != (tt.moved == nil) || (tt.moved != nil && *got.MovedGraph != *tt.moved) || got.BuildFiles != tt.build {
			t.Errorf("%s: got %+v", tt.name, got)
		}
	}
}

func TestBuildFiles(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{
		"pom.xml": true, "a/build.gradle.kts": true, "web/tsconfig.app.json": true, "vite.config.mts": true, "Dockerfile.dev": true, "docker-compose.ci.yaml": true,
		"requirements-dev.txt": true, "go.mod": true, "src/pom.xml.java": false, "mypom.xml": false, "docs/Makefile.md": false,
	} {
		if got := buildFile.MatchString(path); got != want {
			t.Errorf("%s: got %v", path, got)
		}
	}
}

func TestOnlyForADecisionTheTextOfAPullRequestVouchesForAName(t *testing.T) {
	t.Parallel()
	pack := []*note.Note{
		{Kind: "github.pull_request", Summary: "Pull request #30.", Payload: []byte(`{"body":"The OrderEventBus replaces direct calls.","number":30,"title":"Migrate"}`)},
		{Kind: "git.commit", Summary: "Commit abc.", Payload: []byte(`{"body":"Adds the LegacyBridge.","sha":"` + strings.Repeat("a", 40) + `","subject":"Migrate"}`)},
	}
	strict, decision := evidence.NewPack(pack), evidence.NewDecisionPack(pack)
	if strict.CheckCodeAndNames("The OrderEventBus is used.") == "" || decision.CheckCodeAndNames("The OrderEventBus is used.") != "" {
		t.Error("the text of the pull request vouches for the wrong text")
	}
	if decision.CheckCodeAndNames("The LegacyBridge is used.") == "" { // the body of a commit vouches for nothing
		t.Error("the body of a commit vouches for a name")
	}
}
