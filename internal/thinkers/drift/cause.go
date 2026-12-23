package drift

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/Project-Checky/Checky/internal/gitrepo"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

const (
	maxCauses       = 5  // changes per item: the locations of an item are at most five import lines
	maxCauseSources = 50 // the export keeps up to 50 source links of a note
	blamesAtOnce    = 4
	causeMethod     = "Git blame of the import lines at the later snapshot, limited to the commits after the earlier snapshot, " +
		"names the change that last touched each line."
)

// driftCause names the changes behind the new imports of a key pair, read by git blame. No model takes part. One note
// per key pair, in the frame of that pair (docs/adr/0339).
//
// Which items: the drift.item notes of the pair of the types new_usage and edge_targets. Their locations are import lines
// at the later snapshot. Other types are left out, also the api items that carry a location: a handler line is no import a
// change added.
//
// How: one git blame per file at the later commit, for the lines of all items in that file, limited to the commits after
// the earlier snapshot. A line that was last touched at the earlier snapshot or before it has no cause. A commit counts as
// after the earlier snapshot when the earlier commit cannot reach it, so a commit of a pull request branch written before
// the earlier snapshot and merged after it counts too.
//
// From commit to change: a change note lists its commits; a line that a merge commit itself changed (a conflict fix) is
// mapped through the merge commit of the pull request. A commit that no change names has no cause: its subject is not
// read, since the subject of a merge commit holds the login of the owner of the branch.
//
// drift.item is not changed: its field changes stays empty, because a changed drift item would ask the model thinkers that
// read it again. The note names its items by their note ids, and the dashboard builds the link from the pull request
// number, so no relation leads to the change notes. They are no sources either: change is exported only when another note
// points to it (docs/adr/0326). The sources are the drift items the note asked about, else the drift items of the pair.
//
// Privacy (docs/adr/0314): git blame prints the author of every line. It is read past and never kept.
type driftCause struct{}

func (driftCause) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "drift.cause", Version: "1.0.0", Type: thinker.Deterministic, Level: 2, Stage: 3,
		Frame:    note.PairFrame,
		Consumes: slices.Concat(thinker.Needs("drift.item"), thinker.Optional("change", "github.pull_request")),
		Produces: []string{"drift.cause"},
		Sources:  []string{"git clone"},
	}
}

func (driftCause) Run(ctx context.Context, rc *thinker.Run) error {
	pair := rc.Frame
	items, err := rc.Inputs[kind.DriftItem](ctx, "drift.item")
	if err != nil {
		return err
	}
	items = slices.DeleteFunc(items, func(n thinker.Note[kind.DriftItem]) bool {
		return n.Payload.FromCommit != pair.CommitFrom || n.Payload.ToCommit != pair.Commit
	})
	if len(items) == 0 {
		rc.Logf("%s: no drift items, no note", pair.Label)
		return nil
	}
	asked := make(map[string][]codeLine)
	wanted := make(map[string][]int) // file -> lines
	for _, n := range items {
		lines := importLines(n.Payload)
		if len(lines) == 0 {
			continue
		}
		asked[n.ID] = lines
		for _, l := range lines {
			wanted[l.path] = append(wanted[l.path], l.line)
		}
	}
	total := 0
	for path, lines := range wanted {
		slices.Sort(lines)
		wanted[path] = slices.Compact(lines)
		total += len(wanted[path])
	}
	commits, dropped, err := blameAll(ctx, rc, wanted)
	if err != nil {
		return err
	}
	changeOf, err := changesByCommit(ctx, rc)
	if err != nil {
		return err
	}
	causes, unmapped := causesOf(asked, commits, changeOf)

	sources := slices.Sorted(maps.Keys(asked))
	if len(sources) == 0 {
		sources = slices.Sorted(slices.Values(thinker.IDs(items)))
	}
	summary := fmt.Sprintf("%s, git blame found the change behind %d of %d drift items with new import lines.",
		between(pair), len(causes), len(asked))
	if _, err := rc.Emit(rc.Draft("drift.cause", summary, kind.DriftCause{
		FromCommit: pair.CommitFrom, ToCommit: pair.Commit, Method: causeMethod, Asked: len(asked), Found: len(causes), Items: causes,
	}, note.About("repo", rc.Repo.Name)), thinker.From(sources[:min(maxCauseSources, len(sources))]...)); err != nil {
		return err
	}
	rc.Logf("%s: %d of %d drift items with a change, %d of %d lines after %s in %d files, %d lines not readable, %d commits without a change",
		pair.Label, len(causes), len(asked), len(commits), total, pair.LabelFrom, len(wanted), dropped, unmapped)
	return nil
}

// codeLine is a line of a file at the later snapshot, counted from 1.
type codeLine struct {
	path string
	line int
}

// importLines returns the lines the locations of an item name, each once. They are import lines for two types of items
// only, the others give none.
func importLines(i kind.DriftItem) []codeLine {
	if i.Type != kind.DriftNewUsage && i.Type != kind.DriftEdgeTargets {
		return nil
	}
	var lines []codeLine
	for _, place := range i.Locations {
		for line := place.Start; place.Path != "" && line <= max(place.Start, place.End); line++ {
			if l := (codeLine{place.Path, line}); !slices.Contains(lines, l) {
				lines = append(lines, l)
			}
		}
	}
	return lines
}

