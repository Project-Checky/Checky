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

// late ends when its time is up, and returns err.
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

// The clock of the plugin can run out slightly before the one of Checky. Checky then only has this answer to go by.
func TestARunPastItsTimeLimitIsNoSuccess(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithDeadline(t.Context(), time.Now())
	defer cancel()
	for name, err := range map[string]error{"nil": nil, "its own error": errors.New("half done")} {
		s := &server{thinkers: map[string]Thinker{"acme.late": late{err}}, host: pluginv1.NewHostClient(nil)}
		request := &pluginv1.RunRequest{Thinker: "acme.late"}
		if _, got := s.Run(ctx, request); status.Code(got) != codes.DeadlineExceeded {
			t.Errorf("%s: the run ended with %v", name, got)
		}
		if _, got := s.Fingerprint(ctx, request); status.Code(got) != codes.DeadlineExceeded {
			t.Errorf("%s: the fingerprint ended with %v", name, got)
		}
	}
}
