package news

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

const (
	maxTiles       = 3
	maxRows        = 4
	headlineLength = 140
	detailLength   = 320
	entryText      = 1200 // of one issue, pull request, change, finding or decision in a request
)

// notSent are the fields of the facts note that are data for charts.
var notSent = []string{"landed", "files", "lines"}

// The tags of a row.
const (
	tagBetter = "better"
	tagSame   = "same"
	tagWatch  = "watch"
)

// todayRequest is what one call holds: the role, the window, the figures, the candidates of the role with the cut text of
// each entry note, the standing facts and the coverage.
type todayRequest struct {
	Role       sentRole        `json:"role"`
	Compare    string          `json:"compare"`
	Window     sentWindow      `json:"window"`
	Figures    jsontext.Value  `json:"figures"`
	Candidates []sentCandidate `json:"candidates"`
	Known      jsontext.Value  `json:"known"`
	Coverage   jsontext.Value  `json:"coverage"`
}

type sentRole struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Questions string `json:"questions"`
}

// sentWindow is the window as the board holds it, with the two days the fake answer needs.
type sentWindow struct {
	jsontext.Value

	fromDay, toDay string
}

// sentCandidate has the fields in the order of the board.
type sentCandidate struct {
	Direction string      `json:"direction"`
	Entries   []sentEntry `json:"entries"`
	Facts     []string    `json:"facts"`
	Modules   []string    `json:"modules"`
	More      int         `json:"more"`
	Of        *int        `json:"of"`
	Roles     []string    `json:"roles"`
	Tier      int         `json:"tier"`
	Title     string      `json:"title"`
	Type      string      `json:"type"`
	Unit      string      `json:"unit"`
	Unusual   bool        `json:"unusual"`
	Usual     *sentUsual  `json:"usual"`
	Value     *float64    `json:"value"`
}

type sentUsual struct {
	Basis string  `json:"basis"`
	Of    *int    `json:"of"`
	Value float64 `json:"value"`
}

type sentEntry struct {
	Date     string   `json:"date"`
	Detail   string   `json:"detail"`
	Files    *int     `json:"files"`
	Flag     string   `json:"flag,omitzero"`
	Labels   []string `json:"labels"`
	Modules  []string `json:"modules"`
	Note     *string  `json:"note"`
	Question *string  `json:"question,omitzero"`
	Ref      string   `json:"ref"`
	Title    string   `json:"title"`
	URL      string   `json:"url"`

	Text         *string `json:"text,omitzero"`          // the cut text of the note
	LinkedIssues []int   `json:"linked_issues,omitzero"` // of a change
}

func newRequest(persona kind.Persona, facts thinker.Note[kind.NewsFacts], candidates []kind.NewsCandidate, notes []*note.Note) (todayRequest, error) {
	stored, err := note.PayloadOf[struct {
		Window   jsontext.Value `json:"window"`
		Figures  jsontext.Value `json:"figures"`
		Known    jsontext.Value `json:"known"`
		Coverage jsontext.Value `json:"coverage"`
	}](facts.Note)
	if err != nil {
		return todayRequest{}, err
	}
	request := todayRequest{
		Role:    sentRole{ID: persona.PersonaID, Title: persona.Title, Questions: persona.ImplicitQuestion},
		Compare: facts.Payload.Compare,
		Window:  sentWindow{stored.Window, facts.Payload.Window.FromDay, facts.Payload.Window.ToDay},
		Figures: stored.Figures, Known: stored.Known, Coverage: stored.Coverage,
	}
	byID := make(map[string]*note.Note, len(notes))
	for _, n := range notes {
		byID[n.ID] = n
	}
	for _, c := range candidates {
		sent := sentCandidate{
			Direction: c.Direction, Facts: c.Facts, Modules: c.Modules, More: c.More, Of: c.Of, Roles: c.Roles, Tier: c.Tier, Title: c.Title,
			Type: c.Type, Unit: c.Unit, Unusual: c.Unusual, Value: c.Value,
		}
		if c.Usual != nil {
			sent.Usual = &sentUsual{Basis: c.Usual.Basis, Of: c.Usual.Of, Value: c.Usual.Value}
		}
		for _, e := range c.Entries {
			entry, err := newEntry(e, byID)
			if err != nil {
				return todayRequest{}, err
			}
			sent.Entries = append(sent.Entries, entry)
		}
		request.Candidates = append(request.Candidates, sent)
	}
	return request, nil
}

