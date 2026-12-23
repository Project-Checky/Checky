package thinker

import (
	"context"
	"fmt"
	"slices"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
)

// Run is everything one run of one thinker may use. It belongs to the goroutine of the run, except for Models, Git and
// Board, which are safe for concurrent use. Goroutines that read the board side by side need one context, see board.Board.
type Run struct {
	Repo   *config.Repo
	Frame  note.Frame   // what this run is about
	Frames []note.Frame // of the whole analysis
	Git    *gitrepo.Repo
	// Board is for looking things up besides the declared inputs. What a thinker finds there that way is no part of its
	// input set: put it into the fingerprint when a change must cause a new run.
	Board  *board.Reader
	Models *Models
	Env    llm.Env // the environment, for a setting that has a variable of its own
	// Question is the id of the question that the round of checky ask answers, "" in every other round.
	Question string

	manifest Manifest
	inputs   []*inputSet
	log      func(string)
	progress func(done, total int)
	out      Output
}

// Setup is what the runner makes a Run of.
type Setup struct {
	Thinker  Thinker
	Manifest Manifest
	Repo     *config.Repo
	Frame    note.Frame
	Frames   []note.Frame
	Git      *gitrepo.Repo
	Board    *board.Reader
	Access   ModelAccess
	Env      llm.Env
	Question string
	Inputs   []InputIDs // in the order of the manifest, without the kinds it does not read

	Log      func(string)          // may be nil
	Progress func(done, total int) // may be nil
	OnAnswer func(Answered)        // may be nil. Called for one answer at a time
}

// InputIDs are the notes of one kind a run may read, sorted by id. They are decoded when the thinker first asks for
// them: the runner needs only the ids to see that it has processed an input set before, and decoding every note of
// every step for that was most of an idle round.
type InputIDs struct {
	Kind string
	IDs  []string
}

type inputSet struct {
	InputIDs

	notes  []*note.Note
	loaded bool
}

// NewRun returns the run of a thinker.
func NewRun(s Setup) *Run {
	rc := &Run{
		Repo: s.Repo, Frame: s.Frame, Frames: s.Frames, Git: s.Git, Board: s.Board, Env: s.Env, Question: s.Question,
		manifest: s.Manifest, log: s.Log, progress: s.Progress,
	}
	for _, in := range s.Inputs {
		rc.inputs = append(rc.inputs, &inputSet{InputIDs: in})
	}
	rc.Models = newModels(s.Access, s.Manifest.ID, s.OnAnswer, func() (int, error) {
		if t, ok := s.Thinker.(TokenBudgeter); ok {
			return t.TokenBudget(rc)
		}
		return s.Manifest.TokenBudget, nil
	})
	return rc
}

// Manifest returns the manifest of the thinker that runs.
func (rc *Run) Manifest() Manifest { return rc.manifest }

// Note is a note with its payload read into the struct of its kind.
type Note[T any] struct {
	*note.Note

	Payload T
}

// As reads the payload of a note.
func As[T any](n *note.Note) (Note[T], error) {
	payload, err := note.PayloadOf[T](n)
	return Note[T]{Note: n, Payload: payload}, err
}

