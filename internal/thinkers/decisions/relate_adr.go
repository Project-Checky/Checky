package decisions

import (
	"context"
	"errors"
	"slices"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

// relateADR proposes how architecture decisions relate to each other.
//
// For each pair (see decisionPairs) the decision model picks one of: supersedes (the newer replaces the older),
// patches (the newer changes a part of the older), relates_to, unrelated. When one of the two is a draft there is one
// more choice, same_decision: the draft restates the other decision, a record the team wrote or a draft that another
// occasion gave. It is written as relates_to with the selector "same decision", and a view folds the newer draft into
// the older decision (docs/adr/0235 and 0269). The thinker writes relations only, from the newer decision to the older
// one, with the confidence of the model. It writes no notes.
//
// Already answered (the model is not asked again): an earlier run with the same models stated one of the three
// relations for the pair. The thinker states that relation again, with the same type and confidence. The two notes
// belong to other thinkers, so a relation stays current only while the current run states it. Note ids are content
// hashes, so a changed decision is a new note and is asked again. A relation has no payload, so the board says which
// models stood behind it: every run records the model identity it worked with (docs/adr/0153). After a switch to
// another model or mode for this thinker every pair is asked again. A pair that was answered "unrelated" leaves no
// trace and is asked again when the thinker reruns.
type relateADR struct{}

func (relateADR) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "relate.adr", Version: "1.4.0", Type: thinker.DecisionModel, Level: 3, Stage: 3,
		Frame:       note.RepoFrame,
		Consumes:    thinker.Needs("adr"),
		TokenBudget: 1_000_000, // a pair is about 800 tokens
		ModelUse: "Says whether a newer decision supersedes, patches or only relates to an older one. A rule pairs " +
			"them, but only their texts say which.",
	}
}

func (relateADR) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	return map[string]int{"max_pairs": rc.Repo.Limits.RelateMaxPairs}, nil
}

const (
	relationQuestion = "relation"
	unrelated        = "unrelated"
	sameDecision     = "same_decision"
	sameSelector     = "same decision" // of the relation a same_decision is written as
)

// questions asks how the newer decision of a pair relates to the older one. Only a draft can restate another
// decision.
func (p decisionPair) questions() []llm.Question {
	options := []llm.Option{
		{Name: string(note.Supersedes), Description: "The newer decision replaces the older one as a whole."},
		{Name: string(note.Patches), Description: "The newer decision changes or refines a part of the older one. The rest of " +
			"the older one still holds."},
		{Name: string(note.RelatesTo), Description: "Both are about the same part of the system, and neither changes the other."},
		{Name: unrelated, Description: "The decisions have nothing to do with each other."},
	}
	if p.older.Payload.Origin == kind.OriginDerived || p.newer.Payload.Origin == kind.OriginDerived {
		options = append(options, llm.Option{Name: sameDecision, Description: "Both state the same decision: the same choice " +
			"about the same part of the system. One of them is a draft derived from the history, the other is a record the " +
			"team wrote or a second draft."})
	}
	return []llm.Question{{
		Name: relationQuestion, Type: llm.Choice, Options: options,
		Instructions: "How does the newer architecture decision relate to the older one?", CriteriaFirst: true,
	}}
}

// decisionView is a decision as the decision model reads it.
type decisionView struct {
	ADR      string   `json:"adr"`
	Title    string   `json:"title"`
	Date     *string  `json:"date"`
	Origin   string   `json:"origin"`
	Modules  []string `json:"modules"`
	Context  string   `json:"context"`
	Decision string   `json:"decision"`
}

func viewOf(n thinker.Note[kind.ADR]) decisionView {
	p := n.Payload
	return decisionView{
		ADR: p.ADRID, Title: p.Title, Date: p.Date, Origin: p.Origin, Modules: modelrun.Modules(n.Note),
		Context: p.Context, Decision: p.Decision,
	}
}

func (p decisionPair) request() (llm.JevRequest, error) {
	state, err := prompt.State(map[string]decisionView{"older": viewOf(p.older), "newer": viewOf(p.newer)})
	return llm.JevRequest{State: state, Questions: p.questions(), Fake: p.fakeRelation}, err
}

