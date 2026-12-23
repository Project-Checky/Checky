package answer

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/scope"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
	"github.com/Project-Checky/Checky/internal/view"
)

// AgentID is the id of the thinker that answers questions. checky ask runs it alone.
const AgentID = "answer.agent"

const (
	maxBlocks = 6 // on the top level of a view

	noAnswer = "No answer could be built for this question"
	reused   = "reused" // the model of an answer that shows the view of an earlier one
)

// agent builds the view that answers a question.
//
// It selects, it does not calculate: it names components, note ids and board queries, and the dashboard fetches every
// number, graph and line of code from the board. The answer is a note with relations to everything it shows, so it goes
// stale when one of those notes is replaced.
//
// Same input, for the rule that saves model calls on a rerun: the same question note, the same version of the thinker,
// the same models, and every note the answer shows is still current. Such an answer is kept and no model is asked. It
// may be an answer of an earlier run that a later answer had replaced: when the notes it shows are current again, it
// is current again.
//
// A question that gets no answer (a model refused, or the view failed the check twice) gets an answer note without
// blocks and with an error. It is derived from the question and the candidates, and it follows the same rule: it is
// kept, and nothing is asked again, until the models, the version or one of these candidates change (docs/adr/0182). One
// refusal costs only its own question. Models that are down and a spent budget end the run, after the answers written
// so far.
//
// The scope and the cutoff of a question bind the final view, also a reused one: they are written into every query, and
// a block that names a note outside them is refused (docs/adr/0183).
//
// checky ask runs the agent for its own question only. It keeps the other answers as they are and leaves the rest to
// the analysis, so several questions can be answered at once, each in a process of its own, while a round of the
// analysis runs (docs/adr/0290).
//
// A question from Checky's chat carries what the user sees on the page (docs/adr/0300). It goes to the model in a section
// of its own, after the input, and a short head of it to the routing. The request of a question without it is the
// same as if the field did not exist.
type agent struct{}

func (agent) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID:      AgentID,
		Version: "1.6.1", // raised with every change of the text rules, so kept answers are checked again
		Type:    thinker.LLM, Level: 4, Stage: 4, Frame: note.RepoFrame,
		// The agent finds its notes through retrieval, not through these inputs. The other kinds are the ends of the
		// catalogue: they place the agent behind every other thinker in a run, and a change in them makes it run again,
		// so stale answers are rebuilt.
		Consumes: slices.Concat(thinker.Needs("question"), thinker.After(
			"briefing", "topic", "cohort.report", "finding.ranked", "judgment", "drift.item", "drift.verdict",
			"drift.changepoint", "adr", "rule")),
		Produces:    []string{"answer"},
		Trigger:     thinker.OnQuestion,
		TokenBudget: 200000,
		ModelUse: "Picks the views that answer a free question, and asks the decision model to route it. A question in " +
			"plain words has no fixed form for a rule to parse. The numbers shown come from the analysis.",
	}
}

// Fingerprint returns the replaced notes shown by earlier answers, and the key frames for historical questions.
//
// An answer may show notes of any kind, also of kinds that are no input of the agent. When such a note is replaced, the
// input notes are the same and the answer is stale all the same. Old answers count too, so the relations are read with
// their history. This value changes when a shown note is replaced and does not change through the agent's own run: one
// question or one replaced note causes one run. When the replaced notes come back, the value is the one of an earlier
// run, and the runner selects that run with its answers again.
func (agent) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	questions, err := rc.Inputs[kind.Question](ctx, "question")
	if err != nil {
		return nil, err
	}
	earlier, err := readEarlier(ctx, rc)
	if err != nil {
		return nil, err
	}
	var written, replaced []string
	frames := map[string]string{}
	for _, q := range questions {
		if cutoffOf(q) != "" { // the labels are on record even before the first answer names one
			frames = earlier.frames
		}
		answers, err := earlier.to(ctx, q.ID)
		if err != nil {
			return nil, err
		}
		for _, a := range answers {
			stale, err := earlier.stale(ctx, a)
			if err != nil {
				return nil, err
			}
			written, replaced = append(written, a.ID), append(replaced, stale...)
		}
	}
	value := []any{sortedSet(replaced), frames}
	if rc.Question == "" {
		return value, nil
	}
	// The output of a run of checky ask also depends on the answers that other questions got meanwhile, in processes of
	// their own. With them in the input, the run after the answer takes them over, so the last of several questions
	// asked at once leaves every answer current (docs/adr/0290).
	return append(value, rc.Question, sortedSet(written)), nil
}

func sortedSet(ids []string) []string {
	return slices.Compact(slices.Sorted(slices.Values(ids)))
}

