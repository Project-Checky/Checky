// Package round holds what the commands do around a round of the analysis: watch keeps a repository up to date, rebuild
// starts it again from nothing, restore switches back.
//
// A Setup is what every such command works with. The packages ask, review and demo build on it too.
package round

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/Project-Checky/Checky/internal/backup"
	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/config/logfile"
	"github.com/Project-Checky/Checky/internal/export"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/usage"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/status"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// Setup is what a command works with. Dirs, Thinkers and Models are required.
type Setup struct {
	Dirs config.Dirs // Results is the folder of the export and of the status file

	// Thinkers returns the whole catalogue. It is called for every round, because some thinkers keep what they prepared
	// until their round ends.
	Thinkers func() ([]thinker.Registered, error)
	// Models opens the gateway with the keys, the usage log and the budgets of an environment.
	Models func(llm.Env) (llm.Gateway, error)

	// SwitchedOff returns the features that do not run, for the export. nil: none.
	SwitchedOff func() ([]export.SwitchedOff, error)
	// BrokenPlugins returns the plugins that do not work, for the export. nil: none.
	BrokenPlugins func() ([]export.BrokenPlugin, error)
	// SkipEndpoints returns the endpoints of GitHub that are not needed. nil: none.
	SkipEndpoints func() ([]string, error)

	Env     llm.Env          // nil: that of the process
	Sources *Sources         // where rounds get new data from. nil: Git and GitHub
	Say     func(string)     // what the command does, line by line. nil: nobody
	Warn    func(string)     // what goes beside that, for stderr. nil: nobody
	Log     *slog.Logger     // nil: none
	Now     func() time.Time // nil: the clock
}

// WithDefaults returns the setup with every optional field filled in. The functions of this package call it themselves.
func (s Setup) WithDefaults() Setup {
	if s.Env == nil {
		s.Env = os.Getenv
	}
	if s.Say == nil {
		s.Say = func(string) {}
	}
	if s.Warn == nil {
		s.Warn = func(string) {}
	}
	if s.Log == nil {
		s.Log = slog.New(slog.DiscardHandler)
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	if s.Sources == nil {
		s.Sources = newSources(s.Env, s.Log, s.SkipEndpoints)
	}
	return s
}

// NoModelsError says that a command cannot start because no model can be called, for example without a key.
type NoModelsError struct {
	Err error
}

func (e *NoModelsError) Error() string {
	return e.Err.Error() + ". Run with --llm off or --llm fake."
}

// Unwrap returns why there is no model.
func (e *NoModelsError) Unwrap() error { return e.Err }

// Gateway opens the gateway of a round. The error is a *NoModelsError when no model can be called.
func (s Setup) Gateway() (llm.Gateway, error) {
	gateway, err := s.Models(s.Env)
	if errors.Is(err, llm.ErrUnavailable) {
		return nil, &NoModelsError{Err: err}
	}
	return gateway, err
}

// InputError is an argument of a command that is refused before anything is written.
type InputError struct {
	Reason string
}

func (e *InputError) Error() string { return e.Reason }

// Exporter returns what writes the exports of this setup.
func (s Setup) Exporter() (*export.Exporter, error) {
	thinkers, err := s.Thinkers()
	if err != nil {
		return nil, err
	}
	var off []export.SwitchedOff
	if s.SwitchedOff != nil {
		if off, err = s.SwitchedOff(); err != nil {
			return nil, err
		}
	}
	var broken []export.BrokenPlugin
	if s.BrokenPlugins != nil {
		if broken, err = s.BrokenPlugins(); err != nil {
			return nil, err
		}
	}
	return export.New(export.Options{
		Results: s.Dirs.Results, Thinkers: thinkers, SwitchedOff: off, BrokenPlugins: broken, Now: s.Now,
		Budget: func() (any, error) { return s.budget() },
		Backups: func(repo string) ([]backup.Backup, error) {
			return backup.In(s.Dirs.Data, repo).List()
		},
	}), nil
}

func (s Setup) budget() (map[string]usage.State, error) {
	log, err := usage.FromEnv(s.Env, s.Dirs.Data)
	if err != nil {
		return nil, err
	}
	return log.States()
}

// Runner returns a round with the settings every command shares filled into options.
func (s Setup) Runner(ctx context.Context, options runner.Options) (*runner.Runner, error) {
	if options.Thinkers == nil {
		var err error
		if options.Thinkers, err = s.Thinkers(); err != nil {
			return nil, err
		}
	}
	options.Env, options.DataDir, options.Now = s.Env, s.Dirs.Data, s.Now
	options.Log = logfile.Part(s.Log, "runner")
	return runner.New(ctx, options)
}

// StatusFile returns the status file of a repository, empty until something is written.
func (s Setup) StatusFile(repo string) *status.File {
	return status.New(export.StatusPath(s.Dirs.Results, repo))
}

// WithBoard opens the board at path under its lock, so no other command but a question works on it meanwhile. onWait is
// called once when another one does.
func WithBoard(ctx context.Context, path string, onWait func(), work func(*board.Board) error) (err error) {
	lock, err := board.Lock(ctx, path, onWait)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Release()) }()
	b, err := board.Open(ctx, path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, b.Close()) }()
	return work(b)
}

