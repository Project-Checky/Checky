package export

import (
	"context"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
)

// bytesPerToken is a rough mean for source code, see docs/adr/0264.
const bytesPerToken = 4

// headSource is the size of the source at the last key snapshot: what "put all code into a model" would send, next to
// what Checky sent (docs/adr/0264). It counts the files of the configured languages, tests and generated code included.
// No blob is read, so the same tree gives the same numbers.
type headSource struct {
	Label  string `json:"label"`
	Commit string `json:"commit"`
	codeSize

	TokensEstimate int                 `json:"tokens_estimate"`
	Languages      map[string]codeSize `json:"languages"`
}

type codeSize struct {
	Files int `json:"files"`
	Bytes int `json:"bytes"`
}

func (m *manifest) addHeadSource(ctx context.Context, src *source, frames []note.Frame) error {
	notes, err := typed[kind.RepoSnapshot](ctx, src, "repo.snapshot")
	if err != nil {
		return err
	}
	snapshots := make([]kind.RepoSnapshot, len(notes))
	for i, n := range notes {
		snapshots[i] = n.Payload
	}
	m.HeadSource = sizeOfHead(frames, snapshots)
	return nil
}

// sizeOfHead returns nil when the last key snapshot has no note.
func sizeOfHead(frames []note.Frame, snapshots []kind.RepoSnapshot) *headSource {
	keys := keySnapshots(frames)
	if len(keys) == 0 {
		return nil
	}
	last := keys[len(keys)-1]
	for _, s := range snapshots {
		if s.Commit != last.Commit {
			continue
		}
		head := &headSource{Label: last.Label, Commit: last.Commit, Languages: make(map[string]codeSize)}
		for language, stats := range s.ByLanguage {
			size := codeSize{Files: stats["files"], Bytes: stats["bytes"]}
			head.Languages[language] = size
			head.Files += size.Files
			head.Bytes += size.Bytes
		}
		head.TokensEstimate = head.Bytes / bytesPerToken
		return head
	}
	return nil
}