// AllAs reads the payloads of notes of one kind.
func AllAs[T any](notes []*note.Note) ([]Note[T], error) {
	out := make([]Note[T], len(notes))
	for i, n := range notes {
		var err error
		if out[i], err = As[T](n); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// IDs returns the ids of notes, for From and WithPack.
func IDs[T any](notes []Note[T]) []string {
	ids := make([]string, len(notes))
	for i, n := range notes {
		ids[i] = n.ID
	}
	return ids
}

// Inputs returns the current notes of a consumed kind that this frame can see, sorted by id. T is the payload struct
// of the kind: for a part of it take RawInputs and AllAs. A kind the manifest does not declare, or declares with After, is an error.
func (rc *Run) Inputs[T any](ctx context.Context, kindName string) ([]Note[T], error) {
	notes, err := rc.typed[T](ctx, kindName)
	if err != nil {
		return nil, err
	}
	return AllAs[T](notes)
}

// InputsIn is Inputs for the notes of one frame, named by its key.
func (rc *Run) InputsIn[T any](ctx context.Context, kindName, frame string) ([]Note[T], error) {
	notes, err := rc.typed[T](ctx, kindName)
	if err != nil {
		return nil, err
	}
	return AllAs[T](inFrame(notes, frame))
}

// typed is RawInputs for a caller that reads the payloads as T.
func (rc *Run) typed[T any](ctx context.Context, kindName string) ([]*note.Note, error) {
	if spec, known := kind.Lookup(kindName); known {
		if err := spec.Holds[T](); err != nil {
			return nil, fmt.Errorf("inputs of %s: %w", rc.manifest.ID, err)
		}
	}
	return rc.RawInputs(ctx, kindName)
}

// InputIDs returns the ids that Inputs gives, without reading the notes.
func (rc *Run) InputIDs(kindName string) ([]string, error) {
	in, err := rc.input(kindName)
	if err != nil {
		return nil, err
	}
	return in.IDs, nil
}

// RawInputs is Inputs for a thinker that needs no payload. The slice is shared: do not change it.
func (rc *Run) RawInputs(ctx context.Context, kindName string) ([]*note.Note, error) {
	in, err := rc.input(kindName)
	if err != nil || in.loaded {
		return in.read(), err
	}
	// the ids are those of current notes, and a note never changes under its id
	if in.notes, err = rc.Board.GetMany(ctx, in.IDs); err != nil {
		return nil, fmt.Errorf("inputs of %s: %w", rc.manifest.ID, err)
	}
	in.loaded = true
	return in.notes, nil
}

func (in *inputSet) read() []*note.Note {
	if in == nil {
		return nil
	}
	return in.notes
}

func (rc *Run) input(kindName string) (*inputSet, error) {
	i := slices.IndexFunc(rc.inputs, func(in *inputSet) bool { return in.Kind == kindName })
	if i < 0 {
		return nil, fmt.Errorf("%s does not declare %s in its manifest, or only to run after it", rc.manifest.ID, kindName)
	}
	return rc.inputs[i], nil
}

func inFrame(notes []*note.Note, frame string) []*note.Note {
	var out []*note.Note
	for _, n := range notes {
		if n.Frame == frame {
			out = append(out, n)
		}
	}
	return out
}

// One returns the single note of a consumed kind for this frame, for example the dependency graph of a snapshot, or
// nil when there is none. Several are an error: picking one by its id would be a guess, and the run would look fine.
//
// In a snapshot frame the notes of that frame come first. Feeders run in the repo frame and name the snapshot in the
// field "commit" of the payload, so a note with the commit of this snapshot matches too.
func (rc *Run) One[T any](ctx context.Context, kindName string) (*Note[T], error) {
	notes, err := rc.typed[T](ctx, kindName)
	if err != nil {
		return nil, err
	}
	if rc.Frame.Type == note.SnapshotFrame {
		own := inFrame(notes, rc.Frame.Key)
		if len(own) == 0 {
			if own, err = ofCommit(notes, rc.Frame.Commit); err != nil {
				return nil, err
			}
		}
		notes = own
	}
	switch len(notes) {
	case 0:
		return nil, nil // no note is a normal answer, as for board.Reader.Get
	case 1:
		found, err := As[T](notes[0])
		return &found, err
	}
	return nil, fmt.Errorf("%s asked for one %s note in %s, there are %d", rc.manifest.ID, kindName, rc.Frame.Key, len(notes))
}

func ofCommit(notes []*note.Note, commit string) ([]*note.Note, error) {
	var out []*note.Note
	for _, n := range notes {
		payload, err := note.PayloadOf[struct {
			Commit any `json:"commit"`
		}](n)
		if err != nil {
			return nil, err
		}
		if payload.Commit == commit && commit != "" {
			out = append(out, n)
		}
	}
	return out, nil
}

// Attachment returns the large structure of a note, or the zero T when it has none. T is one of the attachment types
// of package kind. The value is shared by all callers: do not change it.
func (rc *Run) Attachment[T any](n *note.Note) (T, error) {
	return board.DecodeAttachment[T](rc.Board.Attachment(n))
}

// Snapshots returns the snapshot frames of the analysis, by date.
func (rc *Run) Snapshots() []note.Frame {
	return slices.DeleteFunc(slices.Clone(rc.Frames), func(f note.Frame) bool { return f.Type != note.SnapshotFrame })
}

// Progress says how far a long run is: done of total pieces of work. Only a reader who waits sees it.
func (rc *Run) Progress(done, total int) {
	if rc.progress != nil {
		rc.progress(done, total)
	}
}

// Logf prints a line below the line of the run.
func (rc *Run) Logf(format string, args ...any) {
	if rc.log != nil {
		rc.log("  " + rc.manifest.ID + ": " + fmt.Sprintf(format, args...))
	}
}
