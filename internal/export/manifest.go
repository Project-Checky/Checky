package export

import (
	"context"
	"encoding/json/jsontext"

	"github.com/Project-Checky/Checky/internal/backup"
	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/reviews"
)

// manifest is the file a view opens first: what was analysed, by whom and at what cost.
type manifest struct {
	Repo        string  `json:"repo"`
	DisplayName string  `json:"display_name"`
	GitHub      *string `json:"github"`
	DefaultRef  string  `json:"default_ref"`
	Cutoff      string  `json:"cutoff"`
	GeneratedAt string  `json:"generated_at"`
	// ExportCode is what wrote this export: a round that changed nothing writes it again when this differs.
	ExportCode string `json:"export_code"`

	Limits    limits     `json:"limits"`
	Reviews   waiting    `json:"reviews"`
	Snapshots []snapshot `json:"snapshots"`
	Pairs     []pair     `json:"pairs"`

	Kinds       map[string]int `json:"kinds"`       // current notes that are exported in full
	BoardKinds  map[string]int `json:"board_kinds"` // current notes on the board
	Idle        []idleThinker  `json:"idle"`
	NotExported map[string]any `json:"not_exported"`
	// The differences of each pair before the rules of the export: pair frame, then type or direction.
	DriftTotals     map[string]map[string]int `json:"drift_totals"`
	DriftDirections map[string]map[string]int `json:"drift_directions"`
	Resolution      map[string]jsontext.Value `json:"resolution"` // frame -> how many imports were resolved

	Catalogue

	// SwitchedOff lets a page say why it is empty. It is absent when everything is on.
	SwitchedOff []SwitchedOff `json:"switched_off,omitempty"`
	// BrokenPlugins is absent when every plugin works.
	BrokenPlugins []BrokenPlugin `json:"broken_plugins,omitempty"`

	Runs          []shownRun `json:"runs"`
	Rounds        []round    `json:"rounds"`
	Usage         spending   `json:"usage"`
	UsageAnalysis tally      `json:"usage_analysis"`
	// HeadSource is the yardstick for UsageAnalysis.
	HeadSource *headSource `json:"head_source"`
	// Budget is as of this export. One usage log serves every board of the machine.
	Budget any `json:"budget"`

	Demo    bool            `json:"demo"`    // the repo steps through its history: the runs page offers the demo buttons
	Backups []backup.Backup `json:"backups"` // checky restore <repo> <id> switches back to one
}

// SwitchedOff is a feature or plugin that does not run in this installation.
type SwitchedOff struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Reason string `json:"reason"` // "switched off", or what it needs
}

// BrokenPlugin is a plugin in plugins.yaml that does not work.
type BrokenPlugin struct {
	Name   string `json:"name"`
	Reason string `json:"reason"` // one line
}

// snapshot is a commit that was analysed.
type snapshot struct {
	Label    string `json:"label"`
	Commit   string `json:"commit"`
	Date     string `json:"date"`
	Frame    string `json:"frame"`
	Key      bool   `json:"key"`      // false: a light snapshot, exported with its metrics only
	Relative bool   `json:"relative"` // counted back from the head commit, so it is another commit after the next head
}

// pair is a comparison of two snapshots.
type pair struct {
	Label     string `json:"label"`
	From      string `json:"from"`
	To        string `json:"to"`
	Frame     string `json:"frame"`
	FromLabel string `json:"from_label"`
	ToLabel   string `json:"to_label"`
	Key       bool   `json:"key"`
}

