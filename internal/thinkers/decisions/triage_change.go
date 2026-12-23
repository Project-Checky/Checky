package decisions

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/decisiontext"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

// triageChange lets the decision model sort every change into one of four sorts, before a larger model reads any.
//
// From the title and the start of the pull request text it picks one: the change makes an architecture decision, a
// feature or product decision, no decision, or the text does not say enough. The answer is a note next to the change.
// adr.retro reads on only what is "architecture" or "unclear", so the larger model sees a small part of the history. A
// change sorted as "feature" or "none" is counted, not dropped without a trace: the decisions page says how many
// changes were checked and what they were.
//
// An answer is used only when its choice is one of the four and its confidence is a number from 0 to 1. Any other
// answer is recorded as refused, and no note is written.
//
// Same input (the model is not asked again): the change note is unchanged, and the thinker has the same version and
// the same models (docs/adr/0267).
type triageChange struct{}

func (triageChange) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "triage.change", Version: "1.0.0", Type: thinker.DecisionModel, Level: 2, Stage: 3,
		Frame:    note.RepoFrame,
		Consumes: thinker.Needs("change"),
		Produces: []string{"change.triage"},
		// One small request per change: Artemis has 6,300 changes of about 700 tokens. The spending limit of the provider
		// is the real guard, this one only stops a run that went wrong.
		TokenBudget: 12_000_000,
		Timeout:     3 * time.Hour, // sorts every change of the history: 19 minutes on Artemis with the live model
		ModelUse: "Sorts every merged change with one choice question: architecture decision, feature decision, no " +
			"decision or unclear. Keywords in the title missed decisions, so the pull request text has to be read.",
	}
}

const sortQuestion = "sort"

// sortQuestions asks for the sort of a change. The options are the sorts of kind.ChangeTriage.
func sortQuestions() []llm.Question {
	return []llm.Question{{
		Name: sortQuestion, Type: llm.Choice,
		Instructions: "What does this change decide for the codebase it was merged into?",
		Options: []llm.Option{
			{Name: kind.SortArchitecture, Description: "An architecture decision. One of: structure (which modules exist, what " +
				"they may know of each other, where boundaries lie), technology (a framework, a library, a build or runtime " +
				"means is chosen or replaced), convention (a rule later code must follow: API style, path scheme, layering), " +
				"cross-cutting (a property of the whole system: authorisation, persistence, scaling, security)."},
			{Name: kind.SortFeature, Description: "A feature or product decision: what the product does for its users is new or " +
				"different. The change follows the structure, the technology and the conventions that were there."},
			{Name: kind.SortNone, Description: "No decision: a bug fix, a version bump, a test, a text, a clean-up or a small " +
				"refactoring."},
			{Name: kind.SortUnclear, Description: "The title and the text do not say enough to tell."},
		},
	}}
}

// sortRequest asks about one change: its title, the start of the pull request text and how wide it is.
func sortRequest(change kind.Change) (llm.JevRequest, error) {
	state, err := prompt.State(struct {
		Title   string   `json:"title"`
		Text    string   `json:"text"`
		Labels  []string `json:"labels"`
		Files   int      `json:"files"`
		Modules []string `json:"modules"`
	}{change.Title, change.Intent, change.Labels, change.Files, change.Modules})
	return llm.JevRequest{
		State: state, Questions: sortQuestions(), Fake: func() any { return fakeSort(change) },
	}, err
}

// fakeSort passes some changes on, so a run without a key has something to read for adr.retro.
func fakeSort(change kind.Change) any {
	sort := kind.SortNone
	switch {
	case decisiontext.SoundsLikeDecision(change.Title):
		sort = kind.SortArchitecture
	case hasPull(change) && utf8.RuneCountInString(change.Intent) > utf8.RuneCountInString(change.Title)+2:
		sort = kind.SortUnclear
	}
	return map[string]llm.ChoiceAnswer{sortQuestion: {Choice: sort, Confidence: 0.8}}
}

func hasPull(change kind.Change) bool {
	return change.PRNumber != nil && *change.PRNumber != 0
}

