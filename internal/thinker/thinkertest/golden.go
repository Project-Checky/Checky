package thinkertest

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/recordedtest"
)

// goldens are the recorded rounds with the fake models, each read once: a test package replays many thinkers.
var goldens = map[string]func() (*recordedtest.Recording, error){
	"shop":   sync.OnceValues(func() (*recordedtest.Recording, error) { return recordedtest.ReadGolden("shop", recordedtest.Fake) }),
	"bazaar": sync.OnceValues(func() (*recordedtest.Recording, error) { return recordedtest.ReadGolden("bazaar", recordedtest.Fake) }),
}

// Golden returns the recorded round of an example repository with the fake models. It is shared: do not change it.
func Golden(tb testing.TB, example string) *recordedtest.Recording {
	tb.Helper()
	recorded, err := goldens[example]()
	if err != nil {
		tb.Fatal(err)
	}
	return recorded
}

// Frames returns the recorded frames of an example repository. They are shared: do not change them.
func Frames(tb testing.TB, example string) []note.Frame {
	tb.Helper()
	return Golden(tb, example).Frames
}

// fill writes a recorded round to a board, without the runs of one thinker. findingCap is the cap of findings per detector
// the round ran with: the recording does not hold it.
func fill(ctx context.Context, b *board.Board, recorded *recordedtest.Recording, without string, findingCap int, inOrder bool) error {
	return b.Update(ctx, func(tx *board.Tx) error {
		var thinkers []string
		ended := false
		for _, run := range recorded.Runs {
			thinkers = append(thinkers, run.Thinker)
			if run.Thinker == without {
				ended = inOrder
			}
			if ended || run.Thinker == without {
				continue
			}
			if err := copyRun(ctx, tx, recorded, run, findingCap); err != nil {
				return err
			}
		}
		slices.Sort(thinkers)
		return errors.Join(
			tx.SetMeta(ctx, board.MetaFrames, recorded.Frames), tx.SetMeta(ctx, board.MetaThinkers, slices.Compact(thinkers)))
	})
}

func copyRun(ctx context.Context, tx *board.Tx, recorded *recordedtest.Recording, run recordedtest.Run, findingCap int) error {
	start := run.RunStart
	start.ID, start.InputHash = "r_"+run.Thinker+"_"+run.Frame.Key, "recorded"
	if err := tx.StartRun(ctx, start); err != nil {
		return err
	}
	result := board.RunResult{
		RunID: start.ID, Status: run.Status, FinishedAt: run.StartedAt, Relations: run.Relations,
		Attachments: make(map[string][]byte),
	}
	for _, id := range run.OutputIDs {
		n := *recorded.Notes[id]
		n.RunID = start.ID
		result.Notes = append(result.Notes, &n)
		if n.Kind == "finding.candidate" {
			result.FindingCap = &findingCap
		}
		if n.Attachment != "" {
			result.Attachments[n.Attachment] = recorded.Attachments[n.Attachment]
		}
	}
	return tx.FinishRun(ctx, result)
}
