package runner

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/status"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// liveRun shows the run under way in the status file. Answers of a model come in from several goroutines.
type liveRun struct {
	file *status.File

	mu      sync.Mutex
	current status.Current
}

func (r *Runner) follow(m thinker.Manifest, frame note.Frame) *liveRun {
	return &liveRun{file: r.Status, current: status.Current{Thinker: m.ID, Frame: frame.Label, FrameKey: frame.Key}}
}

func (l *liveRun) begin(at place, startedAt string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.current.StartedAt = startedAt
	current := l.current
	l.file.Update(func(s *status.State) {
		s.Round, s.Step, s.Steps, s.Current = at.pass, at.step, at.steps, &current
	})
}

func (l *liveRun) change(change func(*status.Current)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	change(&l.current)
	if l.current.StartedAt == "" {
		return // a fingerprint asked a model, or reports progress: no run is under way yet
	}
	current := l.current // the file may be written later, so it gets a value of its own
	l.file.UpdateSoon(func(s *status.State) { s.Current = &current })
}

func (l *liveRun) progress(done, total int) {
	l.change(func(c *status.Current) { c.Done, c.Total = &done, &total })
}

// answered shows every answer: a decision model answers in a fraction of a second, thousands of times, and without this
// its card looks as if nothing happened.
func (l *liveRun) answered(a thinker.Answered) {
	call := &status.Call{
		Kind: string(a.Call), Model: a.Result.Model, Seconds: textutil.Round(a.Took.Seconds(), 2),
		Tokens: a.Result.InputTokens + a.Result.OutputTokens,
	}
	if a.Call == thinker.JevCall {
		if line := answerLine(a.Result.Data); line != "" {
			call.Answer = &line
		}
	}
	l.change(func(c *status.Current) {
		c.Calls++
		c.CostUSD, c.LastCall = textutil.Round(a.Usage.CostUSD, 6), call
	})
}

const (
	answersShown    = 2
	answerLineLimit = 120
)

// answerLine puts the answers of a decision model in a few words: "sort = feature (0.92)", "plausible = 0.90". An answer
// is a choice with a confidence, a score with a confidence, or a probability.
func answerLine(data jsontext.Value) string {
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	if token, err := dec.ReadToken(); err != nil || token.Kind() != jsontext.KindBeginObject {
		return ""
	}
	var parts []string
	for range answersShown {
		question, err := dec.ReadToken()
		if err != nil || question.Kind() != jsontext.KindString {
			break
		}
		name := question.String()
		var answer map[string]jsontext.Value
		raw, err := dec.ReadValue()
		if err != nil {
			break
		}
		if json.Unmarshal(raw, &answer) != nil {
			continue
		}
		if shown := answerValue(answer); shown != "" {
			parts = append(parts, name+" = "+shown)
		}
	}
	return textutil.Truncate(strings.Join(parts, ", "), answerLineLimit)
}

func answerValue(answer map[string]jsontext.Value) string {
	for _, field := range []string{"choice", "score", "noul"} {
		value, stated := answer[field]
		if !stated {
			continue
		}
		shown := string(value)
		switch value.Kind() {
		case jsontext.KindNull:
			return ""
		case jsontext.KindString:
			if json.Unmarshal(value, &shown) != nil {
				return ""
			}
		case jsontext.KindNumber:
			if strings.ContainsAny(shown, ".eE") {
				shown = twoDecimals(shown)
			}
		}
		if confidence := answer["confidence"]; confidence.Kind() == jsontext.KindNumber {
			shown += " (" + twoDecimals(string(confidence)) + ")"
		}
		return shown
	}
	return ""
}

func twoDecimals(number string) string {
	value, err := strconv.ParseFloat(number, 64)
	if err != nil {
		return number
	}
	return fmt.Sprintf("%.2f", value)
}
