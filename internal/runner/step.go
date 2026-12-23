package runner

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// task is a thinker in a frame with one input set.
type task struct {
	thinker.Registered

	frame     note.Frame
	run       *thinker.Run
	live      *liveRun
	models    string // the identity of the models it gets, "" for a thinker without one
	inputHash string
	inputs    int
	runID     string
}

// step looks whether a thinker has a new input set for a frame and runs it then. It reports whether the board shows
// another run than before.
//
// An error here, also one of a fingerprint, ends the round: it is no failure of one run.
func (r *Runner) step(ctx context.Context, t thinker.Registered, frame note.Frame) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	readable, ids, complete, err := r.gather(ctx, t.Manifest, frame)
	if err != nil {
		return false, fmt.Errorf("inputs of %s in %s: %w", t.Manifest.ID, frame.Label, err)
	}
	if !complete {
		return r.retire(ctx, t.Manifest, frame)
	}
	next, err := r.prepare(ctx, t, frame, readable, ids)
	if err != nil {
		return false, fmt.Errorf("%s in %s: %w", t.Manifest.ID, frame.Label, err)
	}
	if r.attempted[next.runID] {
		return false, nil
	}
	r.attempted[next.runID] = true
	done, err := r.Board.FindDoneRun(ctx, t.Manifest.ID, t.Manifest.Version, frame.Key, next.inputHash)
	if err != nil {
		return false, err
	}
	if done != "" {
		return r.reuse(ctx, next)
	}
	if r.Retries.waits(next.runID, time.Now()) {
		r.heldBack[t.Manifest.ID] = true // it has not followed its input: a verdict behind it still waits
		return false, nil
	}
	return true, r.execute(ctx, next)
}

// gather returns the ids of the notes a run may read, by kind, and the sorted ids of its whole input set. It is not
// complete when a required kind has no note. Only ids are read here: an idle round decodes no note.
func (r *Runner) gather(ctx context.Context, m thinker.Manifest, frame note.Frame) (readable []thinker.InputIDs, all []string, complete bool, err error) {
	frames := visible(frame, r.frames)
	for _, in := range m.Consumes {
		ids, err := r.inputIDs(ctx, in, frame, frames)
		if err != nil {
			return nil, nil, false, err
		}
		if len(ids) == 0 && !in.Optional {
			return nil, nil, false, nil
		}
		if !in.OrderOnly {
			readable = append(readable, thinker.InputIDs{Kind: in.Kind, IDs: ids})
		}
		all = append(all, ids...)
	}
	slices.Sort(all)
	return readable, all, true, nil
}

func (r *Runner) inputIDs(ctx context.Context, in thinker.Input, frame note.Frame, frames []string) ([]string, error) {
	switch in.Scope {
	case thinker.OwnCommits:
		keys, err := r.Board.KeysByPayload(ctx, in.Kind, frames, "commit")
		if err != nil {
			return nil, err
		}
		return idsOf(keys, func(k board.NoteKey) bool { return k.Key != "" && (k.Key == frame.Commit || k.Key == frame.CommitFrom) }), nil
	case thinker.History:
		return r.historyIDs(ctx, in.Kind, frame, frames)
	default:
		return r.Board.NoteIDs(ctx, in.Kind, frames)
	}
}

// historyIDs leaves out only the notes of commits that were authored after the commit date of the snapshot and are no
// ancestor of it. A later commit can still be an ancestor (an author date set ahead, a clock that was wrong), so the
// date alone would not do. A note without a commit as subject stays in. Why such a commit cannot change what its
// consumer writes is the argument of the consumer, stated where it declares the scope.
func (r *Runner) historyIDs(ctx context.Context, kind string, frame note.Frame, frames []string) ([]string, error) {
	keys, err := r.Board.KeysBySubject(ctx, kind, frames, "commit")
	if err != nil {
		return nil, err
	}
	var ancestors map[string]bool
	if slices.ContainsFunc(keys, func(k board.NoteKey) bool { return k.ValidFrom > frame.Date && k.Key != "" }) {
		if ancestors, err = r.ancestorsOf(ctx, frame.Commit); err != nil {
			return nil, err
		}
	}
	return idsOf(keys, func(k board.NoteKey) bool { return k.ValidFrom <= frame.Date || k.Key == "" || ancestors[k.Key] }), nil
}

func (r *Runner) ancestorsOf(ctx context.Context, commit string) (map[string]bool, error) {
	if known := r.ancestors[commit]; known != nil {
		return known, nil
	}
	found, err := r.git.Ancestors(ctx, commit, r.Repo.HistorySince)
	if err != nil {
		return nil, err
	}
	r.ancestors[commit] = found
	return found, nil
}

// idsOf returns the ids of the keys that pass, each once. They come sorted by id.
func idsOf(keys []board.NoteKey, keep func(board.NoteKey) bool) []string {
	var ids []string
	for _, k := range keys {
		if keep(k) {
			ids = append(ids, k.ID)
		}
	}
	return slices.Compact(ids)
}

