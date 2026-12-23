package decisions

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/decisiontext"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

const (
	maxIssues = 8    // issue texts per pack
	maxText   = 3000 // characters of a pull request or issue text, after the parts of a template are gone
)

// criteria are the kinds of an architecture decision.
func criteria() []string {
	return []string{"structure", "technology", "convention", "cross-cutting"}
}

const structure = "structure"

// evidencePack is the notes a model reads for one occasion.
type evidencePack struct {
	notes  []*note.Note                    // all of them, in the order of the request
	pulls  []thinker.Note[kind.GithubItem] // of the changes: their text is more than the start a change holds
	issues []thinker.Note[kind.GithubItem]
}

// retroRequest is an occasion with everything the model is asked with. It needs no board, so several can be asked at the
// same time.
type retroRequest struct {
	*occasion

	pack     evidencePack
	measured map[string]measured // id of a change note -> its signals
	known    []knownEntry
}

// prepare makes the requests of a wave.
func (r *retro) prepare(ctx context.Context, wave []occasion, signals *signals) ([]*retroRequest, error) {
	newestFirst(r.known)
	requests := make([]*retroRequest, len(wave))
	for i := range wave {
		o := &wave[i]
		pack, err := packOf(ctx, r.rc.Board, o)
		if err != nil {
			return nil, err
		}
		request := &retroRequest{occasion: o, pack: pack, measured: make(map[string]measured), known: knownFor(o, r.known)}
		for _, c := range o.changes {
			request.measured[c.ID] = signals.of(c)
		}
		requests[i] = request
	}
	return requests, nil
}

// packOf collects the changepoint and the differences of a step, the changes, and the pull requests and issues they link.
func packOf(ctx context.Context, b *board.Reader, o *occasion) (evidencePack, error) {
	var pack evidencePack
	if o.step != nil {
		if o.step.changepoint != nil {
			pack.notes = append(pack.notes, o.step.changepoint)
		}
		for _, item := range o.step.items {
			pack.notes = append(pack.notes, item.Note)
		}
	}
	var ids []string
	for _, c := range o.changes {
		pack.notes = append(pack.notes, c.Note.Note)
		relations, err := b.Outgoing(ctx, c.ID, board.RelationQuery{Type: note.RelatesTo})
		if err != nil {
			return pack, err
		}
		for _, relation := range relations {
			ids = append(ids, relation.Dst)
		}
	}
	linked, err := b.GetMany(ctx, ids)
	if err != nil {
		return pack, err
	}
	for _, n := range linked {
		if n.Kind != "github.pull_request" && n.Kind != "github.issue" {
			continue
		}
		item, err := thinker.As[kind.GithubItem](n)
		if err != nil {
			return pack, err
		}
		if n.Kind == "github.issue" {
			pack.issues = append(pack.issues, item)
		} else {
			pack.pulls = append(pack.pulls, item)
		}
	}
	byNumber := func(a, b thinker.Note[kind.GithubItem]) int {
		return cmp.Or(cmp.Compare(a.Payload.Number, b.Payload.Number), strings.Compare(a.ID, b.ID))
	}
	slices.SortFunc(pack.pulls, byNumber)
	slices.SortFunc(pack.issues, byNumber)
	pack.issues = pack.issues[:min(maxIssues, len(pack.issues))]
	for _, item := range slices.Concat(pack.pulls, pack.issues) {
		pack.notes = append(pack.notes, item.Note)
	}
	return pack, nil
}

func (p evidencePack) ids() []string {
	ids := make([]string, len(p.notes))
	for i, n := range p.notes {
		ids[i] = n.ID
	}
	return ids
}