// Waiting returns a function that says once that another command holds the board.
func Waiting(tell func(string), repo string) func() {
	return func() { tell("Waiting for another command on " + repo + ".") }
}

// NoAnalysisError says that a board holds no completed analysis of a repository.
type NoAnalysisError struct {
	Repo  string
	Board string
	// Moving is set when a rebuild or a restore moves the files of the board at this moment.
	Moving bool
}

func (e *NoAnalysisError) Error() string {
	if e.Moving {
		return fmt.Sprintf("No completed analysis for %s at %s right now: its board is being set aside or put back.", e.Repo, e.Board)
	}
	return fmt.Sprintf("No completed analysis for %s at %s. Run checky run for this repository first.", e.Repo, e.Board)
}

// RequireAnalysis returns a *NoAnalysisError unless the board at path holds an analysis of the repository. It writes
// nothing, also not beside the board.
func RequireAnalysis(ctx context.Context, repo, path string) error {
	found, err := analysed(ctx, repo, path)
	if ctx.Err() != nil {
		return Stopped(ctx)
	}
	if err != nil || !found { // a file that is missing or no board of this version holds none either
		return &NoAnalysisError{Repo: repo, Board: path}
	}
	return nil
}

func analysed(ctx context.Context, repo, path string) (found bool, err error) {
	b, err := board.OpenReadOnly(ctx, path)
	if err != nil {
		return false, err
	}
	defer func() { err = errors.Join(err, b.Close()) }()
	var name string
	if _, err := b.Meta(ctx, board.MetaRepo, &name); err != nil || name != repo {
		return false, err
	}
	if frames, err := recordedFrames(ctx, b.Reader); err != nil || len(frames) == 0 {
		return false, err
	}
	current, err := b.CurrentRunIDs(ctx)
	if err != nil {
		return false, err
	}
	runs, err := b.Runs(ctx)
	if err != nil {
		return false, err
	}
	// a board that holds nothing but questions was never analysed
	return slices.ContainsFunc(runs, func(r board.Run) bool { return current.Has(r.ID) && !isCommand(r.Thinker) }), nil
}

// isCommand reports whether a command and no thinker writes under this id.
func isCommand(id string) bool {
	return slices.ContainsFunc(thinker.ExternalWriters(), func(w thinker.ExternalWriter) bool { return w.ID == id })
}

// Usage is what the runs of a command have used.
type Usage struct {
	InputTokens  int     `json:"input_tokens"`
	OutputTokens int     `json:"output_tokens"`
	CostUSD      float64 `json:"cost_usd"`
}

// UsageOf adds up what some runs have used.
func UsageOf(lines []runner.Line) Usage {
	var total Usage
	var costs []float64
	for _, line := range lines {
		total.InputTokens += line.InputTokens
		total.OutputTokens += line.OutputTokens
		costs = append(costs, line.CostUSD)
	}
	total.CostUSD = textutil.Round(textutil.Sum(costs), 6)
	return total
}

// Stopped returns the error of a command whose context has ended.
func Stopped(ctx context.Context) error {
	return &runner.StoppedError{Cause: context.Cause(ctx)}
}

// LogBroken writes the error that ended a command to the log file, with the place in the code for a panic. A stop is no
// failure. Only the one that handles the error calls it, so a failure is one line.
func (s Setup) LogBroken(part, message string, err error) {
	log, attrs := logfile.Part(s.WithDefaults().Log, part), []any{"error", err}
	if broken, ok := errors.AsType[*thinker.PanicError](err); ok {
		attrs = append(attrs, "stack", string(broken.Stack))
	}
	if _, stopped := errors.AsType[*runner.StoppedError](err); stopped {
		log.Info(message, attrs...)
		return
	}
	log.Error(message, attrs...)
}

// firstLine returns the first line of an error text, short enough for the status file.
func firstLine(err error) string {
	return textutil.Truncate(textutil.FirstLine(err.Error()), 400)
}

func (s Setup) time() string { return isotime.Format(s.Now()) }
