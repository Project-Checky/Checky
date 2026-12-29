// Package export writes a board to JSON files. The dashboard and the submission read only these.
//
// Below the folder of the results, a repository has the folder <repo> with manifest.json, relations.json,
// notes/<kind>.json and attachments/<note id>.json.gz. index.json lists the repositories.
//
// The export is smaller than the board. What it leaves out is stated in one policy, counted in the manifest under
// not_exported and marked on the notes: payload_omitted (an envelope without payload), payload_fields_omitted,
// omitted_sources and omitted_evidence.
package export

import (
	"context"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Project-Checky/Checky/internal/backup"
	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/filelock"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

//go:embed *.go
var files embed.FS

const manifestFile = "manifest.json"

// Options say what an Exporter works with. All of them are required, except Backups and Now.
type Options struct {
	Results  string               // the folder of the results
	Thinkers []thinker.Registered // the whole catalogue

	SwitchedOff   []SwitchedOff  // the features that do not run
	BrokenPlugins []BrokenPlugin // the plugins that do not work

	// Budget returns the limits of the paid models and what is spent, per provider. It is asked at every export and
	// goes into the manifest as it is.
	Budget func() (any, error)
	// Backups lists the boards of a repository that were set aside. nil: none.
	Backups func(repo string) ([]backup.Backup, error)
	Now     func() time.Time // nil: the clock
}

// Exporter writes the exports of one results folder.
type Exporter struct {
	Options

	policy policy
}

// New returns an exporter.
func New(options Options) *Exporter {
	if options.Backups == nil {
		options.Backups = func(string) ([]backup.Backup, error) { return nil, nil }
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	return &Exporter{Options: options, policy: defaultPolicy()}
}

// StatusPath returns the status file of a repository. It is beside the folder of the export, because an export swaps
// that folder.
func StatusPath(results, repo string) string {
	return filepath.Join(results, repo+".status.json")
}

// Export writes the board of a repository and returns the folder of the export. The frames are those of the analysis;
// nil takes them from the board. It writes into a new folder and swaps it in, so a stopped export leaves the old one
// whole.
func (e *Exporter) Export(ctx context.Context, repo *config.Repo, b *board.Board, frames []note.Frame) (folder string, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("export %s: %w", repo.Name, err)
		}
	}()
	place, err := newPlace(e.Results, repo.Name)
	if err != nil {
		return "", err
	}
	lock, err := e.lock(ctx, repo.Name)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, lock.Release()) }()

	if err := os.RemoveAll(place.staging); err != nil {
		return "", err
	}
	// one state of the board for the whole export, also while a question writes to it (docs/adr/0290)
	err = b.View(ctx, func(r *board.Reader) error { return e.write(ctx, repo, newSource(r), frames, place.staging) })
	if err != nil {
		return "", err
	}
	if err := place.swap(); err != nil {
		return "", err
	}
	return place.final, updateIndex(ctx, place.root, repo)
}

// lock keeps two exports of one repository apart, also when they come from different boards.
func (e *Exporter) lock(ctx context.Context, repo string) (*filelock.Lock, error) {
	path, err := filelock.ExportPath(e.Results, repo)
	if err != nil {
		return nil, err
	}
	return filelock.Acquire(ctx, path, nil)
}

func (e *Exporter) write(ctx context.Context, repo *config.Repo, src *source, frames []note.Frame, folder string) error {
	if frames == nil {
		var err error
		if frames, err = recordedFrames(ctx, src.Reader); err != nil {
			return err
		}
	}
	rules, err := newRules(ctx, src, e.policy, frames)
	if err != nil {
		return err
	}
	chosen, err := selectNotes(ctx, src, rules)
	if err != nil {
		return err
	}
	if err := writeNotes(ctx, folder, src, rules, chosen); err != nil {
		return err
	}
	m, err := e.manifest(ctx, repo, src, frames, rules, chosen)
	if err != nil {
		return err
	}
	return writeIndented(filepath.Join(folder, manifestFile), m)
}

// Code returns a fingerprint of what writes the export: this package, the catalogue of the thinkers and the plugins that do
// not work. A board that did not change still needs a new export when this changed, for example after a deploy that adds a
// field to the manifest (docs/adr/0294).
func (e *Exporter) Code() (string, error) {
	c, err := e.catalogue()
	if err != nil {
		return "", err
	}
	return codeOf(c, e.BrokenPlugins)
}

func codeOf(c Catalogue, broken []BrokenPlugin) (string, error) {
	written, err := thinker.HashSources(thinker.Source{Package: "internal/export", Files: files})
	if err != nil {
		return "", err
	}
	parts := []any{written, c}
	if len(broken) > 0 { // a plugin that never worked has no thinkers, so it is not in the catalogue
		parts = append(parts, broken)
	}
	return canon.Hash(parts, 16)
}

// Outdated reports whether the export of a repository is missing, cannot be read, or was written by other code.
func (e *Exporter) Outdated(repo string) (bool, error) {
	code, err := e.Code()
	if err != nil {
		return false, err
	}
	var written struct {
		Code string `json:"export_code"`
	}
	data, err := os.ReadFile(filepath.Join(e.Results, repo, manifestFile))
	if err != nil || json.Unmarshal(data, &written) != nil {
		return true, nil // a new export repairs whatever is wrong with this one
	}
	return written.Code != code, nil
}
