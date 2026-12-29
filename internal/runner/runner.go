// Package runner runs the thinkers of a catalogue over a board: one loop for all of them.
//
// Thinkers run in the order of their inputs. A thinker runs exactly once per input set, and there is no cache: the
// board itself remembers in its runs which input set a thinker has already processed. A note that a later thinker
// writes can be new input for an earlier one, so the order is repeated until nothing runs.
package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/usage"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/reviews"
	"github.com/Project-Checky/Checky/internal/status"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const (
	maxPasses      = 10 // over the thinkers in one round
	roundsKept     = 200
	defaultTimeout = 30 * time.Minute
)

// Options say what a round works on. Repo, Board, Thinkers and Gateway are required.
type Options struct {
	Repo     *config.Repo
	Board    *board.Board
	Thinkers []thinker.Registered // the whole catalogue, also when only some of them run
	Gateway  llm.Gateway

	Env     llm.Env // nil: that of the process
	DataDir string  // where the usage log and the kept answers are by default

	MaxStage int      // only thinkers up to this stage run. 0: all
	Only     []string // only these thinkers run. nil: all
	// RecordedFrames works on the frames of the last complete round, as a question or a review does. It needs no clone,
	// and the round does not become the analysis the board describes.
	RecordedFrames bool
	Question       string // the id of the question a round of checky ask answers

	// RecordRuns names the runs of the round in its entry on the board. A round of ask needs it: it takes no lock and
	// overlaps other rounds, so the time does not say which runs are its own (docs/adr/0290).
	RecordRuns bool

	Source  string           // the command that started the round: run, watch, ask, review. "": run
	Status  *status.File     // where a reader follows the round. nil: nowhere
	Retries *Retries         // nil: every unfinished run is tried again
	Say     func(string)     // gets one line per run, for the terminal. nil: nobody
	Log     *slog.Logger     // nil: none
	Now     func() time.Time // for the times on the board. nil: the clock
}

// Runner is one round. Make a new one for the next.
type Runner struct {
	Options

	git     *gitrepo.Repo
	access  thinker.ModelAccess
	usage   *usage.Log
	timeout time.Duration // of a thinker that names none

	order  []thinker.Registered
	active []thinker.Registered
	frames []note.Frame

	ancestors map[string]map[string]bool // snapshot commit -> its commits since the start of the history
	attempted map[string]bool            // run ids this round has looked at
	heldBack  map[string]bool            // thinkers with a run that waits for its retry time
	runIDs    []string                   // the runs this round started
	place     place
	report    Report
}

// place is where in the round the runner is.
type place struct{ pass, step, steps int }

// Report is what a round did.
type Report struct {
	Lines []Line
	// Changed says that a view of the board shows something else than before: a run with output was executed, selected
	// again or retired.
	Changed bool
	// Settled is false when the passes ran out while thinkers still had new input.
	Settled bool
}

// Line is one executed run.
type Line struct {
	Thinker      string
	Frame        string // the label
	Status       board.RunStatus
	Notes        int // written and kept
	Rejected     int
	Seconds      float64
	InputTokens  int
	OutputTokens int
	CostUSD      float64
	Error        string // "": none
}

// NotDone counts the runs that did not end done.
func (r Report) NotDone() int {
	count := 0
	for _, line := range r.Lines {
		if line.Status != board.Done {
			count++
		}
	}
	return count
}

// CostUSD returns what all runs have cost.
func (r Report) CostUSD() float64 {
	total := 0.0
	for _, line := range r.Lines {
		total += line.CostUSD
	}
	return total
}

// New checks the catalogue and resolves the frames of a round. A runner that is not run must be closed.
func New(ctx context.Context, options Options) (*Runner, error) {
	r := &Runner{
		Options: options, ancestors: make(map[string]map[string]bool), attempted: make(map[string]bool), heldBack: make(map[string]bool),
	}
	r.setDefaults()
	var err error
	if r.timeout, err = timeoutFrom(r.Env); err != nil {
		return nil, err
	}
	if r.access, err = thinker.NewModelAccess(r.Gateway, r.Env, r.DataDir); err != nil {
		return nil, err
	}
	if r.usage, err = usage.FromEnv(r.Env, r.DataDir); err != nil {
		return nil, err
	}
	kept, dropped := thinker.DropStarved(r.Thinkers)
	if r.order, err = thinker.Order(kept); err != nil {
		return nil, err
	}
	if len(dropped) > 0 {
		r.Say("left out, an input kind has no writer: " + strings.Join(dropped, ", "))
	}
	for _, t := range r.order {
		if (r.MaxStage == 0 || t.Manifest.Stage <= r.MaxStage) && (r.Only == nil || slices.Contains(r.Only, t.Manifest.ID)) {
			r.active = append(r.active, t)
		}
	}
	if err := r.openHistory(ctx); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Runner) setDefaults() {
	r.Source = cmp.Or(r.Source, "run")
	if r.Env == nil {
		r.Env = os.Getenv
	}
	if r.Say == nil {
		r.Say = func(string) {}
	}
	if r.Log == nil {
		r.Log = slog.New(slog.DiscardHandler)
	}
	if r.Now == nil {
		r.Now = time.Now
	}
}

