// Package review records what a human says about a derived decision, and applies it.
//
// It works in three steps and says after each one where it stands, so a caller need not wait for the slow part:
//
//  1. recorded: the verdict is one more line in the review log of the repository, see package reviews. This needs no
//     lock on the board, so it is done at once, also while another command works on the board.
//  2. applied: feed.reviews reads the log and adr.retro freezes or drops the decision, and the export is written. This
//     step asks adr.retro nothing new, so it calls no model and a reload shows the verdict after a moment.
//  3. done: the command has ended. By default nothing more ran: the thinkers that depend on decisions (rules, drift
//     verdicts, judgments, topics) wait, and the export says how many decisions wait. They follow with checky
//     apply-reviews, with a checky run, or with the next commit that checky watch sees. With CHECKY_REVIEW_APPLY=now they
//     run in this step instead, which calls models and can take minutes. The follow-up, in either way, lets adr.retro
//     ask the occasions that are open: new drafts can show new problems (docs/adr/0234, 0270).
package review

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/reviews"
	"github.com/Project-Checky/Checky/internal/round"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/status"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// Reviewer applies verdicts to the board of one repository.
type Reviewer struct {
	Setup  round.Setup
	Repo   *config.Repo
	Board  string // the path of the board
	Export bool   // write the export, so a reload shows the verdict
}

// Verdict is what a human says about a derived decision.
type Verdict struct {
	ADRID        string
	Verdict      string // one of reviews.Verdicts
	Reviewer     string
	Comment      string
	Reason       string // corrected: the reason of the decision in the words of the reviewer
	Alternatives string // corrected: the options that were considered
	Ground       string // rejected: "" or one of reviews.Grounds
}

// Phase is how far a verdict has come.
type Phase string

// The phases of a verdict, in their order.
const (
	Recorded Phase = "recorded"
	Applied  Phase = "applied"
	Done     Phase = "done"
)

// Run is a run a verdict has caused.
type Run struct {
	Thinker string          `json:"thinker"`
	Frame   string          `json:"frame"` // the label
	Status  board.RunStatus `json:"status"`
}

// Step says where a verdict stands. Runs and Usage are nil until something could run.
type Step struct {
	Phase   Phase        `json:"phase"`
	ADRID   string       `json:"adr_id"`
	Verdict string       `json:"verdict"`
	Error   *string      `json:"error"`
	Runs    []Run        `json:"runs,omitzero"`
	Usage   *round.Usage `json:"usage,omitzero"`
}

// Review records a verdict and applies it. say gets every step when it is reached; the last one is returned too. A step
// with an Error is the last one: the verdict was not recorded, or the board does not show it.
//
// The error is a *round.InputError for a verdict that cannot be given and a *round.NoAnalysisError for a board without an
// analysis. Nothing was recorded then.
func (r Reviewer) Review(ctx context.Context, v Verdict, say func(Step)) (Step, error) {
	r = r.prepared()
	step := Step{Phase: Recorded, ADRID: v.ADRID, Verdict: v.Verdict}
	v, err := v.checked()
	if err != nil {
		return step, err
	}
	if err := round.RequireAnalysis(ctx, r.Repo.Name, r.Board); err != nil {
		return step, err
	}
	mode, err := round.ApplyModeOf(r.Repo, r.Setup.Env) // a wrong setting stops the command before the verdict is recorded
	if err != nil {
		return step, err
	}
	problem, err := r.record(ctx, v)
	if err != nil {
		return step, err
	}
	if problem != "" {
		step.Error = &problem
		say(step)
		return step, nil
	}
	say(step)
	err = round.WithBoard(ctx, r.Board, round.Waiting(r.Setup.Warn, r.Repo.Name), func(b *board.Board) error {
		step, err = r.apply(ctx, b, step, mode, say)
		return err
	})
	if err != nil {
		return step, err
	}
	say(step)
	return step, nil
}

// prepared returns the reviewer with the budget of the reviews.
func (r Reviewer) prepared() Reviewer {
	r.Setup = r.Setup.WithDefaults()
	r.Setup.Env = ownBudget(r.Setup.Env)
	return r
}

