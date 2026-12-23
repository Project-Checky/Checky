package drift

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/scenetest"
)

// causeOf runs drift.cause and returns its one note.
func causeOf(t *testing.T, s *scenetest.Scene) thinker.Note[kind.DriftCause] {
	t.Helper()
	s.Repo.QuarterlySince = ""
	s.Run(t, driftCause{})
	notes := s.Notes[kind.DriftCause](t, "", "drift.cause")
	if len(notes) != 1 {
		t.Fatalf("got %d notes", len(notes))
	}
	return notes[0]
}

func TestAKeyPairNamesTheChangeOfEveryNewImportLine(t *testing.T) {
	t.Parallel()
	s := scenetest.New(t)
	s.GiveRecorded(t, "drift.item", "change", "github.pull_request")
	n := causeOf(t, s)
	p, pair := n.Payload, s.Frame(t, "t0..head")
	if p.FromCommit != pair.CommitFrom || p.ToCommit != pair.Commit || p.Method != causeMethod || p.Asked != 3 || p.Found != 3 || len(p.Items) != 3 {
		t.Errorf("got %+v", p)
	}
	changes := make(map[string]kind.Change)
	for _, change := range s.Notes[kind.Change](t, "repo", "change") {
		changes[change.Payload.ChangeID] = change.Payload
	}
	git, err := gitrepo.Open(s.Repo.Path)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, item := range s.Notes[kind.DriftItem](t, "t0..head", "drift.item") {
		entries, asked := p.Items[item.ID]
		if !asked {
			continue
		}
		for _, entry := range entries {
			change := changes[entry.Change]
			if diff := cmp.Diff(kind.DriftCauseEntry{
				Change: change.ChangeID, Lines: entry.Lines, PR: change.PRNumber, Title: change.Title, MergedAt: change.MergedAt,
			}, entry); diff != "" {
				t.Errorf("entry (- want, + got):\n%s", diff)
			}
			lines = append(lines, entry.Change+" "+strings.Repeat("|", entry.Lines))
		}
		// the truth from Git itself: the commit of each line belongs to a named change
		for _, place := range item.Payload.Locations {
			blamed, err := git.Blame(t.Context(), pair.Commit, place.Path, []int{place.Start})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.ContainsFunc(entries, func(e kind.DriftCauseEntry) bool {
				return slices.Contains(changes[e.Change].Commits, blamed[place.Start].SHA)
			}) {
				t.Errorf("%s:%d comes from %s, which %+v does not name", place.Path, place.Start, blamed[place.Start].SHA, entries)
			}
		}
	}
	// two import lines of one pull request count as two lines of one change
	slices.Sort(lines)
	if want := []string{"pr:10 ||", "pr:13 |", "pr:20 |"}; !slices.Equal(lines, want) {
		t.Errorf("got %q, want %q", lines, want)
	}
	if from := s.Related(t, n.ID, note.DerivedFrom); len(from) != 3 || n.Level != 2 || !slices.Equal(n.Subjects, []note.Subject{note.About("repo", "shop")}) {
		t.Errorf("got %d sources at level %d about %v", len(from), n.Level, n.Subjects)
	}
	// no person: blame prints the author of every line, and the note keeps none of it
	if text := string(n.Note.Payload); strings.Contains(text, "author") || strings.Contains(text, "@") {
		t.Errorf("got the payload %s", text)
	}
	if err := git.Close(); err != nil {
		t.Error(err)
	}
}

// importsScene has a pair with one new usage at these lines, and an endpoint with a location.
func importsScene(t *testing.T, withChanges bool, places ...kind.Location) *scenetest.Scene {
	t.Helper()
	s := scenetest.New(t)
	if withChanges {
		s.GiveRecorded(t, "change", "github.pull_request")
	}
	recorded := scenetest.Recorded(t, "t0..head", "drift.item")
	var pair kind.DriftItem
	scenetest.EditPayload(t, &recorded[0], func(p *kind.DriftItem) { pair = *p })
	for typ, locations := range map[string][]kind.Location{
		kind.DriftNewUsage: places, kind.DriftAPIAdded: {{Path: invoiceService, Start: 3, End: 3, Role: "endpoint"}},
	} {
		s.Give("t0..head", note.Draft{
			Kind: "drift.item", Summary: "An item " + typ + ".", Subjects: []note.Subject{note.About("module", "billing")},
			Payload: kind.DriftItem{
				Type: typ, Title: "An item " + typ, FromCommit: pair.FromCommit, ToCommit: pair.ToCommit, Direction: kind.Neutral, Magnitude: 0.9,
				Modules: []string{"billing", "orders"}, Locations: locations,
			},
		})
	}
	return s
}

