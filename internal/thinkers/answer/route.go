package answer

import (
	"context"
	"fmt"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

const (
	reuseThreshold  = 0.8 // how likely an existing answer must fit the new question
	reuseCandidates = 5
)

// intents are what a question can be about.
var intents = []llm.Option{
	{Name: "briefing", Description: "what matters now, without a narrower topic"},
	{Name: "findings", Description: "problems, risks or what to fix"},
	{Name: "module", Description: "one module or file: what it does, what it uses, who uses it"},
	{Name: "drift", Description: "what changed between two points in time"},
	{Name: "decisions", Description: "architecture decisions, rules and whether the code follows them"},
	{Name: "history", Description: "who changed what and when"},
	{Name: "other", Description: "none of the others"},
}

var personas = []llm.Option{
	{Name: "cto", Description: "leads the project: whether it is better than before, what broke, what to raise with the team"},
	{Name: "engineer", Description: "works in the code: one area, who uses a module, rules and decisions, how the system hangs together"},
}

// routing is what the decision model says about a question.
type routing struct {
	intent  string // "": not asked yet
	persona string // of the question, else the likely one
}

// askedBefore is an earlier answer that may fit, with its question.
type askedBefore struct {
	answer   thinker.Note[kind.Answer]
	question thinker.Note[kind.Question]
}

// similar returns the current answers to questions with the same words that may be shown again, the best first.
func (w *writer) similar(ctx context.Context) ([]askedBefore, error) {
	found, err := w.rc.Board.Search(ctx, w.text, 50, "answer")
	if err != nil {
		return nil, fmt.Errorf("similar answers: %w", err)
	}
	var similar []askedBefore
	for _, n := range found {
		if len(similar) == reuseCandidates {
			break
		}
		if !w.earlier.current[n.ID] {
			continue
		}
		one, fits, err := w.reusable(ctx, n)
		if err != nil {
			return nil, err
		}
		if fits {
			similar = append(similar, one)
		}
	}
	return similar, nil
}

func (w *writer) reusable(ctx context.Context, n *note.Note) (askedBefore, bool, error) {
	var none askedBefore
	answer, err := thinker.As[kind.Answer](n)
	if err != nil || answer.Payload.Question == w.question.ID || answer.Payload.Error != "" {
		return none, false, err
	}
	asked, err := w.rc.Board.Get(ctx, answer.Payload.Question)
	if err != nil || asked == nil {
		return none, false, err
	}
	question, err := thinker.As[kind.Question](asked)
	if err != nil {
		return none, false, err
	}
	// On the public dashboard only saved questions qualify: a typed question belongs to the login that asked it, and its
	// text must not reach the routing of another login's question (docs/adr/0228). The setting changes no answer that
	// exists, so it is not part of the version.
	if w.rc.Env("CHECKY_REUSE_SAVED_ONLY") == "1" && !question.Payload.Saved {
		return none, false, nil
	}
	// an answer to a question with a page may be shaped by it, so a question without one does not reuse it
	if question.Payload.Context != "" && w.question.Payload.Context == "" {
		return none, false, nil
	}
	fresh, err := w.earlier.fresh(ctx, answer, question)
	return askedBefore{answer, question}, fresh, err
}

// askedQuestion and existingAnswer are what the decision model reads.
type askedQuestion struct {
	Text    string  `json:"text"`
	Persona string  `json:"persona"`
	Scope   string  `json:"scope"`
	AsOf    *string `json:"as_of"`
	Page    *string `json:"page,omitzero"` // only with a page: a question without one sends what it always sent
}

type existingAnswer struct {
	Title   string  `json:"title"`
	Persona string  `json:"persona"`
	Text    *string `json:"text"`
	Scope   string  `json:"scope"`
	AsOf    *string `json:"as_of"`
	Page    *string `json:"page,omitzero"`
}

type routingState struct {
	Question askedQuestion    `json:"question"`
	Existing []existingAnswer `json:"existing_answers"`
}

// route asks the decision model once: for the intent, for the persona when the question has none, and whether an
// existing answer already fits. It returns that answer, or nil.
func (w *writer) route(ctx context.Context, similar []askedBefore) (*thinker.Note[kind.Answer], error) {
	asked := w.question.Payload
	state := routingState{
		Question: askedQuestion{Text: w.text, Persona: asked.Persona, Scope: asked.Scope, AsOf: asked.AsOf, Page: pageBrief(asked)},
		Existing: []existingAnswer{},
	}
	same := "It was built for a question with the same meaning, scope and point in time."
	if state.Question.Page != nil {
		same += ` When the question refers to the page, "page" of both is the same box or part of the page.`
	}
	questions := []llm.Question{{Name: "intent", Type: llm.Choice, Instructions: "What is the question about?", Options: intents}}
	if asked.Persona == "" {
		questions = append(questions, llm.Question{
			Name: "persona", Type: llm.Choice, Instructions: "Which reader is most likely to ask this question?", Options: personas,
		})
	}
	for i, s := range similar {
		earlier := s.question.Payload
		state.Existing = append(state.Existing, existingAnswer{
			Title: s.answer.Payload.Title, Persona: s.answer.Payload.Persona, Text: earlier.Text, Scope: earlier.Scope, AsOf: earlier.AsOf,
			Page: pageBrief(earlier),
		})
		questions = append(questions, llm.Question{
			Name: reuseQuestion(i), Type: llm.Noul, Instructions: fmt.Sprintf("Does existing_answers[%d] already answer the new question?", i),
			True: same, False: "The new question asks for something else, or for another scope or time.",
		})
	}
	result, err := w.rc.Models.Jev(ctx, llm.JevRequest{State: state, Questions: questions, Fake: func() any { return fakeRouting(state) }})
	if err != nil {
		return nil, err
	}
	w.routing.intent = chosen(result, "intent", intents, "other")
	if asked.Persona == "" {
		w.routing.persona = chosen(result, "persona", personas, "cto")
	}
	var best *thinker.Note[kind.Answer]
	likely := reuseThreshold
	for i := range similar {
		if fits := modelrun.AnswerOf(result, reuseQuestion(i)).Noul; fits != nil && *fits > likely {
			best, likely = &similar[i].answer, *fits
		}
	}
	return best, nil
}

func reuseQuestion(i int) string { return fmt.Sprintf("reuse_%d", i) }

// chosen returns the option the model chose, or a default for an answer that is none of them.
func chosen(result llm.Result, question string, options []llm.Option, other string) string {
	choice := modelrun.AnswerOf(result, question).Choice
	for _, option := range options {
		if choice != nil && *choice == option.Name {
			return option.Name
		}
	}
	return other
}

// implicitQuestion returns the standing question of a persona, for a question without text.
func implicitQuestion(ctx context.Context, rc *thinker.Run, persona string) (string, error) {
	if persona != "" {
		subject := note.About("persona", persona)
		notes, err := rc.Board.Notes(ctx, board.Query{Kind: "persona", Subject: &subject})
		if err != nil {
			return "", err
		}
		if len(notes) > 0 {
			known, err := note.PayloadOf[kind.Persona](notes[0])
			return known.ImplicitQuestion, err
		}
	}
	return "What matters in this repository now?", nil
}

// The dashboard writes these words into the context of a question, see dashboard/src/lib/askRun.ts.
const (
	// boxMark starts a question about one box: the dashboard puts that box first, up to the first blank line.
	boxMark = "The user asks about the box"
	// historyMark starts the last turns of the chat, after the box and before the page.
	historyMark = "Earlier in this chat"
	// sourcesMark starts the notes the box was built from, as the dashboard names them on the box (docs/adr/0324).
	sourcesMark = "Notes behind the box"
)

// boxOf returns the box a question is about, from the head of its context, or "". The search gets that much of it.
func boxOf(asked kind.Question) string {
	if !strings.HasPrefix(asked.Context, boxMark) {
		return ""
	}
	box, _, _ := strings.Cut(asked.Context, "\n\n")
	return textutil.Truncate(box, 600)
}

// pageBrief returns the head of the context, for the routing to tell two pages apart: the box asked about, else the page
// and its first box in view. nil for a question without a page.
func pageBrief(asked kind.Question) *string {
	if asked.Context == "" {
		return nil
	}
	return new(textutil.Collapse(textutil.Truncate(asked.Context, 300)))
}
