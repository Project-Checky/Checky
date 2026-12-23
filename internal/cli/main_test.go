package cli_test

import (
	"os"
	"os/signal"
	"syscall"
	"testing"

	"github.com/Project-Checky/Checky/internal/cli"
)

// asChecky makes the test binary behave as the program, so the tests start real processes without a build of their own.
const asChecky = "CHECKY_TEST_AS_PROGRAM"

func TestMain(m *testing.M) {
	if os.Getenv(asChecky) != "" {
		os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
	}
	if signal.Ignored(syscall.SIGINT) { // the processes would inherit that. One with a receiver is reset for them
		signal.Notify(make(chan os.Signal, 1), syscall.SIGINT)
	}
	os.Exit(m.Run())
}
