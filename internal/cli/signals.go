package cli

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// signalError is the cause of a context that a signal has ended.
type signalError struct {
	signal syscall.Signal
}

func (e *signalError) Error() string { return e.signal.String() }

// withSignals returns a context that ends with SIGTERM or an interrupt. The dashboard stops a question that takes too
// long with SIGTERM, and docker stop stops the watcher with it: open requests then still write their line in the usage
// log (docs/adr/0244). A second signal ends the process at once.
func withSignals(parent context.Context) (ctx context.Context, stop func()) {
	ctx, cancel := context.WithCancelCause(parent)

	// A write to a closed pipe must fail like any other write. Unless SIGPIPE has a receiver, it kills the process when
	// the pipe is stdout or stderr, and an open reservation would stay in the usage log.
	pipe := make(chan os.Signal, 1)
	signal.Notify(pipe, syscall.SIGPIPE)

	stops := make(chan os.Signal, 1)
	signal.Notify(stops, syscall.SIGTERM)
	if !signal.Ignored(syscall.SIGINT) { // a shell ignores it for a job in the background
		signal.Notify(stops, syscall.SIGINT)
	}
	go func() {
		select {
		case received := <-stops:
			signal.Stop(stops)
			if number, ok := received.(syscall.Signal); ok {
				cancel(&signalError{signal: number})
			}
		case <-ctx.Done():
		}
	}()
	return ctx, func() {
		signal.Stop(stops)
		signal.Stop(pipe)
		cancel(nil)
	}
}