func (p decisionPair) fakeRelation() any {
	choice := unrelated
	newer := modelrun.Modules(p.newer.Note)
	if slices.ContainsFunc(modelrun.Modules(p.older.Note), func(module string) bool { return slices.Contains(newer, module) }) {
		choice = string(note.RelatesTo)
	}
	return map[string]llm.ChoiceAnswer{relationQuestion: {Choice: choice, Confidence: 0.6}}
}

func (relateADR) Run(ctx context.Context, rc *thinker.Run) error {
	decisions, err := rc.Inputs[kind.ADR](ctx, "adr")
	if err != nil || len(decisions) < 2 {
		return err
	}
	// first the pairs with an answer, which cost nothing: they stay when the token budget ends later
	pairs := decisionPairs(decisions, rc.Repo.Limits.RelateMaxPairs)
	open, err := stateAnswered(ctx, rc, pairs)
	if err != nil {
		return err
	}
	requests := make([]llm.JevRequest, len(open))
	for i, pair := range open {
		if requests[i], err = pair.request(); err != nil {
			return err
		}
	}
	if err := rc.Models.JevAhead(ctx, requests); err != nil {
		return err
	}
	asked, written := 0, 0
	for i, pair := range open {
		result, err := rc.Models.Jev(ctx, requests[i])
		if errors.Is(err, llm.ErrRefused) { // one unusable answer must not cost the others
			pair.reject(rc, "answer", err.Error())
			continue
		}
		if err != nil {
			return err
		}
		asked++
		if pair.relate(rc, requests[i].Questions[0], modelrun.AnswerOf(result, relationQuestion)) {
			written++
		}
	}
	rc.Logf("%d pairs asked, %d relations proposed, %d relations stated again", asked, written, len(pairs)-len(open))
	return nil
}

// stateAnswered states the relations again that the same models gave for a pair, and returns the pairs without one.
func stateAnswered(ctx context.Context, rc *thinker.Run, pairs []decisionPair) (open []decisionPair, err error) {
	stated := make(map[string][]note.Relation) // newer decision -> its relations
	for _, pair := range pairs {
		relations, read := stated[pair.newer.ID]
		if !read {
			// also relations of replaced runs: the answer of the same models for two unchanged notes still holds
			relations, err = rc.Board.Outgoing(ctx, pair.newer.ID, board.RelationQuery{History: true, Models: rc.Models.Identity()})
			if err != nil {
				return nil, err
			}
			stated[pair.newer.ID] = relations
		}
		answered := false
		for _, relation := range relations {
			if relation.Dst == pair.older.ID && isRelation(string(relation.Type)) {
				rc.Relate(relation)
				answered = true
			}
		}
		if !answered {
			open = append(open, pair)
		}
	}
	return open, nil
}

// isRelation reports whether a choice is written as the relation of the same name.
func isRelation(choice string) bool {
	switch note.RelationType(choice) {
	case note.Supersedes, note.Patches, note.RelatesTo:
		return true
	}
	return false
}

func (p decisionPair) reject(rc *thinker.Run, what, reason string) {
	rc.Reject(note.Rejection{What: what, Reason: reason, Kind: string(note.RelatesTo), Summary: p.newer.ID + " -> " + p.older.ID})
}

// relate writes the answer to the question of a pair and reports whether it was a relation.
func (p decisionPair) relate(rc *thinker.Run, question llm.Question, answer modelrun.Answer) bool {
	if answer.Choice == nil {
		p.reject(rc, "relation", "the answer None is not one of the options")
		return false
	}
	choice := *answer.Choice
	if !slices.ContainsFunc(question.Options, func(option llm.Option) bool { return option.Name == choice }) {
		p.reject(rc, "relation", "the answer "+textutil.Quote(choice)+" is not one of the options")
		return false
	}
	relation := note.Relation{Src: p.newer.ID, Dst: p.older.ID, Type: note.RelationType(choice), Confidence: answer.Confidence}
	switch choice {
	case unrelated:
		return false
	case sameDecision:
		relation.Type, relation.Selector = note.RelatesTo, sameSelector
	}
	rc.Relate(relation)
	return true
}
