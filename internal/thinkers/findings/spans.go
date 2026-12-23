package findings

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const maxListedPlaces = 20 // dropped locations named in the run record

// evidenceSpans collects the lines of code behind every finding and every drift item of a snapshot.
//
// For each location of a candidate, and of a drift item of a pair that ends at this snapshot, the lines are read from the
// snapshot commit and written as a code.span note. The candidate or drift item gets an evidence relation to it. Two
// findings that point at the same lines with the same role share one note.
//
// A span holds at most span_max_lines lines. A longer place is cut and says so.
//
// A location whose file does not exist at the commit, or whose lines lie outside the file, is not written. That is a
// fault of the thinker that named it. Such locations are counted, logged and listed in the run record.
type evidenceSpans struct{}

func (evidenceSpans) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "evidence.spans", Version: "1.0.0", Type: thinker.Deterministic, Level: 0, Stage: 2,
		Frame:    note.SnapshotFrame,
		Consumes: slices.Concat(thinker.Needs("finding.candidate"), thinker.Own("repo.snapshot"), thinker.Optional("drift.item")),
		Produces: []string{"code.span"},
	}
}

func (evidenceSpans) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	return map[string]any{"github": rc.Repo.GitHub, "max_lines": rc.Repo.Limits.SpanMaxLines}, nil
}

func (evidenceSpans) Run(ctx context.Context, rc *thinker.Run) error {
	snapshot, err := rc.One[kind.RepoSnapshot](ctx, "repo.snapshot")
	if err != nil || snapshot == nil {
		return err
	}
	holders, err := placeHolders(ctx, rc)
	if err != nil {
		return err
	}
	w := spanWriter{rc: rc, source: snapshot.ID, files: make(map[string][]string), spans: make(map[kind.Location]string)}
	relations := 0
	var dropped []string
	for _, holder := range holders {
		for _, place := range holder.places {
			span, err := w.span(ctx, place)
			if err != nil {
				return err
			}
			if span == "" {
				dropped = append(dropped, fmt.Sprintf("%s %s: %s:%d-%d",
					holder.Kind, cmp.Or(holder.FindingKey, holder.ID), place.Path, place.Start, place.End))
				continue
			}
			rc.Relate(note.Relation{Src: holder.ID, Dst: span, Type: note.Evidence})
			relations++
		}
	}
	for _, place := range dropped[:min(maxListedPlaces, len(dropped))] {
		rc.Reject(note.Rejection{
			What: "location", Reason: "the file or the lines do not exist at the snapshot commit", Kind: "code.span", Summary: place,
		})
	}
	written := 0
	for _, id := range w.spans {
		if id != "" {
			written++
		}
	}
	rc.Logf("%s: %d spans for %d findings and drift items, %d relations, %d locations dropped",
		rc.Frame.Label, written, len(holders), relations, len(dropped))
	return nil
}

// placeHolder is a note that names places in the code.
type placeHolder struct {
	*note.Note

	places []kind.Location
}

func placeHolders(ctx context.Context, rc *thinker.Run) ([]placeHolder, error) {
	candidates, err := rc.InputsIn[kind.FindingCandidate](ctx, "finding.candidate", rc.Frame.Key)
	if err != nil {
		return nil, err
	}
	items, err := rc.Inputs[kind.DriftItem](ctx, "drift.item")
	if err != nil {
		return nil, err
	}
	var holders []placeHolder
	for _, n := range candidates {
		holders = append(holders, placeHolder{n.Note, n.Payload.Locations})
	}
	for _, n := range items {
		if n.Payload.ToCommit == rc.Frame.Commit {
			holders = append(holders, placeHolder{n.Note, n.Payload.Locations})
		}
	}
	return holders, nil
}

// spanWriter writes every place once.
type spanWriter struct {
	rc     *thinker.Run
	source string                   // id of the snapshot
	files  map[string][]string      // path -> lines, nil for a file the commit does not hold
	spans  map[kind.Location]string // place -> id of its note, "" for one that was dropped
}

// span returns the id of the note for a place, "" when there is no such place.
func (w spanWriter) span(ctx context.Context, place kind.Location) (string, error) {
	if id, done := w.spans[place]; done {
		return id, nil
	}
	w.spans[place] = ""
	if place.Path == "" {
		return "", nil
	}
	lines, err := w.lines(ctx, place.Path)
	if err != nil {
		return "", err
	}
	if place.Start < 1 || place.End < place.Start || place.End > len(lines) {
		return "", nil
	}
	n, err := w.rc.Emit(w.draft(place, lines), thinker.From(w.source))
	if err != nil || n == nil {
		return "", err
	}
	w.spans[place] = n.ID
	return n.ID, nil
}

func (w spanWriter) draft(place kind.Location, lines []string) note.Draft {
	commit := w.rc.Frame.Commit
	span := kind.CodeSpan{
		Path: place.Path, Start: place.Start, End: min(place.End, place.Start+w.rc.Repo.Limits.SpanMaxLines-1),
		Language: languageOf(place.Path), Commit: commit, Role: place.Role,
	}
	span.Text = strings.Join(lines[span.Start-1:span.End], "\n")
	if span.End < place.End {
		span.Cut, span.FullEnd = true, place.End
	}
	if github := w.rc.Repo.GitHub; github != "" {
		span.URL = fmt.Sprintf("https://github.com/%s/blob/%s/%s#L%d-L%d", github, commit, place.Path, span.Start, span.End)
	}
	summary := fmt.Sprintf("Lines %d to %d", span.Start, span.End)
	if span.Start == span.End {
		summary = fmt.Sprintf("Line %d", span.Start)
	}
	summary += fmt.Sprintf(" of %s at %s", place.Path, w.rc.Frame.Label)
	if place.Role != "" {
		summary += ": " + place.Role
	}
	draft := w.rc.Draft("code.span", summary+".", span, note.About("file", place.Path))
	draft.Locator = &note.Locator{Commit: commit, Path: place.Path, Start: span.Start, End: span.End, URL: &span.URL}
	return draft
}

func (w spanWriter) lines(ctx context.Context, path string) ([]string, error) {
	if lines, read := w.files[path]; read {
		return lines, nil
	}
	text, err := w.rc.Git.FileText(ctx, w.rc.Frame.Commit, path)
	if errors.Is(err, gitrepo.ErrNotFound) {
		w.files[path] = nil
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// only line feeds count, as in Git and on GitHub, so the numbers fit the link
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if text == "" {
		lines = nil
	}
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, "\r")
	}
	w.files[path] = lines
	return lines, nil
}

// languageOf returns the name of the language for the highlighting of a view, "" for one it does not know.
func languageOf(path string) string {
	return languages[strings.ToLower(path[strings.LastIndexByte(path, '.')+1:])]
}

var languages = map[string]string{
	"java": "java", "ts": "typescript", "tsx": "typescript", "js": "javascript", "kt": "kotlin", "scala": "scala",
	"py": "python", "xml": "xml", "yml": "yaml", "yaml": "yaml", "json": "json", "gradle": "groovy", "md": "markdown",
}
