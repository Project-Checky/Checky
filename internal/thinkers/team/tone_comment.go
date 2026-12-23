package team

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

// toneComment asks the decision model for the tone of each sampled pull request comment.
//
// Two questions per comment: is the tone warm, neutral, tense or unclear, and does the comment thank or praise a person
// or their work. Plain criticism of code is neutral: a review is there to find problems. The model sees the cleaned
// text (no code, no quote, no link, every login as "@someone") and the sort of comment, nothing else: no login and no
// pull request number go out (docs/adr/0314).
//
// Reactions are not part of the comment note, so a new reaction asks nothing. Within one run the same text is asked
// once: "LGTM" is one call for every LGTM.
type toneComment struct{}

func (toneComment) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "tone.comment", Version: "1.0.0", Type: thinker.DecisionModel, Level: 2, Stage: 5,
		Frame:    note.RepoFrame,
		Consumes: thinker.Needs("github.comment"),
		Produces: []string{"comment.tone"},
		// One small request per sampled comment: 400 a quarter, about 300 tokens each. The spending limit of the provider
		// is the real guard, this one only stops a run that went wrong.
		TokenBudget: 5_000_000,
		ModelUse: "Reads the tone of one sampled pull request comment and whether it thanks someone. Review language is too varied " +
			"for a word list: plain criticism of code is not hostility.",
	}
}

// The tones that say something about a comment. The fourth answer of the model is "unclear".
const (
	toneWarm    = "warm"
	toneNeutral = "neutral"
	toneTense   = "tense"
)

func toneQuestions() []llm.Question {
	return []llm.Question{
		{
			Name: "tone", Type: llm.Choice,
			Instructions: "A comment one developer wrote on another developer's pull request. What is its tone towards the people it " +
				"addresses?",
			Options: []llm.Option{
				{Name: toneWarm, Description: "Friendly or appreciative: thanks, praise, encouragement, an offer to help."},
				{Name: toneNeutral, Description: "Matter of fact. Includes plain criticism of the code, a request for a change, a " +
					"question or a short approval such as LGTM."},
				{Name: toneTense, Description: "Dismissive, sarcastic, impatient or aimed at the person rather than the code."},
				{Name: "unclear", Description: "Too short or too dependent on context to tell."},
			},
		},
		{
			Name: "thanks", Type: llm.Noul,
			Instructions: "Does the comment thank or praise a person or their work?",
			True:         "It thanks or praises a person or what they did.",
			False:        "It does neither, or it only thanks a tool or a bot.",
		},
	}
}

type commentNote = thinker.Note[kind.PullComment]

// openComment is a comment without an answer, and the key its answer is found by later.
type openComment struct {
	commentNote

	inputKey string
}

func (toneComment) Run(ctx context.Context, rc *thinker.Run) error {
	comments, err := rc.Inputs[kind.PullComment](ctx, "github.comment")
	if err != nil {
		return err
	}
	slices.SortFunc(comments, func(a, b commentNote) int {
		return cmp.Or(strings.Compare(a.Payload.CommentID, b.Payload.CommentID), strings.Compare(a.ID, b.ID))
	})
	// keep first, then ask: a stop at one comment must not hide the answers of the comments after it
	missing, err := keepAnswered(ctx, rc, comments)
	if err != nil {
		return err
	}
	asker, err := newToneAsker(ctx, rc, missing)
	if err != nil {
		return err
	}
	refused := 0
	for done, comment := range missing {
		rc.Progress(done, len(missing))
		answer, err := asker.ask(ctx, comment.Payload)
		if err != nil {
			return err
		}
		if answer.refused != "" {
			rc.Reject(note.Rejection{
				What: "answer", Reason: answer.refused, Kind: "comment.tone", Summary: "Comment " + comment.Payload.CommentID,
			})
			refused++
			continue
		}
		n, err := emitTone(rc, comment, answer)
		if err != nil {
			return err
		}
		if n == nil {
			refused++
		}
	}
	rc.Logf("%d comments asked, %d answered from the same text, %d kept from an earlier run, %d answers refused", asker.asked,
		len(missing)-asker.asked-refused, len(comments)-len(missing), refused)
	return nil
}

// keepAnswered keeps the answers of earlier runs and returns the comments without one.
func keepAnswered(ctx context.Context, rc *thinker.Run, comments []commentNote) ([]openComment, error) {
	var missing []openComment
	for _, comment := range comments {
		key, err := modelrun.InputKey(rc, comment.ID)
		if err != nil {
			return nil, err
		}
		earlier, err := modelrun.Earlier(ctx, rc, comment.ID, key)
		if err != nil {
			return nil, err
		}
		if len(earlier) == 0 {
			missing = append(missing, openComment{comment, key})
			continue
		}
		if err := rc.Keep(earlier[0]); err != nil {
			return nil, err
		}
	}
	return missing, nil
}