func (agent) Run(ctx context.Context, rc *thinker.Run) error {
	earlier, err := readEarlier(ctx, rc)
	if err != nil {
		return err
	}
	questions, err := rc.Inputs[kind.Question](ctx, "question")
	if err != nil {
		return err
	}
	var open []thinker.Note[kind.Question]
	for _, q := range questions {
		kept, err := earlier.keepable(ctx, q)
		if err != nil {
			return err
		}
		if kept != nil {
			if err := rc.Keep(kept.Note); err != nil {
				return err
			}
		} else if rc.Question == "" || q.ID == rc.Question {
			open = append(open, q)
		}
	}
	// newest first: when the token budget ends, the question just asked has its answer
	slices.SortFunc(open, func(a, b thinker.Note[kind.Question]) int {
		return cmp.Or(strings.Compare(b.ValidFrom, a.ValidFrom), strings.Compare(b.ID, a.ID))
	})
	for _, q := range open {
		w, err := newWriter(ctx, rc, earlier, q)
		if err != nil {
			return err
		}
		if err := w.answer(ctx); err != nil {
			return err
		}
	}
	return nil
}

func cutoffOf(q thinker.Note[kind.Question]) string { return textOr(q.Payload.AsOf, "") }

func textOr(text *string, other string) string {
	if text == nil {
		return other
	}
	return *text
}

// writer answers one question.
type writer struct {
	rc       *thinker.Run
	earlier  *earlier
	question thinker.Note[kind.Question]
	text     string // of the question
	scope    scope.Scope
	asOf     string
	routing  routing
}

func newWriter(ctx context.Context, rc *thinker.Run, before *earlier, q thinker.Note[kind.Question]) (*writer, error) {
	w := &writer{rc: rc, earlier: before, question: q, scope: scope.Parse(q.Payload.Scope), asOf: cutoffOf(q)}
	w.routing.persona = q.Payload.Persona
	if w.text = textOr(q.Payload.Text, ""); w.text != "" {
		return w, nil
	}
	var err error
	w.text, err = implicitQuestion(ctx, rc, q.Payload.Persona)
	return w, err
}

// answer writes the answer, or the reason why there is none.
func (w *writer) answer(ctx context.Context) error {
	done, err := w.reuse(ctx)
	if done || err != nil && !errors.Is(err, llm.ErrRefused) {
		return err
	}
	if err != nil {
		return w.fail(refusal(err), nil)
	}
	candidates, err := w.candidates(ctx)
	if err != nil {
		return err
	}
	return w.build(ctx, candidates)
}

func refusal(err error) string { return "the model gave no usable answer: " + err.Error() }

// reuse routes the question and shows the view of an earlier answer again when it fits. It reports whether it did.
func (w *writer) reuse(ctx context.Context) (bool, error) {
	similar, err := w.similar(ctx)
	if err != nil {
		return false, err
	}
	fitting, err := w.route(ctx, similar)
	if err != nil || fitting == nil {
		return false, err
	}
	spec, err := view.Of(fitting.Payload.Title, fitting.Payload.Blocks)
	if err != nil {
		return false, err
	}
	problems, err := w.check(ctx, spec, nil)
	if err != nil {
		return false, err
	}
	if len(problems) > 0 {
		w.rc.Logf("the fitting earlier answer does not hold for this question: %s", problems[0])
		return false, nil
	}
	shown, err := w.rc.Board.GetMany(ctx, spec.NamedNotes())
	if err != nil {
		return false, err
	}
	return true, w.emit(spec, reused, shown, append(slices.Clone(shown), fitting.Note))
}

// build asks the model for a view of the candidates, and once more with the problems of the first one.
func (w *writer) build(ctx context.Context, candidates []*note.Note) error {
	user, err := w.message(candidates)
	if err != nil {
		return err
	}
	request, problems := user, []string(nil)
	for range 2 {
		var fakeErr error
		result, err := w.rc.Models.Claude(ctx, llm.ClaudeRequest{
			System: systemPrompt(), User: request, Schema: answerSchema, MaxTokens: 4000,
			Fake: func() any {
				var view any
				view, fakeErr = w.fakeView(ctx, candidates)
				return view
			},
		})
		if fakeErr != nil {
			return fakeErr
		}
		if errors.Is(err, llm.ErrRefused) { // one unusable answer must not cost the others
			return w.fail(refusal(err), candidates)
		}
		if err != nil {
			return err
		}
		spec, last, unread := readView(result)
		if problems = unread; len(problems) == 0 {
			if problems, err = w.check(ctx, spec, candidates); err != nil {
				return err
			}
		}
		if len(problems) == 0 {
			return w.emit(spec, result.Model, named(candidates, spec), candidates)
		}
		request = fmt.Sprintf("%s\n\nYour last view was refused. Correct these errors and return the whole view again:\n- %s\n\nYour last view:\n%s",
			user, strings.Join(problems, "\n- "), last)
	}
	return w.fail("the view spec failed the check twice: "+textutil.Truncate(strings.Join(problems, "; "), 1500), candidates)
}

