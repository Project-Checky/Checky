package history

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// historyChurn states how often each file changed, which files change together, and who changes them.
//
// One run per snapshot writes three notes. The window is history_since up to the commit date of the snapshot, and a
// commit belongs to it by its author date. The rules:
//   - Only files that exist in the snapshot have a row.
//   - Churn and ownership follow a rename: the row of a file also counts the commits to its earlier paths. The churn row
//     names those with a counted commit, and says how many commits of the twelve months were made there. A rename is a
//     pair Git reports in a commit among the snapshot's ancestors. One that left the content unchanged is no commit of
//     the file. The commits per module follow the file as well (docs/adr/0274).
//   - Co-change stays at the current path. Ownership counts changes among the snapshot's ancestors.
//   - Large commits count all their files. The payload states how many commit notes list only the first ones.
//   - Authors with the same most-used name share one key. Blank names keep their commit author key.
//   - Co-change counts pairs of production source files in the same commit. A commit with more files than the limit
//     cochange_max_files does not count, neither for the pair nor for the commits of a file. The share is that of the
//     less often changed file. Only pairs with cochange_min_shared common commits are kept, and of these the strongest.
//
// A snapshot sees only the commit notes its history can reach (docs/adr/0330), so a new commit gives no older snapshot
// a new input set. A commit left out that way is authored after the window and no ancestor, and the walk would pass it
// without a trace. An ancestor authored after the window stays in: the walk follows its renames.
type historyChurn struct {
	log *commitLog // for all snapshots of a round (docs/adr/0040)
	key logKey
}

func (*historyChurn) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "history.churn", Version: "1.6.0", Type: thinker.Deterministic, Level: 1, Stage: 2,
		Frame: note.SnapshotFrame, Detail: thinker.AllFrames,
		Consumes: append(thinker.Own("repo.snapshot"), thinker.Input{Kind: "git.commit", Optional: true, Scope: thinker.History}),
		Produces: []string{"history.churn", "history.cochange", "history.ownership"},
	}
}

func (*historyChurn) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	return struct {
		Layout       kind.ModuleMap `json:"layout"`
		HistorySince string         `json:"history_since"`
		MaxFiles     int            `json:"max_files"`
		MinShared    int            `json:"min_shared"`
	}{
		rc.Repo.Layout.ModuleMap(), rc.Repo.HistorySince, rc.Repo.Limits.CochangeMaxFiles, rc.Repo.Ranking.Thresholds.CochangeMinShared,
	}, nil
}

// EndRound gives the prepared commits back: the next round of checky watch may be hours away.
func (t *historyChurn) EndRound() { t.log = nil }

// maxPairs is how many pairs the co-change attachment stores.
const maxPairs = 5000

func (t *historyChurn) Run(ctx context.Context, rc *thinker.Run) error {
	ids, err := rc.InputIDs("git.commit")
	if err != nil {
		return err
	}
	if err := t.prepare(ctx, rc, ids); err != nil {
		return err
	}
	end, err := isotime.Parse(rc.Frame.Date)
	if err != nil {
		return fmt.Errorf("date of %s: %w", rc.Frame.Label, err)
	}
	span := window{
		from: rc.Repo.HistorySince + "T00:00:00Z", to: rc.Frame.Date, yearAgo: isotime.Format(end.Add(-365 * 24 * time.Hour)),
	}
	walk, err := newChurnWalk(ctx, rc, t.log, span)
	if err != nil {
		return err
	}
	walk.run(ids)
	return churnWriter{rc: rc, walk: walk, who: authorsOf(walk.names)}.write(ctx)
}

// prepare brings the commit log up to the notes with these ids.
func (t *historyChurn) prepare(ctx context.Context, rc *thinker.Run, ids []string) error {
	key, err := logKeyOf(ctx, rc)
	if err != nil {
		return err
	}
	if t.log == nil || t.key != key {
		if t.log, err = newCommitLog(ctx, rc); err != nil {
			return err
		}
		t.key = key
	}
	if err := t.log.add(ctx, rc, ids); err != nil {
		t.log = nil // it may hold a part of the notes
		return err
	}
	return nil
}

type churnWriter struct {
	rc   *thinker.Run
	walk *churnWalk
	who  authors
}

