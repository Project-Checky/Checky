package sdk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/Project-Checky/Checky/sdk/pluginv1"
)

type server struct {
	pluginv1.UnimplementedPluginServer

	plugin Plugin
	dial   func(broker uint32) (*grpc.ClientConn, error)

	mu       sync.Mutex
	thinkers map[string]Thinker
	host     pluginv1.HostClient
}

// NewServer returns a plugin as Checky calls it. Serve and package sdktest use it, a plugin does not need it.
func NewServer(p Plugin, dial func(broker uint32) (*grpc.ClientConn, error)) pluginv1.PluginServer {
	return &server{plugin: p, dial: dial}
}

func (s *server) Describe(_ context.Context, request *pluginv1.DescribeRequest) (*pluginv1.DescribeResponse, error) {
	thinkers := s.plugin.Thinkers
	if s.plugin.New != nil {
		err := safely(func() (err error) {
			thinkers, err = s.plugin.New(request.GetConfigJson())
			return err
		})
		if err != nil {
			return nil, status.Error(codes.InvalidArgument, err.Error())
		}
	}
	out := &pluginv1.DescribeResponse{Name: s.plugin.Name}
	byID := make(map[string]Thinker, len(thinkers))
	for _, t := range thinkers {
		m := t.Manifest()
		_, hasFingerprint := t.(Fingerprinter)
		wire := &pluginv1.Manifest{
			Id: m.ID, Version: m.Version, Frame: pluginv1.FrameType(m.Frame), AllFrames: m.AllFrames, //nolint:gosec // the values are the same, and a wrong one is refused
			TimeoutSeconds: int64((m.Timeout + time.Second - 1) / time.Second), HasFingerprint: hasFingerprint,
		}
		for _, in := range m.Consumes {
			wire.Consumes = append(wire.Consumes, &pluginv1.Input{Kind: in.Kind, Optional: in.Optional, Scope: pluginv1.InputScope(in.Scope)}) //nolint:gosec // as above
		}
		for _, d := range m.Detectors {
			detector := &pluginv1.Detector{Id: d.ID, Singular: d.Singular, Plural: d.Plural}
			if d.Severity != 0 {
				detector.Severity = &d.Severity
			}
			wire.Detectors = append(wire.Detectors, detector)
		}
		for _, info := range m.Metrics {
			wire.Metrics = append(wire.Metrics, &pluginv1.MetricInfo{
				Name: info.Name, Label: info.Label, Unit: info.Unit, NotCompared: info.NotCompared,
				Type: pluginv1.MetricType(info.Type), Rising: pluginv1.Rising(info.Rising), //nolint:gosec // as above
			})
		}
		byID[m.ID] = t
		out.Thinkers = append(out.Thinkers, wire)
	}
	s.mu.Lock()
	s.thinkers = byID
	s.mu.Unlock()
	return out, nil
}

func (s *server) Run(ctx context.Context, request *pluginv1.RunRequest) (*pluginv1.RunResponse, error) {
	t, rc, err := s.start(request)
	if err != nil {
		return nil, err
	}
	if err := outcome(ctx, safely(func() error { return t.Run(ctx, rc) })); err != nil {
		return nil, err
	}
	return &pluginv1.RunResponse{}, nil
}

func (s *server) Fingerprint(ctx context.Context, request *pluginv1.RunRequest) (*pluginv1.FingerprintResponse, error) {
	t, rc, err := s.start(request)
	if err != nil {
		return nil, err
	}
	f, ok := t.(Fingerprinter)
	if !ok {
		return nil, status.Errorf(codes.FailedPrecondition, "%s has no fingerprint", request.GetThinker())
	}
	var text []byte
	err = safely(func() error {
		value, err := f.Fingerprint(ctx, rc)
		if err != nil {
			return err
		}
		text, err = json.Marshal(value)
		return err
	})
	if err := outcome(ctx, err); err != nil {
		return nil, err
	}
	return &pluginv1.FingerprintResponse{Json: text}, nil
}

func (s *server) start(request *pluginv1.RunRequest) (Thinker, *Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.thinkers[request.GetThinker()]
	if t == nil {
		return nil, nil, status.Errorf(codes.NotFound, "the plugin has no thinker %s", request.GetThinker())
	}
	if s.host == nil {
		conn, err := s.dial(request.GetHostBroker())
		if err != nil {
			return nil, nil, status.Errorf(codes.Unavailable, "connect to checky: %v", err)
		}
		s.host = pluginv1.NewHostClient(conn) // it lives as long as the process
	}
	f := request.GetFrame()
	return t, &Run{
		Repo: request.GetRepo(), id: request.GetRun(), host: s.host,
		Frame: Frame{
			Key: f.GetKey(), Type: FrameType(f.GetType()), Label: f.GetLabel(), Commit: f.GetCommit(), Date: f.GetDate(),
			CommitFrom: f.GetCommitFrom(), DateFrom: f.GetDateFrom(), LabelFrom: f.GetLabelFrom(), LabelTo: f.GetLabelTo(),
		},
	}, nil
}

// outcome is what Checky gets to know about a call that returned err. A thinker that stops at the time limit often returns
// nil, but its work is not complete.
func outcome(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return status.FromContextError(ctx.Err()).Err()
	case err != nil:
		return failure(err)
	}
	return nil
}

// failure turns an error into a status. Errors that came from the host already have one, so keep its code.
func failure(err error) error {
	if s, ok := status.FromError(err); ok {
		return status.Error(s.Code(), err.Error())
	}
	return status.Error(codes.Unknown, err.Error())
}

type panicError struct {
	value any
	stack []byte
}

func (e *panicError) Error() string { return fmt.Sprintf("panic: %v\n%s", e.value, e.stack) }

func safely(fn func() error) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = &panicError{value: value, stack: debug.Stack()}
		}
	}()
	return fn()
}

// ErrRefused is what the error of Refused wraps.
var ErrRefused = errors.New("checky refused")
