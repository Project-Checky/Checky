package news

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/detectors"
)

const (
	scanImport        = "import.scan"
	structureDetector = "detector.structure"
)

// trendMetrics are the repo metrics of the trend. Lower is better.
var trendMetrics = []string{"repo.cross_module_refs", "repo.cycle_count", "repo.module_edges"}

// briefingPersona writes the start view of every persona for one snapshot, from templates. No model writes here. The
// briefing exists as soon as the ranking exists, and also for a snapshot whose detectors ran and found nothing: then its mood
// is calm, and the payload names the detectors that did not run there (docs/adr/0246). A snapshot whose detectors did not run
// gets no briefing. This note is the page a role sees when no briefing of the day exists.
//
// The first findings of the ranking are to be fixed first, for every role in the order of the ranking, without those that
// only say a source is missing. At most max_per_detector findings of one detector are taken, so a row of hotspots does not
// fill the list, and the note counts the findings the selection went past for this reason (docs/adr/0138).
//
// The rules of the mood, the lights of the modules and the trend are at the functions below, their numbers under "briefing"
// in config/ranking.yaml.
type briefingPersona struct{}

func (briefingPersona) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "briefing.persona", Version: "1.4.0", Type: thinker.Deterministic, Level: 4, Stage: 2, Frame: note.SnapshotFrame,
		Consumes: slices.Concat(
			thinker.Needs("persona", "metric.value"), thinker.Optional("finding.ranked", "judgment", "drift.verdict")),
		Produces: []string{"briefing"},
	}
}

func (briefingPersona) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	seen := map[string]any{"briefing": rc.Repo.Ranking.Briefing, "previous": nil}
	ranked, err := rc.InputsIn[kind.FindingRanked](ctx, "finding.ranked", rc.Frame.Key)
	if err != nil {
		return nil, err
	}
	if len(active(ranked)) == 0 {
		// a detector that finishes later, or a candidate that appears, is new input for an empty briefing
		if seen["coverage"], err = checkedHere(ctx, rc); err != nil {
			return nil, err
		}
		if seen["candidates"], err = rc.Board.NoteIDs(ctx, "finding.candidate", []string{rc.Frame.Key}); err != nil {
			return nil, err
		}
	}
	if previous := previousKey(rc.Snapshots(), rc.Frame.Key); previous != nil {
		if seen["previous"], err = rc.Board.NoteIDs(ctx, "finding.ranked", []string{previous.Key}); err != nil {
			return nil, err
		}
	}
	metrics, err := readTrendMetrics(ctx, rc)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, byMetric := range metrics {
		for _, n := range byMetric {
			ids = append(ids, n.ID)
		}
	}
	slices.Sort(ids)
	seen["trend"] = ids
	return seen, nil
}

func (briefingPersona) Run(ctx context.Context, rc *thinker.Run) error {
	b := personaBriefing{rc: rc, rules: newBriefingRules(rc.Repo.Ranking.Briefing)}
	ready, err := b.read(ctx)
	if err != nil {
		return err
	}
	if !ready {
		rc.Logf("%s: no briefing, the detectors or the ranking did not run", rc.Frame.Label)
		return nil
	}
	personas, err := rc.Inputs[kind.Persona](ctx, "persona")
	if err != nil {
		return err
	}
	slices.SortStableFunc(personas, func(x, y thinker.Note[kind.Persona]) int {
		return cmp.Compare(x.Payload.PersonaID, y.Payload.PersonaID)
	})
	for _, persona := range personas {
		draft, sources := b.draft(persona)
		if _, err := rc.Emit(draft, thinker.From(sources...)); err != nil {
			return err
		}
	}
	rc.Logf("%s: mood %s, %d findings, %d red modules", rc.Frame.Label, b.shared.Mood, len(b.ranked), redModules(b.shared.ModuleLights))
	return nil
}

// previousKey returns the key snapshot before the one with this key, nil without one. A snapshot counted back from the head
// is never the one before.
func previousKey(snapshots []note.Frame, key string) *note.Frame {
	var before *note.Frame
	for i, f := range snapshots {
		if f.Key == key {
			return before
		}
		if !f.Light && !f.Relative {
			before = &snapshots[i]
		}
	}
	return nil
}

// active returns the findings in the order of the ranking, without the ones that only say a source is missing.
func active(ranked []rankedFinding) []rankedFinding {
	found := slices.DeleteFunc(slices.Clone(ranked), func(n rankedFinding) bool { return n.Payload.AnalysisStatus == kind.NotAnalysed })
	slices.SortFunc(found, func(a, b rankedFinding) int {
		return cmp.Or(cmp.Compare(a.Payload.Rank, b.Payload.Rank), cmp.Compare(a.ID, b.ID))
	})
	return found
}

// candidateState is the part of a finding.candidate that says whether its thinker checked the snapshot.
type candidateState struct {
	AnalysisStatus string `json:"analysis_status"`
}

func candidatesHere(ctx context.Context, rc *thinker.Run) ([]thinker.Note[candidateState], error) {
	notes, err := rc.Board.Notes(ctx, board.Query{Kind: "finding.candidate", Frames: []string{rc.Frame.Key}})
	if err != nil {
		return nil, err
	}
	return thinker.AllAs[candidateState](notes)
}

