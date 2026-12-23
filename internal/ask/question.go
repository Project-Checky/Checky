package ask

import (
	"context"
	"errors"
	"slices"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/gate"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const writerVersion = "1.0.0" // of thinker.AskWriter

// write puts a question on the board and records the run. It returns the note, or the reason why it was refused.
//
// Current notes are the output of the last run per thinker. So each run of ask.cli keeps the typed questions of the run
// before it. One transaction holds that step together, so two questions asked at once both stay current.
func write(ctx context.Context, b *board.Board, repo, now string, q Question) (asked *note.Note, refused string, err error) {
	err = b.Update(ctx, func(tx *board.Tx) error {
		asked, refused, err = writeIn(ctx, tx, repo, now, q)
		return err
	})
	return asked, refused, err
}

func writeIn(ctx context.Context, tx *board.Tx, repo, now string, q Question) (*note.Note, string, error) {
	frame := note.WholeRepo()
	payload := kind.Question{
		Text: &q.Text, Persona: q.Persona, Scope: q.Scope, AsOf: q.AsOf, Intent: "question", Saved: q.Saved, Owner: q.Owner, Context: q.Context,
	}
	run, err := startOf(frame, payload, now)
	if err != nil {
		return nil, "", err
	}
	earlier, err := tx.LastRun(ctx, thinker.AskWriter, frame.Key) // read before this run is recorded
	if err != nil {
		return nil, "", err
	}
	if err := tx.StartRun(ctx, run); err != nil {
		return nil, "", err
	}
	written, err := submit(ctx, tx, run, draftOf(repo, now, payload))
	if err != nil {
		return nil, "", err
	}
	result := board.RunResult{
		RunID: run.ID, Status: board.Done, FinishedAt: now, Notes: written.Accepted, Attachments: written.Attachments, Rejected: written.Rejected,
	}
	if earlier != nil {
		result.Kept = slices.Clone(earlier.OutputIDs)
	}
	if err := tx.FinishRun(ctx, result); err != nil {
		return nil, "", err
	}
	if len(written.Accepted) == 0 {
		return nil, written.Rejected[0].Reason, nil
	}
	return written.Accepted[0], "", nil
}

func startOf(frame note.Frame, payload kind.Question, now string) (board.RunStart, error) {
	input, err := canon.Hash(map[string]any{"thinker": thinker.AskWriter, "payload": payload, "at": now}, 32)
	if err != nil {
		return board.RunStart{}, err
	}
	id, err := canon.Hash([]string{thinker.AskWriter, writerVersion, frame.Key, input}, 16)
	if err != nil {
		return board.RunStart{}, err
	}
	return board.RunStart{
		ID: "r_" + id, Thinker: thinker.AskWriter, Version: writerVersion, Type: string(thinker.Feeder), Frame: frame, InputHash: input, StartedAt: now,
	}, nil
}

// draftOf returns the note of a question. A question is an event: it happens when it is asked.
func draftOf(repo, now string, payload kind.Question) note.Draft {
	var about []note.Subject
	if payload.Persona != "" {
		about = append(about, note.About("persona", payload.Persona))
	}
	return note.Draft{
		Kind: "question", Summary: "Question: " + *payload.Text, Subjects: append(about, note.About("repo", repo)), Payload: payload, ValidFrom: now,
	}
}

func submit(ctx context.Context, tx *board.Tx, run board.RunStart, draft note.Draft) (gate.Result, error) {
	checked, err := gate.Check(draft, run.Frame.Key, 0)
	if refusal, ok := errors.AsType[*gate.Refusal](err); ok {
		return gate.Result{Rejected: []note.Rejection{gate.Reject(draft.Kind, draft.Summary, refusal.Reason)}}, nil
	}
	if err != nil {
		return gate.Result{}, err
	}
	return gate.Submit(ctx, tx, gate.Submission{RunID: run.ID, Thinker: thinker.AskWriter, RecordedAt: run.StartedAt, Notes: []*note.Note{checked.Note}})
}
