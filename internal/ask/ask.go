// Package ask puts a question on the board and answers it.
//
// The question is a note like every other. It goes through the write gate, under a run of its own, so the board records
// who wrote it. Then the runner runs answer.agent for this question.
//
// A question never waits for the analysis (docs/adr/0290). It does not take the board lock that run, export, review and
// watch share: it writes through short transactions beside them, and several questions run at once. It writes the export
// only when that lock is free, because an export in the middle of a round would show half an analysis, and only after
// the answer was handed over, so the asker does not wait for the export (docs/adr/0299).
package ask

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/round"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// Question is what somebody asks.
type Question struct {
	Text    string
	Persona string  // "": answer.agent decides
	Scope   string  // one subject the answer is limited to, for example "module:exam"
	AsOf    *string // a day or a second the answer is about. nil: the newest notes
	Saved   bool    // it is answered again on every run
	Owner   string  // the login of the public dashboard that asks (docs/adr/0228)
	Context string  // what the user sees on the page the question comes from (docs/adr/0300)
}

// Asker answers questions about one repository.
type Asker struct {
	Setup  round.Setup
	Repo   *config.Repo
	Board  string // the path of the board
	Export bool   // write the export behind the answer
}

// Ask answers a question. show gets the answer, or the reason why there is none, before the export is written.
//
// The error is a *round.InputError for a question that cannot be asked and a *round.NoAnalysisError for a board without
// an analysis of the repository. Nothing was written then. A question without an answer is no error, Result.Error says
// why.
func (a Asker) Ask(ctx context.Context, q Question, show func(*Result) error) (err error) {
	a.Setup = a.Setup.WithDefaults()
	if q, err = a.check(q); err != nil {
		return err
	}
	if _, err := os.Stat(a.Board); errors.Is(err, fs.ErrNotExist) { // a missing board must not get even a lock file
		return &round.NoAnalysisError{Repo: a.Repo.Name, Board: a.Board}
	}
	// Held until the board is closed: a rebuild or a restore waits before it moves the files (docs/adr/0290).
	open, err := board.MarkOpen(a.Board)
	if err != nil {
		return err
	}
	if open == nil {
		return &round.NoAnalysisError{Repo: a.Repo.Name, Board: a.Board, Moving: true}
	}
	defer func() { err = errors.Join(err, open.Release()) }()
	if err := round.RequireAnalysis(ctx, a.Repo.Name, a.Board); err != nil {
		return err
	}
	b, err := board.Open(ctx, a.Board)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, b.Close()) }()

	result, err := a.answer(ctx, b, q)
	if err != nil {
		return err
	}
	if err := show(result); err != nil {
		return err
	}
	if !a.Export || result.frames == nil {
		return nil
	}
	return a.exportUnlessBusy(ctx, b, result.frames)
}

// contextLimit is for the page as text. The question itself keeps the limit of the dashboard.
const contextLimit = 4000

var (
	moment = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(T\d{2}:\d{2}:\d{2}Z)?$`)
	// control are all control characters but the line feed.
	control = regexp.MustCompile(`[\x00-\x09\x0b-\x1f\x7f]+`)
)

// check returns the question as it is stored.
func (a Asker) check(q Question) (Question, error) {
	if q.Persona != "" {
		known, err := personas(a.Repo)
		if err != nil {
			return q, err
		}
		if !slices.Contains(known, q.Persona) {
			return q, &round.InputError{Reason: fmt.Sprintf("unknown persona %s, known: %s", q.Persona, strings.Join(known, ", "))}
		}
	}
	if q.Text = textutil.Collapse(q.Text); q.Text == "" {
		return q, &round.InputError{Reason: "the question is empty"}
	}
	if q.AsOf != nil && !validMoment(*q.AsOf) {
		return q, &round.InputError{Reason: "--as-of must be a valid date, YYYY-MM-DD or YYYY-MM-DDTHH:MM:SSZ"}
	}
	q.Context = cleanContext(q.Context)
	return q, nil
}

func validMoment(text string) bool {
	_, err := isotime.Parse(text)
	return err == nil && moment.MatchString(text)
}

// cleanContext returns the page without control characters, its lines kept.
func cleanContext(page string) string {
	page = textutil.TrimSpace(control.ReplaceAllLiteralString(page, " "))
	return textutil.TrimRightSpace(textutil.Truncate(page, contextLimit))
}

// personas returns the ids of the reader roles a question can name, sorted.
func personas(repo *config.Repo) ([]string, error) {
	ids := make([]string, 0, len(repo.Personas))
	for _, row := range repo.Personas {
		var persona struct {
			ID string `json:"persona_id"`
		}
		if err := json.Unmarshal(row, &persona); err != nil {
			return nil, fmt.Errorf("reader roles of %s: %w", repo.Name, err)
		}
		ids = append(ids, persona.ID)
	}
	slices.Sort(ids)
	return ids, nil
}

// exportUnlessBusy writes the export when no other command holds the board. A round may be in its middle, with half of
// the thinkers done, or another question writes the export. A later export holds this answer: the next round of the
// watcher writes one.
func (a Asker) exportUnlessBusy(ctx context.Context, b *board.Board, frames []note.Frame) (err error) {
	lock, err := board.TryLock(a.Board)
	if err != nil {
		return err
	}
	if lock == nil {
		a.Setup.Warn(fmt.Sprintf("Export skipped: another command works on %[1]s now. checky watch writes the export with its next round, "+
			"or run checky export %[1]s.", a.Repo.Name))
		return nil
	}
	defer func() { err = errors.Join(err, lock.Release()) }()
	exporter, err := a.Setup.Exporter()
	if err != nil {
		return err
	}
	_, err = exporter.Export(ctx, a.Repo, b, frames)
	return err
}
