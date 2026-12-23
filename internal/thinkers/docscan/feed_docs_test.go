package docscan

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

const shopDecision = "docs/adr/0001-modules-talk-through-api.md"

func onlyDecision(t *testing.T, bench *thinkertest.Bench) thinker.Note[kind.ADR] {
	t.Helper()
	runOnce(t, bench, feedDocs{})
	notes := thinkertest.Notes[kind.ADR](t, bench.Board, "adr")
	if len(notes) != 1 {
		t.Fatalf("got %d decisions, want one", len(notes))
	}
	return notes[0]
}

func replaceInDecision(t *testing.T, repo *config.Repo, old, replacement string) {
	t.Helper()
	path := filepath.Join(repo.Path, shopDecision)
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), old) {
		t.Fatalf("no %q in the decision", old)
	}
	write(t, path, strings.Replace(string(text), old, replacement, 1))
}

func TestADocumentedDecision(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	adr := onlyDecision(t, bench)
	if adr.Level != 0 || adr.Status != note.Active || adr.ValidFrom != "2024-06-03T00:00:00Z" ||
		!hasSubjects(adr.Note, note.About("adr", "0001-modules-talk-through-api"), note.About("file", shopDecision)) {
		t.Errorf("got %+v", adr.Note)
	}
	p := adr.Payload
	if p.ADRID != "0001-modules-talk-through-api" || p.Origin != kind.OriginDocumented || p.ADRStatus != kind.ADRAccepted ||
		*p.Date != "2024-06-03" || *p.Path != shopDecision || p.Title != "Modules talk through their api package" {
		t.Errorf("got %+v", p)
	}
	if !strings.HasPrefix(p.Context, "The shop has several modules.") || !strings.Contains(p.Decision, "api, domain and dto") ||
		p.Consequences != "Services stay private to their module." {
		t.Errorf("got %+v", p)
	}
	head := git(t, bench.Repo, "rev-parse", "main")
	if l := adr.Locator; l.Commit != head || l.Path != shopDecision || l.Start != 1 || l.End <= 10 ||
		*l.URL != "https://github.com/example/shop/blob/"+head+"/"+shopDecision {
		t.Errorf("got %+v", l)
	}
}

func TestADecisionKeepsItsTime(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	const at = "2026-06-28T19:21:06Z"
	replaceInDecision(t, bench.Repo, "Date: 2024-06-03", "Date: "+at)
	commit(t, bench.Repo, "Set the decision time")
	if adr := onlyDecision(t, bench); *adr.Payload.Date != at || adr.ValidFrom != at {
		t.Errorf("got %+v", adr.Note)
	}
}

func TestARemovedDecisionIsReadFromTheLastSnapshotThatHoldsIt(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	git(t, bench.Repo, "rm", "-q", shopDecision)
	commit(t, bench.Repo, "Drop the decision record")
	adr := onlyDecision(t, bench)
	if adr.Payload.ADRStatus != kind.ADRSuperseded || *adr.Payload.RemovedAfter != "t0" || adr.Status != note.Superseded ||
		adr.Payload.Decision == "" || !strings.HasSuffix(adr.Summary, "removed from the repo between t0 and head.") {
		t.Errorf("got %+v", adr.Note)
	}
	for _, frame := range thinkertest.Frames(t, "shop") {
		if frame.Label == "t0" && adr.Locator.Commit != frame.Commit {
			t.Errorf("got the commit %s, want %s", adr.Locator.Commit, frame.Commit)
		}
	}
}

func TestAMovedOrRenamedDecisionIsNoRemovedDecision(t *testing.T) {
	t.Parallel()
	for name, path := range map[string]string{
		"moved":                        "docs/decisions/0001-modules-talk-through-api.md",
		"another number, another name": "docs/adr/0007-modules-talk-through-their-api-package.md",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bench := shopBench(t)
			if err := os.MkdirAll(filepath.Join(bench.Repo.Path, "docs", "decisions"), 0o750); err != nil {
				t.Fatal(err)
			}
			git(t, bench.Repo, "mv", shopDecision, path)
			commit(t, bench.Repo, "Move the decision records")
			if p := onlyDecision(t, bench).Payload; *p.Path != path || p.ADRStatus != kind.ADRAccepted || p.RemovedAfter != nil {
				t.Errorf("got %+v", p)
			}
		})
	}
}

