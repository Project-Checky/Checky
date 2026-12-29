// Package sdktest runs a thinker in a test, without Checky. It uses the real protocol in memory and refuses malformed reports
// the same way Checky does. It does not check whether the notes in the test look like real ones.
package sdktest

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net"
	"slices"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/Project-Checky/Checky/sdk"
	"github.com/Project-Checky/Checky/sdk/pluginv1"
)

// World is what a thinker sees.
type World struct {
	Config any // "config" of the entry in plugins.yaml, any value that encodes as JSON
	Repo   string
	// Frame is what the run is about. A field that is not set gets a usual value for the frame of the thinker.
	Frame sdk.Frame
	Files map[string]File // by path
	Notes []Note
}

// File is a file of the repository.
type File struct {
	Text   string
	Module string
	Role   string // "": production

	Language   string // "java", "typescript", "go", "php" or empty
	Unreadable string // the reason, for a file whose content Checky would not hand out
}

// Note is an input. A repo.snapshot for the frame is there without being given.
type Note struct {
	ID         string // "": one that says the kind and the position
	Kind       string
	Summary    string
	Subjects   []sdk.Subject
	Payload    any
	Attachment any
}

// Report is the result of a run. If Err is set, Checky would drop everything else.
type Report struct {
	Findings []*pluginv1.Finding
	Metrics  []*pluginv1.Metric
	Refused  []sdk.Refusal
	Log      []string
	Err      error
}

// Run runs one thinker once. A plugin that Checky would not load fails the test.
func Run(tb testing.TB, p sdk.Plugin, thinkerID string, w World) *Report {
	tb.Helper()
	h := &host{world: w, plugin: p.Name, report: &Report{}}
	client := pluginv1.NewPluginClient(connect(tb, func(s *grpc.Server) {
		conn := connect(tb, func(s *grpc.Server) { pluginv1.RegisterHostServer(s, h) })
		pluginv1.RegisterPluginServer(s, sdk.NewServer(p, func(uint32) (*grpc.ClientConn, error) { return conn, nil }))
	}))
	var config []byte
	if w.Config != nil {
		config = encode(tb, w.Config)
	}
	described, err := client.Describe(tb.Context(), &pluginv1.DescribeRequest{ConfigJson: config})
	if err == nil {
		err = described.Check()
	}
	if err != nil {
		tb.Fatalf("checky would leave the plugin out: %v", err)
	}
	i := slices.IndexFunc(described.GetThinkers(), func(m *pluginv1.Manifest) bool { return m.GetId() == thinkerID })
	if i < 0 {
		tb.Fatalf("the plugin has no thinker %s", thinkerID)
	}
	h.manifest = described.GetThinkers()[i]
	request := h.request()
	h.notes(tb, request.GetFrame())
	if h.manifest.GetHasFingerprint() {
		h.readOnly = true
		if _, err := client.Fingerprint(tb.Context(), request); err != nil {
			tb.Fatalf("fingerprint: %v", err)
		}
		h.readOnly = false
	}
	if _, err := client.Run(tb.Context(), request); err != nil {
		h.report.Err = errors.New(status.Convert(err).Message())
	}
	return h.report
}

func connect(tb testing.TB, register func(*grpc.Server)) *grpc.ClientConn {
	tb.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer(grpc.MaxRecvMsgSize(pluginv1.MaxReport))
	register(server)
	go func() { _ = server.Serve(listener) }() // it ends with Stop
	conn, err := grpc.NewClient("passthrough:///test", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(math.MaxInt32)), // as go-plugin does
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return listener.DialContext(ctx) }))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		_ = conn.Close()
		server.Stop()
	})
	return conn
}

func encode(tb testing.TB, value any) []byte {
	tb.Helper()
	text, err := json.Marshal(value)
	if err != nil {
		tb.Fatal(err)
	}
	return text
}

type host struct {
	pluginv1.UnimplementedHostServer

	world    World
	plugin   string
	manifest *pluginv1.Manifest
	readOnly bool

	inputs      []*pluginv1.Note
	attachments map[string][]byte

	mu       sync.Mutex
	report   *Report
	reported bool
}

const (
	testCommit  = "2222222222222222222222222222222222222222"
	testCommit0 = "1111111111111111111111111111111111111111"
)

