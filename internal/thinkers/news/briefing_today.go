package news

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

const todayMaxTokens = 8000

// briefingToday has a model read the measured facts of one comparison and write the briefing of one role. There is one note,
// and one call, per role and comparison. It works on a pair whose newer snapshot is named in the limit model_snapshots and
// that holds a news.facts note.
//
// For each entry of a candidate that names a note, the thinker fetches the note and adds a cut text, so the model reads what
// an issue, a pull request, a change, a finding or a decision is about. The evidence pack is the facts note plus these notes.
//
// The model chooses and orders up to three tiles and writes the texts. The program checks the answer, see answerChecks. The
// mood is set by rule from the first tile. Every candidate type of the role that is in no tile is sorted: into usual when its
// candidates are inside the usual range, else into left_out, so the page calls nothing usual that is not.
//
// The model is not asked again while what was sent for the role is the same.
type briefingToday struct{}

func (briefingToday) Manifest() thinker.Manifest {
	return thinker.Manifest{
		ID: "briefing.today", Version: "1.4.0", Type: thinker.LLM, Level: 4, Stage: 5, Frame: note.PairFrame,
		Consumes: thinker.Needs("news.facts", "persona"), Produces: []string{"briefing.today"}, TokenBudget: 300_000,
		ModelUse: "Picks up to three topics from the measured facts of a comparison and writes the briefing for one " +
			"role. Choosing and wording is writing, and every number is checked against the facts.",
	}
}

func (briefingToday) Fingerprint(_ context.Context, rc *thinker.Run) (any, error) {
	return map[string]any{"snapshots": rc.Repo.Limits.ModelSnapshots}, nil
}

// roleQuestion is the request for the briefing of one role.
type roleQuestion struct {
	persona    thinker.Note[kind.Persona]
	candidates []kind.NewsCandidate // of the role
	pack       []*note.Note
	sent       todayRequest
	key        string
	checks     answerChecks
}

func (briefingToday) Run(ctx context.Context, rc *thinker.Run) error {
	if !slices.Contains(rc.Repo.Limits.ModelSnapshots, rc.Frame.LabelTo) {
		return nil
	}
	found, err := rc.InputsIn[kind.NewsFacts](ctx, "news.facts", rc.Frame.Key)
	if err != nil || len(found) == 0 {
		return err
	}
	facts := found[0]
	personas, err := rc.Inputs[kind.Persona](ctx, "persona")
	if err != nil {
		return err
	}
	kept := 0
	var missing []roleQuestion
	// keep first, then ask: a stop at one role must not hide the briefing of the other
	for _, role := range bothRoles {
		for _, persona := range slices.Backward(personas) {
			if persona.Payload.PersonaID != role {
				continue
			}
			question, err := newQuestion(ctx, rc, facts, persona)
			if err != nil {
				return err
			}
			earlier, err := earlierBriefing(ctx, rc, facts.ID, question.key, role)
			if err != nil {
				return err
			}
			if earlier == nil {
				missing = append(missing, question)
			} else if err := rc.Keep(earlier); err != nil {
				return err
			} else {
				kept++
			}
			break
		}
	}
	written, err := askRoles(ctx, rc, facts, missing)
	if err != nil {
		return err
	}
	rc.Logf("%d briefings written, %d kept from an earlier run, %d refused", written, kept, len(missing)-written)
	return nil
}

func newQuestion(
	ctx context.Context, rc *thinker.Run, facts thinker.Note[kind.NewsFacts], persona thinker.Note[kind.Persona],
) (roleQuestion, error) {
	q := roleQuestion{persona: persona, candidates: candidatesFor(facts.Payload, persona.Payload.PersonaID)}
	notes, err := entryNotes(ctx, rc, q.candidates)
	if err != nil {
		return q, err
	}
	q.pack = append([]*note.Note{facts.Note}, notes...)
	if q.sent, err = newRequest(persona.Payload, facts, q.candidates, notes); err != nil {
		return q, err
	}
	// the key covers what is sent: another question of the role or another cut text is another input
	if q.key, err = modelrun.InputKeyOf(rc, q.sent, append(q.packIDs(), persona.ID)...); err != nil {
		return q, err
	}
	schema := answerSchema(candidateTypes(q.candidates), q.pack)
	q.checks, err = newAnswerChecks(q.pack, schema, labelsOf(rc.Snapshots(), facts.Payload.Window), leading(q.candidates))
	return q, err
}

func (q roleQuestion) packIDs() []string {
	ids := make([]string, len(q.pack))
	for i, n := range q.pack {
		ids[i] = n.ID
	}
	return ids
}

func earlierBriefing(ctx context.Context, rc *thinker.Run, factsID, key, role string) (*note.Note, error) {
	notes, err := modelrun.Earlier(ctx, rc, factsID, key)
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		briefing, err := note.PayloadOf[kind.BriefingToday](n)
		if err != nil {
			return nil, err
		}
		if briefing.Role == role {
			return n, nil
		}
	}
	return nil, nil
}

