package cli

import (
	"context"
	"errors"
	"fmt"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/Project-Checky/Checky/internal/quicktext"
	"github.com/Project-Checky/Checky/internal/round"
)

// The exit codes, see the package comment.
const (
	codeFailed     = 1
	codeUsage      = 2
	codeNoAnalysis = 3
	codeSignal     = 128 // plus the number of the signal
)

// exitError ends a command with this code. What there is to say was said.
type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit code %d", int(e)) }

// usageError says that the arguments of a command are wrong.
type usageError struct {
	reason string
}

func (e *usageError) Error() string { return e.reason }

func usagef(format string, args ...any) error {
	return &usageError{reason: fmt.Sprintf(format, args...)}
}

// invalid refuses the value of an argument or an option. The text is part of the contract.
func invalid(argument, reason string) error {
	if argument == "" {
		return usagef("Invalid value: %s", reason)
	}
	return usagef("Invalid value for %s: %s", argument, reason)
}

// exitCode says why a command failed, unless that was said, and returns its exit code.
func (a *app) exitCode(ctx context.Context, command *cobra.Command, err error) int {
	cause := context.Cause(ctx)
	if broken, ok := errors.AsType[*writeError](cause); ok {
		if !errors.Is(broken, syscall.EPIPE) { // a reader that has gone needs no message
			a.err.say(broken.Error())
		}
		return codeFailed
	}
	if stopped, ok := errors.AsType[*signalError](cause); ok { // also when the last request still brought a result
		return codeSignal + int(stopped.signal)
	}
	if err == nil {
		return 0
	}
	if code, ok := errors.AsType[exitError](err); ok {
		return int(code)
	}
	if usage, ok := errors.AsType[*usageError](err); ok {
		a.err.say("Usage: " + command.UseLine() + "\nError: " + usage.reason)
		return codeUsage
	}
	if noModels, ok := errors.AsType[*round.NoModelsError](err); ok {
		a.out.say(noModels.Error())
		return codeUsage
	}
	a.err.say(err.Error())
	if _, ok := errors.AsType[*round.NoAnalysisError](err); ok {
		return codeNoAnalysis
	}
	return codeFailed
}

// asUsage turns the refusal of an argument by the package behind a command into a usage error.
func asUsage(err error) error {
	if input, ok := errors.AsType[*round.InputError](err); ok {
		return invalid("", input.Reason)
	}
	if input, ok := errors.AsType[*quicktext.InputError](err); ok {
		if input.Argument == "question" {
			return invalid("QUESTION", input.Reason)
		}
		return invalid("--"+input.Argument, input.Reason)
	}
	return err
}
