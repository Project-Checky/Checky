package sdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"

	"github.com/Project-Checky/Checky/sdk/pluginv1"
)

// Run is one run of one thinker. Its methods may be called from several goroutines, until the thinker returns.
type Run struct {
	Repo  string // name of the repository in the configuration of Checky
	Frame Frame  // what this run is about

	id   uint64
	host pluginv1.HostClient
}

// Frame is what a run is about.
type Frame struct {
	Key    string // stands in Note.Frame
	Type   FrameType
	Label  string // "head"
	Commit string // full hash, "" for a run over the whole repository. Of a pair the later one
	Date   string

	CommitFrom, DateFrom, LabelFrom, LabelTo string // of a pair
}

// Note is a note of the board with its payload read into a T. Declare a struct with the fields you need and json tags.
type Note[T any] struct {
	ID            string
	Kind          string
	Summary       string
	Subjects      []Subject
	Frame         string // key of the frame it belongs to
	HasAttachment bool
	Payload       T
}

// Subject is what a note is about, for example the type "module" and the name of the module.
type Subject struct {
	Type, Ref string
}

// Inputs yields the notes of a consumed kind that this frame can see, sorted by id. An error is the last thing it yields.
func Inputs[T any](ctx context.Context, rc *Run, kind string) iter.Seq2[Note[T], error] {
	return func(yield func(Note[T], error) bool) {
		ctx, cancel := context.WithCancel(ctx) // a loop that breaks ends the stream
		defer cancel()
		stream, err := rc.host.Notes(ctx, &pluginv1.NotesRequest{Run: rc.id, Kind: kind})
		for wire, err := range received(stream, err) {
			if err != nil {
				yield(Note[T]{}, fmt.Errorf("read %s: %w", kind, err))
				return
			}
			n := Note[T]{ID: wire.GetId(), Kind: wire.GetKind(), Summary: wire.GetSummary(), Frame: wire.GetFrame(), HasAttachment: wire.GetHasAttachment()}
			for _, s := range wire.GetSubjects() {
				n.Subjects = append(n.Subjects, Subject{Type: s.GetType(), Ref: s.GetRef()})
			}
			if err := json.Unmarshal(wire.GetPayloadJson(), &n.Payload); err != nil {
				yield(Note[T]{}, fmt.Errorf("payload of the %s note %s: %w", kind, n.ID, err))
				return
			}
			if !yield(n, nil) {
				return
			}
		}
	}
}

// Attachment reads the large structure of an input note, for example the edges of a dependency graph.
func Attachment[T any](ctx context.Context, rc *Run, noteID string) (T, error) {
	var out T
	var text bytes.Buffer
	stream, err := rc.host.Attachment(ctx, &pluginv1.AttachmentRequest{Run: rc.id, Note: noteID})
	for chunk, err := range received(stream, err) {
		if err != nil {
			return out, fmt.Errorf("attachment of %s: %w", noteID, err)
		}
		text.Write(chunk.GetData())
	}
	if err := json.Unmarshal(text.Bytes(), &out); err != nil {
		return out, fmt.Errorf("attachment of %s: %w", noteID, err)
	}
	return out, nil
}

// File is a file of the analysed repository.
type File struct {
	Path     string
	Size     int64
	Module   string // as the installation divides the repository, "" outside of every module
	Role     string // "production", "test", ...
	Language string // "" when Checky has no parser for it
}

// Production is the role of the files that make up the product.
const Production = "production"

// Tree lists the files at the commit of the frame, sorted by path.
func (rc *Run) Tree(ctx context.Context) ([]File, error) {
	var out []File
	stream, err := rc.host.Tree(ctx, &pluginv1.TreeRequest{Run: rc.id})
	for f, err := range received(stream, err) {
		if err != nil {
			return nil, fmt.Errorf("list the files: %w", err)
		}
		out = append(out, File{Path: f.GetPath(), Size: f.GetSize(), Module: f.GetModule(), Role: f.GetRole(), Language: f.GetLanguage()})
	}
	return out, nil
}

