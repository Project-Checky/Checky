package quicktext

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// ChatPurpose names the model of the chat in the configuration and in the usage log.
const ChatPurpose = "chat.quick"

// What Chat takes, in characters. A longer question is refused, a longer page or history is cut.
const (
	MaxQuestion    = 500  // that of the question field of the dashboard
	MaxPageText    = 4000 // as for the full answer
	MaxChatHistory = 2000 // the end counts
)

const (
	maxReply        = 700 // characters; the prompt asks for 1 to 4 short sentences, this only stops a runaway
	maxReplyTokens  = 1000
	fakeQuestionCut = 60
)

// Question is a question in the chat, with what the user sees.
type Question struct {
	Repo    string // as the dashboard knows it. It needs no repo file
	Text    string
	Page    string // the page as text
	History string // the last turns of the chat
	Persona string // the role of the user, empty for none
}

// Reply is a quick answer. Reply is nil exactly when Error is set.
type Reply struct {
	Reply *string `json:"reply"`
	Spent
	Error string `json:"error,omitzero"`
}

func replySchema() *jsonschema.Schema {
	reply := jsonschema.Scalar("string")
	reply.MinLength = new(1)
	return jsonschema.Object(jsonschema.Prop("reply", reply))
}

var controls = regexp.MustCompile(`[\x00-\x09\x0b-\x1f\x7f]+`) // every control character but the line feed

func withoutControls(text string) string {
	return textutil.TrimSpace(controls.ReplaceAllLiteralString(text, " "))
}

// cutStart returns the first limit characters of a text from the page.
func cutStart(text string, limit int) string {
	return textutil.TrimSpace(textutil.Truncate(withoutControls(text), limit))
}

// cutEnd returns the last limit characters.
func cutEnd(text string, limit int) string {
	runes := []rune(withoutControls(text))
	return textutil.TrimSpace(string(runes[max(0, len(runes)-limit):]))
}

func (q Question) check() (Question, error) {
	q.Text = textutil.Collapse(q.Text)
	if q.Text == "" {
		return q, &InputError{"question", "the question is empty"}
	}
	if err := tooLong("question", q.Text, MaxQuestion); err != nil {
		return q, err
	}
	q.Page = cutStart(q.Page, MaxPageText)
	q.History = cutEnd(q.History, MaxChatHistory)
	return q, nil
}

func chatMessage(repo string, q Question, facts []string, reader *persona) string {
	orElse := func(text, fallback string) string {
		if text == "" {
			return fallback
		}
		return text
	}
	parts := []string{"Repository: " + repo}
	if reader != nil {
		parts = append(parts, textutil.TrimRightSpace("The user usually wants to know: "+reader.Question))
	}
	parts = append(parts,
		"Facts of the last analysis:\n"+orElse(strings.Join(facts, "\n"), "(none available)"),
		"The page the user sees:\n"+orElse(q.Page, "(no page text)"))
	if q.History != "" {
		parts = append(parts, "The chat so far:\n"+q.History)
	}
	return strings.Join(append(parts, "Question: "+q.Text), "\n\n")
}

// Chat answers from what the user sees on the page and from a few facts of the export the dashboard reads anyway. The
// dashboard asks for it when the full answer fails for a reason that is not the user's: no completed analysis while the
// board is rebuilt, a time limit, a model or budget stop (docs/adr/0310). The error is an *InputError for a question
// the dashboard never sends. A model that gives no answer is no error, see Reply.Error.
func (w *Writer) Chat(ctx context.Context, question Question) (Reply, error) {
	question, err := question.check()
	if err != nil {
		return Reply{}, err
	}
	reader, err := w.persona(question.Persona)
	if err != nil {
		return Reply{}, err
	}
	facts := exportFacts(w.Dirs.Results, question.Repo, question.Persona)
	var answer struct {
		Reply string `json:"reply"`
	}
	spent, failure, err := w.ask(ctx, llm.ClaudeRequest{
		Purpose: ChatPurpose, System: chatRules, User: chatMessage(w.repoName(question.Repo), question, facts, reader),
		Schema: replySchema(), MaxTokens: maxReplyTokens, Effort: "low",
		Fake: func() any { return fakeReply(question.Text, len(facts)) },
	}, &answer)
	if err != nil {
		return Reply{Spent: spent}, err
	}
	out := Reply{Spent: spent, Error: failure}
	if failure != "" {
		return out, nil
	}
	if reply := cleanLine(answer.Reply, maxReply); reply != "" {
		out.Reply = &reply
	} else {
		out.Error = "the model gave an empty reply"
	}
	return out, nil
}

func fakeReply(question string, facts int) any {
	reply := `From this page I can only answer part of "` + textutil.Truncate(question, fakeQuestionCut) + `".`
	if facts > 0 {
		reply += fmt.Sprintf(" I see %d facts of the last analysis.", facts)
	}
	return map[string]string{"reply": reply}
}