// ownBudget lets the verdicts count against a usage log and a budget per day of their own.
//
// The dashboard starts the command with the environment of the Ask page, so without these variables a verdict spends
// from the budget of the questions. CHECKY_REVIEW_USAGE_LOG names the log of the verdicts, and
// CHECKY_REVIEW_BUDGET_<provider>_PER_DAY_USD their budget per provider and UTC day (docs/adr/0240). Each one replaces
// its general variable.
func ownBudget(env llm.Env) llm.Env {
	own := map[string]string{"CHECKY_USAGE_LOG": "CHECKY_REVIEW_USAGE_LOG"}
	for _, provider := range llm.Providers() {
		limit := "BUDGET_" + strings.ToUpper(provider) + "_PER_DAY_USD"
		own["CHECKY_"+limit] = "CHECKY_REVIEW_" + limit
	}
	return func(name string) string {
		if instead := own[name]; instead != "" {
			if value := env(instead); value != "" {
				return value
			}
		}
		return env(name)
	}
}

// checked returns the verdict as it is recorded.
func (v Verdict) checked() (Verdict, error) {
	v.Reviewer, v.Comment = textutil.Collapse(v.Reviewer), textutil.TrimSpace(v.Comment)
	v.Reason, v.Alternatives = textutil.TrimSpace(v.Reason), textutil.TrimSpace(v.Alternatives)
	refuse := func(format string, args ...any) (Verdict, error) {
		return v, &round.InputError{Reason: fmt.Sprintf(format, args...)}
	}
	if !slices.Contains(reviews.Verdicts(), v.Verdict) {
		return refuse("unknown verdict %s, known: %s", v.Verdict, strings.Join(reviews.Verdicts(), ", "))
	}
	if v.Reviewer == "" {
		return refuse("the reviewer has no name")
	}
	if v.Ground != "" && (v.Verdict != kind.ReviewRejected || !slices.Contains(reviews.Grounds(), v.Ground)) {
		return refuse("--ground goes with rejected and is one of: %s", strings.Join(reviews.Grounds(), ", "))
	}
	if v.Verdict == kind.ReviewCorrected && v.Reason == "" && v.Alternatives == "" {
		return refuse("a correction needs --reason or --alternatives")
	}
	return v, nil
}

// apply makes the board and the export show the review log: first what needs no model, then, in the mode Now, the rest.
func (r Reviewer) apply(ctx context.Context, b *board.Board, step Step, mode round.ApplyMode, say func(Step)) (Step, error) {
	step.Phase, step.Runs, step.Usage = Done, []Run{}, new(round.Usage)
	w, err := r.start(ctx, b)
	if ctx.Err() != nil {
		return step, round.Stopped(ctx)
	}
	if err != nil {
		step.Error = new(err.Error())
		return step, nil
	}
	// This step applies the verdict, nothing more: adr.retro keeps and freezes, and asks no occasion that is open, so it
	// calls no model and the page answers at once.
	quick := *r.Repo
	quick.Limits.ADRAsk = false
	rounds := []func() error{
		func() error { return w.run(ctx, &quick, round.ShowVerdict()) },
		func() error { return w.run(ctx, r.Repo, w.behind) },
	}
	if mode != round.Now {
		rounds = rounds[:1]
	}
	for i, run := range rounds {
		if err := run(); err != nil {
			return step, err
		}
		step.Runs, step.Usage = runsOf(w.lines), new(round.UsageOf(w.lines))
		if step.Error, err = notApplied(ctx, b, step.ADRID, step.Verdict, w.lines); err != nil {
			return step, err
		}
		if i == 0 {
			step.Phase = Applied
			say(step)
		}
	}
	step.Phase = Done
	return step, nil
}

// work runs the thinkers behind a verdict, one round after the other.
type work struct {
	Reviewer

	board    *board.Board
	gateway  llm.Gateway
	thinkers []thinker.Registered
	behind   []string     // the thinkers a verdict can change
	status   *status.File // nil without an export: a reader follows a round only where the export is written too
	lines    []runner.Line
}