// checkedHere says per thinker that writes findings whether it checked this snapshot, also without a finding. The scanner
// import checks only the newest snapshot, and a "not analysed" marker of a thinker means it did not check.
func checkedHere(ctx context.Context, rc *thinker.Run) (map[string]bool, error) {
	candidates, err := candidatesHere(ctx, rc)
	if err != nil {
		return nil, err
	}
	unavailable := make(map[string]bool)
	for _, n := range candidates {
		if n.Payload.AnalysisStatus == kind.NotAnalysed {
			unavailable[n.Thinker] = true
		}
	}
	snapshots := rc.Snapshots()
	newest := snapshots[len(snapshots)-1].Key
	checked := make(map[string]bool)
	for _, writer := range detectors.Writers() {
		done, err := rc.Board.AnalysisCompleted(ctx, writer.Thinker, rc.Frame.Key)
		if err != nil {
			return nil, err
		}
		checked[writer.Thinker] = done && !unavailable[writer.Thinker] && (writer.Thinker != scanImport || rc.Frame.Key == newest)
	}
	return checked, nil
}

// personaBriefing is one run: what the briefings of all personas share, and the findings they choose from.
type personaBriefing struct {
	rc        *thinker.Run
	rules     briefingRules
	ranked    []rankedFinding
	added     []rankedFinding   // of them those the earlier snapshot did not have
	judgments map[string]string // finding -> judgment
	shared    kind.Briefing
}

// read collects what all personas share. It reports false for a snapshot without a briefing.
func (b *personaBriefing) read(ctx context.Context) (ready bool, err error) {
	rc := b.rc
	ranked, err := rc.InputsIn[kind.FindingRanked](ctx, "finding.ranked", rc.Frame.Key)
	if err != nil {
		return false, err
	}
	b.ranked = active(ranked)
	var checked map[string]bool // only for a snapshot without a finding, so the ids of the other briefings stay
	if len(b.ranked) == 0 {
		if checked, err = checkedHere(ctx, rc); err != nil {
			return false, err
		}
		candidates, err := candidatesHere(ctx, rc)
		if err != nil {
			return false, err
		}
		// "the detectors did not run" or "the ranking did not run yet" is not "nothing found"
		waiting := slices.ContainsFunc(candidates, func(n thinker.Note[candidateState]) bool {
			return n.Payload.AnalysisStatus != kind.NotAnalysed
		})
		if !checked[structureDetector] || waiting {
			return false, nil
		}
	}
	b.shared = kind.Briefing{
		Snapshot: rc.Frame.Label, Commit: rc.Frame.Commit, Findings: len(b.ranked), ByDetector: make(map[string]int),
		DriftVerdicts: make(map[string]int), MaxPerDetector: b.rules.MaxPerDetector, Detectors: checked,
	}
	previous := previousKey(rc.Snapshots(), rc.Frame.Key)
	if err := b.readMood(ctx, previous, checked); err != nil {
		return false, err
	}
	if err := b.readNotes(ctx); err != nil {
		return false, err
	}
	metrics, err := readTrendMetrics(ctx, rc)
	if err != nil {
		return false, err
	}
	b.shared.Trend = b.rules.trend(metrics, rc.Snapshots(), rc.Frame, previous)
	return true, nil
}

