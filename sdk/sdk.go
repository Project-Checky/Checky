// Package sdk is for writing Checky plugins.
//
// A plugin is a program whose main function calls Serve with one or more thinkers. Checky starts the plugins listed in
// plugins.yaml:
//
//	func main() {
//		sdk.Serve(sdk.Plugin{Name: "acme", Thinkers: []sdk.Thinker{todo{}}})
//	}
//
// A thinker reads notes and files through its Run and reports findings and metrics. The same input must
// give the same output, so avoid clocks and random numbers, and sort the keys of maps. Package sdktest runs a thinker in a
// test, without Checky. The guide is docs/plugins.md in the Checky repository.
package sdk

import (
	"context"
	"encoding/json"
	"time"

	"github.com/hashicorp/go-hclog"
	"github.com/hashicorp/go-plugin"

	"github.com/Project-Checky/Checky/sdk/pluginv1"
)

// Plugin is what a program offers.
type Plugin struct {
	Name string // as in plugins.yaml. Every id, detector and metric starts with it and a dot

	// Thinkers are the thinkers of a plugin without settings.
	Thinkers []Thinker
	// New makes the thinkers from the "config" of the entry in plugins.yaml, nil when it has none. An error keeps the
	// plugin out, and Checky shows it. It takes the place of Thinkers.
	New func(config json.RawMessage) ([]Thinker, error)
}

// Thinker is one analysis. Checky runs it once per frame and input set, and again when its input, its configuration or
// the program changes. One value serves all runs, one after the other, so keep what belongs to a run out of its fields.
type Thinker interface {
	Manifest() Manifest
	// Run reads its inputs from rc and reports to it. An error drops everything the run has reported. ctx ends at the
	// time limit and when Checky stops, and the process is killed right after.
	Run(ctx context.Context, rc *Run) error
}

// Fingerprinter is a thinker whose result depends on more than its input notes, the configuration and the code, for
// example on a file it reads itself. Files of the analysed repository need no fingerprint when the thinker consumes
// repo.snapshot.
type Fingerprinter interface {
	// Fingerprint returns that as a value that encodes as JSON. A new value causes a new run. It must not report.
	Fingerprint(ctx context.Context, rc *Run) (any, error)
}

// Manifest is what a thinker declares about itself.
type Manifest struct {
	ID      string // "<plugin>.<name>"
	Version string

	Frame     FrameType
	AllFrames bool // also run on the light snapshots and pairs between the key ones

	// Consumes are the kinds of notes the thinker reads. At least one must be required, and none can be a kind
	// the thinker writes itself. To read files, use Own("repo.snapshot").
	Consumes []Input

	Detectors []Detector   // of the findings it reports. Only with the frame Snapshot, because they are ranked per commit
	Metrics   []MetricInfo // that it reports

	Timeout time.Duration // of one run, in whole seconds. 0: the default of the installation
}

// Detector describes one sort of finding.
type Detector struct {
	ID               string // "<plugin>.<name>"
	Singular, Plural string // "large file", "large files"
	// Severity suggests a weight for the ranking, from 0 to 1. 0 leaves it to Checky, and the installation can override it.
	Severity float64
}

// MetricInfo describes a metric.
type MetricInfo struct {
	Name  string // "<plugin>.<name>"
	Label string // "Test coverage"
	Unit  string // may be empty
	Type  MetricType
	// Rising says what a higher value means.
	Rising Rising
	// NotCompared leaves the metric out of the drift between two snapshots.
	NotCompared bool
}

// MetricType says how the values of the modules relate to each other. It has to be set.
type MetricType int

// The types of a metric.
const (
	Count MetricType = iota + 1 // adds up over the modules, for example lines
	Ratio                       // does not add up, for example a share or an average
)

// Rising says what a higher value of a metric means.
type Rising int

// The meanings of a higher value.
const (
	Neutral Rising = iota
	Worse
	Better
)

// FrameType says how often a thinker runs.
type FrameType int

// The types of a frame.
const (
	Repo     FrameType = iota + 1 // once per repository, over all notes
	Snapshot                      // once per analysed commit
	Pair                          // once per pair of analysed commits, to compare them
)

// Input is a kind of note a thinker consumes. The kinds are in docs/plugins.md.
type Input struct {
	Kind     string
	Optional bool // the thinker also runs without such a note
	Scope    Scope
}

// Scope narrows the notes of an input.
type Scope int

// The scopes of an input.
const (
	All        Scope = iota // all notes the frame can see
	OwnCommits              // only the notes that name a commit of the frame
	History                 // git.commit in a snapshot frame: only the commits up to the snapshot
)

// Needs declares a kind without which the thinker does not run.
func Needs(kind string) Input { return Input{Kind: kind} }

// Optional declares a kind the thinker reads when it is there.
func Optional(kind string) Input { return Input{Kind: kind, Optional: true} }

// Own declares a required kind of which a run sees only the notes of its own commits.
func Own(kind string) Input { return Input{Kind: kind, Scope: OwnCommits} }

// Serve runs the plugin until Checky stops it. Call it from main and do not print anything before. Later output is dropped,
// use Run.Logf instead.
func Serve(p Plugin) {
	plugin.Serve(&plugin.ServeConfig{
		HandshakeConfig: pluginv1.Handshake,
		Plugins: pluginv1.ServerSet(func(broker *plugin.GRPCBroker) pluginv1.PluginServer {
			endWithParent()
			return NewServer(p, broker.Dial)
		}),
		GRPCServer: plugin.DefaultGRPCServer,
		Logger:     hclog.NewNullLogger(),
	})
}