func at(path string, line int) kind.Location {
	return kind.Location{Path: path, Start: line, End: line, Role: "import"}
}

func TestWhichLinesHaveACause(t *testing.T) {
	t.Parallel()
	// line 1 is the package line, written before t0. Line 3 imports Order since pull request 10, after t0.
	for name, tt := range map[string]struct {
		places       []kind.Location
		withChanges  bool
		asked, found int
		sources      int
	}{
		// a line just past the end is dropped alone, the other lines of the file are still read
		"older, outside of the file or in no file": {
			[]kind.Location{at(invoiceService, 1), at(invoiceService, 3), at(invoiceService, 9999), at(java+"/Gone.java", 2)}, true, 1, 1, 1,
		},
		"all lines are older":        {[]kind.Location{at(invoiceService, 1)}, true, 1, 0, 1},
		"no change is known":         {[]kind.Location{at(invoiceService, 3)}, false, 1, 0, 1},
		"no item has an import line": {nil, true, 0, 0, 2}, // it rests on both items of the pair
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := importsScene(t, tt.withChanges, tt.places...)
			n := causeOf(t, s)
			if p := n.Payload; p.Asked != tt.asked || p.Found != tt.found || len(p.Items) != tt.found || p.Items == nil {
				t.Errorf("got %+v", p)
			}
			for _, entries := range n.Payload.Items {
				if len(entries) != 1 || entries[0].Change != "pr:10" || entries[0].Lines != 1 {
					t.Errorf("got %+v", entries)
				}
			}
			if from := s.Related(t, n.ID, note.DerivedFrom); len(from) != tt.sources {
				t.Errorf("it is derived from %d notes, want %d", len(from), tt.sources)
			}
			if run := s.LastRun(t, "drift.cause", "t0..head"); run.Status != board.Done {
				t.Errorf("the run is %s: %s", run.Status, run.Error)
			}
		})
	}
}

func TestCausesAreSortedAndCut(t *testing.T) {
	t.Parallel()
	changeOf := make(map[string]*thinker.Note[kind.Change])
	commits := make(map[codeLine]string)
	var lines []codeLine
	for i, change := range []kind.Change{
		{ChangeID: "pr:1", MergedAt: "2025-01-01"}, {ChangeID: "pr:2", MergedAt: "2025-03-01"}, {ChangeID: "pr:3", MergedAt: "2025-03-01"},
		{ChangeID: "pr:4", MergedAt: "2025-02-01"}, {ChangeID: "pr:5", MergedAt: "2024-01-01"}, {ChangeID: "pr:6", MergedAt: "2023-01-01"},
	} {
		n := &thinker.Note[kind.Change]{Note: &note.Note{ID: change.ChangeID}, Payload: change}
		changeOf[change.ChangeID] = n
		lines = append(lines, codeLine{"a", i})
		commits[codeLine{"a", i}] = change.ChangeID
	}
	lines = append(lines, codeLine{"a", 90}, codeLine{"a", 91}, codeLine{"a", 92})
	commits[codeLine{"a", 90}], commits[codeLine{"a", 91}] = "pr:5", "unknown" // and nothing for 92, it is older
	causes, unmapped := causesOf(map[string][]codeLine{"item": lines, "other": {{"a", 91}}}, commits, changeOf)
	var got []string
	for _, entry := range causes["item"] {
		got = append(got, entry.Change)
	}
	// most lines, then the newest, then the id
	if want := []string{"pr:5", "pr:2", "pr:3", "pr:4", "pr:1"}; !slices.Equal(got, want) || len(causes) != 1 || unmapped != 1 {
		t.Errorf("got %v for %d items, %d commits without a change", got, len(causes), unmapped)
	}
}

func TestAPanicInABlameReachesTheReader(t *testing.T) {
	t.Parallel()
	wanted := make(map[string][]int)
	for i := range 3 * blamesAtOnce {
		wanted[strings.Repeat("a", i+1)] = []int{1}
	}
	_, _, err := blameAll(t.Context(), &thinker.Run{}, wanted) // a run without a clone
	if _, ok := errors.AsType[*thinker.PanicError](err); !ok {
		t.Errorf("got %v", err)
	}
}