func newEntry(e kind.NewsEntry, notes map[string]*note.Note) (sentEntry, error) {
	sent := sentEntry{
		Date: e.Date, Detail: e.Detail, Files: e.Files, Flag: e.Flag, Labels: e.Labels, Modules: e.Modules, Note: e.Note,
		Question: e.Question, Ref: e.Ref, Title: e.Title, URL: e.URL,
	}
	n := notes[textOf(e.Note)]
	if n == nil {
		return sent, nil
	}
	text, err := textOfEntry(n)
	if err != nil {
		return sent, err
	}
	sent.Text = &text
	if n.Kind == "change" {
		c, err := note.PayloadOf[changeLink](n)
		if err != nil {
			return sent, err
		}
		if len(c.IssueNumbers) > 0 {
			sent.LinkedIssues = slices.Sorted(slices.Values(c.IssueNumbers))
		}
	}
	return sent, nil
}

// changeLink is the pull request of a change with the issues it names.
type changeLink struct {
	PRNumber     int   `json:"pr_number"` // null reads as 0
	IssueNumbers []int `json:"issue_numbers"`
}

// textOfEntry returns what the model reads of the note behind an entry, cut.
func textOfEntry(n *note.Note) (string, error) {
	p, err := note.PayloadOf[struct {
		Title    string `json:"title"`
		Body     string `json:"body"`
		Intent   string `json:"intent"`
		Context  string `json:"context"`
		Decision string `json:"decision"`
	}](n)
	if err != nil {
		return "", err
	}
	text := ""
	switch {
	case n.Kind == "github.issue" || n.Kind == "github.pull_request":
		text = p.Title + "\n" + p.Body
	case n.Kind == "change":
		text = cmp.Or(p.Intent, p.Title)
	case n.Kind == "adr":
		text = p.Context + "\n" + p.Decision
	case strings.HasPrefix(n.Kind, "finding."):
		text = p.Title
	}
	return textutil.Truncate(cmp.Or(textutil.TrimSpace(text), n.Summary), entryText), nil
}

// candidatesFor returns the candidates of the facts that are for a role, in the order of the facts.
func candidatesFor(facts kind.NewsFacts, role string) []kind.NewsCandidate {
	return slices.DeleteFunc(slices.Clone(facts.Candidates), func(c kind.NewsCandidate) bool { return !slices.Contains(c.Roles, role) })
}

// candidateTypes returns the types of the candidates, each once, in their order.
func candidateTypes(candidates []kind.NewsCandidate) []string {
	var types []string
	for _, c := range candidates {
		if !slices.Contains(types, c.Type) {
			types = append(types, c.Type)
		}
	}
	return types
}

