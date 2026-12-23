package runner_test

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// bench is a repository with a board, on which a test plays rounds.
type bench struct {
	repo    *config.Repo
	board   *board.Board
	gateway llm.Gateway
	options func(*runner.Options) // may be nil
}

func newBench(t *testing.T) *bench {
	t.Helper()
	repo := thinkertest.Repo(t, "shop")
	repo.QuarterlySince, repo.DailyLight = "", 0 // only the named snapshots
	return &bench{repo: repo, board: thinkertest.NewBoard(t), gateway: llm.Fake{}}
}

func registered(thinkers ...thinker.Thinker) []thinker.Registered {
	var out []thinker.Registered
	for _, th := range thinkers {
		out = append(out, thinker.Register(th, "test"))
	}
	return out
}

func (b *bench) runner(t *testing.T, thinkers ...thinker.Thinker) *runner.Runner {
	t.Helper()
	options := runner.Options{
		Repo: b.repo, Board: b.board, Thinkers: registered(thinkers...), Gateway: b.gateway, Env: thinkertest.NoEnv, DataDir: t.TempDir(),
	}
	if b.options != nil {
		b.options(&options)
	}
	r, err := runner.New(t.Context(), options)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// play runs one round.
func (b *bench) play(t *testing.T, thinkers ...thinker.Thinker) runner.Report {
	t.Helper()
	report, err := b.runner(t, thinkers...).Run(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return report
}

// outcomes are the thinker and the status of every line.
func outcomes(report runner.Report) []string {
	var out []string
	for _, line := range report.Lines {
		out = append(out, line.Thinker+" "+string(line.Status))
	}
	return out
}

func lineOf(t *testing.T, report runner.Report, id string) runner.Line {
	t.Helper()
	i := slices.IndexFunc(report.Lines, func(l runner.Line) bool { return l.Thinker == id })
	if i < 0 {
		t.Fatalf("%s did not run: %v", id, outcomes(report))
	}
	return report.Lines[i]
}

func equal[T comparable](t *testing.T, what string, got, want []T) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
}

// summaries of the current notes of a kind, sorted.
func (b *bench) summaries(t *testing.T, kindName string) []string {
	t.Helper()
	notes, err := b.board.Notes(t.Context(), board.Query{Kind: kindName})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range notes {
		out = append(out, n.Summary)
	}
	slices.Sort(out)
	return out
}

// sources are the summaries of the notes that a current note is derived from, sorted.
func (b *bench) sources(t *testing.T, summary string, typ note.RelationType) []string {
	t.Helper()
	notes, err := b.board.Notes(t.Context(), board.Query{})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, n := range notes {
		if n.Summary != summary {
			continue
		}
		relations, err := b.board.Outgoing(t.Context(), n.ID, board.RelationQuery{Type: typ})
		if err != nil {
			t.Fatal(err)
		}
		for _, rel := range relations {
			target, err := b.board.Get(t.Context(), rel.Dst)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, target.Summary)
		}
	}
	slices.Sort(out)
	return out
}

func (b *bench) runs(t *testing.T, id string) []board.Run {
	t.Helper()
	runs, err := b.board.Runs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(runs, func(r board.Run) bool { return id != "" && r.Thinker != id })
}

type snapshot = config.Snapshot

func openAgain(t *testing.T, path string) *board.Board {
	t.Helper()
	b, err := board.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := b.Close(); err != nil {
			t.Error(err)
		}
	})
	return b
}

// ---- small thinkers ----

func persona(id string) note.Draft {
	p := kind.New[kind.Persona]()
	p.PersonaID, p.Title, p.ImplicitQuestion = id, id, "What matters?"
	return note.Draft{
		Kind: "persona", Summary: "Persona " + id, Subjects: []note.Subject{note.About("persona", id)}, Payload: p, ValidFrom: note.Always,
	}
}

func rule(id string) note.Draft {
	return note.Draft{
		Kind: "rule", Summary: "Rule " + id, Subjects: []note.Subject{note.About("rule", id)}, ValidFrom: note.Always,
		Payload: map[string]any{"rule_id": id, "title": id, "type": "forbidden_dependency"},
	}
}

func metric(summary string, value float64, about ...note.Subject) note.Draft {
	if len(about) == 0 {
		about = []note.Subject{note.About("repo", "shop")}
	}
	return note.Draft{
		Kind: "metric.value", Summary: summary, Subjects: about, ValidFrom: note.Always,
		Payload: kind.MetricValue{Metric: "repo.files", Scope: "repo", Value: &value},
	}
}

// feeds writes the drafts as one feeder. It runs again when they change.
func feeds(id, kindName string, drafts ...note.Draft) thinker.Thinker {
	return thinkertest.Fake{
		Manifest:      thinker.Manifest{ID: id, Type: thinker.Feeder, Frame: note.RepoFrame, Produces: []string{kindName}, Sources: []string{"a test"}},
		OnFingerprint: func() any { return drafts },
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			for _, draft := range drafts {
				if _, err := rc.Emit(draft); err != nil {
					return err
				}
			}
			return nil
		},
	}.Thinker()
}