// schema is the form of the answer. A source can only be the id of a note of this pack, and a decision can only
// continue one of the known decisions of this request.
func (q *retroRequest) schema() *jsonschema.Schema {
	text, ids := jsonschema.Scalar("string"), prompt.IDEnum(q.pack.notes)
	sources := jsonschema.Array(ids)
	sources.MinItems = new(1)
	continued := []string{""}
	for _, k := range q.known {
		continued = append(continued, k.ADR)
	}
	decisions := jsonschema.Array(jsonschema.Object(
		jsonschema.Prop("title", text), jsonschema.Prop("kind_reason", text), jsonschema.Prop("context", text),
		jsonschema.Prop("decision", text), jsonschema.Prop("reason", text), jsonschema.Prop("alternatives", text),
		jsonschema.Prop("consequences", text), jsonschema.Prop("kind", jsonschema.Enum(criteria()...)),
		jsonschema.Prop("sources", sources), jsonschema.Prop("reason_sources", jsonschema.Array(ids)),
		jsonschema.Prop("continues", jsonschema.Enum(continued...)),
	))
	decisions.MinItems, decisions.MaxItems = new(0), new(q.mostDecisions())
	properties := []jsonschema.Property{jsonschema.Prop("decisions", decisions)}
	if len(q.changes) > 0 {
		changes := make([]*note.Note, len(q.changes))
		for i, c := range q.changes {
			changes[i] = c.Note.Note
		}
		listed := jsonschema.Array(prompt.IDEnum(changes))
		properties = append(properties, jsonschema.Prop("features", listed), jsonschema.Prop("repeats", listed))
	}
	return jsonschema.Object(properties...)
}

// user is the text of the request.
func (q *retroRequest) user() (string, error) {
	pack := make([]prompt.Entry, 0, len(q.pack.notes))
	entries, err := q.entries()
	if err != nil {
		return "", err
	}
	for _, n := range q.pack.notes {
		pack = append(pack, entries[n.ID])
	}
	pulls, err := prompt.PullRequests(q.pack.notes)
	if err != nil {
		return "", err
	}
	return prompt.JSON(struct {
		Occasion     string          `json:"occasion"`
		Pack         []prompt.Entry  `json:"pack"`
		PullRequests []string        `json:"pull_requests"`
		Issues       []string        `json:"issues"`
		Signals      signalsByChange `json:"signals"`
		Known        []knownEntry    `json:"known"`
	}{q.sort(), pack, pulls, q.issueNumbers(), signalsByChange{q}, q.known})
}

// issueNumbers returns the issues the changes link, as "#123", in their order.
func (q *retroRequest) issueNumbers() []string {
	var numbers []int
	for _, c := range q.changes {
		numbers = append(numbers, c.Payload.IssueNumbers...)
	}
	slices.Sort(numbers)
	var names []string
	for _, number := range slices.Compact(numbers) {
		names = append(names, fmt.Sprintf("#%d", number))
	}
	return names
}

// signalsByChange is written as one object with a member per change, in the order of the changes.
type signalsByChange struct{ of *retroRequest }