type checkedAnswer = modelrun.Checked[jsontext.Value]

// askRoles asks for the roles at the same time and writes their briefings in the order of the roles.
func askRoles(ctx context.Context, rc *thinker.Run, facts thinker.Note[kind.NewsFacts], questions []roleQuestion) (written int, err error) {
	asks := make([]func(context.Context) (checkedAnswer, error), len(questions))
	for i, q := range questions {
		asks[i] = func(ctx context.Context) (checkedAnswer, error) { return q.ask(ctx, rc.Models) }
	}
	next := 0
	for answer, err := range rc.Models.Together(ctx, asks) {
		q := questions[next]
		next++
		what := fmt.Sprintf("Briefing of the day for %s against %s", q.persona.Payload.Title, facts.Payload.Compare)
		refuse := func(reason string) {
			rc.Reject(note.Rejection{What: "answer", Reason: reason, Kind: "briefing.today", Summary: what})
		}
		if errors.Is(err, llm.ErrRefused) { // one unusable answer must not cost the other role
			refuse(err.Error())
			continue
		}
		if err != nil {
			return written, err
		}
		if answer.Problem != "" {
			// what is left can only be check 5: the program gives every candidate that must have a tile its tile
			if problem := q.checks.refusal(answer.Answer); problem != "" {
				refuse("refused after one more request: " + problem)
				continue
			}
		}
		n, err := q.write(rc, facts, what, answer)
		if err != nil {
			return written, err
		}
		if n != nil {
			written++
		}
	}
	return written, nil
}

// ask sends the request of one role, and one more when the answer has a problem. It reads nothing from the board, so the
// roles can be asked at the same time.
func (q roleQuestion) ask(ctx context.Context, models *thinker.Models) (checkedAnswer, error) {
	user, err := prompt.JSON(q.sent)
	if err != nil {
		return checkedAnswer{}, err
	}
	system := systemPrompt(q.persona.Payload)
	return modelrun.AskChecked(ctx, func(ctx context.Context, extra string) (llm.Result, error) {
		return models.Claude(ctx, llm.ClaudeRequest{
			System: system, User: user + extra, Schema: q.checks.schema, MaxTokens: todayMaxTokens, Fake: func() any { return fakeToday(q.sent) },
		})
	}, q.checks.problem, todayAdvice)
}

// write emits the briefing of one role. The note is nil when the gate refused it.
func (q roleQuestion) write(rc *thinker.Run, facts thinker.Note[kind.NewsFacts], what string, checked checkedAnswer) (*note.Note, error) {
	answer, err := readAnswer(checked.Answer)
	if err != nil {
		return nil, err
	}
	tiles := leadFirst(tilesOf(answer, q.candidates), q.checks.leads)
	for i := range tiles {
		tiles[i].Type = tiles[i].Candidates[0]
	}
	role := q.persona.Payload.PersonaID
	briefing := kind.BriefingToday{
		Role: role, Compare: facts.Payload.Compare, Facts: facts.ID, Headline: answer.Headline, Detail: answer.Detail, Tiles: tiles,
		Model: checked.Result.Model, InputKey: q.key,
	}
	briefing.Mood, briefing.MoodReason = moodOf(tiles, q.candidates)
	briefing.Usual, briefing.LeftOut = q.withoutTile(answer.Usual, tiles)
	draft := rc.Draft("briefing.today", what+": "+answer.Headline, briefing, note.About("persona", role), aboutRepo(rc))
	n, err := rc.Emit(draft, thinker.From(facts.ID, q.persona.ID), thinker.WithPack(q.packIDs()...))
	if err != nil || n == nil {
		return nil, err
	}
	for _, id := range sortedSet(citedIn(tiles)) {
		rc.Relate(note.Relation{Src: n.ID, Dst: id, Type: note.Evidence})
	}
	return n, nil
}

func citedIn(tiles []kind.BriefingTile) []string {
	var ids []string
	for _, tile := range tiles {
		for _, row := range tile.Rows {
			if id := textOf(row.Note); id != "" {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// withoutTile sorts the candidate types that are in no tile, those the model called usual first. Usual is only what the facts
// call usual: a type the three tiles had no room for is not usual by that.
func (q roleQuestion) withoutTile(called []string, tiles []kind.BriefingTile) (usual, leftOut []string) {
	var seen []string
	for _, name := range slices.Concat(called, candidateTypes(q.candidates)) {
		inTile := slices.ContainsFunc(tiles, func(tile kind.BriefingTile) bool { return holds(tile, name) })
		if inTile || slices.Contains(seen, name) {
			continue
		}
		seen = append(seen, name)
		if slices.ContainsFunc(q.candidates, func(c kind.NewsCandidate) bool { return c.Type == name && c.Unusual }) {
			leftOut = append(leftOut, name)
		} else {
			usual = append(usual, name)
		}
	}
	return usual, leftOut
}
