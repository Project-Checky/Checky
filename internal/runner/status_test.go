package runner_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/reviews"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/status"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// withStatus follows the rounds of the bench in a file, and returns what a reader of the file sees.
func withStatus(t *testing.T, b *bench) (file *status.File, read func() status.State) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shop.status.json")
	file = status.New(path)
	b.options = func(o *runner.Options) { o.Status, o.Source = file, "watch" }
	return file, func() status.State {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var state status.State
		if err := json.Unmarshal(data, &state); err != nil {
			t.Fatal(err)
		}
		return state
	}
}

func TestTheStatusFileFollowsARound(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	file, read := withStatus(t, b)
	file.Update(func(s *status.State) { s.Interval, s.Phase, s.Error = new(60), new("fetching"), new("old") })
	var during, answered status.State
	m := derivesManifest("t.sorts", "persona", "")
	m.Type = thinker.DecisionModel
	sorts := thinkertest.Fake{Manifest: m, OnRun: func(ctx context.Context, rc *thinker.Run) error {
		during = read()
		rc.Progress(1, 4)
		_, err := rc.Models.Jev(ctx, llm.JevRequest{
			Questions: []llm.Question{{Name: "sort", Type: llm.Choice, Options: []llm.Option{{Name: "feature"}}}},
			Fake:      func() any { return map[string]any{"sort": llm.ChoiceAnswer{Choice: "feature", Confidence: 0.92}} },
		})
		answered = file.State()
		return err
	}}.Thinker()
	broken := derives("t.zbroken", "persona", "", func(context.Context, *thinker.Run) error { panic("boom") })
	b.play(t, personas("cto"), sorts, broken)

	if during.State != status.Running || during.Source != "watch" || during.Step != 2 || during.Steps != 3 || during.Round != 1 || during.Ran != 1 ||
		during.Phase != nil || during.Error != nil || *during.Interval != 60 || during.Current.Thinker != "t.sorts" || during.Current.Done != nil ||
		during.Last.Thinker != "t.feed" || during.Budget["anthropic"].LimitUSD == 0 {
		t.Errorf("under way: %+v", during)
	}
	if c := answered.Current; *c.Done != 1 || *c.Total != 4 || c.Calls != 1 || c.LastCall.Kind != "decision_model" || *c.LastCall.Answer != "sort = feature (0.92)" {
		t.Errorf("after an answer: %+v", c)
	}
	end := read()
	if end.State != status.Idle || end.Current != nil || end.FinishedAt == nil || end.Ran != 3 || end.Failed != 1 || len(end.Events) != 3 {
		t.Errorf("at the end: %+v", end)
	}
	if e := end.Events[2]; e.Status != "failed" || *e.Error != "panic: boom" || e.FrameKey != "repo" {
		t.Errorf("the event of a failed run: %+v", e)
	}
}

func TestARoundThatBreaksSaysWhy(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	_, read := withStatus(t, b)
	broken := thinkertest.Fake{Manifest: derivesManifest("t.broken", "persona", ""), OnFingerprint: func() any { panic("no idea") }}.Thinker()
	if _, err := b.runner(t, personas("cto"), broken).Run(t.Context()); err == nil {
		t.Fatal("the round did not break")
	}
	if s := read(); s.State != status.Failed || s.Current != nil || *s.Error != "t.broken in repo: fingerprint: panic: no idea" {
		t.Errorf("got %+v", s)
	}
	// what ran before is remembered with its round
	var rounds []runner.Round
	if _, err := b.board.Meta(t.Context(), board.MetaRounds, &rounds); err != nil || len(rounds) != 1 || rounds[0].FinishedAt == "" {
		t.Errorf("got %+v, %v", rounds, err)
	}
}

func TestTheLogNamesEveryRunAndTheWholeError(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	var log bytes.Buffer
	b.options = func(o *runner.Options) { o.Log = slog.New(slog.NewTextHandler(&log, nil)) }
	b.play(t, personas("cto"), derives("t.broken", "persona", "", func(context.Context, *thinker.Run) error { panic("boom") }))
	for _, want := range []string{
		`level=INFO msg="shop: round started by run, 2 thinkers, 4 frames, models fake"`, `msg="shop t.feed: run repo started, version 1.0.0, 0 input notes, models none"`,
		`msg="shop t.feed: run repo done in `, `level=ERROR msg="shop t.broken: run repo failed" error="panic: boom\ngoroutine`, `level=WARN msg="shop t.broken: run repo failed in `,
		`msg="shop: round by run ended, 2 runs, 1 not done, 0.0000 USD"`,
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("no %s in\n%s", want, log.String())
		}
	}
}

func TestARoundRemembersThatItFollowedTheVerdicts(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	review := func(line int) note.Draft {
		return note.Draft{
			Kind: "adr.review", Summary: "Verdict", Subjects: []note.Subject{note.About("adr", "a")}, ValidFrom: note.Always,
			Payload: map[string]any{"adr_id": "a", "verdict": "confirmed", "reviewer": "r", "at": note.Always, "line": line},
		}
	}
	writer := func(line int) thinker.Thinker { return feeds("t.reviews", "adr.review", review(line)) }
	behind := derives("t.behind", "adr.review", "metric.value", func(_ context.Context, rc *thinker.Run) error {
		_, err := rc.Emit(metric("m", 1))
		return err
	})
	further := thinkertest.Fake{Manifest: derivesManifest("t.further", "metric.value", "")}.Thinker()
	followed := func() int {
		t.Helper()
		var line int
		if _, err := b.board.Meta(t.Context(), reviews.MetaFollowed, &line); err != nil {
			t.Fatal(err)
		}
		return line
	}
	b.play(t, writer(3), behind, further, rules("a"))
	if followed() != 3 {
		t.Errorf("got %d", followed())
	}
	b.options = func(o *runner.Options) { o.Only = []string{"t.reviews", "t.behind"} }
	b.play(t, writer(4), behind, further, rules("a"))
	if followed() != 3 {
		t.Error("a round without all thinkers behind the reviews counts")
	}
	b.options = nil
	b.play(t, writer(5), derives("t.behind", "adr.review", "metric.value", func(context.Context, *thinker.Run) error { panic("x") }), further)
	if followed() != 3 {
		t.Error("a round with a failed thinker behind the reviews counts")
	}
	b.play(t, writer(5), behind, further)
	if followed() != 5 {
		t.Errorf("got %d", followed())
	}
}
