package recordedtest

import (
	"compress/gzip"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/note"
)

// clockNames are the words that stand for the times of the rounds in the golden files.
var clockNames = []string{"<round 1>", firstRound, "<round 2>", secondRound}

// ReadGolden returns the recording of an example repository from testdata.
func ReadGolden(example string, variant Variant) (*Recording, error) {
	folder := goldenFolder(example, variant)
	rec := &Recording{Notes: make(map[string]*note.Note), Attachments: make(map[string]jsontext.Value)}
	if err := eachRow(folder, "frames", func(row note.Frame) error { rec.Frames = append(rec.Frames, row); return nil }); err != nil {
		return nil, err
	}
	attachments := folder
	if _, err := os.Stat(filepath.Join(folder, "attachments"+goldenSuffix)); errors.Is(err, os.ErrNotExist) {
		attachments = goldenFolder(example, Fake) // a refused request changes no attachment, so they are not recorded twice
	}
	err := errors.Join(
		rec.readRuns(folder), rec.readNotes(folder), rec.readAttachments(attachments),
		eachRow(folder, "requests", func(row Request) error { rec.Requests = append(rec.Requests, row); return nil }),
	)
	if err != nil {
		return nil, err
	}
	for id, n := range rec.Notes {
		if n.Attachment != "" && rec.Attachments[n.Attachment] == nil {
			return nil, fmt.Errorf("%s: the attachment of note %s is not recorded", folder, id)
		}
	}
	return rec, nil
}

const goldenSuffix = ".jsonl.gz"

func goldenFolder(example string, variant Variant) string {
	return filepath.Join(testdata(example), "golden", string(variant))
}

// readRuns reads the runs, the output of the current ones and their relations. It needs the frames.
func (rec *Recording) readRuns(folder string) error {
	type outputRow struct {
		Thinker string   `json:"thinker"`
		Frame   string   `json:"frame"`
		IDs     []string `json:"ids"`
	}
	type relationRow struct {
		note.Relation

		StatedBy [][2]string `json:"stated_by"`
	}
	output, relations := make(map[writer][]string), make(map[writer][]note.Relation)
	err := errors.Join(
		eachRow(folder, "current", func(row outputRow) error { output[writer{row.Thinker, row.Frame}] = row.IDs; return nil }),
		eachRow(folder, "relations", func(row relationRow) error {
			for _, by := range row.StatedBy {
				w := writer{by[0], by[1]}
				relations[w] = append(relations[w], row.Relation)
			}
			return nil
		}),
	)
	if err != nil {
		return err
	}
	frames := make(map[string]note.Frame)
	for _, f := range rec.Frames {
		frames[f.Key] = f
	}
	err = eachRow(folder, "runs", func(row runRow) error {
		run := row.run(frames)
		if run.Current {
			run.OutputIDs, run.Relations = output[run.writer()], relations[run.writer()]
		}
		rec.Runs = append(rec.Runs, run)
		return nil
	})
	sortRuns(rec.Runs)
	return err
}

type runRow struct {
	Thinker  string           `json:"thinker"`
	Frame    string           `json:"frame"`
	Label    string           `json:"label"`
	Seq      int              `json:"seq"`
	Status   board.RunStatus  `json:"status"`
	Version  string           `json:"version"`
	Type     string           `json:"type"`
	Inputs   int              `json:"inputs"`
	Outputs  int              `json:"outputs"`
	Rejected []note.Rejection `json:"rejected"`
	Current  bool             `json:"current"`
	Model    *string          `json:"model"`
	Models   *string          `json:"models"`
	Error    *string          `json:"error"`
	Started  string           `json:"started"`
}

func (row runRow) run(frames map[string]note.Frame) Run {
	frame, known := frames[row.Frame]
	if !known { // of an earlier round
		frame = note.Frame{Key: row.Frame, Label: row.Label}
	}
	return Run{
		Run: board.Run{
			RunStart: board.RunStart{
				Thinker: row.Thinker, Version: row.Version, Type: row.Type, Frame: frame, InputCount: row.Inputs,
				StartedAt: strings.NewReplacer(clockNames...).Replace(row.Started), Models: text(row.Models),
			},
			Seq: row.Seq, Status: row.Status, Model: text(row.Model), Rejected: row.Rejected, Error: text(row.Error),
		},
		Current: row.Current, Outputs: row.Outputs,
	}
}

func (rec *Recording) readNotes(folder string) error {
	type noteRow struct {
		note.Exported

		AttachmentHash *string `json:"attachment_hash"`
	}
	return eachRow(folder, "notes", func(row noteRow) error {
		payload, err := canon.Canonicalize(row.Payload)
		rec.Notes[row.ID] = &note.Note{
			ID: row.ID, Kind: row.Kind, SchemaVersion: row.SchemaVersion, Level: row.Level, Summary: row.Summary, Subjects: row.Subjects,
			TimeModel: row.TimeModel, ValidFrom: row.ValidFrom, ValidTo: text(row.ValidTo), RecordedAt: firstRound, Status: row.Status,
			Confidence: row.Confidence, Payload: payload, Locator: row.Locator, FindingKey: text(row.FindingKey),
			Frame: row.Frame, Thinker: row.Thinker, Attachment: text(row.AttachmentHash),
		}
		return err
	})
}

func (rec *Recording) readAttachments(folder string) error {
	type attachmentRow struct {
		Hash       string         `json:"hash"`
		Attachment jsontext.Value `json:"attachment"`
	}
	return eachRow(folder, "attachments", func(row attachmentRow) (err error) {
		rec.Attachments[row.Hash], err = canon.Canonicalize(row.Attachment)
		return err
	})
}

// eachRow reads a gzipped file of JSON lines.
func eachRow[T any](folder, name string, use func(T) error) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("%s of %s: %w", name, folder, err)
		}
	}()
	file, err := os.Open(filepath.Join(folder, name+goldenSuffix))
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	dec := jsontext.NewDecoder(unzipped)
	for {
		var row T
		if err := json.UnmarshalDecode(dec, &row); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if err := use(row); err != nil {
			return err
		}
	}
}

func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
