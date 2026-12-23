// Package thinker is the contract of a thinker: what it declares, and what it gets when it runs.
//
// A thinker gets notes and gives back notes and relations. It never writes to the board itself, knows no other
// thinker and has no memory except the board.
package thinker

import (
	"context"
	"time"

	"github.com/Project-Checky/Checky/internal/note"
)

// Thinker is one row of the catalogue. The runner runs it once per frame of its type and input set.
//
// A thinker may also implement Fingerprinter, TokenBudgeter and RoundEnder. One value serves every run of a round, one
// after the other, so what belongs to a run must not stay in its fields.
type Thinker interface {
	Manifest() Manifest
	// Run reads its inputs from rc and hands its output to rc. It returns early when ctx ends: that is how a stop and
	// the time limit reach it. The output of a model thinker must be complete at every model call, because a run that
	// is stopped there keeps what it has emitted.
	Run(ctx context.Context, rc *Run) error
}

// Fingerprinter is a thinker whose result depends on more than its input notes.
type Fingerprinter interface {
	// Fingerprint returns anything besides the input notes that changes the result, as a value that encodes as JSON:
	// configuration, or for a feeder the state of its source. It is part of the input set, so a change causes a new
	// run. A setting a thinker reads and leaves out here can change without one (docs/adr/0316). An error ends the
	// whole round.
	Fingerprint(ctx context.Context, rc *Run) (any, error)
}

// TokenBudgeter is a model thinker whose token budget is a setting.
type TokenBudgeter interface {
	// TokenBudget returns the tokens one run may use, 0 for no limit. It replaces Manifest.TokenBudget.
	TokenBudget(rc *Run) (int, error)
}

// RoundEnder is a thinker that holds something across its runs and must give it back, such as worker processes:
// checky watch is one process that lives for days.
type RoundEnder interface {
	EndRound()
}

// Manifest is what a thinker declares about itself. The catalogue, the export and the runner read it.
type Manifest struct {
	ID      string
	Version string // a new one makes the thinker run again. A change of its code does that too
	Type    Type
	Level   int // 0 observation, 1 model, 2 signal, 3 insight, 4 topic
	Stage   int

	// Frame says how often the thinker runs. A repo frame is one run that sees every note. A snapshot frame is one run
	// per snapshot that sees the notes of that snapshot, of the repo frame and of the pairs that end at it. A pair
	// frame is one run per pair of snapshots that sees both snapshots, the pair itself and the repo frame.
	Frame  note.FrameType
	Detail Detail

	Consumes []Input // the order decides the order of the default sources
	Produces []string
	// Sources names what a thinker reads that reads no note: "git clone", "GitHub cache". A view draws these as the
	// first inputs of the pipeline (docs/adr/0294).
	Sources []string
	Trigger Trigger

	TokenBudget int // model thinkers: tokens one run may use, 0 for no limit
	// Timeout is how long one run may take, 0 for the default of the runner. A run past it ends as failed or partial,
	// the others go on (docs/adr/0294). A thinker that reads the whole history sets more.
	Timeout time.Duration
	// ModelUse says for a model thinker what the model does here and why a rule cannot do that job, in one or two plain
	// sentences of about 25 words. The Runs page shows it next to a chip that already says LLM or decision model: start
	// with the verb, not with "A model".
	ModelUse string
}

// Type says how a thinker works.
type Type string

// The types of a thinker.
const (
	Feeder        Type = "feeder"
	Deterministic Type = "deterministic"
	DecisionModel Type = "decision_model"
	LLM           Type = "llm"
)

// UsesModel reports whether a model writes the output, so the gate asks for evidence.
func (t Type) UsesModel() bool {
	return t == LLM || t == DecisionModel
}

func (t Type) valid() bool {
	return t == Feeder || t == Deterministic || t.UsesModel()
}

// Detail says on which snapshots and pairs a thinker runs.
type Detail int

// The details of a thinker.
const (
	KeyFrames Detail = iota // only key snapshots and pairs
	AllFrames               // also the light ones in between
)

// String returns the name the catalogue shows.
func (d Detail) String() string {
	if d == AllFrames {
		return "all"
	}
	return "key"
}

// Trigger says what makes a thinker run.
type Trigger int

// The triggers of a thinker.
const (
	OnNewInput Trigger = iota
	OnSchedule
	OnQuestion
)

// String returns the name the catalogue shows.
func (t Trigger) String() string {
	switch t {
	case OnSchedule:
		return "schedule"
	case OnQuestion:
		return "on_question"
	default:
		return "on_new_input"
	}
}

// Input is a kind of note a thinker consumes.
type Input struct {
	Kind      string
	Optional  bool // the thinker also runs without such a note
	OrderOnly bool // the thinker never reads these notes, see After
	// Scope leaves notes out of the input set and of the inputs alike, so a thinker that reads more than it declares
	// misses notes in a test instead of going stale on a board.
	Scope Scope
}

// Scope says which of the visible notes of a kind are input (docs/adr/0330).
type Scope int

// The scopes of an input.
const (
	All Scope = iota
	// OwnCommits are only the notes whose payload names a commit of the frame: the snapshot, or one of the two of a pair.
	OwnCommits
	// History, in a snapshot frame, are only the commit notes the snapshot can reach: authored up to its commit date,
	// or ancestors of its commit.
	History
)

// String returns the name an error shows.
func (s Scope) String() string {
	switch s {
	case OwnCommits:
		return "own"
	case History:
		return "history"
	default:
		return "all"
	}
}

func inputs(kinds []string, as Input) []Input {
	out := make([]Input, len(kinds))
	for i, name := range kinds {
		out[i] = as
		out[i].Kind = name
	}
	return out
}

// Needs declares kinds without which the thinker does not run.
func Needs(kinds ...string) []Input {
	return inputs(kinds, Input{})
}

// Optional declares kinds the thinker reads when they are there.
func Optional(kinds ...string) []Input {
	return inputs(kinds, Input{Optional: true})
}

// Own declares required kinds of which a run sees only the notes of its own commits, for example its repo.snapshot.
func Own(kinds ...string) []Input {
	return inputs(kinds, Input{Scope: OwnCommits})
}

// After declares optional kinds that a thinker does not read. They place it behind their writers in a round, and a
// change in them makes it run again.
func After(kinds ...string) []Input {
	return inputs(kinds, Input{Optional: true, OrderOnly: true})
}
