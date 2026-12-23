package modelrun

import (
	"context"
	"fmt"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

// Checked is the last answer to a request and the problem it still has, "" for none.
type Checked[T any] struct {
	Result  llm.Result
	Answer  T
	Problem string
}

// AskChecked asks a model, and asks once more with the reason when check finds a problem in the answer.
//
// ask sends the request with extra added to the end of the user message. check returns the problem as a short text, ""
// for none. advice says how to avoid the problem. A problem that remains is for the caller to record.
func AskChecked[T any](
	ctx context.Context, ask func(ctx context.Context, extra string) (llm.Result, error), check func(T) string, advice string,
) (Checked[T], error) {
	first, err := askOnce(ctx, ask, check, "")
	if err != nil || first.Problem == "" {
		return first, err
	}
	previous, err := prompt.JSON(first.Result.Data)
	if err != nil {
		return first, err
	}
	return askOnce(ctx, ask, check, fmt.Sprintf(
		"\n\nYour previous answer was refused: %s.\n%s\nAnswer again with the whole JSON object.\nYour previous answer:\n%s",
		first.Problem, advice, previous))
}

func askOnce[T any](
	ctx context.Context, ask func(ctx context.Context, extra string) (llm.Result, error), check func(T) string, extra string,
) (Checked[T], error) {
	result, err := ask(ctx, extra)
	if err != nil {
		return Checked[T]{}, err
	}
	checked := Checked[T]{Result: result}
	if err := result.Decode(&checked.Answer); err != nil {
		return checked, err
	}
	checked.Problem = check(checked.Answer)
	return checked, nil
}

// Answer is the answer of the decision model to one question before it is checked. A field is nil when the model left
// it out or gave a value of another type.
type Answer struct {
	Noul       *float64
	Choice     *string
	Score      *float64
	Confidence *float64
}

// AnswerOf reads the answer to one question. For answers that must all be complete, use llm.CheckAnswers and decode
// them into a map of llm.Answer.
func AnswerOf(result llm.Result, question string) Answer {
	var answers map[string]any
	if err := result.Decode(&answers); err != nil {
		return Answer{} // no object, so it answers no question
	}
	fields, _ := answers[question].(map[string]any)
	return Answer{
		Noul: field[float64](fields, "noul"), Choice: field[string](fields, "choice"),
		Score: field[float64](fields, "score"), Confidence: field[float64](fields, "confidence"),
	}
}

func field[T any](fields map[string]any, name string) *T {
	if value, ok := fields[name].(T); ok {
		return &value
	}
	return nil
}