func timeoutFrom(env llm.Env) (time.Duration, error) {
	const name = "CHECKY_THINKER_TIMEOUT_SECONDS"
	value := env(name)
	if value == "" {
		return defaultTimeout, nil
	}
	seconds, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("%s must be a whole number of seconds, not %q", name, value)
	}
	return time.Duration(seconds) * time.Second, nil
}

func (r *Runner) openHistory(ctx context.Context) error {
	if r.RecordedFrames {
		r.git = gitrepo.New(r.Repo.Path)
		found, err := r.Board.Meta(ctx, board.MetaFrames, &r.frames)
		if err == nil && !found {
			err = errors.New("the board holds no completed analysis")
		}
		return err
	}
	git, err := gitrepo.Open(r.Repo.Path)
	if err != nil {
		return err
	}
	r.git = git
	if r.frames, err = ResolveFrames(ctx, r.Repo, git); err != nil {
		return errors.Join(err, git.Close())
	}
	return nil
}

// Frames returns the frames of the round.
func (r *Runner) Frames() []note.Frame { return r.frames }

// Order returns the thinkers of the catalogue in run order, without the ones left out.
func (r *Runner) Order() []thinker.Registered { return r.order }

// Close ends the Git process of a runner. Run does it too.
func (r *Runner) Close() error { return r.git.Close() }

// Run runs the thinkers until none has a new input set. The report is complete up to an error. An error of a thinker
// is no error of the round, it stands in its line. The end of ctx is: the run under way is recorded, and what a model
// thinker has paid for is kept. Whoever gets the error writes it to the log.
func (r *Runner) Run(ctx context.Context) (Report, error) {
	started := isotime.Format(r.Now())
	r.logf(slog.LevelInfo, "round started by %s, %d thinkers, %d frames, models %s", r.Source, len(r.active), len(r.frames), r.Gateway.Mode())
	budget := r.budget()
	r.Status.Update(func(s *status.State) {
		*s = status.State{
			State: status.Running, Source: r.Source, RoundStartedAt: started, Round: 1, Budget: budget, Interval: s.Interval, Last: s.Last,
		}
	})
	stop := r.Status.KeepAlive(status.BeatEvery)
	err := thinker.Safely(func() error { return r.round(ctx) }) // whatever breaks, the round is recorded and Git ends
	stop()
	if err != nil && ctx.Err() != nil {
		err = &StoppedError{Cause: context.Cause(ctx)}
	}
	// also after a stop: what was paid for is recorded, and a reader must not take a dead round for a running one
	err = errors.Join(err, r.end(context.WithoutCancel(ctx), started), r.git.Close())
	r.logf(slog.LevelInfo, "round by %s ended, %d runs, %d not done, %.4f USD", r.Source, len(r.report.Lines), r.report.NotDone(), r.report.CostUSD())
	if err != nil {
		r.Status.Fail(textutil.Truncate(textutil.FirstLine(err.Error()), 400))
		return r.report, err
	}
	budget = r.budget()
	r.Status.Update(func(s *status.State) {
		s.State, s.Current, s.FinishedAt, s.Budget = status.Idle, nil, new(isotime.Format(r.Now())), budget
	})
	return r.report, nil
}