// prepare makes the run of a thinker and the hash of its input set.
func (r *Runner) prepare(ctx context.Context, t thinker.Registered, frame note.Frame, readable []thinker.InputIDs, ids []string) (*task, error) {
	next := &task{Registered: t, frame: frame, inputs: len(ids), live: r.follow(t.Manifest, frame)}
	next.run = thinker.NewRun(thinker.Setup{
		Thinker: t.Thinker, Manifest: t.Manifest, Repo: r.Repo, Frame: frame, Frames: r.frames, Git: r.git, Board: r.Board.Reader,
		Access: r.access, Env: r.Env, Question: r.Question, Inputs: readable,
		Log: r.Say, Progress: next.live.progress, OnAnswer: next.live.answered,
	})
	var fingerprint, models any
	if f, ok := t.Thinker.(thinker.Fingerprinter); ok {
		err := thinker.Safely(func() (err error) {
			fingerprint, err = f.Fingerprint(ctx, next.run)
			return err
		})
		if err != nil {
			return nil, fmt.Errorf("fingerprint: %w", err)
		}
	}
	if t.Manifest.Type.UsesModel() {
		// the models this thinker would get: another model for another thinker is no new input
		next.models = next.run.Models.Identity()
		models = next.models
	}
	var err error
	next.inputHash, next.runID, err = identify(t.Manifest, frame, map[string]any{
		"inputs": ids, "fingerprint": fingerprint, "models": models, "code": t.Code,
	})
	return next, err
}

const inputHashLength = 32

// identify returns the hash of an input set and the id of its run. The same thinker with the same input is the same run.
func identify(m thinker.Manifest, frame note.Frame, input map[string]any) (inputHash, runID string, err error) {
	input["thinker"], input["version"], input["frame"] = m.ID, m.Version, frame.Key
	if inputHash, err = canon.Hash(input, inputHashLength); err != nil {
		return "", "", fmt.Errorf("hash of the input: %w", err)
	}
	id, err := canon.Hash([]string{m.ID, m.Version, frame.Key, inputHash}, 16)
	return inputHash, "r_" + id, err
}

// reuse makes the run that has seen this input set before the current one again.
func (r *Runner) reuse(ctx context.Context, t *task) (bool, error) {
	if writesFindings(t.Manifest) {
		// the cap is part of the input of a thinker that writes findings, so the same input is the same cap: a board that
		// has no entry for this run yet gets one (docs/adr/0224)
		if err := r.Board.RecordCap(ctx, t.runID, r.Repo.Limits.MaxCandidatesPerDetector); err != nil {
			return false, err
		}
	}
	current, err := r.Board.LastRun(ctx, t.Manifest.ID, t.frame.Key)
	if err != nil || current == nil || current.ID == t.runID {
		return false, err
	}
	if err := r.Board.SelectRun(ctx, t.runID); err != nil {
		return false, err
	}
	r.Say(fmt.Sprintf("%-22s %-14s reused an earlier run for the same input", t.Manifest.ID, t.frame.Label))
	r.report.Changed = true
	return true, nil
}

func writesFindings(m thinker.Manifest) bool {
	return slices.Contains(m.Produces, "finding.candidate")
}

// retire handles a required input that is gone. What the thinker wrote for this frame before must not stay current: it
// records a completed run without output, so its earlier notes drop out of every view.
func (r *Runner) retire(ctx context.Context, m thinker.Manifest, frame note.Frame) (bool, error) {
	current, err := r.Board.LastRun(ctx, m.ID, frame.Key)
	if err != nil || current == nil {
		return false, err
	}
	if len(current.OutputIDs) == 0 {
		if related, err := r.Board.RunHasRelations(ctx, current.ID); err != nil || !related {
			return false, err
		}
	}
	inputHash, runID, err := identify(m, frame, map[string]any{"inputs": nil})
	if err != nil || r.attempted[runID] {
		return false, err
	}
	r.attempted[runID] = true
	done, err := r.Board.FindDoneRun(ctx, m.ID, m.Version, frame.Key, inputHash)
	switch {
	case err != nil:
		return false, err
	case done != "":
		err = r.Board.SelectRun(ctx, runID)
	default:
		started := isotime.Format(r.Now())
		r.runIDs = append(r.runIDs, runID)
		err = errors.Join(
			r.Board.StartRun(ctx, board.RunStart{
				ID: runID, Thinker: m.ID, Version: m.Version, Type: string(m.Type), Frame: frame, InputHash: inputHash, StartedAt: started,
			}),
			r.Board.FinishRun(ctx, board.RunResult{RunID: runID, Status: board.Done, FinishedAt: started, Error: "a required input is gone"}),
		)
	}
	if err != nil {
		return false, err
	}
	r.Say(fmt.Sprintf("%-22s %-14s retired: a required input is gone", m.ID, frame.Label))
	r.report.Changed = true
	return true, nil
}