func (b *personaBriefing) readMood(ctx context.Context, previous *note.Frame, checked map[string]bool) error {
	var before *earlierFindings
	if previous != nil {
		notes, err := b.rc.Board.Notes(ctx, board.Query{Kind: "finding.ranked", Frames: []string{previous.Key}})
		if err != nil {
			return err
		}
		ranked, err := thinker.AllAs[kind.FindingRanked](notes)
		if err != nil {
			return err
		}
		before = &earlierFindings{label: previous.Label, ranked: active(ranked)}
	}
	b.shared.Mood, b.shared.MoodReason = b.rules.mood(b.ranked, before)
	var missing []string
	for writer, done := range checked {
		if !done {
			missing = append(missing, writer)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		b.shared.MoodReason += fmt.Sprintf(" Not checked here: %s.", strings.Join(missing, ", "))
	}
	return nil
}

func (b *personaBriefing) readNotes(ctx context.Context) error {
	judgments, err := b.rc.Inputs[kind.Judgment](ctx, "judgment")
	if err != nil {
		return err
	}
	b.judgments = make(map[string]string, len(judgments))
	for _, n := range judgments {
		b.judgments[n.Payload.Finding] = n.ID
	}
	verdicts, err := b.rc.Inputs[kind.DriftVerdict](ctx, "drift.verdict")
	if err != nil {
		return err
	}
	for _, n := range verdicts {
		b.shared.DriftVerdicts[n.Payload.Verdict]++
	}
	metrics, err := b.rc.InputsIn[kind.MetricValue](ctx, "metric.value", b.rc.Frame.Key)
	if err != nil {
		return err
	}
	var modules []string
	for _, n := range metrics {
		if n.Payload.Scope == "module" {
			modules = append(modules, n.Subjects[0].Ref)
		}
	}
	b.shared.ModuleLights = b.rules.lights(modules, b.ranked)
	for _, n := range b.ranked {
		b.shared.ByDetector[n.Payload.Detector]++
		if n.Payload.NewSince != "" {
			b.added = append(b.added, n)
		}
	}
	b.shared.NewFindings = len(b.added)
	return nil
}

func (b *personaBriefing) draft(persona thinker.Note[kind.Persona]) (draft note.Draft, sources []string) {
	p := persona.Payload
	chosen, passedOver := choose(b.ranked, p.TopN, b.rules.MaxPerDetector)
	briefing := b.shared
	briefing.Persona, briefing.PassedOver = p.PersonaID, passedOver
	briefing.Headline = b.headline(p.PersonaID, chosen)
	briefing.View = kind.ViewSpec{
		Title: fmt.Sprintf("%s: briefing at %s", p.Title, briefing.Snapshot), Blocks: b.blocks(p.PersonaID, chosen),
	}
	sources = []string{persona.ID}
	for _, n := range chosen {
		fix := kind.FixFirst{Rank: n.Payload.Rank, Finding: n.Payload.Finding, Ranked: n.ID, Title: n.Payload.Title}
		if judgment, judged := b.judgments[n.Payload.Finding]; judged {
			fix.Judgment = &judgment
		}
		briefing.FixFirst = append(briefing.FixFirst, fix)
		sources = append(sources, n.ID)
	}
	summary := fmt.Sprintf("Briefing for the persona %s at %s: %s", p.PersonaID, briefing.Snapshot, briefing.Headline)
	return b.rc.Draft("briefing", summary, briefing, note.About("persona", p.PersonaID), aboutRepo(b.rc)), sources
}

// viewBlock is one component of the page of a persona. Each component uses its own fields.
type viewBlock struct {
	Component string   `json:"component"`
	Snapshot  string   `json:"snapshot,omitzero"`
	Highlight []string `json:"highlight,omitzero"` // modules
	Note      string   `json:"note,omitzero"`
	Notes     []string `json:"notes,omitzero"`
	Text      string   `json:"text,omitzero"`
}

// blocks returns the page. That of the engineer opens with the module map, which marks the modules of the findings.
func (b *personaBriefing) blocks(persona string, chosen []rankedFinding) []kind.Object {
	var blocks []kind.Object
	if persona == roleEngineer {
		var modules []string
		for _, n := range chosen {
			modules = append(modules, n.Refs("module")...)
		}
		blocks = append(blocks, kind.ObjectOf(viewBlock{Component: "ModuleMap", Snapshot: b.shared.Snapshot, Highlight: sortedSet(modules)}))
	}
	if len(chosen) == 0 {
		return append(blocks, kind.ObjectOf(viewBlock{Component: "Text", Text: "No findings at this snapshot."}))
	}
	return append(blocks,
		kind.ObjectOf(viewBlock{Component: "MascotCallout", Note: chosen[0].ID}),
		kind.ObjectOf(viewBlock{Component: "FindingList", Notes: thinker.IDs(chosen)}))
}

func (b *personaBriefing) headline(persona string, chosen []rankedFinding) string {
	label := b.shared.Snapshot
	if len(b.ranked) == 0 || len(chosen) == 0 {
		return fmt.Sprintf("No findings at %s.", label)
	}
	fresh := ""
	if len(b.added) > 0 {
		fresh = fmt.Sprintf(", %d of them new since %s", len(b.added), b.added[0].Payload.NewSince)
	}
	first := chosen[0].Payload.Title
	findings := textutil.CountOf(len(b.ranked), "finding", "findings")
	if persona == roleEngineer {
		return fmt.Sprintf("%s at %s%s, %s red; start with: %s.", findings, label, fresh,
			textutil.CountOf(redModules(b.shared.ModuleLights), "module is", "modules are"), first)
	}
	alarms := 0
	for _, detector := range b.rules.AlarmDetectors {
		alarms += b.shared.ByDetector[detector]
	}
	return fmt.Sprintf("%s at %s%s, %d of them rule violations or module cycles; fix first: %s.", findings, label, fresh, alarms, first)
}

func redModules(lights []kind.ModuleLight) int {
	red := 0
	for _, light := range lights {
		if light.Light == lightRed {
			red++
		}
	}
	return red
}

// choose returns the first topN findings in the order of the ranking, at most limit per detector (0: no limit), and per
// detector the number of findings that were passed over for it: up to the last finding taken, or to the end of the ranking
// when the list did not fill.
func choose(ranked []rankedFinding, topN, limit int) (chosen []rankedFinding, passedOver map[string]int) {
	passedOver = make(map[string]int)
	taken := make(map[string]int)
	for _, n := range ranked {
		if len(chosen) == topN {
			break
		}
		detector := n.Payload.Detector
		if limit > 0 && taken[detector] >= limit {
			passedOver[detector]++
			continue
		}
		taken[detector]++
		chosen = append(chosen, n)
	}
	return chosen, passedOver
}