// Round is what the board remembers of a round that ran something, under board.MetaRounds.
type Round struct {
	ID         string `json:"id"`
	Source     string `json:"source"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
	// Runs are the ids of its runs, see Options.RecordRuns.
	Runs []string `json:"runs,omitzero"`
}

// end gives back what the thinkers hold and records the round, so a view can say what each one cost.
func (r *Runner) end(ctx context.Context, started string) error {
	for _, t := range r.order {
		if holder, ok := t.Thinker.(thinker.RoundEnder); ok {
			holder.EndRound()
		}
	}
	if len(r.report.Lines) == 0 {
		return nil
	}
	entry := Round{ID: started, Source: r.Source, StartedAt: started, FinishedAt: isotime.Format(r.Now())}
	if r.RecordRuns {
		entry.Runs = r.runIDs
	}
	return r.Board.Update(ctx, func(tx *board.Tx) error {
		var rounds []Round
		if _, err := tx.Meta(ctx, board.MetaRounds, &rounds); err != nil {
			return err
		}
		rounds = append(rounds, entry)
		return tx.SetMeta(ctx, board.MetaRounds, rounds[max(0, len(rounds)-roundsKept):])
	})
}

func (r *Runner) round(ctx context.Context) error {
	if err := r.chooseAnalysis(ctx); err != nil {
		return err
	}
	if err := r.repeat(ctx); err != nil {
		return err
	}
	if !r.RecordedFrames {
		// The board remembers the frames and thinkers of this analysis, and the export describes these frames. A round of
		// only some thinkers does not hide the others.
		err := r.Board.Update(ctx, func(tx *board.Tx) error {
			return errors.Join(tx.SetMeta(ctx, board.MetaFrames, r.frames), tx.SetMeta(ctx, board.MetaThinkers, r.Writers()))
		})
		if err != nil {
			return err
		}
	}
	return r.followReviews(ctx)
}

// chooseAnalysis makes the runs of the frames and thinkers of this analysis the current ones.
//
// The runner reads the board that way from now on. Every other reader keeps the state of the last complete round until
// this one has ended: a round that moves the head would show a head without findings for its whole length, and one
// that is stopped would leave the board like that (docs/adr/0316). A thinker that was left out is not among them: its
// old output must go.
func (r *Runner) chooseAnalysis(ctx context.Context) error {
	if !r.RecordedFrames {
		keys := make([]string, len(r.frames))
		for i, f := range r.frames {
			keys[i] = f.Key
		}
		r.Board.LookAhead(keys, r.Writers())
		return nil
	}
	// A command runs a thinker the last analysis did not have, for example answer.agent: its output is current from now on.
	return r.Board.Update(ctx, func(tx *board.Tx) error {
		var recorded []string
		if found, err := tx.Meta(ctx, board.MetaThinkers, &recorded); err != nil || !found || len(recorded) == 0 {
			return err
		}
		var missing []string
		for _, t := range r.active {
			if !slices.Contains(recorded, t.Manifest.ID) {
				missing = append(missing, t.Manifest.ID)
			}
		}
		if len(missing) == 0 {
			return nil
		}
		slices.Sort(missing)
		return tx.SetMeta(ctx, board.MetaThinkers, append(recorded, missing...))
	})
}

// Writers returns the ids of everything that writes to the board, sorted. The board keeps those of the last round under
// board.MetaThinkers.
func (r *Runner) Writers() []string {
	var ids []string
	for _, t := range r.order {
		ids = append(ids, t.Manifest.ID)
	}
	for _, w := range thinker.ExternalWriters() {
		ids = append(ids, w.ID)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

// repeat runs the order again and again until a pass changes nothing.
func (r *Runner) repeat(ctx context.Context) error {
	type step struct {
		thinker thinker.Registered
		frame   note.Frame
	}
	var steps []step
	for _, t := range r.active {
		for _, f := range r.frames {
			if f.Type == t.Manifest.Frame && (!f.Light || t.Manifest.Detail == thinker.AllFrames) {
				steps = append(steps, step{t, f})
			}
		}
	}
	for pass := range maxPasses {
		changed, before := false, len(r.report.Lines)
		for i, s := range steps {
			r.place = place{pass: pass + 1, step: i + 1, steps: len(steps)}
			ran, err := r.step(ctx, s.thinker, s.frame)
			if err != nil {
				return err
			}
			changed = changed || ran
		}
		if !changed {
			r.report.Settled = true
			return nil
		}
		if pass == maxPasses-1 {
			// later thinkers may not have seen the output of this pass yet
			r.Say(fmt.Sprintf("not settled after %d rounds, the last one still ran: %s. Run again.", maxPasses, r.ranSince(before)))
		}
	}
	return nil
}

func (r *Runner) ranSince(line int) string {
	var ids []string
	for _, l := range r.report.Lines[line:] {
		ids = append(ids, l.Thinker)
	}
	slices.Sort(ids)
	return cmp.Or(strings.Join(slices.Compact(ids), ", "), "reused runs")
}

// followReviews remembers that this round took every verdict on the board into account: all thinkers behind the reviews
// were part of it, and none of them stopped early or waited for its retry time. checky review shows a verdict at once
// and leaves the rest to such a round (docs/adr/0270, 0297).
func (r *Runner) followReviews(ctx context.Context) error {
	behind := reviews.Affected(r.order)
	if len(behind) == 0 {
		return nil
	}
	part := 0
	for _, t := range r.active {
		if behind[t.Manifest.ID] {
			part++
		}
	}
	if part < len(behind) {
		return nil
	}
	for id := range r.heldBack {
		if behind[id] {
			return nil
		}
	}
	for _, line := range r.report.Lines {
		if behind[line.Thinker] && line.Status != board.Done {
			return nil
		}
	}
	last, err := reviews.LastLine(ctx, r.Board)
	if err != nil {
		return err
	}
	return r.Board.SetMeta(ctx, reviews.MetaFollowed, last)
}

func (r *Runner) budget() map[string]usage.State {
	if r.Status == nil {
		return nil
	}
	states, err := r.usage.States()
	if err != nil { // the reader misses the budget, the round goes on
		r.Log.Warn("the usage log cannot be read", "error", err)
	}
	return states
}

// logf writes a line about the repository to the log file.
func (r *Runner) logf(level slog.Level, format string, args ...any) {
	r.Log.Log(context.Background(), level, r.Repo.Name+": "+fmt.Sprintf(format, args...))
}
