package thinker

import "github.com/Project-Checky/Checky/internal/guard"

// PanicError is a panic in the code of a thinker.
type PanicError = guard.PanicError

// Safely runs fn and returns a panic in it as a *PanicError: a mistake in one thinker must not stop the others. A
// goroutine that a thinker starts needs it too.
func Safely(fn func() error) error { return guard.Safely(fn) }