func (r Reviewer) start(ctx context.Context, b *board.Board) (*work, error) {
	thinkers, err := r.Setup.Thinkers()
	if err != nil {
		return nil, err
	}
	if _, err := thinker.Order(thinkers); err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(thinkers, func(t thinker.Registered) bool { return t.Manifest.ID == "adr.retro" }) {
		return nil, errors.New("the architecture decisions are switched off")
	}
	gateway, err := r.Setup.Models(r.Setup.Env)
	if err != nil {
		return nil, err
	}
	w := &work{
		Reviewer: r, board: b, gateway: gateway, thinkers: thinkers, behind: slices.Sorted(maps.Keys(reviews.Affected(thinkers))),
	}
	if r.Export {
		w.status = r.Setup.StatusFile(r.Repo.Name)
	}
	return w, ctx.Err()
}

func (w *work) run(ctx context.Context, repo *config.Repo, only []string) error {
	one, err := w.Setup.Runner(ctx, runner.Options{
		Repo: repo, Board: w.board, Thinkers: w.thinkers, Gateway: w.gateway, Only: only, RecordedFrames: true, Source: "review", Status: w.status,
	})
	if err != nil {
		return err
	}
	report, err := one.Run(ctx)
	w.lines = append(w.lines, report.Lines...)
	if err != nil {
		w.Setup.LogBroken("review", repo.Name+": round of the review broke", err)
	}
	if err != nil || !w.Export {
		return err
	}
	exporter, err := w.Setup.Exporter()
	if err != nil {
		return err
	}
	_, err = exporter.Export(ctx, w.Repo, w.board, one.Frames())
	return err
}

func runsOf(lines []runner.Line) []Run {
	runs := make([]Run, len(lines))
	for i, line := range lines {
		runs[i] = Run{Thinker: line.Thinker, Frame: line.Frame, Status: line.Status}
	}
	return runs
}

// notApplied says why the board does not show the verdict after a run, nil when it does.
//
// The line is in the log either way. A run that was skipped or refused leaves the decision as it was, and the next checky
// run tries again.
func notApplied(ctx context.Context, b *board.Board, adrID, verdict string, lines []runner.Line) (*string, error) {
	there, confirmed := false, false
	err := eachDecision(ctx, b, adrID, func(d decision) {
		there = true
		confirmed = confirmed || d.Origin == kind.OriginConfirmed
	})
	if err != nil {
		return nil, err
	}
	shown := !confirmed // of a withdrawn verdict a draft may be left
	switch {
	case reviews.Accepts(verdict):
		shown = confirmed
	case verdict == kind.ReviewRejected:
		shown = !there
	}
	if shown {
		return nil, nil
	}
	why, err := whyNotApplied(ctx, b, lines)
	if err != nil {
		return nil, err
	}
	return new("the verdict is in the review log, but the board does not show it yet. " + why), nil
}

func whyNotApplied(ctx context.Context, b *board.Board, lines []runner.Line) (string, error) {
	for _, line := range lines {
		if slices.Contains(round.ShowVerdict(), line.Thinker) && line.Error != "" {
			return fmt.Sprintf("%s %s: %s", line.Thinker, line.Status, textutil.FirstLine(line.Error)), nil
		}
	}
	runs, err := b.Runs(ctx)
	if err != nil {
		return "", err
	}
	why := "adr.retro did not run"
	for _, run := range runs {
		if run.Thinker == "adr.retro" && len(run.Rejected) > 0 {
			why = "adr.retro refused the decision: " + run.Rejected[len(run.Rejected)-1].Reason
		}
	}
	return why, nil
}

// Text returns the last step of a verdict for a terminal.
func (s Step) Text(reviewer string) string {
	switch {
	case s.Error != nil && s.Phase == Recorded:
		return "Not recorded: " + *s.Error
	case s.Error != nil:
		return "Not applied: " + *s.Error
	}
	return fmt.Sprintf("%s %s %s. Ran again: %s.", reviewer, s.Verdict, s.ADRID, ranAgain(s.Runs))
}

func ranAgain(runs []Run) string {
	if len(runs) == 0 {
		return "nothing"
	}
	ids := make([]string, len(runs))
	for i, run := range runs {
		ids[i] = run.Thinker
	}
	slices.Sort(ids)
	return strings.Join(slices.Compact(ids), ", ")
}
