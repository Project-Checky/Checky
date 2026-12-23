package llm

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/llm/internal/loose"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// QuestionType is the form of an answer of the decision model.
type QuestionType string

// The question types.
const (
	Noul   QuestionType = "noul"   // how likely a statement is true, 0 to 1
	Choice QuestionType = "choice" // one of the options
	Score  QuestionType = "score"  // a place on the scale of the levels, counted from 0
)

// Question is one typed question. Only the criteria of its type are sent.
type Question struct {
	Name         string
	Type         QuestionType
	Instructions string
	True, False  string   // Noul: what each answer means
	Options      []Option // Choice, in the order the model reads them
	Levels       []string // Score, from low to high
	// CriteriaFirst sends the criteria before the instructions. The model reads them in this order, so a question keeps
	// the order its answers were tried with.
	CriteriaFirst bool
}

// Option is one possible answer of a Choice.
type Option struct {
	Name        string
	Description string
}

// Answer is the answer to one question. The fields of its type are set.
type Answer struct {
	Noul       float64 `json:"noul"`
	Choice     string  `json:"choice"`
	Score      float64 `json:"score"`
	Confidence float64 `json:"confidence"`
}

// NoulAnswer is a fake answer to a Noul question.
type NoulAnswer struct {
	Noul float64 `json:"noul"`
}

// ChoiceAnswer is a fake answer to a Choice question.
type ChoiceAnswer struct {
	Choice     string  `json:"choice"`
	Confidence float64 `json:"confidence"`
}

// ScoreAnswer is a fake answer to a Score question.
type ScoreAnswer struct {
	Score      float64 `json:"score"`
	Confidence float64 `json:"confidence"`
}

// questions is written as one object with a member per question, in their order.
type questions []Question

// MarshalQuestions returns the questions as the decision model gets them: an object with one member per question,
// in their order.
func MarshalQuestions(list []Question) (jsontext.Value, error) {
	return loose.Marshal(questions(list))
}

// MarshalJSONTo implements json.MarshalerTo.
func (q questions) MarshalJSONTo(enc *jsontext.Encoder) error {
	return writeObject(enc, q, func(question Question) (string, any) { return question.Name, question })
}

// MarshalJSONTo implements json.MarshalerTo.
func (q Question) MarshalJSONTo(enc *jsontext.Encoder) error {
	if q.CriteriaFirst {
		return json.MarshalEncode(enc, struct {
			Type         QuestionType `json:"type"`
			Criteria     any          `json:"criteria,omitzero"`
			Instructions string       `json:"instructions"`
		}{q.Type, q.criteria(), q.Instructions})
	}
	return json.MarshalEncode(enc, struct {
		Type         QuestionType `json:"type"`
		Instructions string       `json:"instructions"`
		Criteria     any          `json:"criteria,omitzero"`
	}{q.Type, q.Instructions, q.criteria()})
}

func (q Question) criteria() any {
	switch {
	case q.Type == Noul && (q.True != "" || q.False != ""):
		return options{{"true", q.True}, {"false", q.False}}
	case q.Type == Choice && q.Options != nil:
		return options(q.Options)
	case q.Type == Score && q.Levels != nil:
		return q.Levels
	default:
		return nil
	}
}

type options []Option

func (o options) MarshalJSONTo(enc *jsontext.Encoder) error {
	return writeObject(enc, o, func(option Option) (string, any) { return option.Name, option.Description })
}

func writeObject[T any](enc *jsontext.Encoder, items []T, member func(T) (string, any)) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, item := range items {
		name, value := member(item)
		if err := enc.WriteToken(jsontext.String(name)); err != nil {
			return err
		}
		if err := json.MarshalEncode(enc, value); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// CheckAnswers says why the answers to typed questions cannot be used, or returns nil.
//
// Every question needs an answer of its type. A noul and a confidence are numbers from 0 to 1. A choice is one of
// the options. A score is a number on the scale its levels define: from 0 to the number of levels minus 1.
func CheckAnswers(list []Question, data jsontext.Value) error {
	var answers map[string]any
	if err := loose.Unmarshal(data, &answers); err != nil || answers == nil {
		return errors.New("no answers")
	}
	byName := slices.SortedFunc(slices.Values(list), func(a, b Question) int { return strings.Compare(a.Name, b.Name) })
	for _, question := range byName {
		answer, ok := answers[question.Name].(map[string]any)
		if !ok {
			return fmt.Errorf("no answer for %s", question.Name)
		}
		if err := question.check(answer); err != nil {
			return fmt.Errorf("%s.%w", question.Name, err)
		}
	}
	return nil
}

func (q Question) check(answer map[string]any) error {
	switch q.Type {
	case Noul:
		return checkNumber(answer, "noul", 1)
	case Choice:
		choice, ok := answer["choice"].(string)
		isOption := func(option Option) bool { return option.Name == choice }
		if !ok || (q.Options != nil && !slices.ContainsFunc(q.Options, isOption)) {
			return errors.New("choice is not one of the options")
		}
	case Score:
		if err := checkNumber(answer, "score", len(q.Levels)-1); err != nil {
			return err
		}
	}
	return checkNumber(answer, "confidence", 1)
}

// checkNumber wants a number from 0 to top. A negative top is unknown and does not bound it.
func checkNumber(answer map[string]any, key string, top int) error {
	value, ok := answer[key].(float64)
	if !ok {
		return fmt.Errorf("%s is not a number", key)
	}
	if value >= 0 && (top < 0 || value <= float64(top)) {
		return nil
	}
	end := "the top level"
	if top >= 0 {
		end = fmt.Sprint(top)
	}
	return fmt.Errorf("%s is %s, outside the range 0 to %s", key, textutil.Short6(value), end)
}
