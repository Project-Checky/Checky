package drift

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

// The names of the questions: did a change say that it wanted the difference, and per change and per decision, does the
// difference go against what it states?
const askedIntended = "intended"

func askedAgainstChange(i int) string { return fmt.Sprintf("against_change_%d", i) }

func askedAgainstDecision(i int) string { return fmt.Sprintf("against_decision_%d", i) }

// requestFor asks the decision model about one item. pair is the frame of the item.
func requestFor(c itemContext, pair note.Frame) (llm.JevRequest, error) {
	state, err := stateOf(c, pair)
	if err != nil {
		return llm.JevRequest{}, fmt.Errorf("the request about %s: %w", c.item.ID, err)
	}
	questions := questionsFor(c)
	return llm.JevRequest{State: state, Questions: questions, Fake: func() any { return fakeAnswers(c.item.Payload, questions) }}, nil
}

type pairState struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type driftState struct {
	Type      string             `json:"type"`
	Title     string             `json:"title"`
	Direction string             `json:"direction"`
	Measures  kind.DriftMeasures `json:"measures"`
	Modules   []string           `json:"modules"`
}

type changeState struct {
	Change  string   `json:"change"`
	Title   string   `json:"title"`
	Intent  string   `json:"intent"`
	Merged  string   `json:"merged"`
	Modules []string `json:"modules"`
}

type decisionState struct {
	ADR      string  `json:"adr"`
	Title    string  `json:"title"`
	Origin   string  `json:"origin"`
	Date     *string `json:"date"`
	Decision string  `json:"decision"`
	Context  string  `json:"context"`
}

// stateOf is what the decision model reads: the dates of the pair, the drift item, the intents of the changes and the texts
// of the decisions. Everything is cut to a size that cannot fill a request, except the series of a metric.
func stateOf(c itemContext, pair note.Frame) (string, error) {
	p := c.item.Payload
	changes, decisions := make([]changeState, len(c.changes)), make([]decisionState, len(c.decisions))
	for i, n := range c.changes {
		changes[i] = changeState{
			Change: n.Payload.ChangeID, Title: n.Payload.Title, Intent: n.Payload.Intent, Merged: day(mergedAt(n)), Modules: n.Payload.Modules,
		}
	}
	for i, n := range c.decisions {
		decisions[i] = decisionState{
			ADR: n.Payload.ADRID, Title: n.Payload.Title, Origin: n.Payload.Origin, Date: n.Payload.Date, Decision: n.Payload.Decision,
			Context: n.Payload.Context,
		}
	}
	state := make(map[string]jsontext.Value)
	for part, value := range map[string]any{
		"pair": pairState{day(pair.DateFrom), day(pair.Date)}, "changes": changes, "decisions": decisions,
		"drift": driftState{p.Type, p.Title, p.Direction, p.Measures, modulesOf(p)},
	} {
		var err error
		if state[part], err = prompt.Compact(value); err != nil {
			return "", err
		}
	}
	if c.series != nil {
		var drift map[string]any
		if err := json.Unmarshal(state["drift"], &drift); err != nil {
			return "", err
		}
		drift["series"] = c.series
		var err error
		if state["drift"], err = json.Marshal(drift); err != nil {
			return "", err
		}
	}
	text, err := canon.Marshal(state)
	return string(text), err
}

// questionsFor returns the yes/no questions about one item.
func questionsFor(c itemContext) []llm.Question {
	var questions []llm.Question
	if len(c.changes) > 0 {
		questions = append(questions, llm.Question{
			Name: askedIntended, Type: llm.Noul,
			Instructions: "Does one of the entries in \"changes\" say, in its title or intent, that it wants the difference described in \"drift\"?",
			True: "A change names this difference as its purpose, or names the move, split, merge, removal or new " +
				"connection of these modules that directly produces it.",
			False: "No change speaks about this difference. The changes have other purposes, for example a feature, " +
				"a fix, an upgrade or a clean-up, and only touch the same modules.",
		})
	}
	for i, n := range c.changes {
		questions = append(questions, llm.Question{
			Name: askedAgainstChange(i), Type: llm.Noul,
			Instructions: fmt.Sprintf("Does the difference described in \"drift\" go against a goal that the change %s (changes[%d]) states "+
				"in its title or intent?", n.Payload.ChangeID, i),
			True: "The change states a goal about this dependency or this direction of use, and the difference is the " +
				"opposite of it. Example: the change wants one module to stop using another, and the difference is a " +
				"new use of it.",
			False: "The change states no goal that this difference breaks. The difference fits its goal, or the change " +
				"says nothing about it. A goal about the size or the content of one module (to shrink it, declutter " +
				"it, or move code out of it) is no goal about which modules may use it: a new use of that module does " +
				"not go against it. That a difference looks bad is not enough.",
		})
	}
	for i, n := range c.decisions {
		questions = append(questions, llm.Question{
			Name: askedAgainstDecision(i), Type: llm.Noul,
			Instructions: fmt.Sprintf("Does the difference described in \"drift\" go against the decision %s (decisions[%d])?", n.Payload.ADRID, i),
			True: "The decision forbids or wants to remove what the difference adds, or it requires what the difference " +
				"removes. The text of the decision speaks about these modules or this kind of dependency.",
			False: "The decision is about something else, or the difference fits it, or the decision is too general to " +
				"tell. That a difference looks bad is not enough.",
		})
	}
	if c.series != nil {
		for i := range questions {
			questions[i].Instructions += " The drift series shows when the metric moved. Use the merge dates to match changes to those movements."
		}
	}
	return slices.Clip(questions)
}

// fakeAnswers leaves every question about a contradiction below the threshold.
func fakeAnswers(p kind.DriftItem, questions []llm.Question) map[string]llm.NoulAnswer {
	answers := make(map[string]llm.NoulAnswer, len(questions))
	for _, question := range questions {
		answer := llm.NoulAnswer{Noul: 0.1}
		if question.Name == askedIntended && p.Direction != kind.Worse {
			answer.Noul = 0.7
		}
		answers[question.Name] = answer
	}
	return answers
}
