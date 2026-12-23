package facts

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/changes"
)

// hotspotSourceLimit bounds the findings a note rests on, the first by rank. The change comes first.
const hotspotSourceLimit = 30

// changeHotspots names for each merged change the ranked hotspot files it touched (docs/adr/0351). news.facts counts these
// files for a pair and keeps one sentence with the first names, and no exported note holds the files of a change. So a
// view could say that a pull request touched 22 hotspot files and could not list them.
//
// The hotspot files are the files of the ranked hotspot findings at the newest key snapshot, as news.facts takes them. The
// changes are those merged in the twelve months up to the newest merge: a hotspot counts the commits of twelve months, so
// an older change is no part of what made the file hot.
type changeHotspots struct{}

func (changeHotspots) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "change.hotspots", Version: "1.0.0", Type: thinker.Deterministic, Level: 2, Stage: 4, Frame: note.RepoFrame,
		Consumes: thinker.Needs("change", "git.commit", "finding.ranked"),
		Produces: []string{"change.hotspots"},
	}
}

func (changeHotspots) Run(ctx context.Context, rc *thinker.Run) error {
	snapshots := slices.DeleteFunc(rc.Snapshots(), func(f note.Frame) bool { return f.Light })
	if len(snapshots) == 0 {
		rc.Logf("no key snapshot, no note")
		return nil
	}
	head := snapshots[len(snapshots)-1]
	hot, err := rankedHotspots(ctx, rc, head)
	if err != nil {
		return err
	}
	merged, err := mergedByID(ctx, rc)
	if err != nil {
		return err
	}
	if len(hot.findings) == 0 || len(merged) == 0 {
		rc.Logf("%d ranked hotspot files and %d merged changes, no note", len(hot.findings), len(merged))
		return nil
	}
	paths, err := changes.NewPaths(ctx, rc)
	if err != nil {
		return err
	}
	since := changes.MonthsBefore(merged[len(merged)-1].Time, yearMonths)
	written := 0
	for _, change := range merged {
		if !change.Time.After(since) {
			continue
		}
		touched, err := paths.Of(ctx, change.Payload)
		if err != nil {
			return err
		}
		hit := hot.among(touched)
		if len(hit) == 0 {
			continue
		}
		draft, sources := hot.draft(rc, change, hit)
		if _, err := rc.Emit(draft, thinker.From(sources...)); err != nil {
			return err
		}
		written++
	}
	rc.Logf("%d changes of the last %d months touched one of the %d ranked hotspot files at %s",
		written, yearMonths, len(hot.findings), head.Label)
	return nil
}

// hotspotRanking holds the ranked hotspot finding of every file at one snapshot.
type hotspotRanking struct {
	snapshot string // label
	findings map[string]thinker.Note[kind.FindingRanked]
}

func rankedHotspots(ctx context.Context, rc *thinker.Run, at note.Frame) (hotspotRanking, error) {
	hot := hotspotRanking{snapshot: at.Label, findings: make(map[string]thinker.Note[kind.FindingRanked])}
	ranked, err := rc.InputsIn[kind.FindingRanked](ctx, "finding.ranked", at.Key)
	for _, n := range ranked {
		if n.Payload.Detector != kind.DetectorHotspot {
			continue
		}
		for _, path := range n.Refs("file") {
			hot.findings[path] = n
		}
	}
	return hot, err
}

// among returns the hotspot files among sorted paths, by rank.
func (h hotspotRanking) among(paths []string) []string {
	var hit []string
	for _, path := range paths {
		if _, found := h.findings[path]; found {
			hit = append(hit, path)
		}
	}
	slices.SortStableFunc(hit, func(a, b string) int {
		return cmp.Compare(h.findings[a].Payload.Rank, h.findings[b].Payload.Rank)
	})
	return hit
}

func (h hotspotRanking) draft(rc *thinker.Run, change mergedChange, hit []string) (draft note.Draft, sources []string) {
	p := change.Payload
	files := make([]kind.HotspotFile, len(hit))
	names := make([]string, len(hit))
	sources = []string{change.ID}
	var about []note.Subject
	for _, s := range change.Subjects {
		if s.Type == "pr" || s.Type == "commit" {
			about = append(about, s)
		}
	}
	if len(about) == 0 {
		about = append(about, aboutRepo(rc))
	}
	for i, path := range hit {
		finding := h.findings[path]
		names[i] = path[strings.LastIndexByte(path, '/')+1:]
		files[i] = kind.HotspotFile{
			Name: names[i], Rank: finding.Payload.Rank, Score: finding.Payload.Score, Path: path, Finding: finding.ID,
		}
		if modules := finding.Refs("module"); len(modules) > 0 {
			files[i].Module = modules[0]
		}
		about = append(about, note.About("file", path))
		if i < hotspotSourceLimit {
			sources = append(sources, finding.ID)
		}
	}
	who := "Change " + p.ChangeID
	if p.PRNumber != nil && *p.PRNumber != 0 {
		who = fmt.Sprintf("Pull request #%d", *p.PRNumber)
	}
	summary := fmt.Sprintf("%s touched %d of the %d ranked hotspot files at %s: %s.",
		who, len(files), len(h.findings), h.snapshot, strings.Join(names, ", "))
	draft = rc.Draft("change.hotspots", summary, kind.ChangeHotspots{
		ChangeID: p.ChangeID, PRNumber: p.PRNumber, Title: p.Title, MergedAt: p.MergedAt, Snapshot: h.snapshot,
		Ranked: len(h.findings), Touched: len(files), Files: files,
	}, about...)
	draft.ValidFrom = p.MergedAt
	return draft, sources
}
