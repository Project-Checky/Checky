// Package llm is the one door to paid models. Thinkers state requests, never an SDK.
//
// There are three modes. Off refuses every request, Fake answers with what the request itself supplies (tests, runs
// without a key), and live, in the package live, calls the real services and enforces the budget.
package llm

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"

	"github.com/Project-Checky/Checky/internal/llm/internal/loose"
)

// Mode says where answers come from.
type Mode string

// The modes. Any other value of CHECKY_LLM_MODE switches the models off.
const (
	ModeOff  Mode = "off"
	ModeFake Mode = "fake"
	ModeLive Mode = "live"
)

// The providers of paid models, as they stand in the usage log and in the names of the budget variables.
const (
	Anthropic = "anthropic"
	TypeSafe  = "typesafe"
)

// Providers lists the providers in the order of every report.
func Providers() []string { return []string{Anthropic, TypeSafe} }

// Gateway answers model requests. It is safe for concurrent use.
//
// When ctx ends, no new request goes out. A request that is open gets a bounded time to finish: it is paid for
// either way, so its answer is still returned when it arrives in time.
type Gateway interface {
	Mode() Mode
	// Identity returns what the answers to one thinker depend on besides the input: the mode and the models this
	// thinker gets (purpose is its id). It is part of the input hash of its runs and of the input key of its notes.
	// A switch from fake to live, or to another model for this thinker, so causes a new run and new requests, and
	// another model for another thinker does not.
	Identity(purpose string) string
	// Claude sends one request that must be answered with JSON matching its schema.
	Claude(ctx context.Context, request ClaudeRequest) (Result, error)
	// Jev asks typed questions to the decision model Jev (TypeSafe System One).
	Jev(ctx context.Context, request JevRequest) (Result, error)
}

// Result is the answer to a request and what it cost.
type Result struct {
	Data         jsontext.Value // the answer, with its keys in the order of the model
	Model        string
	Provider     string
	InputTokens  int
	OutputTokens int
	CostUSD      float64
}

// Decode reads the answer into v.
func (r Result) Decode(v any) error {
	if err := loose.Unmarshal(r.Data, v); err != nil {
		return fmt.Errorf("answer of %s: %w", r.Model, err)
	}
	return nil
}

// Off is the gateway without models.
type Off struct{}

// Mode returns ModeOff.
func (Off) Mode() Mode { return ModeOff }

// Identity returns the mode.
func (Off) Identity(string) string { return string(ModeOff) }

// Claude refuses the request.
func (Off) Claude(context.Context, ClaudeRequest) (Result, error) { return Result{}, errOff() }

// Jev refuses the request.
func (Off) Jev(context.Context, JevRequest) (Result, error) { return Result{}, errOff() }

func errOff() error {
	return Errorf(ErrUnavailable, "models are switched off (CHECKY_LLM_MODE=off)")
}

// Fake answers with what the Fake function of a request builds. It costs nothing and gives the same answer every time.
type Fake struct{}

// Mode returns ModeFake.
func (Fake) Mode() Mode { return ModeFake }

// Identity returns the mode.
func (Fake) Identity(string) string { return string(ModeFake) }

// Claude returns the fake answer of the request.
func (Fake) Claude(ctx context.Context, request ClaudeRequest) (Result, error) {
	return fakeAnswer(ctx, "fake-claude", request.Fake)
}

// Jev returns the fake answers of the request.
func (Fake) Jev(ctx context.Context, request JevRequest) (Result, error) {
	return fakeAnswer(ctx, "fake-jev", request.Fake)
}

func fakeAnswer(ctx context.Context, model string, build func() any) (Result, error) {
	if ctx.Err() != nil {
		return Result{}, Stopped(ctx)
	}
	if build == nil {
		return Result{}, errors.New("the request has no fake answer")
	}
	data, err := loose.Marshal(build())
	if err != nil {
		return Result{}, fmt.Errorf("fake answer: %w", err)
	}
	return Result{Data: data, Model: model, Provider: string(ModeFake)}, nil
}

// Stopped returns the error of a call whose context has ended.
func Stopped(ctx context.Context) *Error {
	cause := context.Cause(ctx)
	return &Error{Kind: ErrStopped, Message: fmt.Sprintf("the model request was stopped: %v", cause), Cause: cause}
}
