package modelrun_test

import (
	"context"
	"slices"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

// TestEarlier runs one thinker round after round on one board. Every round has another fingerprint, so it runs.
func TestEarlier(t *testing.T) {
	t.Parallel()
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	bench.Give("repo", note.Draft{
		Kind: "change", Summary: "A change.", Subjects: []note.Subject{note.About("repo", "shop")},
		Payload: kind.Change{ChangeID: "pr:1", Title: "T"},
	})
	written := ""
	for i, round := range []struct {
		name  string
		sent  string
		found int
		write bool // write or keep an answer in this round
	}{
		{"nothing is there yet", "a", 0, true},
		{"the answer of the round before", "a", 1, false},
		{"it is no longer current", "a", 1, true},
		{"another input", "b", 0, false},
	} {
		report := bench.Run(t, thinkertest.Fake{
			Manifest: thinker.Manifest{
				ID: "t.model", Type: thinker.Deterministic, Level: 2, Frame: note.RepoFrame,
				Consumes: thinker.Needs("change"), Produces: []string{"change.triage"},
			},
			OnFingerprint: func() any { return i },
			OnRun: func(ctx context.Context, rc *thinker.Run) error {
				change, err := rc.One[kind.Change](ctx, "change")
				if err != nil {
					return err
				}
				key, err := modelrun.InputKeyOf(rc, round.sent, change.ID)
				if err != nil {
					return err
				}
				found, err := modelrun.Earlier(ctx, rc, change.ID, key)
				if err != nil {
					return err
				}
				if len(found) != round.found || (len(found) > 0 && found[0].ID != written) {
					t.Errorf("%s: found %d notes, want %d", round.name, len(found), round.found)
				}
				if !round.write {
					return nil
				}
				if len(found) > 0 {
					return rc.Keep(found[0])
				}
				n, err := rc.Emit(rc.Draft("change.triage", "An answer.",
					kind.ChangeTriage{Change: change.ID, ChangeID: "pr:1", Sort: kind.SortNone, InputKey: key}, note.About("repo", "shop")),
					thinker.From(change.ID))
				if err != nil {
					return err
				}
				written = n.ID
				return nil
			},
		}.Thinker())
		if len(report.Lines) != 1 || report.Lines[0].Status != board.Done {
			t.Fatalf("%s: %+v", round.name, report.Lines)
		}
	}
}

func TestTopRanked(t *testing.T) {
	t.Parallel()
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	about := note.About("repo", "shop")
	bench.Give("head", note.Draft{
		Kind: "finding.candidate", Summary: "A hub.", Subjects: []note.Subject{about}, FindingKey: "hub:m",
		Payload: kind.FindingCandidate{Detector: kind.DetectorHub, Category: kind.CategoryArchitecture, Title: "T", AnalysisStatus: kind.Analysed},
	})
	var got [][]string
	reader := thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: "t.model", Type: thinker.Deterministic, Level: 2, Frame: note.SnapshotFrame,
			Consumes: thinker.Optional("finding.ranked", "finding.candidate"),
		},
		OnRun: func(ctx context.Context, rc *thinker.Run) error {
			for _, count := range []int{2, 9} {
				ranked, err := modelrun.TopRanked(ctx, rc, count)
				if err != nil || len(ranked) == 0 {
					return err
				}
				var titles []string
				for _, n := range ranked {
					titles = append(titles, n.Payload.Title)
				}
				got = append(got, titles)
			}
			return nil
		},
	}.Thinker()
	bench.Run(t, reader)
	candidate := thinkertest.Notes[kind.FindingCandidate](t, bench.Board, "finding.candidate")[0] // a ranked note must name a note
	for i, title := range []string{"third", "first", "second"} {
		bench.Give("head", note.Draft{
			Kind: "finding.ranked", Summary: title, Subjects: []note.Subject{about},
			Payload: kind.FindingRanked{
				Finding: candidate.ID, FindingKey: title, Detector: kind.DetectorHub, Title: title, Rank: []int{3, 1, 2}[i], AnalysisStatus: kind.Analysed,
			},
		})
	}
	bench.Run(t, reader)
	want := [][]string{{"first", "second"}, {"first", "second", "third"}}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("got %v, want %v", got, want)
	}
}
