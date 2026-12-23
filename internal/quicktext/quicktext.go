// Package quicktext writes the texts Checky says without the board: a line or a short explanation about a box of the
// dashboard, and a quick answer in his chat when the full one cannot be had.
//
// Each is one request to a model through the gateway, with its budget and its usage log. Nothing here opens a board or
// takes a lock: such a text never waits for the analysis (docs/adr/0290).
package quicktext

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// Writer writes the texts.
type Writer struct {
	Dirs config.Dirs
	// Open returns the gateway. It is called once the input is checked, and a failure that is one of the models counts
	// like a request that got no answer.
	Open func() (llm.Gateway, error)
}

// InputError is an argument that is refused before any model is asked.
type InputError struct {
	Argument string // "title", "text", "mode", "context", "persona" or "question"
	Reason   string
}

func (e *InputError) Error() string { return e.Argument + ": " + e.Reason }

// Spent says what a text cost, also one that did not come.
type Spent struct {
	Model   string  `json:"model"`
	Seconds float64 `json:"seconds"`
	CostUSD float64 `json:"cost_usd"`
}

// ask sends one request and decodes the answer. failure says why there is none. The error is for what is no matter of
// the models, and for a stop.
func (w *Writer) ask(ctx context.Context, request llm.ClaudeRequest, answer any) (spent Spent, failure string, err error) {
	started := time.Now()
	result, err := w.send(ctx, request)
	spent.Seconds = textutil.Round(time.Since(started).Seconds(), 3)
	if err != nil {
		if paid := llm.PaidBy(err); paid != nil {
			spent.count(*paid)
		}
		if isModelFailure(err) {
			return spent, err.Error(), nil
		}
		return spent, "", err
	}
	spent.count(result)
	if err := result.Decode(answer); err != nil {
		return spent, "", err
	}
	return spent, "", nil
}

func (w *Writer) send(ctx context.Context, request llm.ClaudeRequest) (llm.Result, error) {
	gateway, err := w.Open()
	if err != nil {
		return llm.Result{}, err
	}
	return gateway.Claude(ctx, request)
}

func (s *Spent) count(r llm.Result) {
	s.Model, s.CostUSD = r.Model, textutil.Round(r.CostUSD, 8)
}

func isModelFailure(err error) bool {
	return errors.Is(err, llm.ErrUnavailable) || errors.Is(err, llm.ErrBudgetExceeded) || errors.Is(err, llm.ErrRefused)
}

// persona is the part of a reader role that goes into a prompt: what the role asks, not its name. A named role comes
// back as "For a CTO, ...".
type persona struct {
	ID       string `json:"persona_id"`
	Question string `json:"implicit_question"`
}

// persona returns the role of an id, nil for the empty one.
func (w *Writer) persona(id string) (*persona, error) {
	if id == "" {
		return nil, nil
	}
	raw, err := w.Dirs.Personas()
	if err != nil {
		return nil, err
	}
	known := make(map[string]*persona)
	for _, row := range raw {
		var p persona
		if err := json.Unmarshal(row, &p); err != nil {
			return nil, fmt.Errorf("reader roles: %w", err)
		}
		if p.ID != "" {
			known[p.ID] = &p
		}
	}
	if known[id] == nil {
		names := strings.Join(slices.Sorted(maps.Keys(known)), ", ")
		return nil, &InputError{"persona", fmt.Sprintf("unknown persona %s, known: %s", id, names)}
	}
	return known[id], nil
}

// repoName is the display name of a repository. One without a usable repo file, such as the samples of the dashboard,
// keeps the name it was called by: that is enough for one line.
func (w *Writer) repoName(name string) string {
	repo, err := w.Dirs.Repo(name)
	if err != nil {
		return name
	}
	return repo.DisplayName
}

func tooLong(argument, text string, limit int) error {
	if length := len([]rune(text)); length > limit {
		return &InputError{argument, fmt.Sprintf("at most %d characters, this one has %d", limit, length)}
	}
	return nil
}

var (
	numberRange   = regexp.MustCompile(`(\p{Nd}) *[\x{2013}\x{2014}] *(\p{Nd})`)
	dash          = regexp.MustCompile(` *[\x{2013}\x{2014}] *`)
	commaThenStop = regexp.MustCompile(`, *([.!?])`)
)

const ellipsis = "\u2026"

// cleanLine returns a text as Checky says it: one line in the house style, without em or en dash and without quotes
// around it, cut at a word when it is longer than limit.
func cleanLine(text string, limit int) string {
	line := numberRange.ReplaceAllString(textutil.Collapse(text), "${1} to ${2}")
	line = strings.TrimSpace(dash.ReplaceAllLiteralString(line, ", "))
	line = strings.TrimSpace(strings.Trim(line, "\"\u201c\u201d"))
	line = commaThenStop.ReplaceAllString(line, "${1}") // a dash before the end leaves ", ." behind
	if textutil.Truncate(line, limit) == line {
		return line
	}
	head := textutil.Truncate(line, limit-1)
	if at := strings.LastIndexByte(head, ' '); at > 0 {
		head = head[:at]
	} else {
		head = textutil.Truncate(head, 1)
	}
	return strings.TrimRight(head, " ,;:") + ellipsis
}

// texts returns the strings of a JSON list. A model answer that is no list has none.
func texts(list jsontext.Value) []string {
	var items []jsontext.Value
	if json.Unmarshal(list, &items) != nil {
		return nil
	}
	var out []string
	for _, item := range items {
		var text string
		if item.Kind() == jsontext.KindString && json.Unmarshal(item, &text) == nil {
			out = append(out, text)
		}
	}
	return out
}
