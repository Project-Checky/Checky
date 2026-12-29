package export

import (
	"slices"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// rejectionsShown is how many refused items of a run the manifest holds.
const rejectionsShown = 20

// round is a round that ran something: who started it and when.
type round struct {
	ID         string   `json:"id"`
	Source     string   `json:"source"`
	StartedAt  string   `json:"started_at"`
	FinishedAt string   `json:"finished_at"`
	Runs       []string `json:"runs,omitzero"` // only a round of a question has them. They stay on the board
}

// roundOf returns a function that names the round a run started in, nil for a run from before rounds were recorded.
//
// A round of a question names its runs: it takes no lock and overlaps the other rounds (docs/adr/0290). Those hold the
// board lock, so they never overlap each other, and the window of time places their runs.
func roundOf(rounds []round) func(board.Run) *string {
	named := make(map[string]string)
	for _, r := range rounds {
		for _, run := range r.Runs {
			named[run] = r.ID
		}
	}
	return func(run board.Run) *string {
		if id, found := named[run.ID]; found {
			return &id
		}
		for _, r := range slices.Backward(rounds) {
			if r.Runs == nil && r.StartedAt <= run.StartedAt && run.StartedAt <= r.FinishedAt {
				return &r.ID
			}
		}
		return nil
	}
}

// shownRounds returns the rounds without the ids of their runs: a run names its round.
func shownRounds(rounds []round) []round {
	out := slices.Clone(rounds)
	for i := range out {
		out[i].Runs = nil
	}
	return out
}

// shownRun is a run as the Runs page lists it.
type shownRun struct {
	Thinker      string           `json:"thinker"`
	Version      string           `json:"version"`
	Type         string           `json:"type"`
	Frame        string           `json:"frame"` // the label
	FrameKey     string           `json:"frame_key"`
	Status       board.RunStatus  `json:"status"`
	InputTokens  int              `json:"input_tokens"`
	OutputTokens int              `json:"output_tokens"`
	CostUSD      float64          `json:"cost_usd"`
	Model        *string          `json:"model"`
	Notes        int              `json:"notes"`
	Rejected     int              `json:"rejected"`
	Rejections   []note.Rejection `json:"rejections"` // the first ones
	Error        *string          `json:"error"`      // its first line
	Current      bool             `json:"current"`
	StartedAt    string           `json:"started_at"`
	FinishedAt   *string          `json:"finished_at"`
	Round        *string          `json:"round"`
}

func shownRuns(runs []board.Run, current board.IDs, rounds []round) []shownRun {
	place := roundOf(rounds)
	out := make([]shownRun, 0, len(runs))
	for _, r := range runs {
		shown := shownRun{
			Thinker: r.Thinker, Version: r.Version, Type: r.Type, Frame: r.Frame.Label, FrameKey: r.Frame.Key, Status: r.Status,
			InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, CostUSD: r.CostUSD, Model: orNull(r.Model),
			Notes: len(r.OutputIDs), Rejected: len(r.Rejected), Rejections: shownRejections(r.Rejected),
			Current: current.Has(r.ID), StartedAt: r.StartedAt, FinishedAt: orNull(r.FinishedAt), Round: place(r),
		}
		if r.Error != "" {
			shown.Error = &textutil.Lines(r.Error)[0]
		}
		out = append(out, shown)
	}
	return out
}

// tokens is what model calls have used.
type tokens struct {
	Input   int     `json:"input_tokens"`
	Output  int     `json:"output_tokens"`
	CostUSD float64 `json:"cost_usd"`
}

func (t *tokens) add(r board.Run) {
	t.Input += r.InputTokens
	t.Output += r.OutputTokens
	t.CostUSD = textutil.Round(t.CostUSD+r.CostUSD, 6)
}

// tally is what a number of runs have used.
type tally struct {
	tokens

	Runs int `json:"runs"`
}

func (t *tally) add(r board.Run) {
	t.Runs++
	t.tokens.add(r)
}

// spending is everything ever spent on a board.
type spending struct {
	tokens

	ByThinker map[string]*tally `json:"by_thinker"`
	ByModel   map[string]*tally `json:"by_model"` // only runs that used tokens
}

// spendingOf returns everything the runs have used, and what the analysis that is shown has: without replaced runs and
// failed attempts.
func spendingOf(runs []board.Run, current board.IDs) (total spending, analysis tally) {
	total = spending{ByThinker: make(map[string]*tally), ByModel: make(map[string]*tally)}
	count := func(by map[string]*tally, name string, r board.Run) {
		if by[name] == nil {
			by[name] = &tally{}
		}
		by[name].add(r)
	}
	for _, r := range runs {
		total.add(r)
		if current.Has(r.ID) {
			analysis.add(r)
		}
		count(total.ByThinker, r.Thinker, r)
		if r.Model != "" && (r.InputTokens > 0 || r.OutputTokens > 0) {
			count(total.ByModel, r.Model, r)
		}
	}
	return total, analysis
}

// orNull returns nil, which the file shows as null, for a text that is not set.
func orNull(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// shownRejections returns the first refused items. The summary of a kind that stays on the board stays there too.
func shownRejections(all []note.Rejection) []note.Rejection {
	shown := slices.Clone(all[:min(len(all), rejectionsShown)])
	for i, r := range shown {
		if _, known := kind.Lookup(r.Kind); known && kind.AudienceOf(r.Kind) == kind.BoardOnly {
			shown[i].Summary = ""
		}
	}
	return shown
}