// MarshalJSONTo implements json.MarshalerTo.
func (s signalsByChange) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, c := range s.of.changes {
		if err := enc.WriteToken(jsontext.String(c.ID)); err != nil {
			return err
		}
		if err := json.MarshalEncode(enc, s.of.measured[c.ID]); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// sentChange is what of a change says what it was.
type sentChange struct {
	ChangeID     string   `json:"change_id"`
	Title        string   `json:"title"`
	PRNumber     *int     `json:"pr_number"`
	IssueNumbers []int    `json:"issue_numbers"`
	MergedAt     string   `json:"merged_at"`
	Labels       []string `json:"labels"`
	Files        int      `json:"files"`
	Modules      []string `json:"modules"`
	Intent       *string  `json:"intent,omitzero"` // only when the pack holds no pull request with the whole text
}

// sentItem is what a reader of a pull request or an issue reads of it.
type sentItem struct {
	Number int      `json:"number"`
	Title  string   `json:"title"`
	Body   string   `json:"body"`
	Labels []string `json:"labels"`
}

// entries returns every note of the pack as the model sees it, by id.
func (q *retroRequest) entries() (map[string]prompt.Entry, error) {
	entries := make(map[string]prompt.Entry, len(q.pack.notes))
	add := func(n *note.Note, payload any) error {
		entry, err := prompt.EntryWith(n, payload)
		entries[n.ID] = entry
		return err
	}
	withText := make(map[int]bool) // numbers of the pull requests in the pack
	for _, item := range slices.Concat(q.pack.pulls, q.pack.issues) {
		p := item.Payload
		if item.Kind == "github.pull_request" {
			withText[p.Number] = true
		}
		if err := add(item.Note, sentItem{p.Number, p.Title, readable(p), p.Labels}); err != nil {
			return nil, err
		}
	}
	for _, c := range q.changes {
		p := c.Payload
		sent := sentChange{p.ChangeID, p.Title, p.PRNumber, p.IssueNumbers, p.MergedAt, p.Labels, p.Files, p.Modules, nil}
		if p.PRNumber == nil || !withText[*p.PRNumber] {
			sent.Intent = &p.Intent
		}
		if err := add(c.Note.Note, sent); err != nil {
			return nil, err
		}
	}
	for _, n := range q.pack.notes { // the changepoint and the differences, as they are
		if _, done := entries[n.ID]; !done {
			if err := add(n, n.Payload); err != nil {
				return nil, err
			}
		}
	}
	return entries, nil
}

// noDecision is a fixed list of words that stands for "this section says how to test or review, not what was decided". A
// setting per repository can replace it when a template uses other headings.
var noDecision = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}_])test|screenshot|review progress|coverage|checklist`)

// readable returns the text of a pull request or an issue as a reader reads it: the whole text the board holds, without
// the comments and check boxes of a template and without the sections that say how to test or review. It is cut after
// that, so a long template does not push the description out.
func readable(item kind.GithubItem) string {
	var kept []string
	skipped := 0 // the level of the heading whose section is left out
	for _, line := range decisiontext.WithoutTemplate(item.Body + item.BodyRest) {
		trimmed := textutil.TrimSpace(line)
		if level, text := decisiontext.Heading(trimmed); level > 0 {
			if skipped > 0 && level > skipped {
				continue
			}
			skipped = 0
			if noDecision.MatchString(text) {
				skipped = level
			}
		}
		if skipped == 0 && trimmed != "" {
			kept = append(kept, textutil.TrimRightSpace(line))
		}
	}
	return textutil.Truncate(strings.Join(kept, "\n"), maxText)
}

// reply is an answer after its checks.
type reply struct {
	result llm.Result
	verdict
	features, repeats []string // ids of change notes
}

// ask asks the model, with one more request when the answer has a problem.
func (q *retroRequest) ask(ctx context.Context, models *thinker.Models) (reply, error) {
	user, err := q.user()
	if err != nil {
		return reply{}, err
	}
	schema, checker := q.schema(), newDraftChecker(q)
	var last verdict
	checked, err := modelrun.AskChecked(ctx, func(ctx context.Context, extra string) (llm.Result, error) {
		return models.Claude(ctx, llm.ClaudeRequest{
			System: retroSystem, User: user + extra, Schema: schema, MaxTokens: 8000, Fake: func() any { return q.fake() },
		})
	}, func(answer retroAnswer) string {
		last = checker.check(answer)
		if len(last.refused) > 0 {
			return last.refused[0].reason
		}
		return ""
	}, retroAdvice)
	return reply{checked.Result, last, checked.Answer.Features, checked.Answer.Repeats}, err
}

// fake is the answer of the gateway without a model.
func (q *retroRequest) fake() retroAnswer {
	if q.step != nil {
		return q.fakeStep()
	}
	answer := retroAnswer{Features: []string{}}
	for _, c := range q.changes {
		if len(answer.Decisions) == q.mostDecisions() {
			break
		}
		if !decisiontext.SoundsLikeDecision(c.Payload.Title) {
			continue
		}
		answer.Decisions = append(answer.Decisions, retroEntry{
			Title: c.Payload.Title, Kind: "technology",
			KindReason:   "The title of the change names a means that is chosen or replaced.",
			Context:      "Before this change the code followed another approach.",
			Decision:     "The changes suggest that the team decided what the title of the change says.",
			Consequences: "The pack shows no measured effect.", Sources: []string{c.ID},
		})
	}
	return answer
}

func (q *retroRequest) fakeStep() retroAnswer {
	modules := cmp.Or(strings.Join(q.step.modules, ", "), "the codebase")
	entry := retroEntry{
		Title: "Restructure " + modules, Kind: structure, KindReason: "The dependencies between modules changed.",
		Context: fmt.Sprintf("Between %s and %s the dependencies of %s changed.", textutil.Truncate(q.step.frame.DateFrom, 10),
			textutil.Truncate(q.step.frame.Date, 10), modules),
		Decision:     "The changes suggest that the team decided to restructure " + modules + ".",
		Consequences: "The measured differences of the step are the visible effect.",
		Sources:      []string{q.pack.notes[0].ID},
	}
	for _, c := range q.changes[:min(3, len(q.changes))] {
		entry.Sources = append(entry.Sources, c.ID)
	}
	answer := retroAnswer{Decisions: []retroEntry{entry}}
	if len(q.changes) > 0 {
		answer.Features = []string{}
	}
	return answer
}
