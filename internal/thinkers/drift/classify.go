package drift

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

// classifyDrift says how a difference between two snapshots relates to what the team wanted.
//
// Drift is not bad by itself. For the largest drift items the thinker collects the changes that were merged between the two
// snapshots in the same modules, and the decisions that name these modules and state a decision, see context.go. The
// verdict is one of: intended, incidental, against_goal, goal_unknown.
//
// The part without a model comes first. An item without any change or decision has nothing to ask about: its verdict is
// goal_unknown and no model is called. These verdicts are also written with the models switched off. The items with
// context are then left out, and the run record says so with one refused item. Like every run that left something out, it
// is recorded as partial (docs/adr/0151): its verdicts are current, and a run with models has another model identity and
// classifies the rest.
//
// For an item with context the decision model answers yes/no questions in one call, and the thinker draws the verdict from
// the probabilities (docs/adr/0154), see questions.go and verdictOf.
//
// A decision with origin "derived" is a draft. When every contradicted entry is such a draft, the verdict carries
// against_derived_adr and its summary says so, so a view can show it as a weaker signal.
//
// Same input (the model is not asked again): the drift item and the changes and decisions read as context are unchanged,
// and the thinker has the same version and the same models.
//
// The verdict cites its basis by note id. The write gate checks these ids against the pack: the drift item and the
// context.
type classifyDrift struct{}

func (classifyDrift) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "classify.drift", Version: "2.5.0", Type: thinker.DecisionModel, Level: 3, Stage: 3,
		Frame:       note.PairFrame,
		Consumes:    slices.Concat(thinker.Needs("drift.item"), thinker.Optional("change", "adr", "metric.value")),
		Produces:    []string{"drift.verdict"},
		TokenBudget: 600_000,
		ModelUse: "Answers yes or no per large difference between two snapshots: did a merged change intend it, or go against a " +
			"stated goal? That depends on what the texts mean, so a rule cannot decide it.",
	}
}

func (classifyDrift) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	items, err := topItems(ctx, rc)
	if err != nil {
		return nil, err
	}
	series, err := metricSeries(ctx, rc, items)
	return map[string]any{"top_n": rc.Repo.Limits.ClassifyTopN, "series": series}, err
}

// topItems returns the largest drift items. An unresolved path is a gap of the measurement and no drift.
func topItems(ctx context.Context, rc *thinker.Run) ([]thinker.Note[kind.DriftItem], error) {
	items, err := rc.Inputs[kind.DriftItem](ctx, "drift.item")
	if err != nil {
		return nil, err
	}
	items = slices.DeleteFunc(items, func(n thinker.Note[kind.DriftItem]) bool { return n.Payload.Type == kind.DriftAPIPathUnresolved })
	slices.SortFunc(items, largestFirst)
	return items[:min(rc.Repo.Limits.ClassifyTopN, len(items))], nil
}

func (classifyDrift) Run(ctx context.Context, rc *thinker.Run) error {
	w := classifier{rc: rc}
	missing, err := w.withoutModel(ctx)
	if err != nil {
		return err
	}
	if len(missing) > 0 && rc.Models.Mode() == llm.ModeOff {
		left := fmt.Sprintf("%d drift items with changes or decisions were not classified", len(missing))
		rc.Reject(note.Rejection{What: "model", Reason: "models are switched off: " + left, Kind: "drift.verdict"})
		rc.Logf("%d verdicts without context written, models are switched off: %s", w.unknown, left)
		return nil
	}
	if err := w.ask(ctx, missing); err != nil {
		return err
	}
	rc.Logf("%d drift items classified, %d kept from an earlier run, %d without context", w.asked, w.kept, w.unknown)
	return nil
}

// classifier writes the verdicts of one pair and counts how it came to them.
type classifier struct {
	rc                   *thinker.Run
	asked, kept, unknown int
}

