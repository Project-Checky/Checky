package plugin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/Project-Checky/Checky/internal/gate"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/guard"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/finding"
	"github.com/Project-Checky/Checky/sdk/pluginv1"
)

const (
	chunkBytes = 1 << 20 // of an attachment in one message
	// sourceLimit is that of thinker.Run.Emit: more notes of one kind are sources only when the plugin names them.
	sourceLimit = 50
)

// host answers what a plugin asks during a run.
type host struct {
	pluginv1.UnimplementedHostServer

	mu  sync.Mutex
	now *session // the run under way, nil between two
}

// session is one run as the plugin sees it.
type session struct {
	id       uint64
	rc       *thinker.Run
	wire     *pluginv1.Manifest
	manifest thinker.Manifest
	readOnly bool // a fingerprint

	ctx  context.Context // of the run. Every read of the board shares it, as board.Board asks for
	stop context.CancelFunc
	open sync.WaitGroup // calls being answered

	mu       sync.Mutex // guards rc, which belongs to one goroutine
	reported bool
}

// begin gives the plugin access to a run, and end takes it away. Wait for idle before using the run again: until then a call
// is still being answered. That can block if the plugin left a stream open and does not read it.
func (h *host) begin(ctx context.Context, s *session) (end func() (idle <-chan struct{})) {
	s.ctx, s.stop = context.WithCancel(ctx)
	h.mu.Lock()
	h.now = s
	h.mu.Unlock()
	return func() <-chan struct{} {
		h.mu.Lock()
		h.now = nil
		h.mu.Unlock()
		s.stop()
		idle := make(chan struct{})
		go func() {
			s.open.Wait()
			close(idle)
		}()
		return idle
	}
}

// enter returns the run a call is about. Call done when it is answered.
func (h *host) enter(run uint64) (s *session, done func(), err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.now == nil || h.now.id != run {
		return nil, nil, status.Error(codes.Canceled, "this run is over")
	}
	h.now.open.Add(1)
	return h.now, h.now.open.Done, nil
}

// Without a guard, a panic in a handler would take Checky down.
func guardCall(ctx context.Context, request any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (answer any, err error) {
	err = guard.Safely(func() (err error) {
		answer, err = handler(ctx, request)
		return err
	})
	return answer, err
}

func guardStream(server any, stream grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	return guard.Safely(func() error { return handler(server, stream) })
}

func (h *host) Notes(request *pluginv1.NotesRequest, stream grpc.ServerStreamingServer[pluginv1.Note]) error {
	s, done, err := h.enter(request.GetRun())
	if err != nil {
		return err
	}
	defer done()
	s.mu.Lock()
	notes, err := s.rc.RawInputs(s.ctx, request.GetKind())
	s.mu.Unlock()
	if err != nil {
		return err
	}
	for _, n := range notes {
		if err := s.send(func() error { return stream.Send(wireNote(n)) }); err != nil {
			return err
		}
	}
	return nil
}

// send sends one item of a stream unless the run is over.
func (s *session) send(send func() error) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	return send()
}

func wireNote(n *note.Note) *pluginv1.Note {
	out := &pluginv1.Note{
		Id: n.ID, Kind: n.Kind, Summary: n.Summary, Frame: n.Frame, PayloadJson: n.Payload, HasAttachment: n.Attachment != "",
	}
	for _, about := range n.Subjects {
		out.Subjects = append(out.Subjects, &pluginv1.Subject{Type: about.Type, Ref: about.Ref})
	}
	return out
}