// A proposal that was dropped never held: it stays proposed, with the snapshot that still shows it.
func TestARemovedProposalStaysAProposal(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	replaceInDecision(t, bench.Repo, "Accepted", "Proposed")
	commit(t, bench.Repo, "Only a proposal")
	bench.Repo.Snapshots = []config.Snapshot{{Label: "t0", Commit: git(t, bench.Repo, "rev-parse", "HEAD")}, {Label: "head", Ref: "main"}}
	git(t, bench.Repo, "rm", "-q", shopDecision)
	commit(t, bench.Repo, "Drop the proposal")
	if p := onlyDecision(t, bench).Payload; p.ADRStatus != kind.ADRProposed || *p.RemovedAfter != "t0" {
		t.Errorf("got %+v", p)
	}
}

// Two decisions with one file name get their path as the id. A file without a date takes the one of its first commit.
func TestDecisionsWithOneNameAndWithoutADate(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	for _, folder := range []string{"a/adr", "b/adr"} {
		if err := os.MkdirAll(filepath.Join(bench.Repo.Path, folder), 0o750); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(bench.Repo.Path, folder, "0002-queues.md"), "# Use queues\n\nWe use queues in "+folder+".\n")
	}
	commit(t, bench.Repo, "Two decisions")
	runOnce(t, bench, feedDocs{})
	dates := make(map[string]string)
	for _, n := range thinkertest.Notes[kind.ADR](t, bench.Board, "adr") {
		dates[n.Payload.ADRID] = *n.Payload.Date
	}
	if len(dates) != 3 || dates["a/adr/0002-queues"] != "2026-11-02T10:00:00Z" || dates["b/adr/0002-queues"] != "2026-11-02T10:00:00Z" {
		t.Errorf("got %v", dates)
	}
}

func TestAnAPIDescriptionAtEachSnapshot(t *testing.T) {
	t.Parallel()
	bench := shopBench(t)
	runOnce(t, bench, feedDocs{})
	frames := make(map[string]note.Frame)
	for _, frame := range thinkertest.Frames(t, "shop") {
		if frame.Label == "t0" || frame.Label == "head" {
			frames[frame.Commit] = frame
		}
	}
	specs := thinkertest.Notes[kind.APISpec](t, bench.Board, "api.spec")
	if len(specs) != 2 || specs[0].Payload.Commit == specs[1].Payload.Commit {
		t.Fatalf("got %+v", specs)
	}
	want := []kind.SpecEndpoint{
		{Method: "POST", Path: "/api/orders", OperationID: "createOrder", Line: new(10)},
		{Method: "GET", Path: "/api/orders/{id}", OperationID: "getOrder", Line: new(7)},
	}
	for _, spec := range specs {
		frame, ok := frames[spec.Payload.Commit]
		if !ok || spec.ValidFrom != frame.Date || spec.Level != 0 || spec.Payload.Path != "docs/openapi.yaml" ||
			spec.Payload.Endpoints != 2 || !hasSubjects(spec.Note, note.About("file", "docs/openapi.yaml")) ||
			spec.Locator.Commit != frame.Commit || spec.Locator.Path != "docs/openapi.yaml" {
			t.Errorf("got %+v", spec.Note)
		}
		if got := thinkertest.Attachment[kind.SpecEndpoints](t, bench.Board, spec.Note).Endpoints; !sameEndpoints(got, want) {
			t.Errorf("got %+v", got)
		}
	}
}

func sameEndpoints(a, b []kind.SpecEndpoint) bool {
	return slices.EqualFunc(a, b, func(a, b kind.SpecEndpoint) bool {
		line := func(e kind.SpecEndpoint) int {
			if e.Line == nil {
				return 0
			}
			return *e.Line
		}
		return a.Method == b.Method && a.Path == b.Path && a.OperationID == b.OperationID && line(a) == line(b)
	})
}

func TestIsDecisionPath(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{
		"docs/adr/0001-x.md": true, "Docs/ADRs/use-kafka.md": true, "a/b/Architecture-Decisions/x/0002.md": true,
		"docs/adr/README.md": false, "docs/adr/template.md": false, "docs/adr/index.md": false, "docs/adr/0001.txt": false,
		"docs/readme.md": false, "docs/adrenaline/0001.md": false, "adr.md": false,
	} {
		if got := isDecisionPath(path); got != want {
			t.Errorf("%s: got %v", path, got)
		}
	}
}

func TestMayBeSpec(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		path string
		size int64
		want bool
	}{
		{"api/Shop.YAML", 10, true}, {"api/shop.yml", maxSpecBytes, true}, {"api/shop.json", maxSpecBytes + 1, false},
		{"web/node_modules/a/openapi.json", 10, false}, {"web/package-lock.json", 10, false}, {"openapi.md", 10, false},
	} {
		if got := mayBeSpec(gitrepo.TreeEntry{Path: tt.path, Size: tt.size}); got != tt.want {
			t.Errorf("%s: got %v", tt.path, got)
		}
	}
}