func personas(ids ...string) thinker.Thinker {
	var drafts []note.Draft
	for _, id := range ids {
		drafts = append(drafts, persona(id))
	}
	return feeds("t.feed", "persona", drafts...)
}

func rules(ids ...string) thinker.Thinker {
	var drafts []note.Draft
	for _, id := range ids {
		drafts = append(drafts, rule(id))
	}
	return feeds("t.rules", "rule", drafts...)
}

// derives is a thinker without a model that reads one kind and writes another.
func derives(id, from, to string, run func(ctx context.Context, rc *thinker.Run) error) thinker.Thinker {
	return thinkertest.Fake{Manifest: derivesManifest(id, from, to), OnRun: run}.Thinker()
}

func derivesManifest(id, from, to string) thinker.Manifest {
	m := thinker.Manifest{ID: id, Type: thinker.Deterministic, Level: 2, Frame: note.RepoFrame, Consumes: thinker.Needs(from)}
	if to != "" {
		m.Produces = []string{to}
	}
	return m
}

// counts writes how many notes of a kind there are.
func counts(from string) thinker.Thinker {
	return derives("t.count", from, "metric.value", func(ctx context.Context, rc *thinker.Run) error {
		notes, err := rc.RawInputs(ctx, from)
		if err != nil {
			return err
		}
		_, err = rc.Emit(metric(textOf(len(notes), from), float64(len(notes))))
		return err
	})
}

func textOf(count int, noun string) string {
	return string(rune('0'+count)) + " " + noun
}

// paid is a gateway that refuses some requests, is down for others, and counts the calls.
type paid struct {
	llm.Fake

	refuse, down []string
	onCall       func(user string) // may be nil
	calls        []string
}

func (g *paid) Claude(_ context.Context, r llm.ClaudeRequest) (llm.Result, error) {
	g.calls = append(g.calls, r.User)
	if g.onCall != nil {
		g.onCall(r.User)
	}
	cost := llm.Result{Data: jsontext.Value(`{"v":1}`), Model: "m", InputTokens: 40, CostUSD: 0.01}
	switch {
	case slices.Contains(g.down, r.User):
		return llm.Result{}, llm.Errorf(llm.ErrUnavailable, "the service is down")
	case slices.Contains(g.refuse, r.User):
		refused := llm.Errorf(llm.ErrRefused, "refused")
		refused.Paid = &cost
		return llm.Result{}, refused
	}
	return cost, nil
}

// asksPerPersona asks a model once per persona. It keeps the answers it has before it asks, as every model thinker does:
// a stop at one item must not hide the answers after it.
func asksPerPersona(change func(*thinker.Manifest)) thinker.Thinker {
	m := derivesManifest("t.items", "persona", "metric.value")
	m.Type = thinker.LLM
	if change != nil {
		change(&m)
	}
	return thinkertest.Fake{Manifest: m, OnRun: func(ctx context.Context, rc *thinker.Run) error {
		inputs, err := rc.Inputs[kind.Persona](ctx, "persona")
		if err != nil {
			return err
		}
		slices.SortFunc(inputs, func(a, b thinker.Note[kind.Persona]) int {
			return strings.Compare(a.Payload.PersonaID, b.Payload.PersonaID)
		})
		var missing []thinker.Note[kind.Persona]
		for _, p := range inputs {
			old, err := earlier(ctx, rc, p.Note)
			if err != nil {
				return err
			}
			if old == nil {
				missing = append(missing, p)
				continue
			}
			if err := rc.Keep(old); err != nil {
				return err
			}
		}
		for _, p := range missing {
			id := p.Payload.PersonaID
			_, err := rc.Models.Claude(ctx, llm.ClaudeRequest{System: "s", User: id, Schema: jsonschema.Object(), Fake: func() any { return struct{}{} }})
			if errors.Is(err, llm.ErrRefused) {
				rc.Reject(note.Rejection{What: "answer", Reason: err.Error(), Kind: "metric.value", Summary: id})
				continue
			}
			if err != nil {
				return err
			}
			if _, err := rc.Emit(metric("Answer for "+id, 1, p.Subjects...), thinker.From(p.ID)); err != nil {
				return err
			}
		}
		return nil
	}}.Thinker()
}

// earlier returns a note this thinker has derived from another one, in any run before.
func earlier(ctx context.Context, rc *thinker.Run, from *note.Note) (*note.Note, error) {
	relations, err := rc.Board.Incoming(ctx, from.ID, board.RelationQuery{Type: note.DerivedFrom, History: true})
	if err != nil {
		return nil, err
	}
	for _, rel := range relations {
		n, err := rc.Board.Get(ctx, rel.Src)
		if err != nil {
			return nil, err
		}
		if n.Thinker == rc.Manifest().ID {
			return n, nil
		}
	}
	return nil, nil
}