func emitTone(rc *thinker.Run, comment openComment, answer toneAnswer) (*note.Note, error) {
	p := comment.Payload
	draft := rc.Draft("comment.tone",
		fmt.Sprintf("The decision model reads the tone of a comment on pull request #%d as ", p.Number)+`"`+answer.tone.Choice+`".`,
		kind.CommentTone{
			Comment: comment.ID, Number: p.Number, MergedAt: p.MergedAt, Tone: answer.tone.Choice, Confidence: &answer.tone.Confidence,
			Thanks: &answer.thanks.Noul, Model: answer.model, InputKey: comment.inputKey,
		}, comment.Subjects...)
	draft.ValidFrom = comment.ValidFrom
	return rc.Emit(draft, thinker.From(comment.ID))
}

// toneAnswer is what the model said about a text, or the reason its answer was refused.
type toneAnswer struct {
	tone, thanks llm.Answer
	model        string
	refused      string
}

// toneAsker asks each text once. It also remembers a refusal: a refused "LGTM" is not paid again for the next LGTM.
type toneAsker struct {
	rc    *thinker.Run
	known map[sameText]toneAnswer
	asked int
}

// sameText is a comment as far as its answer depends on it.
type sameText struct {
	text, sort string
}

func sameTextOf(p kind.PullComment) sameText {
	return sameText{textutil.Collapse(strings.ToLower(p.Text)), p.Type}
}

// newToneAsker sends one request per text ahead.
func newToneAsker(ctx context.Context, rc *thinker.Run, missing []openComment) (*toneAsker, error) {
	var requests []llm.JevRequest
	seen := make(map[sameText]bool)
	for _, comment := range missing {
		if same := sameTextOf(comment.Payload); !seen[same] {
			seen[same] = true
			request, err := toneRequest(comment.Payload)
			if err != nil {
				return nil, err
			}
			requests = append(requests, request)
		}
	}
	if err := rc.Models.JevAhead(ctx, requests); err != nil {
		return nil, err
	}
	return &toneAsker{rc: rc, known: make(map[sameText]toneAnswer, len(requests))}, nil
}

func toneRequest(p kind.PullComment) (llm.JevRequest, error) {
	state, err := canon.Marshal(struct {
		Text string `json:"text"`
		Type string `json:"type"`
	}{p.Text, p.Type})
	if err != nil {
		return llm.JevRequest{}, fmt.Errorf("comment %s: %w", p.CommentID, err)
	}
	return llm.JevRequest{State: string(state), Questions: toneQuestions(), Fake: func() any { return fakeTone(p.Text) }}, nil
}

func (a *toneAsker) ask(ctx context.Context, p kind.PullComment) (toneAnswer, error) {
	same := sameTextOf(p)
	if answer, known := a.known[same]; known {
		return answer, nil
	}
	answer, err := a.request(ctx, p)
	if err != nil {
		return toneAnswer{}, err
	}
	a.known[same] = answer
	return answer, nil
}

func (a *toneAsker) request(ctx context.Context, p kind.PullComment) (toneAnswer, error) {
	request, err := toneRequest(p)
	if err != nil {
		return toneAnswer{}, err
	}
	result, err := a.rc.Models.Jev(ctx, request)
	if errors.Is(err, llm.ErrRefused) { // one unusable answer must not cost the others
		return toneAnswer{refused: err.Error()}, nil
	}
	if err != nil {
		return toneAnswer{}, err
	}
	a.asked++
	if problem := llm.CheckAnswers(request.Questions, result.Data); problem != nil {
		return toneAnswer{refused: fmt.Sprintf("the answer has a value that cannot be used: %v", problem)}, nil
	}
	var answers map[string]llm.Answer
	if err := result.Decode(&answers); err != nil {
		return toneAnswer{}, err
	}
	return toneAnswer{tone: answers["tone"], thanks: answers["thanks"], model: result.Model}, nil
}

// The fake gateway: words of thanks or praise give "warm", a short list of harsh words "tense", the rest is neutral.
// Package regexp knows word boundaries of ASCII only, so the class says what no word may touch.
var (
	fakeWarm = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:thanks?|thank you|thx|great|nice|awesome|excellent|well done|good job|` +
		`love|kudos|appreciate[\p{L}\p{N}_]*)(?:$|[^\p{L}\p{N}_])`)
	fakeTense = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])(?:stupid|nonsense|terrible|ridiculous|useless|awful|garbage|lazy|` +
		`again\?|seriously\?)`)
)

func fakeTone(text string) map[string]any {
	tone, thanks := toneNeutral, 0.1
	if fakeWarm.MatchString(text) {
		tone, thanks = toneWarm, 0.9
	}
	if fakeTense.MatchString(text) {
		tone = toneTense
	}
	return map[string]any{"tone": llm.ChoiceAnswer{Choice: tone, Confidence: 0.8}, "thanks": llm.NoulAnswer{Noul: thanks}}
}
