package plugin

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/sdk/pluginv1"
)

const (
	findingKind = "finding.candidate"
	metricKind  = "metric.value"

	fingerprintLimit = time.Minute
	leftOpen         = 200 * time.Millisecond // for calls that are still open when a thinker returns
)

// shared is the process that all thinkers of a plugin use in a round. It starts with the first run.
type shared struct {
	*described

	running *process
	runs    uint64
}

// remote is a thinker of a plugin.
type remote struct {
	*shared

	wire     *pluginv1.Manifest
	manifest thinker.Manifest
	broken   error // error of the fingerprint, returned by Run. Returned by Fingerprint it would end the whole round
}

func newRemote(s *shared, m *pluginv1.Manifest) *remote {
	r := &remote{shared: s, wire: m, manifest: thinker.Manifest{
		ID: m.GetId(), Version: m.GetVersion(), Type: thinker.Deterministic, Level: 2, Stage: 2, Frame: frameTypes[m.GetFrame()],
		Timeout: time.Duration(m.GetTimeoutSeconds()) * time.Second,
	}}
	if m.GetAllFrames() {
		r.manifest.Detail = thinker.AllFrames
	}
	if len(m.GetDetectors()) > 0 {
		r.manifest.Produces = append(r.manifest.Produces, findingKind)
	}
	if len(m.GetMetrics()) > 0 {
		r.manifest.Produces = append(r.manifest.Produces, metricKind)
	}
	for _, in := range m.GetConsumes() {
		r.manifest.Consumes = append(r.manifest.Consumes, thinker.Input{Kind: in.GetKind(), Optional: in.GetOptional(), Scope: scopes[in.GetScope()]})
	}
	return r
}

var frameTypes = map[pluginv1.FrameType]note.FrameType{
	pluginv1.FrameType_FRAME_TYPE_REPO:     note.RepoFrame,
	pluginv1.FrameType_FRAME_TYPE_SNAPSHOT: note.SnapshotFrame,
	pluginv1.FrameType_FRAME_TYPE_PAIR:     note.PairFrame,
}

var scopes = map[pluginv1.InputScope]thinker.Scope{
	pluginv1.InputScope_INPUT_SCOPE_UNSPECIFIED: thinker.All,
	pluginv1.InputScope_INPUT_SCOPE_OWN_COMMITS: thinker.OwnCommits,
	pluginv1.InputScope_INPUT_SCOPE_HISTORY:     thinker.History,
}

func (r *remote) Manifest() thinker.Manifest { return r.manifest }

// EndRound ends the process. The first thinker of the plugin does it for all of them.
func (r *remote) EndRound() {
	if r.running != nil {
		r.running.stop()
		r.running = nil
	}
}

// Fingerprint holds everything a run can see besides its input notes and the program itself.
func (r *remote) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	r.broken = nil
	parts := map[string]any{
		"protocol":  pluginv1.ProtocolVersion,
		"config":    cmp.Or(string(r.Config), "null"),
		"arguments": r.Command[1:],
		"env":       environmentOf(r.Env, rc),
		"cap":       rc.Repo.Limits.MaxCandidatesPerDetector, // the runner relies on it, see runner.reuse
	}
	if rc.Repo.Layout != nil {
		parts["layout"] = rc.Repo.Layout.ModuleMap() // the modules and roles of the files
	}
	if !r.wire.GetHasFingerprint() {
		return parts, nil
	}
	limited, cancel := context.WithTimeoutCause(ctx, fingerprintLimit, fmt.Errorf("it took longer than %s", fingerprintLimit))
	defer cancel()
	var own []byte
	err := r.call(limited, rc, true, func(ctx context.Context, p *process, request *pluginv1.RunRequest) error {
		answer, err := p.plugin.Fingerprint(ctx, request)
		own = answer.GetJson()
		return err
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err == nil && !jsontext.Value(own).IsValid() {
		err = errors.New("the answer is no JSON")
	}
	if err != nil {
		r.broken = fmt.Errorf("fingerprint: %w", err)
		return parts, nil
	}
	parts["own"] = jsontext.Value(own)
	return parts, nil
}

// environmentOf returns the values of the named variables: a changed one can change the result.
func environmentOf(names []string, rc *thinker.Run) map[string]string {
	values := make(map[string]string, len(names))
	for _, name := range names {
		if rc.Env != nil {
			values[name] = rc.Env(name)
		}
	}
	return values
}

func (r *remote) Run(ctx context.Context, rc *thinker.Run) error {
	if r.broken != nil {
		return r.broken
	}
	return r.call(ctx, rc, false, func(ctx context.Context, p *process, request *pluginv1.RunRequest) error {
		_, err := p.plugin.Run(ctx, request)
		return err
	})
}

// call runs do with access to rc for the plugin. The access is gone when it returns.
func (r *remote) call(ctx context.Context, rc *thinker.Run, readOnly bool, do func(context.Context, *process, *pluginv1.RunRequest) error) error {
	p, err := r.process(ctx)
	if err != nil {
		return err
	}
	p.serveHost()
	r.runs++
	f := rc.Frame
	request := &pluginv1.RunRequest{Run: r.runs, Thinker: r.manifest.ID, Repo: rc.Repo.Name, HostBroker: hostID, Frame: &pluginv1.Frame{
		Key: f.Key, Type: r.wire.GetFrame(), Label: f.Label, Commit: f.Commit, Date: f.Date,
		CommitFrom: f.CommitFrom, DateFrom: f.DateFrom, LabelFrom: f.LabelFrom, LabelTo: f.LabelTo,
	}}
	end := p.host.begin(ctx, &session{id: r.runs, rc: rc, wire: r.wire, manifest: r.manifest, readOnly: readOnly})
	err = do(ctx, p, request)
	if code := status.Code(err); code == codes.Canceled || code == codes.DeadlineExceeded {
		// the plugin knows the deadline too and can be a little faster than our own clock
		select {
		case <-ctx.Done():
		case <-time.After(grace):
		}
	}
	idle := end()
	if ctx.Err() == nil {
		select {
		case <-idle:
		case <-ctx.Done():
		case <-time.After(leftOpen): // short, because this time counts against the limit of a run that is already done
		}
	}
	select {
	case <-idle:
	default:
		p.kill() // first, because a stream that the plugin does not read stays blocked until the process is gone
		r.running = nil
		<-idle
	}
	if ctx.Err() != nil {
		// the call has returned, but the thinker may still compute, and the next run must not wait for it
		p.kill()
		r.running = nil
		return context.Cause(ctx)
	}
	if err == nil {
		return nil
	}
	err = p.explain(err)
	if p.client.Exited() {
		p.kill()
		r.running = nil // the next run starts a new process
	}
	return err
}

func (r *remote) process(ctx context.Context) (*process, error) {
	if r.running != nil && !r.running.client.Exited() {
		return r.running, nil
	}
	// notes are recorded with the hash of the program, so it must not have changed since
	_, code, err := codeOf(r.path, r.Command[1:])
	if err != nil {
		return nil, err
	}
	if code != r.code {
		return nil, errors.New("the program has changed since the round began. The next round uses the new one")
	}
	p, err := start(ctx, r.described)
	if err != nil {
		return nil, err
	}
	if !p.sameAs(r.described) {
		p.stop()
		return nil, errors.New("the program describes itself differently at every start")
	}
	r.running = p
	return p, nil
}

func jsonObject(text []byte) (out map[string]any, err error) {
	if len(text) > 0 {
		err = json.Unmarshal(text, &out)
	}
	return out, err
}