func (w churnWriter) write(ctx context.Context) error {
	churn, err := w.writeChurn(ctx)
	if err != nil || churn == nil {
		return err
	}
	source := thinker.From(churn.ID)
	pairs, err := w.writeCochange(source)
	if err != nil {
		return err
	}
	if err := w.writeOwnership(source); err != nil {
		return err
	}
	w.rc.Logf("%s: %d commits, %d files, %d co-change pairs", w.rc.Frame.Label, len(w.walk.notes), len(w.walk.files), pairs)
	return nil
}

func (w churnWriter) writeChurn(ctx context.Context) (*note.Note, error) {
	label, span, commits := w.rc.Frame.Label, w.walk.window, len(w.walk.notes)
	table := w.walk.churnTable(w.who)
	recent, renamed := 0, 0
	for _, file := range table.Files {
		if file.Commits12M > 0 {
			recent++
		}
		if file.EarlierPaths != nil {
			renamed++
		}
	}
	summary := fmt.Sprintf("Between %s and %s, %d commits changed %d of the files that exist at %s; %d of these files changed in "+
		"the last twelve months (renames are followed: the commits of %s include commits at an earlier path).",
		day(span.from), day(span.to), commits, len(table.Files), label, recent, textutil.Count(renamed, "file"))
	sources := slices.Clone(w.walk.notes)
	slices.Reverse(sources) // the oldest first
	// asked in every case: a commit that stands under two snapshots fails the run, as in the other thinkers
	snapshot, err := w.rc.One[kind.RepoSnapshot](ctx, "repo.snapshot")
	if err != nil {
		return nil, err
	}
	if commits == 0 {
		summary = fmt.Sprintf("No commits in the configured history window for %s.", label)
		if snapshot != nil {
			sources = []string{snapshot.ID}
		}
	}
	return w.emit("history.churn", summary, kind.HistoryChurn{
		WindowFrom: span.from, WindowTo: span.to, Commits: commits, Files: len(table.Files), Commit: w.rc.Frame.Commit,
		Files12M: recent, CutCommits: w.walk.cut, FilesWithEarlierPaths: renamed,
	}, table, thinker.From(sources...))
}

// writeCochange returns how many pairs it found.
func (w churnWriter) writeCochange(source thinker.EmitOption) (int, error) {
	span, minShared := w.walk.window, w.rc.Repo.Ranking.Thresholds.CochangeMinShared
	pairs := w.walk.cochange(minShared)
	found, stored := len(pairs), ""
	capped := found > maxPairs
	if capped {
		pairs, stored = pairs[:maxPairs], fmt.Sprintf("; the %d strongest are stored", maxPairs)
	}
	slices.SortFunc(pairs, comparePaths)
	_, err := w.emit("history.cochange",
		fmt.Sprintf("At %s, %d pairs of production files changed together in at least %d commits since %s (commits with more than "+
			"%d files do not count)%s.", w.rc.Frame.Label, found, minShared, day(span.from), w.walk.maxFiles, stored),
		kind.HistoryCochange{
			WindowFrom: span.from, WindowTo: span.to, Pairs: len(pairs), MinShared: minShared, Commit: w.rc.Frame.Commit,
			PairsFound: found, Capped: capped, MaxFiles: w.walk.maxFiles,
		}, kind.CochangeTable{Pairs: pairs}, source)
	return found, err
}

func (w churnWriter) writeOwnership(source thinker.EmitOption) error {
	span := w.walk.window
	table, people := w.walk.ownership(w.who)
	single := 0
	for _, file := range table.Files {
		if file.Authors == 1 {
			single++
		}
	}
	_, err := w.emit("history.ownership",
		fmt.Sprintf("At %s, %d authors changed %d files in the recorded history (renames are followed); %d of these files were "+
			"changed by one author only.", w.rc.Frame.Label, people, len(table.Files), single),
		kind.HistoryOwnership{
			WindowFrom: span.from, WindowTo: span.to, Files: len(table.Files), Commit: w.rc.Frame.Commit, Authors: people,
			FilesWithOneAuthor: single, FollowsRenames: true,
		}, table, source)
	return err
}

func (w churnWriter) emit(kindName, summary string, payload, attachment any, sources thinker.EmitOption) (*note.Note, error) {
	draft := w.rc.Draft(kindName, summary, payload, note.About("repo", w.rc.Repo.Name))
	draft.Attachment = attachment
	return w.rc.Emit(draft, sources)
}

// day returns the day of a time as a note states it.
func day(date string) string { return textutil.Truncate(date, 10) }
