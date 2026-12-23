package team

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/recordedtest"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// counting is the fake gateway. It remembers the states that were sent, and may replace an answer.
type counting struct {
	llm.Gateway

	states []string
	answer func(state string, data jsontext.Value) jsontext.Value
}

func (g *counting) Jev(ctx context.Context, request llm.JevRequest) (llm.Result, error) {
	state := fmt.Sprint(request.State)
	g.states = append(g.states, state)
	result, err := g.Gateway.Jev(ctx, request)
	if err == nil && g.answer != nil {
		result.Data = g.answer(state, result.Data)
	}
	return result, err
}

// furious is an answer that is none of the options, for the texts with a word in it.
func furious(about string) func(string, jsontext.Value) jsontext.Value {
	return func(state string, data jsontext.Value) jsontext.Value {
		if strings.Contains(state, about) {
			return jsontext.Value(`{"tone": {"choice": "furious", "confidence": 0.9}, "thanks": {"noul": 0.1}}`)
		}
		return data
	}
}

// comments returns the recorded comments of the example by their id.
func comments(t *testing.T) map[string]note.Draft {
	t.Helper()
	recorded, err := recordedtest.ReadGolden("shop", recordedtest.Fake)
	if err != nil {
		t.Fatal(err)
	}
	found := make(map[string]note.Draft)
	for _, n := range recorded.Notes {
		if n.Kind == "github.comment" {
			p, err := note.PayloadOf[kind.PullComment](n)
			if err != nil {
				t.Fatal(err)
			}
			found[p.CommentID] = note.Draft{
				Kind: n.Kind, Summary: n.Summary, Subjects: n.Subjects, Payload: p, ValidFrom: n.ValidFrom, Locator: n.Locator,
			}
		}
	}
	if len(found) == 0 {
		t.Fatal("the example has no comment")
	}
	return found
}

func withText(t *testing.T, draft note.Draft, id, text string) note.Draft {
	t.Helper()
	p, ok := draft.Payload.(kind.PullComment)
	if !ok {
		t.Fatalf("payload %T", draft.Payload)
	}
	p.CommentID, p.Text = id, text
	draft.Payload = p
	return draft
}

// askTones runs tone.comment on the comments, on a board that may hold an earlier round.
func askTones(t *testing.T, bench *thinkertest.Bench, given map[string]note.Draft) runner.Report {
	t.Helper()
	next := thinkertest.NewBench(t, bench.Repo)
	next.Board, next.Gateway = bench.Board, bench.Gateway
	for _, id := range slices.Sorted(maps.Keys(given)) {
		next.Give("repo", given[id])
	}
	return next.Run(t, toneComment{})
}

func tonesOf(t *testing.T, b *board.Board) map[string]kind.CommentTone {
	t.Helper()
	ids := make(map[string]string)
	for _, n := range thinkertest.Notes[kind.PullComment](t, b, "github.comment") {
		ids[n.ID] = n.Payload.CommentID
	}
	found := make(map[string]kind.CommentTone)
	for _, n := range thinkertest.Notes[kind.CommentTone](t, b, "comment.tone") {
		found[ids[n.Payload.Comment]] = n.Payload
	}
	return found
}

func toneBench(t *testing.T, answer func(string, jsontext.Value) jsontext.Value) (*thinkertest.Bench, *counting) {
	t.Helper()
	bench, gateway := thinkertest.NewBench(t, thinkertest.Repo(t, "shop")), &counting{Gateway: llm.Fake{}, answer: answer}
	bench.Gateway = gateway
	return bench, gateway
}

func checkLine(t *testing.T, report runner.Report, status board.RunStatus, rejected int) {
	t.Helper()
	if len(report.Lines) != 1 || report.Lines[0].Status != status || report.Lines[0].Rejected != rejected {
		t.Fatalf("got %+v, want %s with %d refused", report.Lines, status, rejected)
	}
}

