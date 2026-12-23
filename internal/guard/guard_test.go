package guard_test

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/guard"
)

func TestSafely(t *testing.T) {
	t.Parallel()
	if err := guard.Safely(func() error { return nil }); err != nil {
		t.Error(err)
	}
	if err := guard.Safely(func() error { return io.EOF }); err != io.EOF { //nolint:errorlint // the error itself comes back
		t.Error(err)
	}
	err := guard.Safely(func() error { panic(io.ErrUnexpectedEOF) })
	broken, ok := errors.AsType[*guard.PanicError](err)
	if !ok || !errors.Is(err, io.ErrUnexpectedEOF) || err.Error() != "panic: unexpected EOF" {
		t.Fatalf("got %v", err)
	}
	if !strings.Contains(string(broken.Stack), "guard_test.go") {
		t.Errorf("the stack does not name the place:\n%s", broken.Stack)
	}
}
