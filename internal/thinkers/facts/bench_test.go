package facts

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/recordedtest"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// newBench returns a bench on the shop repository with the two snapshots t0 and head.
func newBench(t *testing.T) *thinkertest.Bench {
	t.Helper()
	repo := thinkertest.Repo(t, "shop")
	repo.QuarterlySince = "" // the snapshots in between are of no interest here and only cost time
	bench := thinkertest.NewBench(t, repo)
	bench.Give("repo", note.Draft{
		Kind: "persona", Summary: "A reader", Subjects: []note.Subject{note.About("persona", "test")},
		Payload: kind.Persona{PersonaID: "test", Title: "A reader", ImplicitQuestion: "What is new?"},
	})
	return bench
}

// finishes returns a thinker with the id of a detector that writes the notes per snapshot or pair label, and finishes also
// where it writes none.
func finishes(id string, frame note.FrameType, kindName string, notes map[string][]note.Draft) thinker.Thinker {
	return thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: id, Type: thinker.Deterministic, Level: 2, Frame: frame, Consumes: thinker.Needs("persona"), Produces: []string{kindName},
		},
		OnFingerprint: func() any { return notes },
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			for _, draft := range notes[rc.Frame.Label] {
				draft.ValidFrom = rc.Frame.Date
				if _, err := rc.Emit(draft); err != nil {
					return err
				}
			}
			return nil
		},
	}.Thinker()
}

// runAll runs the thinkers and fails the test when one of them does not end done.
func runAll(t *testing.T, bench *thinkertest.Bench, thinkers ...thinker.Thinker) runner.Report {
	t.Helper()
	report := bench.Run(t, thinkers...)
	for _, line := range report.Lines {
		if line.Status != board.Done || line.Rejected > 0 {
			t.Fatalf("%s in %s: %s %s, %d refused", line.Thinker, line.Frame, line.Status, line.Error, line.Rejected)
		}
	}
	return report
}

// only returns the single note of a kind.
func only[T any](t *testing.T, bench *thinkertest.Bench, kindName string) thinker.Note[T] {
	t.Helper()
	notes := thinkertest.Notes[T](t, bench.Board, kindName)
	if len(notes) != 1 {
		t.Fatalf("got %d notes of %s, want 1", len(notes), kindName)
	}
	return notes[0]
}

// sourcesOf returns the notes a note was derived from.
func sourcesOf(t *testing.T, bench *thinkertest.Bench, id string) []*note.Note {
	t.Helper()
	relations, err := bench.Board.Outgoing(t.Context(), id, board.RelationQuery{Type: note.DerivedFrom})
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(relations))
	for i, r := range relations {
		ids[i] = r.Dst
	}
	notes, err := bench.Board.GetMany(t.Context(), ids)
	if err != nil {
		t.Fatal(err)
	}
	return notes
}

// recorded returns the notes of the whole shop repository of some kinds, sorted by id.
func recorded(t *testing.T, kinds ...string) []note.Draft {
	t.Helper()
	golden, err := recordedtest.ReadGolden("shop", recordedtest.Fake)
	if err != nil {
		t.Fatal(err)
	}
	var drafts []note.Draft
	for _, id := range slices.Sorted(maps.Keys(golden.Notes)) {
		if n := golden.Notes[id]; slices.Contains(kinds, n.Kind) && n.Frame == "repo" {
			drafts = append(drafts, note.Draft{
				Kind: n.Kind, Summary: n.Summary, Subjects: n.Subjects, Payload: n.Payload, ValidFrom: n.ValidFrom, Locator: n.Locator,
			})
		}
	}
	return drafts
}

func aboutShop() []note.Subject { return []note.Subject{note.About("repo", "shop")} }

// repoMetric is a metric.value of the whole repository.
func repoMetric(name string, value float64) note.Draft {
	return note.Draft{
		Kind: "metric.value", Summary: "Shop " + name, Subjects: aboutShop(),
		Payload: kind.MetricValue{Metric: name, Scope: "repo", Value: &value},
	}
}

func mergedNote(change kind.Change) note.Draft {
	number := strings.TrimPrefix(change.ChangeID, "pr:")
	if change.Title == "" {
		change.Title = "Change " + number
	}
	return note.Draft{
		Kind: "change", Summary: "Change " + number, Subjects: []note.Subject{note.About("pr", number)}, Payload: change,
		ValidFrom: validFrom(change.MergedAt),
	}
}

func validFrom(date string) string {
	if date == "" {
		return note.Always
	}
	return date
}

func issueNote(issue kind.GithubItem) note.Draft {
	issue.Title, issue.Author, issue.AuthorType = fmt.Sprintf("Issue %d", issue.Number), "ben", kind.AuthorUser
	issue.URL = fmt.Sprintf("https://github.com/example/shop/issues/%d", issue.Number)
	return note.Draft{
		Kind: "github.issue", Summary: issue.Title, Subjects: []note.Subject{note.About("issue", fmt.Sprint(issue.Number))},
		Payload: issue, ValidFrom: issue.CreatedAt, Locator: &note.Locator{URL: &issue.URL},
	}
}

// headDate is the date of the newest commit of shop.
const headDate = "2026-10-05T10:00:00Z"

// daysBefore returns the time that many days before the newest commit of shop.
func daysBefore(t *testing.T, days int) string {
	t.Helper()
	head, err := isotime.Parse(headDate)
	if err != nil {
		t.Fatal(err)
	}
	return isotime.Format(head.AddDate(0, 0, -days))
}

// namesNobody fails when a payload holds one of the names.
func namesNobody(t *testing.T, payload any, names ...string) {
	t.Helper()
	text, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if strings.Contains(string(text), name) {
			t.Errorf("the payload names %s", name)
		}
	}
}
