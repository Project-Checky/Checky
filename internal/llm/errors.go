package llm

import (
	"errors"
	"fmt"
)

// The kinds of failure a caller tells apart with errors.Is.
var (
	// ErrUnavailable: no model can be called. The mode is off, a key or a price is missing, or the service is down.
	ErrUnavailable = errors.New("model unavailable")
	// ErrBudgetExceeded: a spending limit or the token budget of the thinker is reached.
	ErrBudgetExceeded = errors.New("model budget exceeded")
	// ErrRefused: the model declined or did not return usable output.
	ErrRefused = errors.New("model refused")
	// ErrStopped: the caller's context ended. The cause of the context is in the chain too.
	ErrStopped = errors.New("model request stopped")
)

// Error is a call that ended without an answer.
type Error struct {
	Kind    error  // one of the Err values above, nil for a failure of Checky itself
	Message string // for a reader, without keys and without text of the prompt
	Cause   error  // may be nil
	// Paid holds the model, the tokens and the cost of the attempts that were paid for, or that count with their
	// worst case because nobody knows whether they were processed. It is nil when nothing was billed. The caller
	// adds it to its run before it passes the error on.
	Paid *Result
}

// Errorf returns an Error of the given kind.
func Errorf(kind error, format string, args ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

func (e *Error) Error() string { return e.Message }

// Unwrap returns the kind and the cause.
func (e *Error) Unwrap() []error {
	var chain []error
	for _, err := range []error{e.Kind, e.Cause} {
		if err != nil {
			chain = append(chain, err)
		}
	}
	return chain
}

// PaidBy returns what the attempts behind a failed call have cost, or nil when nothing was billed.
func PaidBy(err error) *Result {
	if failed, ok := errors.AsType[*Error](err); ok {
		return failed.Paid
	}
	return nil
}