// Files yields path and content of files at the commit of the frame, in the order of the paths. Ask for all of them in
// one call: only one is in memory at a time. An error is the last thing it yields.
func (rc *Run) Files(ctx context.Context, paths ...string) iter.Seq2[FileContent, error] {
	return func(yield func(FileContent, error) bool) {
		if len(paths) == 0 {
			return
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		stream, err := rc.host.Files(ctx, &pluginv1.FilesRequest{Run: rc.id, Paths: paths})
		for f, err := range received(stream, err) {
			if err != nil {
				yield(FileContent{}, fmt.Errorf("read files: %w", err))
				return
			}
			if !yield(FileContent{Path: f.GetPath(), Data: f.GetData(), Unreadable: f.GetUnreadable()}, nil) {
				return
			}
		}
	}
}

// FileContent is a file with its bytes.
type FileContent struct {
	Path       string
	Data       []byte
	Unreadable string // why there is no Data, for example for a file of more than 50 MiB. Empty for every other file
}

// received turns a stream into a loop that ends without an error at its end.
func received[T any](stream grpc.ServerStreamingClient[T], err error) iter.Seq2[*T, error] {
	return func(yield func(*T, error) bool) {
		for err == nil {
			var item *T
			if item, err = stream.Recv(); err == nil && !yield(item, nil) {
				return
			}
		}
		if !errors.Is(err, io.EOF) {
			yield(nil, readable(err))
		}
	}
}

// hostError is an error from Checky without the gRPC prefix.
type hostError struct{ error }

func (e hostError) Error() string {
	s, _ := status.FromError(e.error)
	return s.Message()
}

func (e hostError) Unwrap() error { return e.error }

func readable(err error) error {
	if err == nil {
		return nil
	}
	return hostError{err}
}

// The categories of a finding.
const (
	Architecture = "architecture"
	ChangeRisk   = "change_risk"
	Testing      = "testing"
	Security     = "security"
)

// Finding is something a detector found at the commit of the frame.
type Finding struct {
	Detector string // "<plugin>.<name>"
	// Key tells the findings of a detector apart. The same problem must have the same key in every snapshot, so leave
	// line numbers out. Empty: the files.
	Key      string
	Category string
	Title    string
	Summary  string // one sentence with the facts
	Strength float64

	Files     []string // at least one. The modules follow from them
	Locations []Location
	Measures  map[string]any
	From      []string // ids of input notes that are its evidence, beside the inputs of the run
}

// Location is a place in a file. Lines count from 1.
type Location struct {
	Path       string
	Start, End int
	Shows      string // what this place shows, may be empty
}

// ReportFindings reports everything the run found. Call it once: Checky keeps the strongest findings of each detector, up
// to the limit of the installation. Refused findings are returned with a reason. Refused turns them into an error.
func (rc *Run) ReportFindings(ctx context.Context, found []Finding) ([]Refusal, error) {
	request := &pluginv1.ReportFindingsRequest{Run: rc.id}
	for _, f := range found {
		wire := &pluginv1.Finding{
			Detector: f.Detector, Key: f.Key, Category: f.Category, Title: f.Title, Summary: f.Summary, Strength: f.Strength, Files: f.Files, From: f.From,
		}
		if wire.Key == "" {
			wire.Key = strings.Join(f.Files, "|")
		}
		for _, l := range f.Locations {
			wire.Locations = append(wire.Locations, &pluginv1.Location{Path: l.Path, Start: int64(l.Start), End: int64(l.End), Shows: l.Shows})
		}
		if f.Measures != nil {
			text, err := json.Marshal(f.Measures)
			if err != nil {
				return nil, fmt.Errorf("measures of the finding %s: %w", wire.GetKey(), err)
			}
			wire.MeasuresJson = text
		}
		request.Findings = append(request.Findings, wire)
	}
	response, err := rc.host.ReportFindings(ctx, request)
	return refusals(response), readable(err)
}

// Metric is a number of the repository or of one module at the commit of the frame.
type Metric struct {
	Name    string // "<plugin>.<name>"
	Module  string // empty: the whole repository
	Value   float64
	Unit    string   // "functions"
	Summary string   // one sentence with the number
	From    []string // ids of the input notes it was counted from. Empty: the inputs of the run
}

// ReportMetrics reports metrics. It may be called several times.
func (rc *Run) ReportMetrics(ctx context.Context, metrics ...Metric) ([]Refusal, error) {
	request := &pluginv1.ReportMetricsRequest{Run: rc.id}
	for _, m := range metrics {
		request.Metrics = append(request.Metrics, &pluginv1.Metric{
			Name: m.Name, Module: m.Module, Value: m.Value, Unit: m.Unit, Summary: m.Summary, From: m.From,
		})
	}
	response, err := rc.host.ReportMetrics(ctx, request)
	return refusals(response), readable(err)
}

// Refusal is a finding or metric that Checky did not accept. The others are kept.
type Refusal struct {
	Item   string // key of the finding, or name of the metric
	Reason string
}

func refusals(response *pluginv1.ReportResponse) []Refusal {
	var out []Refusal
	for _, r := range response.GetRefused() {
		out = append(out, Refusal{Item: r.GetItem(), Reason: r.GetReason()})
	}
	return out
}

// Refused is for a thinker that wants to fail when something was refused:
//
//	return sdk.Refused(rc.ReportFindings(ctx, found))
func Refused(refused []Refusal, err error) error {
	if err != nil || len(refused) == 0 {
		return err
	}
	return fmt.Errorf("%w %d items, the first is %s: %s", ErrRefused, len(refused), refused[0].Item, refused[0].Reason)
}

// Logf writes a line to the output of the run.
func (rc *Run) Logf(ctx context.Context, format string, args ...any) {
	_, _ = rc.host.Log(ctx, &pluginv1.LogRequest{Run: rc.id, Text: fmt.Sprintf(format, args...)}) // a lost log line is no reason to fail
}

// Progress says how far a long run is, for the page that follows it.
func (rc *Run) Progress(ctx context.Context, done, total int) {
	_, _ = rc.host.Progress(ctx, &pluginv1.ProgressRequest{Run: rc.id, Done: int64(done), Total: int64(total)})
}