func (h *host) request() *pluginv1.RunRequest {
	f := &h.world.Frame
	f.Type = sdk.FrameType(h.manifest.GetFrame())
	setDefault(&h.world.Repo, "example")
	switch f.Type {
	case sdk.Repo:
		setDefault(&f.Key, "repo")
		setDefault(&f.Label, "repo")
	case sdk.Snapshot:
		setDefault(&f.Label, "head")
	case sdk.Pair:
		setDefault(&f.CommitFrom, testCommit0)
		setDefault(&f.DateFrom, "2026-01-01T00:00:00Z")
		setDefault(&f.LabelFrom, "t0")
		setDefault(&f.LabelTo, "head")
		setDefault(&f.Label, f.LabelFrom+".."+f.LabelTo)
	}
	if f.Type != sdk.Repo {
		setDefault(&f.Commit, testCommit)
		setDefault(&f.Date, "2026-06-01T00:00:00Z")
		setDefault(&f.Key, "test:"+f.CommitFrom+f.Commit)
	}
	return &pluginv1.RunRequest{Run: 1, Thinker: h.manifest.GetId(), Repo: h.world.Repo, Frame: &pluginv1.Frame{
		Key: f.Key, Type: h.manifest.GetFrame(), Label: f.Label, Commit: f.Commit, Date: f.Date,
		CommitFrom: f.CommitFrom, DateFrom: f.DateFrom, LabelFrom: f.LabelFrom, LabelTo: f.LabelTo,
	}}
}

func setDefault(field *string, value string) {
	if *field == "" {
		*field = value
	}
}

func (h *host) notes(tb testing.TB, frame *pluginv1.Frame) {
	tb.Helper()
	h.attachments = make(map[string][]byte)
	given := h.world.Notes
	if frame.GetCommit() != "" && !slices.ContainsFunc(given, func(n Note) bool { return n.Kind == "repo.snapshot" }) {
		given = append(slices.Clone(given), Note{
			Kind: "repo.snapshot", Summary: "The snapshot of the test.", Subjects: []sdk.Subject{{Type: "repo", Ref: h.world.Repo}},
			Payload: map[string]any{"commit": frame.GetCommit(), "label": cmp.Or(frame.GetLabelTo(), frame.GetLabel())},
		})
		if frame.GetCommitFrom() != "" {
			given = append(given, Note{
				Kind: "repo.snapshot", Summary: "The earlier snapshot of the test.", Subjects: []sdk.Subject{{Type: "repo", Ref: h.world.Repo}},
				Payload: map[string]any{"commit": frame.GetCommitFrom(), "label": frame.GetLabelFrom()},
			})
		}
	}
	for i, n := range given {
		setDefault(&n.ID, fmt.Sprintf("test-%s-%d", n.Kind, i))
		wire := &pluginv1.Note{
			Id: n.ID, Kind: n.Kind, Summary: n.Summary, Frame: frame.GetKey(), PayloadJson: encode(tb, n.Payload), HasAttachment: n.Attachment != nil,
		}
		for _, s := range n.Subjects {
			wire.Subjects = append(wire.Subjects, &pluginv1.Subject{Type: s.Type, Ref: s.Ref})
		}
		if n.Attachment != nil {
			h.attachments[n.ID] = encode(tb, n.Attachment)
		}
		h.inputs = append(h.inputs, wire)
	}
	slices.SortFunc(h.inputs, func(a, b *pluginv1.Note) int {
		if a.GetId() < b.GetId() {
			return -1
		}
		return 1
	})
	for _, in := range h.manifest.GetConsumes() {
		if !in.GetOptional() && !slices.ContainsFunc(h.inputs, func(n *pluginv1.Note) bool { return n.GetKind() == in.GetKind() }) {
			tb.Fatalf("%s needs %s, and World.Notes has none: checky would not run it", h.manifest.GetId(), in.GetKind())
		}
	}
}

func (h *host) consumes(kind string) bool {
	return slices.ContainsFunc(h.manifest.GetConsumes(), func(in *pluginv1.Input) bool { return in.GetKind() == kind })
}

func (h *host) Notes(request *pluginv1.NotesRequest, stream grpc.ServerStreamingServer[pluginv1.Note]) error {
	if !h.consumes(request.GetKind()) {
		return status.Errorf(codes.InvalidArgument, "%s does not declare %s in its manifest", h.manifest.GetId(), request.GetKind())
	}
	for _, n := range h.inputs {
		if n.GetKind() != request.GetKind() {
			continue
		}
		if err := stream.Send(n); err != nil {
			return err
		}
	}
	return nil
}

