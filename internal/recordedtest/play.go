package recordedtest

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/status"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// Play is a course of rounds over an example repository, from an empty board.
type Play struct {
	Example  string
	Variant  Variant
	Thinkers []thinker.Registered
	Clones   string // the folder Clone wrote to
	Board    string // the path of the new board
	// Anew plays without anything recorded, for a new recording: no stand-ins, and each request names its frame.
	Anew bool
}

// Played is what a course of rounds left.
type Played struct {
	*Recording

	// StandIns are the ids of the recorded thinkers that Thinkers lacks: their recorded output was used.
	StandIns []string
}

// Run plays the rounds. The board stays for the caller, its lock and its export are not part of it.
func (p Play) Run(ctx context.Context) (_ *Played, err error) {
	rounds, err := p.Variant.rounds()
	if err != nil {
		return nil, err
	}
	b, err := board.Open(ctx, p.Board)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, b.Close()) }()
	if err := b.SetMeta(ctx, board.MetaRepo, p.Example); err != nil {
		return nil, err
	}
	played := &Played{}
	var requests []Request
	var problems []string
	for i, r := range rounds {
		recorder := &Recorder{Gateway: llm.Fake{}, RefuseEvery: r.refuseEvery}
		if r.mode == llm.ModeOff {
			recorder.Gateway = llm.Off{}
		}
		var standIns []thinker.Registered
		if !p.Anew {
			if standIns, err = StandIns(p.Example, r.recorded, p.Thinkers, recorder); err != nil {
				return nil, err
			}
		}
		played.StandIns = nil
		for _, s := range standIns {
			played.StandIns = append(played.StandIns, s.Manifest.ID)
		}
		settled, err := p.round(ctx, b, r, recorder, standIns)
		if err != nil {
			return nil, fmt.Errorf("round %d of %s %s: %w", i+1, p.Example, p.Variant, err)
		}
		if !settled {
			problems = append(problems, fmt.Sprintf("round %d did not settle", i+1))
		}
		requests = recorder.Requests()
	}
	broken, err := b.Check(ctx, rounds[len(rounds)-1].now)
	if err != nil {
		return nil, err
	}
	if played.Recording, err = ReadBoard(ctx, b); err != nil {
		return nil, err
	}
	played.Requests, played.Problems = requests, slices.Concat(problems, broken)
	return played, nil
}

func (p Play) round(ctx context.Context, b *board.Board, r round, recorder *Recorder, standIns []thinker.Registered) (settled bool, err error) {
	repo, err := OpenRepo(p.Example, p.Clones, r.moved)
	if err != nil {
		return false, err
	}
	var file *status.File
	if p.Anew {
		file = status.New(p.Board + ".status.json")
		recorder.Frame = func() string {
			if current := file.State().Current; current != nil {
				return current.FrameKey
			}
			return ""
		}
	}
	one, err := runner.New(ctx, runner.Options{
		Repo: repo, Board: b, Thinkers: append(standIns, p.Thinkers...), Gateway: recorder, Status: file, Env: Env, DataDir: filepath.Dir(p.Board),
		Now: func() time.Time { return r.now },
	})
	if err != nil {
		return false, err
	}
	report, err := one.Run(ctx)
	return report.Settled, err
}
