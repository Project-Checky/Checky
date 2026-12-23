package judgment

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

const (
	maxSpans         = 8 // code spans per finding
	maxDriftVerdicts = 5
)

// material is what the packs of a snapshot are made of.
type material struct {
	spans  map[string]*note.Note // code.span by id
	triage map[string]*note.Note // finding.triage by the id of its finding
	drift  []driftVerdict        // the largest difference first
}

// driftVerdict is a verdict with the size and the modules of the difference it is about.
type driftVerdict struct {
	*note.Note

	magnitude float64
	modules   []string
}

func readMaterial(ctx context.Context, rc *thinker.Run) (*material, error) {
	spans, err := rc.RawInputs(ctx, "code.span")
	if err != nil {
		return nil, err
	}
	m := &material{spans: make(map[string]*note.Note, len(spans)), triage: make(map[string]*note.Note)}
	for _, n := range spans {
		m.spans[n.ID] = n
	}
	triage, err := rc.Inputs[kind.FindingTriage](ctx, "finding.triage")
	if err != nil {
		return nil, err
	}
	for _, n := range triage {
		m.triage[n.Payload.Finding] = n.Note
	}
	m.drift, err = readDriftVerdicts(ctx, rc)
	return m, err
}

func readDriftVerdicts(ctx context.Context, rc *thinker.Run) ([]driftVerdict, error) {
	verdicts, err := rc.Inputs[kind.DriftVerdict](ctx, "drift.verdict")
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(verdicts))
	for i, n := range verdicts {
		ids[i] = n.Payload.DriftItem
	}
	notes, err := rc.Board.GetMany(ctx, ids)
	if err != nil {
		return nil, err
	}
	items, err := thinker.AllAs[kind.DriftItem](notes)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]kind.DriftItem, len(items))
	for _, item := range items {
		byID[item.ID] = item.Payload
	}
	out := make([]driftVerdict, len(verdicts))
	for i, n := range verdicts {
		out[i] = driftVerdict{Note: n.Note, modules: modelrun.Modules(n.Note)}
		if item, found := byID[n.Payload.DriftItem]; found {
			out[i].magnitude, out[i].modules = item.Magnitude, item.Modules
		}
	}
	slices.SortFunc(out, func(a, b driftVerdict) int {
		return cmp.Or(cmp.Compare(b.magnitude, a.magnitude), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

// judgeTask is a finding with its evidence pack.
type judgeTask struct {
	rankedCandidate

	spans   []thinker.Note[kind.CodeSpan]
	pack    []*note.Note           // the notes behind the entries
	entries []prompt.QuotableEntry // what the model sees
	key     string                 // covers what is sent, in its order: a changed selector or a cut text is another input
}

func (t *judgeTask) add(n *note.Note, entry prompt.QuotableEntry) {
	t.pack = append(t.pack, n)
	t.entries = append(t.entries, entry)
}

func (t *judgeTask) addWhole(n *note.Note) error {
	entry, err := prompt.QuotableEntryOf(n)
	t.add(n, entry)
	return err
}

func (t *judgeTask) packIDs() []string {
	ids := make([]string, len(t.pack))
	for i, n := range t.pack {
		ids[i] = n.ID
	}
	return ids
}

// taskOf builds the evidence pack of one finding.
func (m *material) taskOf(ctx context.Context, rc *thinker.Run, finding rankedCandidate) (*judgeTask, error) {
	t := &judgeTask{rankedCandidate: finding}
	relations, err := rc.Board.Outgoing(ctx, finding.candidate.ID, board.RelationQuery{Type: note.Evidence})
	if err != nil {
		return nil, err
	}
	if err := t.addWhole(finding.candidate.Note); err != nil {
		return nil, err
	}
	if err := m.addSpans(t, relations); err != nil {
		return nil, err
	}
	if err := m.addGraphs(ctx, rc, t, relations); err != nil {
		return nil, err
	}
	if triage := m.triage[finding.candidate.ID]; triage != nil {
		if err := t.addWhole(triage); err != nil {
			return nil, err
		}
	}
	modules := slices.Concat(finding.candidate.Payload.Modules, modelrun.Modules(finding.candidate.Note))
	added := 0
	for _, verdict := range m.drift {
		if added == maxDriftVerdicts {
			break
		}
		if !slices.ContainsFunc(verdict.modules, func(module string) bool { return slices.Contains(modules, module) }) {
			continue
		}
		if err := t.addWhole(verdict.Note); err != nil {
			return nil, err
		}
		added++
	}
	t.key, err = modelrun.InputKeyOf(rc, t.entries, t.packIDs()...)
	return t, err
}

// addSpans adds the code the candidate points to, in the order of its locations.
func (m *material) addSpans(t *judgeTask, relations []note.Relation) error {
	type place struct {
		path  string
		start int
	}
	order := make(map[place]int)
	for i, location := range t.candidate.Payload.Locations {
		order[place{location.Path, location.Start}] = i
	}
	seen := make(map[string]bool)
	for _, r := range relations {
		n := m.spans[r.Dst]
		if n == nil || seen[r.Dst] {
			continue
		}
		seen[r.Dst] = true
		span, err := thinker.As[kind.CodeSpan](n)
		if err != nil {
			return err
		}
		t.spans = append(t.spans, span)
	}
	position := func(span thinker.Note[kind.CodeSpan]) int {
		if at, found := order[place{span.Payload.Path, span.Payload.Start}]; found {
			return at
		}
		return len(t.candidate.Payload.Locations) // behind all others
	}
	slices.SortFunc(t.spans, func(a, b thinker.Note[kind.CodeSpan]) int {
		return cmp.Or(cmp.Compare(position(a), position(b)), strings.Compare(a.ID, b.ID))
	})
	t.spans = t.spans[:min(maxSpans, len(t.spans))]
	for _, span := range t.spans {
		entry, err := prompt.SpanEntry(span)
		if err != nil {
			return err
		}
		t.add(span.Note, entry)
	}
	return nil
}

// addGraphs adds the dependency graph. Its note stores the two ends of an edge apart, and its payload is too large to
// send. So its selectors go in as pointers: the model can find the edges, but a selector is no text of the note.
func (m *material) addGraphs(ctx context.Context, rc *thinker.Run, t *judgeTask, relations []note.Relation) error {
	var ids []string
	for _, r := range relations {
		if m.spans[r.Dst] == nil {
			ids = append(ids, r.Dst)
		}
	}
	notes, err := rc.Board.GetMany(ctx, ids)
	if err != nil {
		return err
	}
	for _, graph := range notes {
		if graph.Kind != "code.dependency_graph" {
			continue
		}
		selectors := slices.Clone(t.candidate.Payload.GraphSelectors)
		for _, r := range relations {
			if r.Dst == graph.ID && r.Selector != "" {
				selectors = append(selectors, r.Selector)
			}
		}
		slices.Sort(selectors)
		t.add(graph, prompt.PointerEntry(graph, slices.Compact(selectors)))
	}
	return nil
}

// verdicts and confidences are the values an answer may have.
func verdicts() []string {
	return []string{kind.JudgmentConfirmed, kind.JudgmentDisputed, kind.JudgmentNeedsContext}
}

func confidences() []string {
	return []string{"high", "medium", "low"}
}

// schema is the form of the answer. "finding" can only be the candidate of the call, and an evidence only the id of a
// note of its pack.
func (t *judgeTask) schema() *jsonschema.Schema {
	text := jsonschema.Scalar("string")
	evidence := jsonschema.Array(jsonschema.Object(
		jsonschema.Prop("note", prompt.IDEnum(t.pack)), jsonschema.Prop("quote", jsonschema.Nullable(text)),
	))
	evidence.MinItems = new(1)
	return jsonschema.Object(
		jsonschema.Prop("finding", prompt.IDEnum([]*note.Note{t.candidate.Note})),
		jsonschema.Prop("verdict", jsonschema.Enum(verdicts()...)),
		jsonschema.Prop("claim", text), jsonschema.Prop("impact", text), jsonschema.Prop("action", text),
		jsonschema.Prop("confidence", jsonschema.Enum(confidences()...)),
		jsonschema.Prop("evidence", evidence),
	)
}

func (t *judgeTask) ask(ctx context.Context, models *thinker.Models) (modelrun.Checked[judgeAnswer], error) {
	user, err := prompt.JSON(struct {
		Finding string                 `json:"finding"`
		Pack    []prompt.QuotableEntry `json:"pack"`
	}{t.candidate.ID, t.entries})
	if err != nil {
		return modelrun.Checked[judgeAnswer]{}, err
	}
	schema := t.schema()
	return modelrun.AskChecked(ctx, func(ctx context.Context, extra string) (llm.Result, error) {
		return models.Claude(ctx, llm.ClaudeRequest{
			System: judgeSystem, User: user + extra, Schema: schema, MaxTokens: 4000, Effort: "low", Fake: t.fake,
		})
	}, t.problem, judgeAdvice)
}

// evidenceOf returns the evidence of an answer as the note stores it: an empty quote is none.
func evidenceOf(answer judgeAnswer) []kind.EvidenceRef {
	cited := slices.Clone(answer.Evidence)
	for i, ref := range cited {
		if ref.Quote != nil && *ref.Quote == "" {
			cited[i].Quote = nil
		}
	}
	return cited
}

// problem says why an answer cannot become a judgment of the candidate, or "". The last step are the checks of the write
// gate.
func (t *judgeTask) problem(answer judgeAnswer) string {
	if answer.Finding != t.candidate.ID {
		return fmt.Sprintf("the answer is about finding %s, the request was about finding %s", textutil.Quote(answer.Finding),
			textutil.Quote(t.candidate.ID))
	}
	if !slices.Contains(verdicts(), answer.Verdict) || !slices.Contains(confidences(), answer.Confidence) {
		return "the answer has an unknown verdict or confidence"
	}
	if len(answer.Evidence) == 0 {
		return "the answer cites no evidence"
	}
	return modelrun.GateProblem(t.pack, []string{answer.Claim, answer.Impact, answer.Action}, evidenceOf(answer))
}

func (t *judgeTask) fake() any {
	evidence := kind.EvidenceRef{Note: t.candidate.ID}
	if len(t.spans) > 0 {
		evidence.Note = t.spans[0].ID
		for _, line := range textutil.Lines(t.spans[0].Payload.Text) {
			if line = textutil.TrimSpace(line); line != "" {
				evidence.Quote = &line
				break
			}
		}
	}
	return judgeAnswer{
		Finding: t.candidate.ID, Verdict: kind.JudgmentConfirmed, Claim: strings.TrimRight(t.candidate.Payload.Title, ".") + ".",
		Impact:     "A change at this place can have effects in the other places the finding names.",
		Action:     "Read the cited code and decide whether this structure is wanted.",
		Confidence: "medium", Evidence: []kind.EvidenceRef{evidence},
	}
}