// itemContext is a drift item with what was wanted in its modules.
type itemContext struct {
	item      thinker.Note[kind.DriftItem]
	changes   []thinker.Note[kind.Change]
	decisions []thinker.Note[kind.ADR]
	series    []seriesPoint // of a metric, nil for another item
	key       string        // input key
}

func (c itemContext) ids() []string {
	return slices.Concat(thinker.IDs(c.changes), thinker.IDs(c.decisions))
}

// withoutModel writes the verdicts that need no model and keeps those of an earlier run. It returns the items to ask
// about. These verdicts do not depend on the models in use, and a round without models has them too.
func (w *classifier) withoutModel(ctx context.Context) ([]itemContext, error) {
	items, err := topItems(ctx, w.rc)
	if err != nil {
		return nil, err
	}
	series, err := metricSeries(ctx, w.rc, items)
	if err != nil {
		return nil, err
	}
	wanted, err := readIntentions(ctx, w.rc)
	if err != nil {
		return nil, err
	}
	var missing []itemContext
	for _, item := range items {
		c := itemContext{item: item, series: series[item.ID], changes: wanted.changesFor(item.Payload)}
		if c.decisions, err = wanted.decisionsFor(item.Payload); err != nil {
			return nil, err
		}
		if len(c.changes)+len(c.decisions) == 0 {
			w.unknown++
			key, err := modelrun.InputKeyWithoutModel(w.rc, item.ID)
			if err != nil {
				return nil, err
			}
			if err := w.emit(c, verdict{name: kind.DriftGoalUnknown}, kind.DriftVerdict{InputKey: key}); err != nil {
				return nil, err
			}
			continue
		}
		if c.key, err = inputKey(w.rc, c); err != nil {
			return nil, err
		}
		earlier, err := modelrun.Earlier(ctx, w.rc, item.ID, c.key)
		if err != nil {
			return nil, err
		}
		if len(earlier) == 0 {
			missing = append(missing, c)
			continue
		}
		if err := w.rc.Keep(earlier[0]); err != nil {
			return nil, err
		}
		w.kept++
	}
	return missing, nil
}

func inputKey(rc *thinker.Run, c itemContext) (string, error) {
	ids := append([]string{c.item.ID}, c.ids()...)
	if c.series == nil {
		return modelrun.InputKey(rc, ids...)
	}
	return modelrun.InputKeyOf(rc, c.series, ids...)
}

func (w *classifier) ask(ctx context.Context, missing []itemContext) error {
	requests := make([]llm.JevRequest, len(missing))
	for i, c := range missing {
		var err error
		if requests[i], err = requestFor(c, w.rc.Frame); err != nil {
			return err
		}
	}
	if err := w.rc.Models.JevAhead(ctx, requests); err != nil {
		return err
	}
	for i, c := range missing {
		title := c.item.Payload.Title
		result, err := w.rc.Models.Jev(ctx, requests[i])
		if errors.Is(err, llm.ErrRefused) { // one unusable answer must not cost the others
			w.rc.Reject(note.Rejection{What: "answer", Reason: err.Error(), Kind: "drift.verdict", Summary: title})
			continue
		}
		if err != nil {
			return err
		}
		w.asked++
		probabilities, lacking := probabilitiesOf(result, requests[i].Questions)
		if lacking != "" {
			w.rc.Reject(note.Rejection{
				What: "note", Reason: "the answer has no probability for " + lacking, Kind: "drift.verdict", Summary: title,
			})
			continue
		}
		v := verdictOf(probabilities, c.changes, c.decisions)
		for name, probability := range probabilities {
			probabilities[name] = textutil.Round(probability, 4)
		}
		payload := kind.DriftVerdict{
			Confidence: new(textutil.Round(v.confidence, 4)), Model: result.Model, InputKey: c.key, Probabilities: probabilities,
		}
		if err := w.emit(c, v, payload); err != nil {
			return err
		}
	}
	return nil
}

