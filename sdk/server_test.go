package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/Project-Checky/Checky/sdk/pluginv1"
)

// late runs into the deadline and then returns err.
type late struct{ err error }

func (late) Manifest() Manifest { return Manifest{ID: "acme.late"} }

func (l late) Run(ctx context.Context, _ *Run) error {
	<-ctx.Done()
	return l.err
}

func (l late) Fingerprint(ctx context.Context, _ *Run) (any, error) {
	<-ctx.Done()
	return json.RawMessage(`1`), l.err
}

// The plugin can hit the deadline before Checky does, so it has to report the timeout itself.
func TestALateRunIsATimeout(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithDeadline(t.Context(), time.Now())
	defer cancel()
	for name, err := range map[string]error{"nil": nil, "error": errors.New("no luck")} {
		s := &server{thinkers: map[string]Thinker{"acme.late": late{err}}, host: pluginv1.NewHostClient(nil)}
		request := &pluginv1.RunRequest{Thinker: "acme.late"}
		if _, got := s.Run(ctx, request); status.Code(got) != codes.DeadlineExceeded {
			t.Errorf("%s: run returned %v", name, got)
		}
		if _, got := s.Fingerprint(ctx, request); status.Code(got) != codes.DeadlineExceeded {
			t.Errorf("%s: fingerprint returned %v", name, got)
		}
	}
}
