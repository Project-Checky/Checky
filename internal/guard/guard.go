// Package guard turns a panic into an error. recover works only in the goroutine that panics, so every goroutine that
// does the work of a thinker needs a guard of its own.
package guard

import (
	"fmt"
	"runtime/debug"
)

// PanicError is a panic in guarded code.
type PanicError struct {
	Value any
	Stack []byte
}

func (e *PanicError) Error() string { return fmt.Sprintf("panic: %v", e.Value) }

// Unwrap returns the value when it is an error.
func (e *PanicError) Unwrap() error {
	err, _ := e.Value.(error)
	return err
}

// Safely runs fn and returns a panic in it as a *PanicError.
func Safely(fn func() error) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = &PanicError{Value: value, Stack: debug.Stack()}
		}
	}()
	return fn()
}
