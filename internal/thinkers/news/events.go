package news

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/stats"
)

type (
	change = changes.Dated[kind.Change]
	item   = changes.Dated[kind.GithubItem]
)

const (
	largePercentile = 0.99     // a change is large when 99 of 100 recent changes touched fewer files
	largeHistory    = 90 * day // "recent" is one quarter
	largeMinChanges = 30       // with fewer changes the 99th percentile is only the largest of them
)

// events are the changes and pull requests of a comparison, read the same way for the news and for the charts.
//
// An event is inside the window when it comes after the date of the earlier commit and not after that of the later one.
// An event after the later commit is not read at all: it shows with the next commit. The cache of GitHub is fetched every
// hour, and a window up to the newest event would change the notes with every new issue or pull request, so
// briefing.today would ask its model again without a new commit. No clock of the machine is read.
type events struct {
	window  changes.Window
	changes []change // merged up to the later commit, the oldest first
	merged  []change // of them those in the window
	pulls   []thinker.Note[kind.GithubItem]
	at      map[string]time.Time // changes and pull requests that are a commit of the pair, with its time
}

// isNews reports whether the frame is a key pair that ends at the commit of the newest snapshot.
func isNews(rc *thinker.Run) bool {
	snapshots := rc.Snapshots()
	return !rc.Frame.Light && rc.Frame.Commit == snapshots[len(snapshots)-1].Commit
}

func readEvents(ctx context.Context, rc *thinker.Run) (*events, error) {
	start, err := isotime.Parse(rc.Frame.DateFrom)
	if err != nil {
		return nil, err
	}
	end, err := isotime.Parse(rc.Frame.Date)
	if err != nil {
		return nil, err
	}
	all, err := rc.Inputs[kind.Change](ctx, "change")
	if err != nil {
		return nil, err
	}
	e := &events{window: changes.Window{Start: start, End: end}, at: make(map[string]time.Time)}
	if e.pulls, err = rc.Inputs[kind.GithubItem](ctx, "github.pull_request"); err != nil {
		return nil, err
	}
	e.placeCommit(rc.Frame.CommitFrom, start, all)
	e.placeCommit(rc.Frame.Commit, end, all)
	e.changes = changes.UpTo(all, func(c kind.Change) string { return c.MergedAt }, end, e.at)
	for _, n := range e.changes {
		if e.window.Holds(n.Time) {
			e.merged = append(e.merged, n)
		}
	}
	return e, nil
}

// placeCommit notes the time of a commit of the pair for the change that is this commit. GitHub stamps the merge of a pull
// request a second after the date of its commit, so by its own time that change would lie behind the commit. It is the
// change that holds the commit, or the change of the pull request whose merge commit it is.
func (e *events) placeCommit(commit string, at time.Time, all []thinker.Note[kind.Change]) {
	mergedAs, numbers := make(map[int]bool), make(map[int]bool)
	for _, pull := range e.pulls {
		if textOf(pull.Payload.MergeCommitSHA) == commit {
			mergedAs[pull.Payload.Number], numbers[pull.Payload.Number] = true, true
		}
	}
	for _, n := range all {
		number := n.Payload.PRNumber
		if !slices.Contains(n.Payload.Commits, commit) && (number == nil || !mergedAs[*number]) {
			continue
		}
		e.at[n.ID] = at
		if number != nil {
			numbers[*number] = true
		}
	}
	for _, pull := range e.pulls {
		if numbers[pull.Payload.Number] {
			e.at[pull.ID] = at
		}
	}
}

// largeCut returns the number of files from which on a change is large. ok is false with too few recent changes to say.
func (e *events) largeCut() (files int, ok bool) {
	recent := changes.Window{Start: e.window.End.Add(-largeHistory), End: e.window.End}
	var sizes []int
	for _, n := range e.changes {
		if recent.Holds(n.Time) {
			sizes = append(sizes, n.Payload.Files)
		}
	}
	if len(sizes) < largeMinChanges {
		return 0, false
	}
	cut, ok := stats.Quantile(sizes, largePercentile)
	return int(math.Ceil(cut)), ok
}

// hotspotRanks returns the ranked hotspot findings of a snapshot by file.
func hotspotRanks(ranked []thinker.Note[kind.FindingRanked]) map[string]int {
	ranks := make(map[string]int)
	for _, n := range ranked {
		if n.Payload.Detector != kind.DetectorHotspot {
			continue
		}
		for _, path := range n.Refs("file") {
			ranks[path] = n.Payload.Rank
		}
	}
	return ranks
}

func timesOf[T any](dated []changes.Dated[T]) []time.Time {
	times := make([]time.Time, len(dated))
	for i, n := range dated {
		times[i] = n.Time
	}
	return times
}

// first returns the first time, nil without one.
func first(times []time.Time) *time.Time {
	if len(times) == 0 {
		return nil
	}
	return &times[0]
}

func textOf(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func aboutRepo(rc *thinker.Run) note.Subject { return note.About("repo", rc.Repo.Name) }
