package note

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
)

// FrameType says what a frame covers.
type FrameType string

// The types of a frame.
const (
	RepoFrame     FrameType = "repo"
	SnapshotFrame FrameType = "snapshot"
	PairFrame     FrameType = "pair"
)

// Frame is what a run is about: the whole repository, one snapshot, or a pair of snapshots. A text that is not
// set is null in the run record.
type Frame struct {
	Type       FrameType
	Key        string // "repo" | "snap:<sha12>" | "pair:<sha12>..<sha12>"
	Label      string // "repo" | "t0" | "head" | "t0..head"
	Commit     string // snapshot: the commit. pair: the later commit
	Date       string // of Commit
	CommitFrom string // pair only: the earlier commit
	DateFrom   string
	LabelFrom  string
	LabelTo    string
	Light      bool // only for metrics and drift over time. A frame that is not light is a key frame
	Relative   bool // snapshot only: counted back from the head commit, so it moves with the head
}

// WholeRepo returns the frame of the whole repository.
func WholeRepo() Frame {
	return Frame{Type: RepoFrame, Key: "repo", Label: "repo"}
}

// SnapshotKey returns the key of the snapshot frame of a commit.
func SnapshotKey(commit string) string {
	return "snap:" + shortSHA(commit)
}

// PairKey returns the key of the frame of two commits, the earlier one first.
func PairKey(from, to string) string {
	return "pair:" + shortSHA(from) + ".." + shortSHA(to)
}

func shortSHA(commit string) string {
	return commit[:min(len(commit), 12)]
}

type frameJSON struct {
	Type       FrameType `json:"type"`
	Key        string    `json:"key"`
	Label      *string   `json:"label"`
	Commit     *string   `json:"commit"`
	Date       *string   `json:"date"`
	CommitFrom *string   `json:"commit_from"`
	DateFrom   *string   `json:"date_from"`
	LabelFrom  *string   `json:"label_from"`
	LabelTo    *string   `json:"label_to"`
	KeyFrame   bool      `json:"key_frame"`
	Relative   bool      `json:"relative"`
}

// MarshalJSONTo writes the form of the run record.
func (f Frame) MarshalJSONTo(enc *jsontext.Encoder) error {
	return json.MarshalEncode(enc, frameJSON{
		Type: f.Type, Key: f.Key, Label: &f.Label, Commit: nullable(f.Commit), Date: nullable(f.Date),
		CommitFrom: nullable(f.CommitFrom), DateFrom: nullable(f.DateFrom), LabelFrom: nullable(f.LabelFrom),
		LabelTo: nullable(f.LabelTo), KeyFrame: !f.Light, Relative: f.Relative,
	})
}

// UnmarshalJSONFrom reads a frame as a run recorded it. The export reads frames from the board, not from the clone.
func (f *Frame) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	stored := frameJSON{KeyFrame: true}
	if err := json.UnmarshalDecode(dec, &stored); err != nil {
		return err
	}
	if stored.Type == "" || stored.Key == "" {
		return errors.New("a frame needs a type and a key")
	}
	*f = Frame{
		Type: stored.Type, Key: stored.Key, Label: textOf(stored.Label), Commit: textOf(stored.Commit),
		Date: textOf(stored.Date), CommitFrom: textOf(stored.CommitFrom), DateFrom: textOf(stored.DateFrom),
		LabelFrom: textOf(stored.LabelFrom), LabelTo: textOf(stored.LabelTo), Light: !stored.KeyFrame, Relative: stored.Relative,
	}
	if f.Label == "" {
		f.Label = f.Key
	}
	return nil
}