func TestEachCommentGetsAToneAndTheSameTextIsAskedOnce(t *testing.T) {
	t.Parallel()
	bench, gateway := toneBench(t, nil)
	given := comments(t)
	checkLine(t, askTones(t, bench, given), board.Done, 0)
	found := tonesOf(t, bench.Board)
	equal(t, "comments", slices.Sorted(maps.Keys(found)), slices.Sorted(maps.Keys(given)))
	said := func(id string) [3]any { return [3]any{found[id].Tone, *found[id].Confidence, *found[id].Thanks} }
	equal(t, "thanks", said("c10-thanks"), [3]any{"warm", 0.8, 0.9})
	equal(t, "harsh", said("c10-harsh"), [3]any{"tense", 0.8, 0.1})
	equal(t, "lgtm", said("c12-lgtm"), [3]any{"neutral", 0.8, 0.1})
	review := found["c10-review"]
	equal(t, "review", [3]any{review.Number, review.MergedAt, review.Model}, [3]any{10, "2025-04-07T10:00:00Z", "fake-jev"})
	// LGTM on a dozen pull requests is one call; the four texts of #10 are one each
	equal(t, "calls", len(gateway.states), 5)
	// the model reads the text and the sort of comment, and nothing that names a person or a pull request
	for _, state := range gateway.states {
		var sent map[string]string
		if err := json.Unmarshal([]byte(state), &sent); err != nil {
			t.Fatal(err)
		}
		equal(t, "state", slices.Sorted(maps.Keys(sent)), []string{"text", "type"})
		for _, login := range []string{"ada", "ben", "cem"} {
			if slices.Contains(strings.FieldsFunc(strings.ToLower(state), func(r rune) bool { return r < 'a' || r > 'z' }), login) {
				t.Errorf("%s names %s", state, login)
			}
		}
	}
	for _, n := range thinkertest.Notes[kind.CommentTone](t, bench.Board, "comment.tone") {
		sources, err := bench.Board.Outgoing(t.Context(), n.ID, board.RelationQuery{Type: note.DerivedFrom})
		if err != nil {
			t.Fatal(err)
		}
		if n.Level != 2 || len(sources) != 1 || sources[0].Dst != n.Payload.Comment {
			t.Errorf("note %+v, sources %v", n.Note, sources)
		}
	}
}

func TestAnAnswerIsKeptAndAnEditedCommentAsksOnce(t *testing.T) {
	t.Parallel()
	bench, gateway := toneBench(t, nil)
	given := comments(t)
	checkLine(t, askTones(t, bench, given), board.Done, 0)
	ids := func() []string {
		var ids []string
		for _, n := range thinkertest.Notes[kind.CommentTone](t, bench.Board, "comment.tone") {
			ids = append(ids, n.ID)
		}
		return ids
	}
	before := ids()

	// a new reaction does not change the comment notes
	if report := askTones(t, bench, given); len(report.Lines) > 0 {
		t.Errorf("runs %+v", report.Lines)
	}
	equal(t, "calls for the same comments", len(gateway.states), 5)

	given["c10-harsh"] = withText(t, given["c10-harsh"], "c10-harsh", "Could the order be read once?")
	checkLine(t, askTones(t, bench, given), board.Done, 0)
	equal(t, "calls", len(gateway.states), 5+1)
	equal(t, "tone", tonesOf(t, bench.Board)["c10-harsh"].Tone, "neutral")
	after := ids()
	kept := slices.DeleteFunc(slices.Clone(before), func(id string) bool { return !slices.Contains(after, id) })
	equal(t, "kept", len(kept), len(before)-1)
}

func TestAnUnusableAnswerIsRefusedAndTheOthersStay(t *testing.T) {
	t.Parallel()
	bench, _ := toneBench(t, furious("nonsense"))
	checkLine(t, askTones(t, bench, comments(t)), board.Partial, 1)
	found := tonesOf(t, bench.Board)
	if _, harsh := found["c10-harsh"]; harsh || found["c10-thanks"].Tone != "warm" {
		t.Errorf("tones %+v", found)
	}
}

func TestWithoutModelsNoToneIsWritten(t *testing.T) {
	t.Parallel()
	bench, _ := toneBench(t, nil)
	bench.Gateway = llm.Off{}
	checkLine(t, askTones(t, bench, comments(t)), board.Skipped, 0)
	equal(t, "tones", len(tonesOf(t, bench.Board)), 0)
}

func TestARefusedTextIsNotAskedAgainInTheSameRun(t *testing.T) {
	t.Parallel()
	bench, gateway := toneBench(t, furious("LGTM"))
	given := comments(t)
	given["c-again"] = withText(t, given["c12-lgtm"], "c-again", "LGTM")
	same := 0
	for _, draft := range given {
		if p, ok := draft.Payload.(kind.PullComment); ok && p.Text == "LGTM" {
			same++
		}
	}
	if same < 2 {
		t.Fatalf("%d comments with the same text", same)
	}
	checkLine(t, askTones(t, bench, given), board.Partial, same)
	equal(t, "calls", len(gateway.states), 5)
}

func TestFakeTone(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"Thanks!": toneWarm, "I appreciate-d it": toneWarm, "appreciatedly": toneWarm, "Greatest": toneNeutral,
		"Great, but lazy": toneTense, "Why again?": toneTense, "again": toneNeutral, "\u00e9love": toneNeutral,
	} {
		answer, ok := fakeTone(text)["tone"].(llm.ChoiceAnswer)
		if !ok || answer.Choice != want {
			t.Errorf("%s: got %v, want %s", text, answer, want)
		}
	}
}