// entryNotes returns the notes the entries of the candidates name, each once, in the order of the entries.
func entryNotes(ctx context.Context, rc *thinker.Run, candidates []kind.NewsCandidate) ([]*note.Note, error) {
	var ids []string
	for _, c := range candidates {
		for _, e := range c.Entries {
			if id := textOf(e.Note); id != "" && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	notes, err := rc.Board.GetMany(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("notes behind the news: %w", err)
	}
	slices.SortFunc(notes, func(a, b *note.Note) int { return cmp.Compare(slices.Index(ids, a.ID), slices.Index(ids, b.ID)) })
	return notes, nil
}

// asSent returns the pack as the checks read it: the facts note without the fields a request leaves out. The model cannot
// copy from them, so a file name or a number that stands only there is not in the request.
func asSent(pack []*note.Note) ([]*note.Note, error) {
	sent := slices.Clone(pack)
	for i, n := range pack {
		if n.Kind != "news.facts" {
			continue
		}
		fields, err := note.PayloadOf[map[string]jsontext.Value](n)
		if err != nil {
			return nil, err
		}
		maps.DeleteFunc(fields, func(name string, _ jsontext.Value) bool { return slices.Contains(notSent, name) })
		cut := *n
		if cut.Payload, err = canon.Marshal(fields); err != nil {
			return nil, err
		}
		sent[i] = &cut
	}
	return sent, nil
}

// answerSchema is the schema of one call. A tile can only name candidate types of this role, and a row only a note of this
// pack.
func answerSchema(types []string, pack []*note.Note) *jsonschema.Schema {
	text := func() *jsonschema.Schema { return jsonschema.Scalar("string") }
	limited := func(length int) *jsonschema.Schema {
		schema := text()
		schema.MaxLength = &length
		return schema
	}
	candidates := jsonschema.Array(jsonschema.Enum(types...))
	candidates.MinItems = new(1)
	rows := jsonschema.Array(jsonschema.Object(
		jsonschema.Prop("text", text()),
		jsonschema.Prop("note", jsonschema.Nullable(prompt.IDEnum(pack))),
		jsonschema.Prop("tag", jsonschema.Enum(tagBetter, tagSame, tagWatch)),
	))
	rows.MinItems, rows.MaxItems = new(1), new(maxRows)
	tiles := jsonschema.Array(jsonschema.Object(
		jsonschema.Prop("candidates", candidates),
		jsonschema.Prop("title", text()),
		jsonschema.Prop("statement", text()),
		jsonschema.Prop("rows", rows),
		jsonschema.Prop("why", text()),
	))
	tiles.MaxItems = new(min(maxTiles, len(types)))
	return jsonschema.Object(
		jsonschema.Prop("headline", limited(headlineLength)),
		jsonschema.Prop("detail", limited(detailLength)),
		jsonschema.Prop("tiles", tiles),
		jsonschema.Prop("usual", jsonschema.Array(jsonschema.Enum(types...))),
	)
}

// todayAnswer is what the model writes.
type todayAnswer struct {
	Headline string       `json:"headline"`
	Detail   string       `json:"detail"`
	Tiles    []answerTile `json:"tiles"`
	Usual    []string     `json:"usual"`
}

type answerTile struct {
	Candidates []string       `json:"candidates"`
	Title      string         `json:"title"`
	Statement  string         `json:"statement"`
	Rows       []kind.TileRow `json:"rows"`
	Why        string         `json:"why"`
}

// fakeToday builds an answer from the request alone: the first candidate as headline, and up to three tiles from the
// candidates in their order, with their facts as rows.
func fakeToday(sent todayRequest) todayAnswer {
	var firsts []sentCandidate // of each type
	for _, c := range sent.Candidates {
		if !slices.ContainsFunc(firsts, func(known sentCandidate) bool { return known.Type == c.Type }) {
			firsts = append(firsts, c)
		}
	}
	answer := todayAnswer{
		Headline: fmt.Sprintf("Nothing new since %s.", sent.Window.fromDay),
		Detail:   fmt.Sprintf("I compared %s with %s.", sent.Window.fromDay, sent.Window.toDay),
	}
	for i, c := range firsts {
		if i >= maxTiles {
			answer.Usual = append(answer.Usual, c.Type)
			continue
		}
		tag := tagSame
		switch c.Direction {
		case kind.Worse:
			tag = tagWatch
		case kind.Better:
			tag = tagBetter
		}
		answer.Tiles = append(answer.Tiles, answerTile{
			Candidates: []string{c.Type}, Title: c.Title, Statement: c.Title, Rows: factRows(c.Facts, c.Title, tag),
			Why: "The facts list it for this reader.",
		})
	}
	if len(answer.Tiles) > 0 {
		answer.Headline = answer.Tiles[0].Title
	}
	if cut := textutil.Truncate(answer.Headline, headlineLength); cut != answer.Headline {
		if blank := strings.LastIndexByte(cut, ' '); blank >= 0 { // between two words, so no number is cut in half
			cut = cut[:blank]
		}
		answer.Headline = cut
	}
	return answer
}

// factRows returns the first facts as rows, or the title when there is none.
func factRows(facts []string, title, tag string) []kind.TileRow {
	if len(facts) == 0 {
		facts = []string{title}
	}
	rows := make([]kind.TileRow, min(maxRows, len(facts)))
	for i := range rows {
		rows[i] = kind.TileRow{Text: facts[i], Tag: tag}
	}
	return rows
}
