package judgment

import (
	"context"
	"errors"
	"fmt"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

// triageFinding lets the decision model pre-sort the top findings of a snapshot.
//
// For every finding it answers two typed questions in one call: is this a plausible problem, and how severe is it. The
// answer is a note next to the finding. Rank and score stay as rank.score wrote them: a model never changes the set or
// the order of the findings.
//
// An answer is used only when its values are valid: the probability and the confidence are numbers from 0 to 1, and the
// score lies on the five levels of the question. Any other answer is recorded as refused, and no note is written.
//
// Same input (the model is not asked again): the candidate is unchanged, and the thinker has the same version and the
// same models. The model reads the candidate only, so the note is derived from the candidate, and a finding that moves
// to another rank keeps its answer (docs/adr/0223).
type triageFinding struct{}

func (triageFinding) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "triage.finding", Version: "1.2.1", Type: thinker.DecisionModel, Level: 2, Stage: 2,
		Frame:       note.SnapshotFrame,
		Consumes:    thinker.Needs("finding.ranked"),
		Produces:    []string{"finding.triage"},
		TokenBudget: 200_000,
		ModelUse: "Answers two typed questions per top finding: is it a plausible problem, and how severe. That takes " +
			"judgment, and the answer never moves the rank.",
	}
}

func (triageFinding) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	return struct {
		TopN      int      `json:"top_n"`
		Snapshots []string `json:"snapshots"`
	}{rc.Repo.Limits.TriageTopN, rc.Repo.Limits.ModelSnapshots}, nil
}

const (
	plausibleQuestion = "plausible"
	severityQuestion  = "severity"
)

func triageQuestions() []llm.Question {
	return []llm.Question{
		{
			Name: plausibleQuestion, Type: llm.Noul, Instructions: "Is this finding a real, plausible problem in production code?",
			True:  "The measures describe a real structural or change risk in production code.",
			False: "The finding is an artefact of tests, of generated code or of a measuring error.",
		},
		{
			Name: severityQuestion, Type: llm.Score, Instructions: "How severe is this finding for the people who change this code?",
			Levels: []string{ // position 0 is severity 1, position 4 is severity 5
				"Cosmetic. No effect on changes.",
				"Minor. Slows down work in one file.",
				"Moderate. Makes changes in one module harder or riskier.",
				"Major. Changes in one module regularly force changes in other modules.",
				"Critical. Blocks safe changes across several modules.",
			},
		},
	}
}

func triageRequest(candidate kind.FindingCandidate) (llm.JevRequest, error) {
	state, err := prompt.State(struct {
		Title     string          `json:"title"`
		Detector  string          `json:"detector"`
		Category  string          `json:"category"`
		Measures  kind.Object     `json:"measures"`
		Modules   []string        `json:"modules"`
		Files     []string        `json:"files"`
		Locations []kind.Location `json:"locations"`
	}{
		candidate.Title, candidate.Detector, candidate.Category, candidate.Measures, candidate.Modules, candidate.Files,
		candidate.Locations[:min(3, len(candidate.Locations))],
	})
	return llm.JevRequest{
		State: state, Questions: triageQuestions(), Fake: func() any { return fakeTriage(candidate.Detector) },
	}, err
}

// fakeTriage reads the candidate only, like the key of an answer: a board that kept an answer and a fresh board then
// show the same level, whatever the ranking is configured to.
func fakeTriage(detector string) any {
	level := 2.0
	switch detector {
	case kind.DetectorRuleViolation, kind.DetectorModuleCycle:
		level = 4
	case kind.DetectorHotspot:
		level = 3
	}
	return map[string]any{
		plausibleQuestion: llm.NoulAnswer{Noul: 0.9},
		severityQuestion:  llm.ScoreAnswer{Score: level, Confidence: 0.8},
	}
}

// triageTask is a finding without an answer.
type triageTask struct {
	rankedCandidate

	key     string // its input key
	request llm.JevRequest
}

func (triageFinding) Run(ctx context.Context, rc *thinker.Run) error {
	if !modelrun.InModelSnapshots(rc) {
		return nil
	}
	top, err := topCandidates(ctx, rc, rc.Repo.Limits.TriageTopN)
	if err != nil {
		return err
	}
	// keep first, then ask: a stop at one finding must not hide the answers of the findings after it
	var missing []triageTask
	var requests []llm.JevRequest
	for _, finding := range top {
		key, err := modelrun.InputKey(rc, finding.candidate.ID) // the request holds the candidate and nothing of the ranked note
		if err != nil {
			return err
		}
		found, err := keepEarlier(ctx, rc, finding.candidate.ID, key)
		if err != nil {
			return err
		}
		if found {
			continue
		}
		request, err := triageRequest(finding.candidate.Payload)
		if err != nil {
			return err
		}
		missing = append(missing, triageTask{finding, key, request})
		requests = append(requests, request)
	}
	if err := rc.Models.JevAhead(ctx, requests); err != nil {
		return err
	}
	asked, refused := 0, 0
	for _, task := range missing {
		result, err := rc.Models.Jev(ctx, task.request)
		if errors.Is(err, llm.ErrRefused) { // one unusable answer must not cost the others
			task.refuse(rc, err.Error())
			refused++
			continue
		}
		if err != nil {
			return err
		}
		asked++
		written, err := task.write(rc, result)
		if err != nil {
			return err
		}
		if !written {
			refused++
		}
	}
	rc.Logf("%d findings assessed, %d kept from an earlier run, %d answers refused", asked, len(top)-len(missing), refused)
	return nil
}

func (t triageTask) refuse(rc *thinker.Run, reason string) {
	rc.Reject(note.Rejection{What: "answer", Reason: reason, Kind: "finding.triage", Summary: t.ranked.Summary})
}

func (t triageTask) write(rc *thinker.Run, result llm.Result) (written bool, err error) {
	// a probability above 1 or a level the scale does not have must not reach a note
	if err := llm.CheckAnswers(t.request.Questions, result.Data); err != nil {
		t.refuse(rc, "the answer has a value that cannot be used: "+err.Error())
		return false, nil
	}
	var answers map[string]llm.Answer
	if err := result.Decode(&answers); err != nil {
		return false, err
	}
	plausible, severity := answers[plausibleQuestion].Noul, answers[severityQuestion]
	// the model counts levels from 0, the note states severity from 1 to 5
	score := textutil.Round(severity.Score+1, 2)
	n, err := rc.Emit(rc.Draft("finding.triage",
		`Triage of "`+t.ranked.Payload.Title+`"`+fmt.Sprintf(": plausible %s, severity %s of %d.", textutil.Fixed(plausible, 2),
			textutil.Short6(score), len(t.request.Questions[1].Levels)),
		kind.FindingTriage{
			Finding: t.candidate.ID, Plausible: plausible, SeverityScore: &score, SeverityConfidence: &severity.Confidence,
			Model: result.Model, InputKey: t.key,
		}, t.candidate.Subjects...), thinker.From(t.candidate.ID))
	return n != nil, err
}