// probabilitiesOf returns the answers by question. lacking is the first question by name without one, "" for none.
func probabilitiesOf(result llm.Result, questions []llm.Question) (probabilities map[string]float64, lacking string) {
	probabilities = make(map[string]float64, len(questions))
	for _, question := range questions {
		answer := modelrun.AnswerOf(result, question.Name).Noul
		switch {
		case answer != nil:
			probabilities[question.Name] = *answer
		case lacking == "" || question.Name < lacking:
			lacking = question.Name
		}
	}
	return probabilities, lacking
}

// emit writes a verdict. payload holds what the verdict itself does not say: the model and its answers.
func (w *classifier) emit(c itemContext, v verdict, payload kind.DriftVerdict) error {
	payload.DriftItem, payload.Verdict, payload.Basis, payload.AgainstDerivedADR = c.item.ID, v.name, v.basis, v.onlyDrafts
	draft := w.rc.Draft("drift.verdict", "Drift \""+c.item.Payload.Title+"\" is "+v.words()+".", payload, c.item.Subjects...)
	draft.Confidence = payload.Confidence
	pack := append([]string{c.item.ID}, c.ids()...) // the gate checks that the basis is in the pack
	_, err := w.rc.Emit(draft, thinker.From(pack...), thinker.WithPack(pack...))
	return err
}

const (
	intendedFrom = 0.5 // probability from which a change counts as having wanted the difference
	againstFrom  = 0.7 // probability from which a stated goal or a decision counts as contradicted
)

// verdict is what the answers say about one item.
type verdict struct {
	name       string
	confidence float64
	basis      []string // ids of the notes it rests on
	onlyDrafts bool     // it goes only against decisions that are drafts
}

func (v verdict) words() string {
	switch {
	case v.onlyDrafts:
		return "against a derived decision, not confirmed"
	case v.name == kind.DriftAgainstGoal:
		return "against a stated goal"
	case v.name == kind.DriftGoalUnknown:
		return "of unknown intent"
	default:
		return v.name
	}
}

// verdictOf draws the verdict from the probabilities.
//
// against_goal needs a stated goal of a change or a decision that the difference contradicts, clearly and with a higher
// probability than that a change wanted it. Its basis then names exactly the contradicted notes. Else intended, when a
// change says so. Else incidental: changes touched the modules and none speaks about the difference. With decisions only
// and none contradicted: goal_unknown.
func verdictOf(probabilities map[string]float64, changes []thinker.Note[kind.Change], decisions []thinker.Note[kind.ADR]) verdict {
	wanted := probabilities[askedIntended]
	against := verdict{name: kind.DriftAgainstGoal, onlyDrafts: true}
	contradicts := func(question, id string, draft bool) {
		if p := probabilities[question]; p >= againstFrom && p > wanted {
			against.basis = append(against.basis, id)
			against.confidence = max(against.confidence, p)
			against.onlyDrafts = against.onlyDrafts && draft
		}
	}
	for i, change := range changes {
		contradicts(askedAgainstChange(i), change.ID, false)
	}
	for i, decision := range decisions {
		contradicts(askedAgainstDecision(i), decision.ID, decision.Payload.Origin == "derived")
	}
	if len(against.basis) > 0 {
		return against
	}
	v := verdict{name: kind.DriftGoalUnknown, basis: slices.Concat(thinker.IDs(changes), thinker.IDs(decisions))}
	if wanted >= intendedFrom {
		v.name, v.confidence = kind.DriftIntended, wanted
		return v
	}
	if len(changes) > 0 {
		v.name = kind.DriftIncidental
	}
	highest := 0.0
	for _, p := range probabilities {
		highest = max(highest, p)
	}
	v.confidence = 1 - highest
	return v
}

// day returns the day of a time.
func day(at string) string { return textutil.Truncate(at, 10) }

// mergedAt returns the time of a change.
func mergedAt(n thinker.Note[kind.Change]) string { return cmp.Or(n.Payload.MergedAt, n.ValidFrom) }
