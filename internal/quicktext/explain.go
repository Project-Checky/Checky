package quicktext

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// ExplainPurpose names the model of the explanations in the configuration and in the usage log.
const ExplainPurpose = "box.explain"

// What Explain takes, in characters.
const (
	MaxTitle   = 200
	MaxText    = 2000
	MaxContext = 6000 // as the dashboard builds the sources (lib/explainSources.ts)
)

const (
	maxPage         = 60
	maxSaid         = 300
	maxNextQuestion = 80 // characters; the prompt asks for at most 9 words
	minNextQuestion = 8
	maxNext         = 3
)

// Mode says how much Checky says about a box.
type Mode string

// The modes. Every one but Line reads the sources behind the box (docs/adr/0324).
const (
	Line   Mode = "line"   // one short line from the text of the box, on the tour (docs/adr/0305)
	Drop   Mode = "drop"   // three or four sentences, when he was put on the box
	Notice Mode = "notice" // the same, after he said by himself that the box stands out
	Page   Mode = "page"   // the longer text that opens the page of a topic
)

// Modes lists the modes.
func Modes() []Mode { return []Mode{Line, Drop, Notice, Page} }

// Box is a box of the dashboard. Everything about it comes from the dashboard.
type Box struct {
	Repo      string // as the dashboard knows it. It needs no repo file
	Title     string
	Text      string // what the reader sees in it
	Page      string // the page or view it is on
	Persona   string // the role of the reader, empty for none
	Mode      Mode
	Context   string // the sources behind the box. Not read in the mode Line
	Said      string // the sentence he said already. Read in the mode Notice
	Questions bool   // also write what the reader may ask next (docs/adr/0344)
}

// Explanation is what Checky says about a box. Line is nil exactly when Error is set.
type Explanation struct {
	Line *string `json:"line"`
	Spent
	Questions []string `json:"questions,omitzero"` // at most three, nil when none were wanted
	Error     string   `json:"error,omitzero"`
}

// Limits of the texts, in characters. The prompts ask for about 26, 75 and 150 words, so these only stop a runaway.
// Thinking counts as output, and the deeper answers read more before they write.
func (m Mode) limits() (characters, tokens int) {
	switch m {
	case Line:
		return 300, 1000
	case Page:
		return 1400, 3500
	default:
		return 700, 2500
	}
}

// explainPrompt returns the system prompt.
func explainPrompt(mode Mode, questions bool) string {
	end := lineOnly
	if questions {
		end = withQuestions
	}
	switch mode {
	case Line:
		return lineRules + end
	case Notice:
		return deepRules + noticeRules + end
	case Page:
		return deepRules + pageRules + end
	default:
		return deepRules + end
	}
}

func explainSchema() *jsonschema.Schema {
	line := jsonschema.Scalar("string")
	line.MinLength = new(1)
	schema := jsonschema.Object(
		jsonschema.Prop("line", line),
		jsonschema.Prop("questions", jsonschema.Array(jsonschema.Scalar("string"))),
	)
	schema.Required = []string{"line"}
	return schema
}

// check returns the box as it goes into the prompt, or an *InputError.
func (b Box) check() (Box, error) {
	b.Title = textutil.Collapse(b.Title)
	if b.Title == "" {
		return b, &InputError{"title", "the title is empty"}
	}
	if err := tooLong("title", b.Title, MaxTitle); err != nil {
		return b, err
	}
	if err := tooLong("text", b.Text, MaxText); err != nil {
		return b, err
	}
	if !slices.Contains(Modes(), b.Mode) {
		var known []string
		for _, mode := range Modes() {
			known = append(known, string(mode))
		}
		return b, &InputError{"mode", fmt.Sprintf("unknown mode %s, known: %s", b.Mode, strings.Join(known, ", "))}
	}
	if err := tooLong("context", b.Context, MaxContext); err != nil {
		return b, err
	}
	b.Text, b.Context = textutil.TrimSpace(b.Text), textutil.TrimSpace(b.Context)
	b.Page = textutil.Truncate(textutil.Collapse(b.Page), maxPage)
	b.Said = textutil.Truncate(textutil.Collapse(b.Said), maxSaid)
	if b.Mode == Line {
		b.Context = ""
	}
	if b.Mode != Notice {
		b.Said = ""
	}
	return b, nil
}

func explainMessage(repo string, b Box, reader *persona) string {
	lines := []string{"Repository: " + repo}
	if b.Page != "" {
		lines = append(lines, "Page: "+b.Page)
	}
	if reader != nil {
		lines = append(lines, textutil.TrimRightSpace("The reader cares about: "+reader.Question))
	}
	text := b.Text
	if text == "" {
		text = "(no text)"
	}
	lines = append(lines, "Box title: "+b.Title, "Box text, as the reader sees it:", text)
	if b.Said != "" {
		lines = append(lines, "", "You said already: "+b.Said)
	}
	if b.Context != "" {
		lines = append(lines, "", "Sources behind the box:", b.Context)
	}
	return strings.Join(lines, "\n")
}

// Explain says what a box means for the reader. The error is an *InputError for a box the dashboard never sends. A
// model that gives no answer is no error, see Explanation.Error.
func (w *Writer) Explain(ctx context.Context, box Box) (Explanation, error) {
	box, err := box.check()
	if err != nil {
		return Explanation{}, err
	}
	reader, err := w.persona(box.Persona)
	if err != nil {
		return Explanation{}, err
	}
	characters, tokens := box.Mode.limits()
	var answer struct {
		Line      string         `json:"line"`
		Questions jsontext.Value `json:"questions"`
	}
	spent, failure, err := w.ask(ctx, llm.ClaudeRequest{
		Purpose: ExplainPurpose, System: explainPrompt(box.Mode, box.Questions),
		User: explainMessage(w.repoName(box.Repo), box, reader), Schema: explainSchema(), MaxTokens: tokens, Effort: "low",
		Fake: func() any { return fakeExplanation(box) },
	}, &answer)
	if err != nil {
		return Explanation{Spent: spent}, err
	}
	out := Explanation{Spent: spent, Error: failure}
	if failure != "" {
		return out, nil
	}
	line := cleanLine(answer.Line, characters)
	if line == "" {
		out.Error = "the model gave an empty line"
		return out, nil
	}
	out.Line = &line
	if box.Questions {
		out.Questions = nextQuestions(answer.Questions)
	}
	return out, nil
}

// nextQuestions returns the questions as Checky offers them: at most three, one line each that ends with "?", no
// repeats and none too long. The list is never nil.
func nextQuestions(raw jsontext.Value) []string {
	out := []string{}
	offered := make(map[string]bool)
	for _, text := range texts(raw) {
		question := cleanLine(text, maxNextQuestion)
		if !strings.HasSuffix(question, "?") || len([]rune(question)) < minNextQuestion { // a cut one ends with an ellipsis
			continue
		}
		key := strings.ToLower(question)
		if offered[key] {
			continue
		}
		offered[key] = true
		if out = append(out, question); len(out) == maxNext {
			break
		}
	}
	return out
}

func fakeExplanation(box Box) any {
	answer := struct {
		Line      string   `json:"line"`
		Questions []string `json:"questions,omitzero"`
	}{Line: fmt.Sprintf("This is where you check %s before you go on.", box.Title)}
	if box.Questions {
		answer.Questions = []string{
			fmt.Sprintf("What stands behind %s?", box.Title), "Which items count here?", "Where should I start?",
		}
	}
	return answer
}