// sortTask is a change without an answer.
type sortTask struct {
	change  thinker.Note[kind.Change]
	key     string // its input key
	request llm.JevRequest
}

func (triageChange) Run(ctx context.Context, rc *thinker.Run) error {
	changes, err := rc.Inputs[kind.Change](ctx, "change")
	if err != nil {
		return err
	}
	slices.SortFunc(changes, func(a, b thinker.Note[kind.Change]) int {
		return cmp.Or(strings.Compare(a.Payload.ChangeID, b.Payload.ChangeID), strings.Compare(a.ID, b.ID))
	})
	w := sortWriter{rc: rc, counts: make(map[string]int)}
	// keep first, then ask: a stop at one change must not hide the answers of the changes after it
	var missing []sortTask
	var requests []llm.JevRequest
	for _, change := range changes {
		key, err := modelrun.InputKey(rc, change.ID)
		if err != nil {
			return err
		}
		if found, err := w.keep(ctx, change.ID, key); err != nil || found {
			if err != nil {
				return err
			}
			continue
		}
		request, err := sortRequest(change.Payload)
		if err != nil {
			return err
		}
		missing = append(missing, sortTask{change, key, request})
		requests = append(requests, request)
	}
	if err := rc.Models.JevAhead(ctx, requests); err != nil {
		return err
	}
	for done, task := range missing {
		rc.Progress(done, len(missing))
		result, err := rc.Models.Jev(ctx, task.request)
		if errors.Is(err, llm.ErrRefused) { // one unusable answer must not cost the others
			w.refuse(task, err.Error())
			continue
		}
		if err != nil {
			return err
		}
		if err := w.write(task, result); err != nil {
			return err
		}
	}
	var sorts []string
	for _, option := range sortQuestions()[0].Options {
		sorts = append(sorts, fmt.Sprintf("%d %s", w.counts[option.Name], option.Name))
	}
	rc.Logf("%d changes sorted, %d kept from an earlier run, %d answers refused: %s", w.asked, w.kept, w.refused, strings.Join(sorts, ", "))
	return nil
}

// sortWriter writes the answers of one run and counts them.
type sortWriter struct {
	rc                   *thinker.Run
	counts               map[string]int // sort -> changes
	asked, kept, refused int
}

// keep looks for the answer an earlier run got for a change and keeps it.
func (w *sortWriter) keep(ctx context.Context, change, key string) (found bool, err error) {
	old, err := modelrun.Earlier(ctx, w.rc, change, key)
	if err != nil || len(old) == 0 {
		return false, err
	}
	answer, err := note.PayloadOf[kind.ChangeTriage](old[0])
	if err != nil {
		return false, err
	}
	w.counts[answer.Sort]++
	w.kept++
	return true, w.rc.Keep(old[0])
}

func (w *sortWriter) refuse(task sortTask, reason string) {
	w.refused++
	w.rc.Reject(note.Rejection{What: "answer", Reason: reason, Kind: "change.triage", Summary: "Change " + task.change.Payload.ChangeID})
}

func (w *sortWriter) write(task sortTask, result llm.Result) error {
	w.asked++
	if err := llm.CheckAnswers(task.request.Questions, result.Data); err != nil {
		w.refuse(task, "the answer has a value that cannot be used: "+err.Error())
		return nil
	}
	var answers map[string]llm.Answer
	if err := result.Decode(&answers); err != nil {
		return err
	}
	change, answer := task.change, answers[sortQuestion]
	draft := w.rc.Draft("change.triage",
		"Change "+change.Payload.ChangeID+` is sorted as "`+answer.Choice+`" for the search for architecture decisions.`,
		kind.ChangeTriage{
			Change: change.ID, ChangeID: change.Payload.ChangeID, Sort: answer.Choice, Confidence: &answer.Confidence,
			Model: result.Model, InputKey: task.key,
		}, change.Subjects...)
	draft.ValidFrom = change.ValidFrom
	n, err := w.rc.Emit(draft, thinker.From(change.ID))
	if err != nil {
		return err
	}
	if n == nil {
		w.refused++
		return nil
	}
	w.counts[answer.Choice]++
	return nil
}
