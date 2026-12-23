package finding

import (
	"fmt"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/internal/vectors"
)

func newRun(limit int, log func(string)) *thinker.Run {
	return thinker.NewRun(thinker.Setup{
		Manifest: thinker.Manifest{ID: "t.detector", Type: thinker.Deterministic, Level: 2, Frame: note.SnapshotFrame},
		Repo:     &config.Repo{Name: "r", Limits: config.Limits{MaxCandidatesPerDetector: limit}},
		Frame:    note.Frame{Type: note.SnapshotFrame, Key: "snap:c0", Label: "head", Commit: "c0", Date: "2026-01-01T00:00:00Z"},
		Log:      log,
	})
}

type writtenNote struct {
	Key      string         `json:"key"`
	Summary  string         `json:"summary"`
	Subjects []note.Subject `json:"subjects"`
	Sources  []string       `json:"sources"`
	Evidence [][]string     `json:"evidence"`
}

func TestWrite(t *testing.T) {
	t.Parallel()
	want := vectors.Read[struct {
		Limit   int
		Sources []string
		Drafts  []struct {
			Detector, Key, Summary, Person string
			Strength                       []float64
			Ties, Modules, Files           []string
			Evidence                       [][]string
			AboutFile                      bool `json:"about_file"`
		}
		Log     []string
		Text    string
		Written []writtenNote
	}](t, "write")
	var drafts []Draft
	for i, d := range want.Drafts {
		draft := Draft{
			Key: d.Key, Strength: d.Strength, Ties: d.Ties, Summary: d.Summary, AboutFile: d.AboutFile, Person: d.Person,
			Finding: kind.FindingCandidate{
				Detector: d.Detector, Category: kind.CategoryTesting, Title: fmt.Sprintf("T%d", i), Modules: d.Modules, Files: d.Files,
			},
		}
		for _, e := range d.Evidence {
			draft.Evidence = append(draft.Evidence, Evidence{Note: e[0], Selector: e[1]})
		}
		drafts = append(drafts, draft)
	}
	var lines []string
	rc := newRun(want.Limit, func(line string) { lines = append(lines, line) })
	written, err := Write(rc, drafts, want.Sources...)
	if err != nil {
		t.Fatal(err)
	}
	if written.String() != want.Text {
		t.Errorf("got %q, want %q", written, want.Text)
	}
	for i := range want.Log {
		want.Log[i] = "  t.detector: " + want.Log[i]
	}
	if diff := cmp.Diff(want.Log, lines); diff != "" {
		t.Errorf("log (- want, + got):\n%s", diff)
	}
	var got []writtenNote
	out := rc.Output()
	for _, n := range out.Notes {
		w := writtenNote{Key: n.FindingKey, Summary: n.Summary, Subjects: n.Subjects}
		for _, r := range out.Relations {
			switch {
			case r.Src != n.ID:
			case r.Type == note.DerivedFrom:
				w.Sources = append(w.Sources, r.Dst)
			case r.Type == note.Evidence:
				w.Evidence = append(w.Evidence, []string{r.Dst, r.Selector})
			}
		}
		slices.SortFunc(w.Evidence, slices.Compare)
		got = append(got, w)
		payload, err := note.PayloadOf[kind.FindingCandidate](n)
		if err != nil {
			t.Fatal(err)
		}
		if payload.Commit != "c0" || payload.AnalysisStatus != kind.Analysed {
			t.Errorf("%s: commit %q, status %q", n.FindingKey, payload.Commit, payload.AnalysisStatus)
		}
	}
	if diff := cmp.Diff(want.Written, got, cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("(- want, + got):\n%s", diff)
	}
}

func TestWriteDoesNotCountARefusedFinding(t *testing.T) {
	t.Parallel()
	rc := newRun(5, nil)
	written, err := Write(rc, []Draft{{
		Key: "k", Summary: "No category", Finding: kind.FindingCandidate{Detector: kind.DetectorHub, Title: "T"}, Evidence: []Evidence{{Note: "n_1"}},
	}}, "n_1")
	if err != nil {
		t.Fatal(err)
	}
	if out := rc.Output(); written.String() != "0 hub" || len(out.Rejected) != 1 || len(out.Relations) != 0 {
		t.Errorf("got %q, %d refused, %d relations", written, len(out.Rejected), len(out.Relations))
	}
}

func TestWrittenOfNothing(t *testing.T) {
	t.Parallel()
	written, err := Write(newRun(5, nil), nil)
	if err != nil || written.String() != "no findings" {
		t.Errorf("got %q, %v", written, err)
	}
}

func TestPaths(t *testing.T) {
	t.Parallel()
	for _, row := range vectors.Read[[][3]string](t, "paths") {
		if Name(row[0]) != row[1] || Folder(row[0]) != row[2] {
			t.Errorf("%q: got %q in %q, want %q in %q", row[0], Name(row[0]), Folder(row[0]), row[1], row[2])
		}
	}
}