func (h *host) Attachment(request *pluginv1.AttachmentRequest, stream grpc.ServerStreamingServer[pluginv1.AttachmentChunk]) error {
	text, found := h.attachments[request.GetNote()]
	if !found {
		return status.Errorf(codes.NotFound, "%s is no input with an attachment", request.GetNote())
	}
	return stream.Send(&pluginv1.AttachmentChunk{Data: text})
}

func (h *host) Tree(_ *pluginv1.TreeRequest, stream grpc.ServerStreamingServer[pluginv1.File]) error {
	if h.world.Frame.Commit == "" {
		return status.Error(codes.FailedPrecondition, "a run over the whole repository has no commit to read files from")
	}
	for _, path := range slices.Sorted(maps.Keys(h.world.Files)) {
		f := h.world.Files[path]
		setDefault(&f.Role, sdk.Production)
		if err := stream.Send(&pluginv1.File{Path: path, Size: int64(len(f.Text)), Module: f.Module, Role: f.Role, Language: f.Language}); err != nil {
			return err
		}
	}
	return nil
}

func (h *host) Files(request *pluginv1.FilesRequest, stream grpc.ServerStreamingServer[pluginv1.FileContent]) error {
	for _, path := range request.GetPaths() {
		f, found := h.world.Files[path]
		if !found {
			return status.Errorf(codes.NotFound, "%s: no such file in this commit", path)
		}
		content := &pluginv1.FileContent{Path: path, Data: []byte(f.Text), Unreadable: f.Unreadable}
		if f.Unreadable != "" {
			content.Data = nil
		}
		if err := stream.Send(content); err != nil {
			return err
		}
	}
	return nil
}

func (h *host) ReportFindings(_ context.Context, request *pluginv1.ReportFindingsRequest) (*pluginv1.ReportResponse, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.mayReport(h.manifest.GetFindings(), "findings"); err != nil {
		return nil, err
	}
	if h.reported {
		return nil, status.Error(codes.FailedPrecondition, "a run reports its findings once")
	}
	h.reported = true
	response := &pluginv1.ReportResponse{}
	wrong := pluginv1.CheckFindings(h.plugin, request.GetFindings())
	for i, f := range request.GetFindings() {
		if h.refuse(response, f.GetKey(), wrong[i], f.GetFrom()) {
			continue
		}
		h.report.Findings = append(h.report.Findings, f)
	}
	return response, nil
}

func (h *host) ReportMetrics(_ context.Context, request *pluginv1.ReportMetricsRequest) (*pluginv1.ReportResponse, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.mayReport(h.manifest.GetMetrics(), "metrics"); err != nil {
		return nil, err
	}
	response := &pluginv1.ReportResponse{}
	for _, m := range request.GetMetrics() {
		if h.refuse(response, m.GetName(), m.Check(h.plugin), m.GetFrom()) {
			continue
		}
		h.report.Metrics = append(h.report.Metrics, m)
	}
	return response, nil
}

func (h *host) mayReport(declared bool, what string) error {
	if h.readOnly {
		return status.Error(codes.FailedPrecondition, "a fingerprint only reads")
	}
	if !declared {
		return status.Errorf(codes.FailedPrecondition, "the manifest of %s does not declare %s", h.manifest.GetId(), what)
	}
	return nil
}

func (h *host) refuse(response *pluginv1.ReportResponse, item string, err error, from []string) bool {
	for _, id := range from {
		if err == nil && !slices.ContainsFunc(h.inputs, func(n *pluginv1.Note) bool { return n.GetId() == id && h.consumes(n.GetKind()) }) {
			err = fmt.Errorf("%s is no input of this run", id)
		}
	}
	if err == nil {
		return false
	}
	response.Refused = append(response.Refused, &pluginv1.Refusal{Item: item, Reason: err.Error()})
	h.report.Refused = append(h.report.Refused, sdk.Refusal{Item: item, Reason: err.Error()})
	return true
}

func (h *host) Log(_ context.Context, request *pluginv1.LogRequest) (*pluginv1.LogResponse, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.report.Log = append(h.report.Log, request.GetText())
	return &pluginv1.LogResponse{}, nil
}

func (h *host) Progress(context.Context, *pluginv1.ProgressRequest) (*pluginv1.ProgressResponse, error) {
	return &pluginv1.ProgressResponse{}, nil
}
