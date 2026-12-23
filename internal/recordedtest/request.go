package recordedtest

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"
	"sync"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
)

// Request is a request to a model with its answer, as testdata records it.
type Request struct {
	Thinker   string         `json:"thinker"`
	Frame     string         `json:"frame"` // "" when a Recorder without Frame has seen it: a gateway is not told the frame
	Call      string         `json:"call"`  // claude or jev
	System    string         `json:"system"`
	User      string         `json:"user"`
	Schema    jsontext.Value `json:"schema"` // with the properties in the order sent, as the questions
	Model     string         `json:"model"`
	MaxTokens int            `json:"max_tokens"`
	Effort    string         `json:"effort"`
	State     jsontext.Value `json:"state"`
	Questions jsontext.Value `json:"questions"`
	Answer    jsontext.Value `json:"answer"`
	Error     string         `json:"error"` // "": it was answered
}

// inOneForm returns the request with its JSON values without blanks and every number in its shortest form. The order
// of their keys stays, because the model reads it. Only the keywords of a schema get the order of jsonschema.Schema,
// which says the same in another order. The error is only yes or no: its text is that of the language.
func (r Request) inOneForm() (Request, error) {
	if len(r.Schema) > 0 && r.Schema.Kind() != 'n' {
		var schema jsonschema.Schema
		err := json.Unmarshal(r.Schema, &schema, json.RejectUnknownMembers(true))
		if err == nil {
			r.Schema, err = json.Marshal(&schema)
		}
		if err != nil {
			return r, fmt.Errorf("schema of %s: %w", r.Thinker, err)
		}
	}
	for _, value := range []*jsontext.Value{&r.Schema, &r.State, &r.Questions} {
		if len(*value) == 0 || value.Kind() == 'n' {
			*value = nil
			continue
		}
		*value = value.Clone()
		if err := value.Compact(jsontext.CanonicalizeRawFloats(true), jsontext.CanonicalizeRawInts(true)); err != nil {
			return r, fmt.Errorf("request of %s: %w", r.Thinker, err)
		}
	}
	if r.Error != "" {
		r.Error = "refused or not available"
	}
	r.Frame, r.Answer = "", nil
	return r, nil
}

// answerValue returns the answer as values. A text that holds JSON is read too: how it is written does not matter.
func (r Request) answerValue() (any, error) {
	if len(r.Answer) == 0 {
		return nil, nil // no answer
	}
	var answer any
	if err := json.Unmarshal(r.Answer, &answer); err != nil {
		return nil, fmt.Errorf("answer for %s: %w", r.Thinker, err)
	}
	return unfold(answer), nil
}

func unfold(value any) any {
	switch value := value.(type) {
	case map[string]any:
		for key, inner := range value {
			value[key] = unfold(inner)
		}
	case []any:
		for i, inner := range value {
			value[i] = unfold(inner)
		}
	case string:
		var inner any
		if strings.HasPrefix(value, "{") && json.Unmarshal([]byte(value), &inner) == nil {
			return inner
		}
	}
	return value
}

// Recorder is a gateway that remembers the requests in the order in which they end, with the answers of the gateway
// inside.
type Recorder struct {
	llm.Gateway

	RefuseEvery int           // n: request n, 2n, 3n and so on is refused. 0: none
	Frame       func() string // the key of the frame that asks. nil: nobody knows it

	mu       sync.Mutex
	requests []Request
}

// Requests returns what was asked so far.
func (g *Recorder) Requests() []Request {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.requests
}

// Claude passes the request on.
func (g *Recorder) Claude(ctx context.Context, r llm.ClaudeRequest) (llm.Result, error) {
	schema, err := json.Marshal(r.Schema)
	if err != nil {
		return llm.Result{}, err
	}
	seen := Request{
		Thinker: r.Purpose, Call: "claude", System: r.System, User: r.User, Schema: schema, Model: r.Model,
		MaxTokens: r.OutputLimit(), Effort: r.Effort,
	}
	return g.pass(seen, func() (llm.Result, error) { return g.Gateway.Claude(ctx, r) })
}

// Jev passes the request on.
func (g *Recorder) Jev(ctx context.Context, r llm.JevRequest) (llm.Result, error) {
	state, err := json.Marshal(r.State)
	if err != nil {
		return llm.Result{}, err
	}
	questions, err := llm.MarshalQuestions(r.Questions)
	if err != nil {
		return llm.Result{}, err
	}
	seen := Request{Thinker: r.Purpose, Call: "jev", State: state, Questions: questions}
	return g.pass(seen, func() (llm.Result, error) { return g.Gateway.Jev(ctx, r) })
}

func (g *Recorder) pass(seen Request, ask func() (llm.Result, error)) (result llm.Result, err error) {
	if g.refusesNext() {
		err = llm.Errorf(llm.ErrRefused, "refused on purpose")
	} else {
		result, err = ask()
	}
	if err != nil {
		seen.Error = err.Error()
	}
	seen.Answer = result.Data
	if g.Frame != nil {
		seen.Frame = g.Frame()
	}
	g.add(seen)
	return result, err
}

func (g *Recorder) refusesNext() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.RefuseEvery > 0 && g.Mode() == llm.ModeFake && (len(g.requests)+1)%g.RefuseEvery == 0
}

func (g *Recorder) add(r Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests = append(g.requests, r)
}