// named returns the candidates the view names, in the order of the view.
func named(candidates []*note.Note, spec view.Spec) []*note.Note {
	byID := make(map[string]*note.Note, len(candidates))
	for _, n := range candidates {
		byID[n.ID] = n
	}
	var shown []*note.Note
	for _, id := range spec.NamedNotes() {
		shown = append(shown, byID[id])
	}
	return shown
}

// check binds a view to the scope and the cutoff of the question and returns its problems. The view may name only the
// candidates, nil for a reused view, which names the notes of its own answer.
func (w *writer) check(ctx context.Context, spec view.Spec, candidates []*note.Note) ([]string, error) {
	problems := spec.Bind(w.scope, w.asOf)
	found, err := spec.Validate(ctx, w.rc.Board, w.rc.Frames, w.question.Note)
	if err != nil {
		return nil, err
	}
	problems = append(problems, found...)
	_, blocks, ok := spec.Parts()
	if !ok {
		return problems, nil
	}
	if candidates != nil {
		for _, id := range spec.NamedNotes() {
			if !slices.ContainsFunc(candidates, func(n *note.Note) bool { return n.ID == id }) {
				problems = append(problems, fmt.Sprintf("note %s is not in the candidate list", id))
			}
		}
	}
	if len(blocks) < 1 || len(blocks) > maxBlocks {
		problems = append(problems, fmt.Sprintf("the view needs 1 to %d blocks on the top level", maxBlocks))
	}
	outside, err := spec.OutOfBounds(ctx, w.rc.Board, w.rc.Frames, w.scope, w.asOf)
	return append(problems, outside...), err
}

// emit writes the answer. pack is what the view was made of, besides the question.
func (w *writer) emit(spec view.Spec, model string, shown, pack []*note.Note) error {
	title, _, _ := spec.Parts()
	payload, err := w.payload(title)
	if err != nil {
		return err
	}
	payload.Blocks, payload.Model = spec.Blocks(), model
	if w.asOf != "" {
		if bindings := spec.NamedGraphFrames(w.earlier.frames); len(bindings) > 0 {
			payload.GraphFrames = bindings
		}
	}
	// the summary carries the question, so the full-text search finds the answer for a similar question
	summary := `Answer to "` + textutil.Truncate(w.text, 160) + `": ` + title
	n, err := w.rc.Emit(w.draft(summary, payload), w.from(shown), thinker.WithPack(append(noteIDs(pack), w.question.ID)...))
	if err != nil || n == nil {
		return err
	}
	w.rc.Relate(note.Relation{Src: n.ID, Dst: w.question.ID, Type: note.Answers})
	for _, target := range shown {
		w.rc.Relate(note.Relation{Src: n.ID, Dst: target.ID, Type: note.RelatesTo})
	}
	return nil
}

// fail remembers on the board that this question got no answer, so it is not asked again for nothing.
//
// The note has no blocks and names the reason. It is derived from the question and the candidates: when one of them is
// replaced, or the models change, the question is asked again.
func (w *writer) fail(reason string, candidates []*note.Note) error {
	w.rc.Reject(note.Rejection{What: "answer", Reason: reason, Kind: "answer", Summary: "Question: " + w.text})
	payload, err := w.payload(noAnswer)
	if err != nil {
		return err
	}
	payload.Error = reason
	if payload.CandidateKey, err = canon.Hash(slices.Sorted(slices.Values(noteIDs(candidates))), 16); err != nil {
		return err
	}
	summary := `No answer to "` + textutil.Truncate(w.text, 160) + `": ` + textutil.Truncate(reason, 200)
	n, err := w.rc.Emit(w.draft(summary, payload), w.from(candidates), thinker.WithPack(w.question.ID))
	if err != nil || n == nil {
		return err
	}
	w.rc.Relate(note.Relation{Src: n.ID, Dst: w.question.ID, Type: note.Answers})
	return nil
}

func (w *writer) payload(title string) (kind.Answer, error) {
	key, err := modelrun.InputKey(w.rc, w.question.ID)
	return kind.Answer{
		Question: w.question.ID, Title: title, Persona: w.routing.persona, Intent: w.routing.intent, InputKey: key,
	}, err
}

func (w *writer) draft(summary string, payload kind.Answer) note.Draft {
	draft := w.rc.Draft("answer", summary, payload, w.question.Subjects...)
	draft.ValidFrom = w.question.ValidFrom
	return draft
}

func (w *writer) from(notes []*note.Note) thinker.EmitOption {
	return thinker.From(append([]string{w.question.ID}, noteIDs(notes)...)...)
}

func noteIDs(notes []*note.Note) []string {
	ids := make([]string, len(notes))
	for i, n := range notes {
		ids[i] = n.ID
	}
	return ids
}
