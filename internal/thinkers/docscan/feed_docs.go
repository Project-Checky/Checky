package docscan

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// feedDocs writes the documented architecture decisions and the API description files of the repository.
//
// Decisions are read at the head snapshot, and a decision file that only an earlier snapshot holds is read there and
// marked as superseded (docs/adr/0235). API descriptions are read at every snapshot. Both come out of this one thinker,
// in the repo frame. A consumer picks the API description of its snapshot through the commit of the payload.
type feedDocs struct{}

func (feedDocs) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "feed.docs", Version: "1.4.0", Type: thinker.Feeder, Level: 0, Stage: 3, Frame: note.RepoFrame,
		Sources:  []string{"git clone"},
		Produces: []string{"adr", "api.spec"},
	}
}

func (feedDocs) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	var commits []string
	for _, frame := range rc.Snapshots() {
		if frame.Commit != "" {
			commits = append(commits, frame.Commit)
		}
	}
	slices.Sort(commits)
	return slices.Compact(commits), nil
}

func (feedDocs) Run(ctx context.Context, rc *thinker.Run) error {
	if len(rc.Snapshots()) == 0 {
		rc.Logf("no snapshot configured, nothing to read")
		return nil
	}
	if err := feedDecisions(ctx, rc); err != nil {
		return err
	}
	if err := feedSpecs(ctx, rc); err != nil {
		return err
	}
	decisions := 0
	notes := rc.Output().Notes
	for _, n := range notes {
		if n.Kind == "adr" {
			decisions++
		}
	}
	rc.Logf("%d decisions, %d API descriptions", decisions, len(notes)-decisions)
	return nil
}

// feedDecisions writes the decision files at the head, then those an earlier snapshot still had: a decision the team
// removed is part of the record too. It is written from the last snapshot that holds it.
func feedDecisions(ctx context.Context, rc *thinker.Run) error {
	w := decisionWriter{rc: rc, seen: make(map[string]bool), ids: make(map[string]bool)}
	var later *note.Frame
	for _, frame := range slices.Backward(rc.Snapshots()) {
		if err := w.snapshot(ctx, frame, later); err != nil {
			return err
		}
		later = &frame
	}
	return nil
}

type decisionWriter struct {
	rc   *thinker.Run
	seen map[string]bool // paths and file names already written: a moved file is no removed decision
	ids  map[string]bool
}

// snapshot writes the decisions that no later snapshot holds. later is nil for the head.
func (w decisionWriter) snapshot(ctx context.Context, frame note.Frame, later *note.Frame) error {
	tree, err := w.rc.Git.Tree(ctx, frame.Commit)
	if err != nil {
		return err
	}
	var paths []string
	for _, file := range tree {
		if isDecisionPath(file.Path) && !w.seen[file.Path] && !w.seen[textutil.BaseName(file.Path)] {
			paths = append(paths, file.Path)
		}
	}
	for _, path := range paths {
		w.seen[path], w.seen[textutil.BaseName(path)] = true, true
	}
	if later != nil && len(paths) > 0 {
		gone, err := w.rc.Git.RenamedAway(ctx, frame.Commit, later.Commit)
		if err != nil {
			return err
		}
		paths = slices.DeleteFunc(paths, func(path string) bool { return gone[path] })
	}
	stems := make(map[string]int)
	for _, path := range paths {
		stems[stem(path)]++
	}
	for _, path := range paths {
		id := stem(path)
		if stems[id] > 1 || w.ids[id] {
			id = path[:strings.LastIndexByte(path, '.')]
		}
		if err := w.decision(ctx, path, id, frame, later); err != nil {
			return err
		}
	}
	return nil
}

func (w decisionWriter) decision(ctx context.Context, path, id string, frame note.Frame, later *note.Frame) error {
	text, err := w.rc.Git.FileText(ctx, frame.Commit, path)
	if err != nil {
		return err
	}
	parsed, err := parseDecision(text, stem(path))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if parsed.date == "" {
		if parsed.date, err = w.rc.Git.FirstCommitDate(ctx, frame.Commit, path); err != nil {
			return err
		}
	}
	if parsed.date == "" {
		w.rc.Reject(note.Rejection{What: "adr", Reason: path + ": no date in the file and none in the history"})
		return nil
	}
	w.ids[id] = true
	if later != nil && parsed.status == kind.ADRAccepted {
		// a removed decision that was in force no longer holds. One that was only proposed never did.
		parsed.status = kind.ADRSuperseded
	}
	draft := parsed.note(id, path, frame, later)
	draft.Locator = fileLocator(w.rc.Repo, frame.Commit, path, len(textutil.Lines(text)))
	_, err = w.rc.Emit(draft)
	return err
}

