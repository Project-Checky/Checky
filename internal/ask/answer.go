package ask

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/round"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinkers/answer"
	"github.com/Project-Checky/Checky/internal/view"
)

// Result is what the dashboard needs to show an answer.
type Result struct {
	Question  *note.Exported  `json:"question"`
	Answer    *note.Exported  `json:"answer"`    // also the note that remembers a question without an answer (docs/adr/0182)
	Notes     []note.Exported `json:"notes"`     // that the answer shows
	Relations []note.Relation `json:"relations"` // of the answer
	Error     *string         `json:"error"`     // why there is no answer
	Usage     round.Usage     `json:"usage"`

	board  *board.Board
	frames []note.Frame // of the analysis. nil: the agent did not run
}

func (r *Result) fail(reason string) { r.Error = &reason }

// answer writes the question, runs answer.agent and collects what came out.
func (a Asker) answer(ctx context.Context, b *board.Board, q Question) (*Result, error) {
	result := &Result{board: b}
	asked, refused, err := write(ctx, b, a.Repo.Name, isotime.Format(a.Setup.Now()), q)
	if err != nil {
		return nil, err
	}
	if asked == nil {
		result.fail("the question was refused: " + refused)
		return result, nil
	}
	result.Question = new(asked.Export())
	r, err := a.runnerFor(ctx, b, asked.ID)
	if ctx.Err() != nil {
		return nil, round.Stopped(ctx)
	}
	if err != nil {
		result.fail(err.Error())
		return result, nil
	}
	report, err := r.Run(ctx)
	if err != nil {
		a.Setup.LogBroken("ask", a.Repo.Name+": round of the question broke", err)
		return nil, err
	}
	var lines []runner.Line
	for _, line := range report.Lines {
		if line.Thinker == answer.AgentID {
			lines = append(lines, line)
		}
	}
	result.frames, result.Usage = r.Frames(), round.UsageOf(lines)
	if err := result.collect(ctx, lines); err != nil {
		return nil, err
	}
	return result, nil
}

// runnerFor returns the round that answers this question. Other open questions belong to their own commands or to the
// analysis. The agent runs a second time after the answer, without a model, to take over the answers that other
// questions got meanwhile.
func (a Asker) runnerFor(ctx context.Context, b *board.Board, question string) (*runner.Runner, error) {
	gateway, err := a.Setup.Models(a.Setup.Env)
	if err != nil {
		return nil, err
	}
	return a.Setup.Runner(ctx, runner.Options{
		Repo: a.Repo, Board: b, Gateway: gateway, Only: []string{answer.AgentID}, RecordedFrames: true, Question: question,
		RecordRuns: true, Source: "ask",
	})
}

func (r *Result) collect(ctx context.Context, lines []runner.Line) error {
	found, current, err := findAnswer(ctx, r.board, r.Question.ID)
	if err != nil {
		return err
	}
	if found == nil {
		reason, err := whyNoAnswer(ctx, r.board, lines)
		if err != nil {
			return err
		}
		r.fail(reason)
		return nil
	}
	r.Answer = new(found.Export())
	payload, err := note.PayloadOf[kind.Answer](found)
	if err != nil {
		return err
	}
	if payload.Error != "" {
		r.fail(payload.Error)
	}
	if r.Relations, err = r.board.Outgoing(ctx, found.ID, board.RelationQuery{History: !current}); err != nil {
		return err
	}
	var shown []string
	for _, relation := range r.Relations {
		if relation.Type == note.RelatesTo {
			shown = append(shown, relation.Dst)
		}
	}
	notes, err := r.board.GetMany(ctx, shown)
	if err != nil {
		return err
	}
	for _, n := range notes {
		r.Notes = append(r.Notes, n.Export())
	}
	return nil
}