// blameAll returns the commit after the earlier snapshot that last touched each line. A line without one is not in it.
// dropped counts the lines that could not be read.
func blameAll(ctx context.Context, rc *thinker.Run, wanted map[string][]int) (commits map[codeLine]string, dropped int, err error) {
	paths := slices.Sorted(maps.Keys(wanted))
	answers := make([]chan blameAnswer, len(paths))
	for i := range answers {
		answers[i] = make(chan blameAnswer, 1)
	}
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(blamesAtOnce)
	launched := make(chan struct{})
	go func() { // Go blocks at the limit, and the answers are read meanwhile
		defer close(launched)
		for i, path := range paths {
			group.Go(func() error {
				var answer blameAnswer
				if err := thinker.Safely(func() error {
					answer = blameFile(ctx, rc, path, wanted[path])
					return nil
				}); err != nil {
					answer.err = err
				}
				answers[i] <- answer // also after a panic: the reader waits for every file
				return answer.err
			})
		}
	}()
	commits = make(map[codeLine]string)
	for i, path := range paths { // also after a failure: it ends ctx, so the others answer at once
		answer := <-answers[i]
		if answer.refused != "" {
			rc.Logf("%s: git blame of %s failed: %s", rc.Frame.Label, path, answer.refused)
		}
		dropped += answer.dropped
		for line, sha := range answer.commits {
			commits[codeLine{path, line}] = sha
		}
		rc.Progress(i+1, len(paths))
	}
	<-launched
	return commits, dropped, group.Wait()
}

type blameAnswer struct {
	commits map[int]string // line -> commit
	dropped int
	refused string // what Git said about a file it cannot blame
	err     error
}

func blameFile(ctx context.Context, rc *thinker.Run, path string, wanted []int) blameAnswer {
	data, err := rc.Git.File(ctx, rc.Frame.Commit, path)
	if errors.Is(err, gitrepo.ErrNotFound) {
		return blameAnswer{dropped: len(wanted)}
	}
	if err != nil {
		return blameAnswer{err: err}
	}
	// Git refuses the whole file for one line behind its end
	length := bytes.Count(data, []byte("\n"))
	if len(data) > 0 && !bytes.HasSuffix(data, []byte("\n")) {
		length++
	}
	lines := slices.DeleteFunc(slices.Clone(wanted), func(line int) bool { return line < 1 || line > length })
	answer := blameAnswer{dropped: len(wanted) - len(lines)}
	if len(lines) == 0 {
		return answer
	}
	answer.commits, err = rc.Git.BlameSince(ctx, rc.Frame.CommitFrom, rc.Frame.Commit, path, lines)
	var failed *exec.ExitError
	switch {
	case err == nil:
	case ctx.Err() == nil && errors.As(err, &failed):
		return blameAnswer{dropped: len(wanted), refused: textutil.Truncate(textutil.TrimSpace(err.Error()), 200)}
	default:
		answer.err = err
	}
	return answer
}

// changesByCommit returns the change behind every commit that a change or a merged pull request names.
func changesByCommit(ctx context.Context, rc *thinker.Run) (map[string]*thinker.Note[kind.Change], error) {
	changes, err := rc.Inputs[kind.Change](ctx, "change")
	if err != nil {
		return nil, err
	}
	pulls, err := rc.Inputs[kind.GithubItem](ctx, "github.pull_request")
	if err != nil {
		return nil, err
	}
	of := make(map[string]*thinker.Note[kind.Change])
	byNumber := make(map[int]*thinker.Note[kind.Change])
	claim := func(sha string, change *thinker.Note[kind.Change]) { // the first change that names a commit has it
		if of[sha] == nil {
			of[sha] = change
		}
	}
	for i := range changes {
		change := &changes[i]
		for _, sha := range change.Payload.Commits {
			claim(sha, change)
		}
		if number := change.Payload.PRNumber; number != nil {
			byNumber[*number] = change
		}
	}
	for _, pull := range pulls {
		merge, change := pull.Payload.MergeCommitSHA, byNumber[pull.Payload.Number]
		if merge != nil && *merge != "" && change != nil {
			claim(*merge, change)
		}
	}
	return of, nil
}

// causesOf returns the changes behind each item, the one with the most lines first. unmapped counts the commits that no
// change names.
func causesOf(
	asked map[string][]codeLine, commits map[codeLine]string, changeOf map[string]*thinker.Note[kind.Change],
) (causes map[string][]kind.DriftCauseEntry, unmapped int) {
	causes = make(map[string][]kind.DriftCauseEntry)
	unknown := make(map[string]bool)
	for id, lines := range asked {
		counts := make(map[*thinker.Note[kind.Change]]int)
		for _, l := range lines {
			sha, touched := commits[l]
			switch change := changeOf[sha]; {
			case !touched:
			case change == nil:
				unknown[sha] = true
			default:
				counts[change]++
			}
		}
		if len(counts) == 0 {
			continue
		}
		var entries []kind.DriftCauseEntry
		for change, count := range counts {
			p := change.Payload
			entries = append(entries, kind.DriftCauseEntry{
				Change: p.ChangeID, Lines: count, PR: p.PRNumber, Title: p.Title, MergedAt: p.MergedAt,
			})
		}
		slices.SortFunc(entries, func(a, b kind.DriftCauseEntry) int {
			return cmp.Or(cmp.Compare(b.Lines, a.Lines), strings.Compare(b.MergedAt, a.MergedAt), strings.Compare(a.Change, b.Change))
		})
		causes[id] = entries[:min(maxCauses, len(entries))]
	}
	return causes, len(unknown)
}