func (h *host) Attachment(request *pluginv1.AttachmentRequest, stream grpc.ServerStreamingServer[pluginv1.AttachmentChunk]) error {
	s, done, err := h.enter(request.GetRun())
	if err != nil {
		return err
	}
	defer done()
	text, err := s.attachment(request.GetNote())
	if err != nil {
		return err
	}
	for chunk := range slices.Chunk(text, chunkBytes) {
		if err := s.send(func() error { return stream.Send(&pluginv1.AttachmentChunk{Data: chunk}) }); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) attachment(id string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.isInput(id); err != nil {
		return nil, err
	}
	n, err := s.rc.Board.Get(s.ctx, id)
	if err != nil {
		return nil, err
	}
	if n == nil || n.Attachment == "" {
		return nil, fmt.Errorf("%s has no attachment", id)
	}
	return s.rc.Board.Attachment(n).JSON()
}

func (s *session) isInput(id string) error {
	for _, in := range s.manifest.Consumes {
		ids, err := s.rc.InputIDs(in.Kind)
		if err != nil {
			return err
		}
		if slices.Contains(ids, id) {
			return nil
		}
	}
	return fmt.Errorf("%s is no input of this run", id)
}

var errNoCommit = errors.New("a run over the whole repository has no commit to read files from")

func (h *host) Tree(request *pluginv1.TreeRequest, stream grpc.ServerStreamingServer[pluginv1.File]) error {
	s, done, err := h.enter(request.GetRun())
	if err != nil {
		return err
	}
	defer done()
	if s.rc.Frame.Commit == "" {
		return errNoCommit
	}
	entries, err := s.rc.Git.Tree(s.ctx, s.rc.Frame.Commit)
	if err != nil {
		return err
	}
	layout := s.rc.Repo.Layout
	for _, e := range entries {
		module, _ := layout.Module(e.Path)
		file := &pluginv1.File{Path: e.Path, Size: e.Size, Module: module, Role: layout.Role(e.Path), Language: layout.Language(e.Path)}
		if err := s.send(func() error { return stream.Send(file) }); err != nil {
			return err
		}
	}
	return nil
}

func (h *host) Files(request *pluginv1.FilesRequest, stream grpc.ServerStreamingServer[pluginv1.FileContent]) error {
	s, done, err := h.enter(request.GetRun())
	if err != nil {
		return err
	}
	defer done()
	if s.rc.Frame.Commit == "" {
		return errNoCommit
	}
	entries, err := s.rc.Git.Tree(s.ctx, s.rc.Frame.Commit)
	if err != nil {
		return err
	}
	// read by blob, because Tree cleans up paths that are not UTF-8 and Git would not find the file by that name
	blobs := make(map[string]string, len(entries))
	for _, e := range entries {
		blobs[e.Path] = e.Blob
	}
	for _, path := range request.GetPaths() {
		blob, found := blobs[path]
		if !found {
			return status.Errorf(codes.NotFound, "%s: no such file in this commit", path)
		}
		content := &pluginv1.FileContent{Path: path}
		content.Data, err = s.rc.Git.Blob(s.ctx, blob)
		if errors.Is(err, gitrepo.ErrTooLarge) { // skip the file, not the whole request
			content.Unreadable = gitrepo.ErrTooLarge.Error()
		} else if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if err := s.send(func() error { return stream.Send(content) }); err != nil {
			return err
		}
	}
	return nil
}

func (h *host) ReportFindings(_ context.Context, request *pluginv1.ReportFindingsRequest) (*pluginv1.ReportResponse, error) {
	s, done, err := h.enter(request.GetRun())
	if err != nil {
		return nil, err
	}
	defer done()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.mayReport(findingKind, "detectors"); err != nil {
		return nil, err
	}
	if s.reported {
		return nil, errors.New("a run reports its findings once: the limit per detector counts over all of them")
	}
	s.reported = true

	var refused refusals
	var drafts []finding.Draft
	keys := make(map[string]string) // by summary, because the gate does not return the key
	wrong := s.wire.CheckFindings(request.GetFindings())
	for i, f := range request.GetFindings() {
		draft, err := s.draftOf(f, wrong[i])
		if err != nil {
			refused.add(s.rc, findingKind, f.GetKey(), f.GetSummary(), err)
			continue
		}
		drafts = append(drafts, draft)
		keys[gate.Reject(findingKind, f.GetSummary(), "").Summary] = f.GetKey()
	}
	sources, err := s.sources(nil)
	if err != nil {
		return nil, err
	}
	before := len(s.rc.Output().Rejected)
	if _, err := finding.Write(s.rc, drafts, sources...); err != nil {
		return nil, err
	}
	for _, r := range s.rc.Output().Rejected[before:] {
		refused = append(refused, &pluginv1.Refusal{Item: cmp.Or(keys[r.Summary], r.Summary), Reason: r.Reason})
	}
	return &pluginv1.ReportResponse{Refused: refused}, nil
}

func (s *session) mayReport(kindName, what string) error {
	if s.readOnly {
		return errors.New("a fingerprint only reads")
	}
	if !slices.Contains(s.manifest.Produces, kindName) {
		return fmt.Errorf("the manifest of %s does not declare %s", s.manifest.ID, what)
	}
	return nil
}

func (s *session) draftOf(f *pluginv1.Finding, wrong error) (finding.Draft, error) {
	if wrong != nil {
		return finding.Draft{}, wrong
	}
	measures, err := jsonObject(f.GetMeasuresJson())
	if err != nil {
		return finding.Draft{}, fmt.Errorf("measures: %w", err)
	}
	d := finding.Draft{Key: f.GetKey(), Strength: []float64{f.GetStrength()}, Summary: f.GetSummary(), Finding: kind.FindingCandidate{
		Detector: f.GetDetector(), Category: f.GetCategory(), Title: f.GetTitle(), Files: f.GetFiles(), Measures: kind.ObjectOf(measures),
	}}
	if declared := s.wire.Detector(f.GetDetector()); declared != nil {
		d.Finding.DetectorNames = &kind.DetectorNames{Singular: declared.GetSingular(), Plural: declared.GetPlural()}
		d.Finding.Severity = declared.Severity
	}
	for _, id := range f.GetFrom() {
		if err := s.isInput(id); err != nil {
			return finding.Draft{}, err
		}
		d.Evidence = append(d.Evidence, finding.Evidence{Note: id})
	}
	for _, l := range f.GetLocations() {
		d.Finding.Locations = append(d.Finding.Locations, kind.Location{
			Path: l.GetPath(), Start: int(l.GetStart()), End: int(l.GetEnd()), Role: l.GetShows(),
		})
	}
	for _, path := range f.GetFiles() {
		if module, _ := s.rc.Repo.Layout.Module(path); module != "" && !slices.Contains(d.Finding.Modules, module) {
			d.Finding.Modules = append(d.Finding.Modules, module)
		}
	}
	return d, nil
}

// sources returns the notes a report rests on: those it names, else the inputs as thinker.Run.Emit takes them.
func (s *session) sources(named []string) ([]string, error) {
	for _, id := range named {
		if err := s.isInput(id); err != nil {
			return nil, err
		}
	}
	if len(named) > 0 {
		return named, nil
	}
	var small, all []string
	for _, in := range s.manifest.Consumes {
		ids, err := s.rc.InputIDs(in.Kind)
		if err != nil {
			return nil, err
		}
		all = append(all, ids...)
		if len(ids) <= sourceLimit {
			small = append(small, ids...)
		}
	}
	if len(small) == 0 {
		return all, nil
	}
	return small, nil
}

func (h *host) ReportMetrics(_ context.Context, request *pluginv1.ReportMetricsRequest) (*pluginv1.ReportResponse, error) {
	s, done, err := h.enter(request.GetRun())
	if err != nil {
		return nil, err
	}
	defer done()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.mayReport(metricKind, "metrics"); err != nil {
		return nil, err
	}
	var refused refusals
	for _, m := range request.GetMetrics() {
		err := s.wire.CheckMetric(m)
		var sources []string
		if err == nil {
			sources, err = s.sources(m.GetFrom())
		}
		if err != nil {
			refused.add(s.rc, metricKind, m.GetName(), m.GetSummary(), err)
			continue
		}
		scope, about := "repo", note.About("repo", s.rc.Repo.Name)
		if m.GetModule() != "" {
			scope, about = "module", note.About("module", m.GetModule())
		}
		before := len(s.rc.Output().Rejected)
		draft := s.rc.Draft(metricKind, m.GetSummary(), kind.MetricValue{
			Metric: m.GetName(), Scope: scope, Value: new(m.GetValue()), Unit: s.wire.Metric(m.GetName()).GetUnit(),
			Details: detailsOf(s.wire.Metric(m.GetName())), Commit: s.rc.Frame.Commit,
		}, about)
		if _, err := s.rc.Emit(draft, thinker.From(sources...)); err != nil {
			return nil, err
		}
		for _, r := range s.rc.Output().Rejected[before:] {
			refused = append(refused, &pluginv1.Refusal{Item: m.GetName(), Reason: r.Reason})
		}
	}
	return &pluginv1.ReportResponse{Refused: refused}, nil
}

// detailsOf returns the declaration of a metric for its note, so other thinkers do not need a list of plugin metrics.
func detailsOf(info *pluginv1.MetricInfo) kind.MetricDetails {
	d := kind.MetricDetails{Label: info.GetLabel(), Ratio: info.GetType() == pluginv1.MetricType_METRIC_TYPE_RATIO, NotCompared: info.GetNotCompared()}
	switch info.GetRising() {
	case pluginv1.Rising_RISING_WORSE:
		d.Rising = kind.Worse
	case pluginv1.Rising_RISING_BETTER:
		d.Rising = kind.Better
	}
	return d
}

type refusals []*pluginv1.Refusal

// add records a refusal in the run and tells the plugin.
func (r *refusals) add(rc *thinker.Run, kindName, item, summary string, err error) {
	rc.Reject(note.Rejection{What: "note", Reason: err.Error(), Kind: kindName, Summary: summary})
	*r = append(*r, &pluginv1.Refusal{Item: item, Reason: err.Error()})
}

func (h *host) Log(_ context.Context, request *pluginv1.LogRequest) (*pluginv1.LogResponse, error) {
	s, done, err := h.enter(request.GetRun())
	if err != nil {
		return nil, err
	}
	defer done()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rc.Logf("%s", request.GetText())
	return &pluginv1.LogResponse{}, nil
}

func (h *host) Progress(_ context.Context, request *pluginv1.ProgressRequest) (*pluginv1.ProgressResponse, error) {
	s, done, err := h.enter(request.GetRun())
	if err != nil {
		return nil, err
	}
	defer done()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rc.Progress(int(request.GetDone()), int(request.GetTotal()))
	return &pluginv1.ProgressResponse{}, nil
}