// findAnswer returns the answer to a question, nil without one. When a run for another question became current just now
// without it, the answer is still this one: the next run of the agent takes it over.
func findAnswer(ctx context.Context, b *board.Board, question string) (found *note.Note, current bool, err error) {
	relations, err := b.Incoming(ctx, question, board.RelationQuery{Type: note.Answers, History: true})
	if err != nil {
		return nil, false, err
	}
	ids := make([]string, len(relations))
	for i, relation := range relations {
		ids[i] = relation.Src
	}
	notes, err := b.GetMany(ctx, ids)
	if err != nil {
		return nil, false, err
	}
	shown, err := b.CurrentNoteIDs(ctx)
	if err != nil {
		return nil, false, err
	}
	for _, n := range notes {
		if n.Thinker == answer.AgentID && (shown.Has(n.ID) || !current) {
			found, current = n, shown.Has(n.ID)
		}
	}
	return found, current, nil
}

func whyNoAnswer(ctx context.Context, b *board.Board, lines []runner.Line) (string, error) {
	if len(lines) == 0 {
		return answer.AgentID + " did not run", nil
	}
	reason := ""
	for _, line := range lines {
		if line.Error != "" {
			reason = fmt.Sprintf("%s %s: %s", answer.AgentID, line.Status, textutil.FirstLine(line.Error))
		}
	}
	if reason != "" {
		return reason, nil
	}
	runs, err := b.Runs(ctx)
	if err != nil {
		return "", err
	}
	reason = answer.AgentID + " wrote no answer"
	for _, run := range runs {
		if run.Thinker == answer.AgentID && len(run.Rejected) > 0 {
			reason = run.Rejected[len(run.Rejected)-1].Reason
		}
	}
	return reason, nil
}

// block is the part of a view block that the text shows.
type block struct {
	Component string      `json:"component"`
	Text      *string     `json:"text"`
	Query     *view.Query `json:"query"`
	Notes     []string    `json:"notes"`
	Note      *string     `json:"note"`
}

// Text returns the answer for a terminal. Call it while the result is shown: it asks the board what the queries of the
// answer find.
func (r *Result) Text(ctx context.Context) (string, error) {
	var out strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }
	if r.Question == nil {
		line("No question.")
	} else {
		line("%s", r.Question.Summary) // "Question: " and the text
	}
	if r.Answer == nil || r.Error != nil {
		line("No answer: %s", *r.Error)
		return out.String(), nil
	}
	var payload kind.Answer
	if err := json.Unmarshal(r.Answer.Payload, &payload); err != nil {
		return "", fmt.Errorf("read the answer: %w", err)
	}
	line("Answer: %s (persona %s, intent %s, %s)", payload.Title, payload.Persona, payload.Intent, payload.Model)
	summaries := make(map[string]string)
	for _, n := range r.Notes {
		summaries[n.ID] = n.Summary
	}
	for i, object := range payload.Blocks {
		b, err := kind.DecodeObject[block](object)
		if err != nil {
			return "", err
		}
		line("%d. %s", i+1, b.Component)
		if b.Text != nil {
			line("   %s", *b.Text)
		}
		if b.Query != nil {
			text, err := r.describe(ctx, *b.Query)
			if err != nil {
				return "", err
			}
			line("   %s", text)
		}
		if b.Note != nil {
			b.Notes = append(b.Notes, *b.Note)
		}
		for _, id := range b.Notes {
			summary, known := summaries[id]
			if !known {
				summary = id
			}
			line("   - %s", summary)
		}
	}
	line("tokens in %d out %d, cost %s USD", r.Usage.InputTokens, r.Usage.OutputTokens, textutil.Fixed(r.Usage.CostUSD, 4))
	return out.String(), nil
}

// describe says what a query finds: "4 notes of metric.value {"metric":"module.instability"}".
func (r *Result) describe(ctx context.Context, q view.Query) (string, error) {
	found, err := view.RunQuery(ctx, r.board, q, r.frames)
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf("%d notes of %s", len(found), q.Kind)
	if q.Where == nil {
		return text, nil
	}
	where, err := json.Marshal(q.Where, json.Deterministic(true))
	if err != nil {
		return "", fmt.Errorf("write a query: %w", err)
	}
	return text + " " + string(where), nil
}
