package answer

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/evidence"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

// The answers of this file are for tests and runs without a key: they come from rules and are always the same.

var plainWord = regexp.MustCompile(`[a-z]+`)

// wordRule names the intent or persona of a question that has one of the words.
type wordRule struct {
	name  string
	words []string
}

func (r wordRule) matches(words []string) bool {
	return slices.ContainsFunc(words, func(word string) bool { return slices.Contains(r.words, word) })
}

var intentRules = []wordRule{
	{"drift", []string{"drift", "drifted", "changed", "since", "before", "after"}},
	{"decisions", []string{"adr", "adrs", "decision", "decisions", "rule", "rules", "deviate", "deviates"}},
	{"history", []string{"who", "when", "history", "author", "authors"}},
	{"findings", []string{
		"fix", "wrong", "problem", "problems", "risk", "risks", "finding", "findings", "cycle", "cycles", "hotspot", "hotspots", "watch",
	}},
	{"module", []string{"module", "modules", "file", "depend", "depends", "uses"}},
	{"briefing", []string{"matters"}},
}

var engineerRule = wordRule{"engineer", []string{
	"overview", "together", "structure", "start", "adr", "adrs", "decision", "decisions", "rule", "rules", "deviate", "deviates",
	"my", "module", "file", "code",
}}

// fakeRouting routes by key words. An existing answer fits when text, persona, scope and time are the same.
func fakeRouting(state routingState) map[string]any {
	asked := state.Question
	words := plainWord.FindAllString(strings.ToLower(asked.Text), -1)
	intent := "other"
	if i := slices.IndexFunc(intentRules, func(r wordRule) bool { return r.matches(words) }); i >= 0 {
		intent = intentRules[i].name
	}
	answers := map[string]any{"intent": llm.ChoiceAnswer{Choice: intent, Confidence: 1}}
	if asked.Persona == "" {
		persona := "cto"
		if engineerRule.matches(words) {
			persona = engineerRule.name
		}
		answers["persona"] = llm.ChoiceAnswer{Choice: persona, Confidence: 1}
	}
	normal := func(text string) string { return textutil.Collapse(strings.ToLower(text)) }
	for i, other := range state.Existing {
		fits := 0.0
		if normal(textOr(other.Text, "")) == normal(asked.Text) && other.Scope == asked.Scope &&
			textOr(other.AsOf, "") == textOr(asked.AsOf, "") && (asked.Persona == "" || asked.Persona == other.Persona) &&
			textOr(other.Page, "") == textOr(asked.Page, "") {
			fits = 1
		}
		answers[reuseQuestion(i)] = llm.NoulAnswer{Noul: fits}
	}
	return answers
}

// fakeView shows the ranked findings of the newest snapshot among the candidates, the instability of the modules, and a
// text without a number. It names only candidates inside the scope and the cutoff of the question.
func (w *writer) fakeView(ctx context.Context, candidates []*note.Note) (any, error) {
	candidates = w.inBounds(candidates)
	ranked, err := newestByRank(slices.DeleteFunc(slices.Clone(candidates), func(n *note.Note) bool { return n.Kind != "finding.ranked" }))
	if err != nil {
		return nil, err
	}
	var blocks []any
	var shown []string
	list := func(notes []*note.Note) []string {
		ids := noteIDs(notes)
		shown = append(shown, ids...)
		return ids
	}
	if len(ranked) > 0 {
		newest := ranked[0].ValidFrom
		ranked = slices.DeleteFunc(ranked, func(n *note.Note) bool { return n.ValidFrom != newest })
		blocks = append(blocks, map[string]any{"component": "FindingList", "notes": list(ranked[:min(5, len(ranked))])})
	}
	metrics, err := w.rc.Board.KeysByPayload(ctx, "metric.value", nil, "metric")
	if err != nil {
		return nil, err
	}
	for _, m := range metrics {
		if m.Key == "module.instability" {
			blocks = append(blocks, map[string]any{
				"component": "Table", "columns": []string{"subject.ref", "value"},
				"query": map[string]any{"kind": "metric.value", "where": map[string]any{"metric": "module.instability"}},
			})
			break
		}
	}
	if len(candidates) > 0 {
		blocks = append(blocks, map[string]any{
			"component": "Text", "notes": list(candidates[:min(3, len(candidates))]),
			"text": "These notes match the question. Open one to see what it was derived from.",
		})
	} else {
		blocks = append(blocks, map[string]any{"component": "Text", "text": "No note on the board matches this question."})
	}
	title := textutil.Truncate(textutil.Collapse(strings.NewReplacer("`", "", "#", "").Replace(w.text)), 80)
	vouching := slices.DeleteFunc(slices.Clone(candidates), func(n *note.Note) bool { return !slices.Contains(shown, n.ID) })
	if title == "" || evidence.CheckText(title, vouching, []*note.Note{w.question.Note}) != "" {
		title = "View for a question about " + w.routing.intent
	}
	text, err := prompt.JSON(map[string]any{"title": title, "blocks": blocks})
	return map[string]string{"view": text}, err
}
