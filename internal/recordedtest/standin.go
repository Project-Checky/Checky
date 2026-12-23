package recordedtest

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// StandIns returns a thinker for every recorded one that thinkers lacks. It hands the recorded output of that thinker
// to the gate and adds its recorded requests to the recorder, so a round over a part of the catalogue is complete. When
// thinkers is empty, a round tests the runner, the gate and the board against the recording, and this package.
func StandIns(example string, variant Variant, thinkers []thinker.Registered, recorder *Recorder) ([]thinker.Registered, error) {
	entries, err := readCatalog(example)
	if err != nil {
		return nil, err
	}
	entries = slices.DeleteFunc(entries, func(e catalogEntry) bool {
		return slices.ContainsFunc(thinkers, func(t thinker.Registered) bool { return t.Manifest.ID == e.ID })
	})
	if len(entries) == 0 {
		return nil, nil
	}
	recorded, err := ReadGolden(example, variant)
	if err != nil {
		return nil, err
	}
	var out []thinker.Registered
	for _, e := range entries {
		out = append(out, thinker.Register(standIn{manifest: e.manifest(), recorded: recorded, recorder: recorder}, "recorded"))
	}
	return out, nil
}

// catalogEntry is a thinker in catalog.json, the output of checky catalog --pipeline. It lacks the scopes of the inputs.
type catalogEntry struct {
	ID       string         `json:"id"`
	Type     thinker.Type   `json:"type"`
	Level    int            `json:"level"`
	Frame    note.FrameType `json:"frame"`
	Detail   string         `json:"detail"`
	Version  string         `json:"version"`
	Consumes []struct {
		Kind     string `json:"kind"`
		Optional bool   `json:"optional"`
	} `json:"consumes"`
	Produces []string `json:"produces"`
}

func readCatalog(example string) ([]catalogEntry, error) {
	data, err := os.ReadFile(filepath.Join(testdata(example), "golden", "catalog.json"))
	if err != nil {
		return nil, err
	}
	var catalog struct {
		Thinkers []catalogEntry `json:"thinkers"`
	}
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, fmt.Errorf("catalog.json of %s: %w", example, err)
	}
	return catalog.Thinkers, nil
}

func (e catalogEntry) manifest() thinker.Manifest {
	m := thinker.Manifest{
		ID: e.ID, Version: e.Version, Type: e.Type, Level: e.Level, Stage: 1, Frame: e.Frame, Produces: e.Produces,
		Sources: []string{"testdata"},
	}
	if e.Detail == thinker.AllFrames.String() {
		m.Detail = thinker.AllFrames
	}
	for _, in := range e.Consumes {
		m.Consumes = append(m.Consumes, thinker.Input{Kind: in.Kind, Optional: in.Optional})
	}
	return m
}

type standIn struct {
	manifest thinker.Manifest
	recorded *Recording
	recorder *Recorder
}

func (s standIn) Manifest() thinker.Manifest { return s.manifest }

// Fingerprint makes a stand-in run again in every round in which the thinker did.
func (s standIn) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	if run := s.recorded.Last(s.manifest.ID, rc.Frame.Key); run != nil {
		return run.Seq, nil
	}
	return nil, nil // it never ran in this frame
}

func (s standIn) Run(_ context.Context, rc *thinker.Run) error {
	run := s.recorded.Last(s.manifest.ID, rc.Frame.Key)
	if run == nil {
		return nil
	}
	for _, r := range s.recorded.Of(run.Thinker, run.Frame.Key).Requests {
		s.recorder.add(r)
	}
	if run.Status == board.Skipped {
		return llm.Errorf(llm.ErrUnavailable, "%s", run.Error)
	}
	for _, id := range run.OutputIDs {
		if err := s.emit(rc, s.recorded.Notes[id], run.Relations); err != nil {
			return err
		}
	}
	for _, rel := range run.Relations {
		rc.Relate(rel)
	}
	for _, r := range run.Rejected {
		rc.Reject(r)
	}
	return nil
}

func (s standIn) emit(rc *thinker.Run, n *note.Note, relations []note.Relation) error {
	draft := note.Draft{
		Kind: n.Kind, Summary: n.Summary, Subjects: n.Subjects, Payload: n.Payload, ValidFrom: n.ValidFrom, ValidTo: n.ValidTo,
		Status: n.Status, Confidence: n.Confidence, Locator: n.Locator, FindingKey: n.FindingKey, Level: &n.Level,
	}
	if n.Attachment != "" {
		draft.Attachment = s.recorded.Attachments[n.Attachment]
	}
	written, err := rc.Emit(draft, thinker.From(), thinker.WithPack(packOf(n, relations)...))
	switch {
	case err != nil:
		return err
	case written == nil:
		return errors.New("a recorded note is refused: " + n.ID)
	case written.ID != n.ID || written.Attachment != n.Attachment:
		return fmt.Errorf("the recorded note %s got the id %s, attachment %q", n.ID, written.ID, written.Attachment)
	}
	return nil
}

var noteID = regexp.MustCompile(`n_[0-9a-f]{16}`)

// packOf returns the notes a model can have seen: the recording holds no evidence packs.
func packOf(n *note.Note, relations []note.Relation) []string {
	pack := noteID.FindAllString(string(n.Payload), -1)
	for _, rel := range relations {
		if rel.Src == n.ID {
			pack = append(pack, rel.Dst)
		}
	}
	return pack
}

// WriterOf returns a thinker that claims to write everything t reads, and never runs. With it t runs alone on a board
// that holds its input: a thinker whose input nobody writes is left out of a round.
func WriterOf(t thinker.Registered) thinker.Registered {
	m := thinker.Manifest{
		ID: "test.recorded", Version: "1.0.0", Type: thinker.Feeder, Stage: 1, Frame: note.RepoFrame, Sources: []string{"testdata"},
	}
	for _, in := range t.Manifest.Consumes {
		m.Produces = append(m.Produces, in.Kind)
	}
	return thinker.Register(standIn{manifest: m, recorded: &Recording{}}, "recorded")
}