func (d decision) note(id, path string, frame note.Frame, later *note.Frame) note.Draft {
	payload := kind.ADR{
		ADRID: id, Title: d.title, Origin: kind.OriginDocumented, ADRStatus: d.status, Date: &d.date, Context: d.context,
		Decision: d.decision, Consequences: d.consequences, Path: &path,
	}
	summary := `Documented decision "` + textutil.Short(d.title, 90) + fmt.Sprintf(`" (%s, %s) in %s`, d.status, d.date, path)
	if later != nil {
		payload.RemovedAfter = &frame.Label
		summary += fmt.Sprintf(", removed from the repo between %s and %s", frame.Label, later.Label)
	}
	validFrom := d.date
	if len(validFrom) == len("2026-06-28") {
		validFrom += "T00:00:00Z"
	}
	return note.Draft{
		Kind: "adr", Summary: summary + ".", Payload: payload, ValidFrom: validFrom, Status: noteStatus(d.status),
		Subjects: []note.Subject{note.About("adr", id), note.About("file", path)},
	}
}

func noteStatus(status string) note.Status {
	if status == kind.ADRAccepted {
		return note.Active
	}
	return note.Status(status) // the other three have the same names
}

// feedSpecs writes the API descriptions of every snapshot.
func feedSpecs(ctx context.Context, rc *thinker.Run) error {
	specs := make(map[string]*apiSpec) // by blob, so a file that several snapshots hold is parsed once
	seen := make(map[string]bool)
	for _, frame := range rc.Snapshots() {
		if seen[frame.Commit] {
			continue
		}
		seen[frame.Commit] = true
		tree, err := rc.Git.Tree(ctx, frame.Commit)
		if err != nil {
			return err
		}
		for _, file := range tree {
			if !mayBeSpec(file) {
				continue
			}
			spec, known := specs[file.Blob]
			if !known {
				raw, err := rc.Git.Blob(ctx, file.Blob)
				if err != nil {
					return err
				}
				spec = parseSpec(raw, file.Path)
				specs[file.Blob] = spec
			}
			if spec == nil {
				continue
			}
			if _, err := rc.Emit(spec.note(rc.Repo, file, frame)); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *apiSpec) note(repo *config.Repo, file gitrepo.TreeEntry, frame note.Frame) note.Draft {
	return note.Draft{
		Kind: "api.spec", ValidFrom: cmp.Or(frame.Date, note.Always), Subjects: []note.Subject{note.About("file", file.Path)},
		Summary: fmt.Sprintf("API description %s lists %d endpoints at %s (%s).", file.Path, len(s.endpoints), frame.Label,
			textutil.Truncate(frame.Commit, 7)),
		Payload: kind.APISpec{
			Path: file.Path, Format: "openapi", Endpoints: len(s.endpoints), Commit: frame.Commit, Version: s.version,
		},
		Attachment: kind.SpecEndpoints{Endpoints: s.endpoints},
		Locator:    fileLocator(repo, frame.Commit, file.Path, s.lines),
	}
}

func fileLocator(repo *config.Repo, commit, path string, lines int) *note.Locator {
	locator := &note.Locator{Commit: commit, Path: path, Start: 1, End: max(lines, 1)}
	if repo.GitHub != "" {
		locator.URL = new(repo.URL() + "/blob/" + commit + "/" + path)
	}
	return locator
}

var (
	decisionFolders = []string{"adr", "adrs", "decisions", "architecture-decisions"}
	noDecisions     = []string{"readme", "index", "_index"} // other files inside a decision folder
)

// isDecisionPath reports whether a file is a decision record: a Markdown file somewhere below a folder for decisions.
func isDecisionPath(path string) bool {
	folders := strings.Split(strings.ToLower(path), "/")
	name := folders[len(folders)-1]
	folders = folders[:len(folders)-1]
	if !strings.HasSuffix(name, ".md") && !strings.HasSuffix(name, ".markdown") {
		return false
	}
	if !slices.ContainsFunc(folders, func(folder string) bool { return slices.Contains(decisionFolders, folder) }) {
		return false
	}
	name = name[:strings.LastIndexByte(name, '.')]
	return !slices.Contains(noDecisions, name) && !strings.Contains(name, "template")
}

// stem is the name of a file without its ending. A name that is nothing but an ending stays.
func stem(path string) string {
	name := textutil.BaseName(path)
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		return name[:dot]
	}
	return name
}