func (e *Exporter) manifest(ctx context.Context, repo *config.Repo, src *source, frames []note.Frame, r *rules, chosen *selection) (*manifest, error) {
	m := &manifest{
		Repo: repo.Name, DisplayName: repo.DisplayName, GitHub: orNull(repo.GitHub), DefaultRef: repo.DefaultRef,
		Cutoff: repo.Cutoff, GeneratedAt: isotime.Format(e.Now()), Demo: repo.DemoUpstream != "",
		SwitchedOff: e.SwitchedOff, BrokenPlugins: e.BrokenPlugins,
	}
	m.addFrames(frames)
	for _, add := range []func() error{
		func() (err error) { m.Limits, err = capsOf(ctx, src.Reader); return err },
		func() (err error) { m.Reviews, err = waitingReviews(ctx, src); return err },
		func() (err error) { m.BoardKinds, err = src.CountsByKind(ctx); return err },
		func() (err error) { m.NotExported, err = notExported(ctx, src, frames, r, chosen); return err },
		func() (err error) { m.Budget, err = e.Budget(); return err },
		func() (err error) { m.Backups, err = e.Backups(repo.Name); return err },
		func() (err error) { m.Catalogue, err = e.catalogue(); return err },
		func() (err error) { m.ExportCode, err = codeOf(m.Catalogue, e.BrokenPlugins); return err },
		func() error { return m.addNotes(chosen) },
		func() error { return m.addDrift(ctx, src) },
		func() error { return m.addHeadSource(ctx, src, frames) },
		func() error { return e.addRuns(ctx, m, src.Reader) }, // needs BoardKinds
	} {
		if err := add(); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *manifest) addFrames(frames []note.Frame) {
	m.DriftTotals, m.DriftDirections = make(map[string]map[string]int), make(map[string]map[string]int)
	for _, f := range frames {
		switch f.Type {
		case note.SnapshotFrame:
			m.Snapshots = append(m.Snapshots, snapshot{
				Label: f.Label, Commit: f.Commit, Date: f.Date, Frame: f.Key, Key: !f.Light, Relative: f.Relative,
			})
		case note.PairFrame:
			m.Pairs = append(m.Pairs, pair{
				Label: f.Label, From: f.CommitFrom, To: f.Commit, Frame: f.Key, FromLabel: f.LabelFrom, ToLabel: f.LabelTo, Key: !f.Light,
			})
			m.DriftTotals[f.Key], m.DriftDirections[f.Key] = make(map[string]int), make(map[string]int)
		case note.RepoFrame: // the whole repository needs no entry
		}
	}
}

func (m *manifest) addNotes(chosen *selection) error {
	m.Kinds, m.Resolution = make(map[string]int), make(map[string]jsontext.Value)
	for _, id := range chosen.ids() {
		n := chosen.notes[id]
		if chosen.envelopes[id] || !chosen.current.Has(id) {
			continue
		}
		m.Kinds[n.Kind]++
		if n.Kind != dependencyGraph {
			continue
		}
		graph, err := note.PayloadOf[struct {
			Resolution jsontext.Value `json:"resolution"`
		}](n)
		if err != nil {
			return err
		}
		if graph.Resolution == nil {
			graph.Resolution = jsontext.Value("{}")
		}
		m.Resolution[n.Frame] = graph.Resolution
	}
	return nil
}

// addDrift counts the differences of every pair. How many endpoints have no known path is no difference but coverage.
func (m *manifest) addDrift(ctx context.Context, src *source) error {
	items, err := src.driftItems(ctx)
	if err != nil {
		return err
	}
	for _, item := range items {
		totals := m.DriftTotals[item.Frame]
		if totals == nil || item.Payload.Type == kind.DriftAPIPathUnresolved {
			continue
		}
		totals[item.Payload.Type]++
		m.DriftDirections[item.Frame][item.Payload.Direction]++
	}
	return nil
}

func (e *Exporter) addRuns(ctx context.Context, m *manifest, r *board.Reader) error {
	runs, err := r.Runs(ctx)
	if err != nil {
		return err
	}
	current, err := r.CurrentRunIDs(ctx)
	if err != nil {
		return err
	}
	var rounds []round
	if _, err := r.Meta(ctx, board.MetaRounds, &rounds); err != nil {
		return err
	}
	var recorded []string
	if _, err := r.Meta(ctx, board.MetaThinkers, &recorded); err != nil {
		return err
	}
	ran := make(set)
	for _, run := range runs {
		ran[run.Thinker] = true
	}
	m.Runs, m.Rounds = shownRuns(runs, current, rounds), shownRounds(rounds)
	m.Usage, m.UsageAnalysis = spendingOf(runs, current)
	m.Idle = idleThinkers(e.Thinkers, recorded, ran, m.BoardKinds)
	return nil
}

// limits is the cap a view needs to read a count: a detector at its cap may have found more.
type limits struct {
	// Smallest of all caps, for older readers. Not stated when one is unknown.
	Smallest *int `json:"max_candidates_per_detector,omitzero"`
	// ByFrame has the cap per snapshot and detector, from the runs that wrote the current findings (docs/adr/0246). null:
	// one of these runs has none recorded, and a view takes no such detector for complete (docs/adr/0224).
	ByFrame map[string]map[string]*int `json:"by_frame,omitempty"`
}

func capsOf(ctx context.Context, r *board.Reader) (limits, error) {
	byFrame, err := r.FindingCaps(ctx, nil)
	if err != nil {
		return limits{}, err
	}
	return limitsOf(byFrame), nil
}

func limitsOf(byFrame map[string]map[string]*int) limits {
	out := limits{ByFrame: byFrame}
	for _, detectors := range byFrame {
		for _, limit := range detectors {
			if limit == nil {
				return limits{ByFrame: byFrame}
			}
			if out.Smallest == nil || *limit < *out.Smallest {
				out.Smallest = limit
			}
		}
	}
	return out
}

// waiting are the verdicts on decisions that the analysis has not followed yet: lines of the review log after the last
// one that a run of everything behind decisions has covered (docs/adr/0270). The board shows such a verdict already.
// Rules, drift verdicts, judgments and topics still stand on the decisions as they were before it.
type waiting struct {
	Pending int     `json:"pending"` // decisions
	Since   *string `json:"since"`   // the time of the oldest of these verdicts
}

func waitingReviews(ctx context.Context, src *source) (waiting, error) {
	followed := 0
	if _, err := src.Meta(ctx, reviews.MetaFollowed, &followed); err != nil {
		return waiting{}, err
	}
	verdicts, err := typed[kind.ADRReview](ctx, src, reviews.Kind)
	if err != nil {
		return waiting{}, err
	}
	var out waiting
	decisions := make(set)
	for _, n := range verdicts {
		if n.Payload.Line <= followed {
			continue
		}
		decisions[n.Payload.ADRID] = true
		if out.Since == nil || n.Payload.At < *out.Since {
			out.Since = &n.Payload.At
		}
	}
	out.Pending = len(decisions)
	return out, nil
}
