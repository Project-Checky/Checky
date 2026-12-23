// Package viewtest gives the tests of the reading side (views, retrieval, answer.agent, checky ask) a board to read.
//
// A Stage is a small board: stubs write what the feeders and detectors write, exactly as the schemas of the kinds
// describe it. Recorded is the board of a whole recorded round.
package viewtest

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/recordedtest"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/textutil"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// The files the stubs write about, and the dates of the two snapshots of a stage.
const (
	OrderService   = "server/src/main/java/com/example/shop/orders/service/OrderService.java"
	InvoiceService = "server/src/main/java/com/example/shop/billing/InvoiceService.java"
	T0             = "2025-02-10T10:00:00Z"
	Head           = "2026-10-05T10:00:00Z"
)

// Recorded returns the board of the recorded round with the fake models over an example repository.
func Recorded(tb testing.TB, example string) *board.Board {
	tb.Helper()
	folder := tb.TempDir()
	if err := recordedtest.CloneFor(tb.Context(), example, recordedtest.Fake, folder); err != nil {
		tb.Fatal(err)
	}
	path := filepath.Join(folder, "board.sqlite")
	if _, err := (recordedtest.Play{Example: example, Variant: recordedtest.Fake, Clones: folder, Board: path}).Run(tb.Context()); err != nil {
		tb.Fatal(err)
	}
	b, err := board.OpenReadOnly(tb.Context(), path)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = b.Close() })
	return b
}

// Frames returns the frames of the last round on a board.
func Frames(tb testing.TB, b *board.Board) []note.Frame {
	tb.Helper()
	var frames []note.Frame
	if _, err := b.Meta(tb.Context(), board.MetaFrames, &frames); err != nil {
		tb.Fatal(err)
	}
	return frames
}

// Frame returns the frame with a label.
func Frame(tb testing.TB, b *board.Board, label string) note.Frame {
	tb.Helper()
	for _, f := range Frames(tb, b) {
		if f.Label == label {
			return f
		}
	}
	tb.Fatalf("no frame has the label %s", label)
	return note.Frame{}
}

// Question is a question on the board. A nil Text is the implicit question of the persona.
type Question struct {
	kind.Question

	Asked string
}

// Draft returns the note of the question.
func (q Question) Draft(repo string) note.Draft {
	text := "the question of the persona"
	if q.Text != nil {
		text = *q.Text
	}
	var about []note.Subject
	if q.Persona != "" {
		about = append(about, note.About("persona", q.Persona))
	}
	return note.Draft{
		Kind: "question", Summary: "Question: " + text, Subjects: append(about, note.About("repo", repo)), Payload: q.Question, ValidFrom: q.Asked,
	}
}

// Ask returns a question somebody typed.
func Ask(text, asked, persona string) Question {
	return Question{Question: kind.Question{Text: &text, Persona: persona, Intent: "question"}, Asked: asked}
}

// Stubs is what the stubs write.
type Stubs struct {
	Questions []Question
	// Score is the score of the first finding, 0 for 0.42. Another value replaces the ranked finding.
	Score float64
	// Bump is added to every metric. Another value replaces the metrics and nothing else.
	Bump float64
}

// Stage runs the stubs, and thinkers behind them, on a board of its own with the snapshots t0 and head.
type Stage struct {
	Repo     *config.Repo
	Board    *board.Board
	Gateway  llm.Gateway // Fake, unless a test sets another one
	Question string      // as for a round of checky ask
	Env      llm.Env
}

// NewStage returns a stage over the example repository shop.
func NewStage(tb testing.TB) *Stage {
	tb.Helper()
	repo := thinkertest.Repo(tb, "shop")
	repo.QuarterlySince = ""
	return &Stage{Repo: repo, Board: thinkertest.NewBoard(tb), Gateway: llm.Fake{}, Env: thinkertest.NoEnv}
}

// Run plays one round and returns what the runner reports about the thinkers behind the stubs.
func (s *Stage) Run(tb testing.TB, stubs Stubs, behind ...thinker.Thinker) runner.Report {
	tb.Helper()
	if stubs.Score == 0 {
		stubs.Score = 0.42
	}
	report := s.RunOnly(tb, append(stubs.Thinkers(), behind...)...)
	lines := report.Lines[:0:0]
	for _, line := range report.Lines {
		if line.Thinker != feedID && line.Thinker != snapshotID {
			lines = append(lines, line)
		} else if line.Status != board.Done || line.Rejected > 0 {
			tb.Fatalf("a stub was refused: %+v", line)
		}
	}
	report.Lines = lines
	return report
}

// RunOnly plays one round of just these thinkers.
func (s *Stage) RunOnly(tb testing.TB, thinkers ...thinker.Thinker) runner.Report {
	tb.Helper()
	var catalogue []thinker.Registered
	for _, t := range thinkers {
		catalogue = append(catalogue, thinker.Register(t, "test"))
	}
	r, err := runner.New(tb.Context(), runner.Options{
		Repo: s.Repo, Board: s.Board, Thinkers: catalogue, Gateway: s.Gateway, Env: s.Env, DataDir: tb.TempDir(), Question: s.Question,
	})
	if err != nil {
		tb.Fatal(err)
	}
	report, err := r.Run(tb.Context())
	if err != nil {
		tb.Fatal(err)
	}
	return report
}

const feedID, snapshotID = "s.feed", "s.snapshot"

// Feed returns the stub of the repo frame, for a round without the stub of the snapshots: a module map, personas, a
// documented decision and the questions.
func (s Stubs) Feed() thinker.Thinker {
	return thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: feedID, Type: thinker.Feeder, Frame: note.RepoFrame, Produces: []string{"module.map", "persona", "adr", "question"},
		},
		OnFingerprint: func() any { return s.Questions },
		OnRun: func(_ context.Context, rc *thinker.Run) error {
			drafts := []note.Draft{{
				Kind: "module.map", Summary: "Files map to modules by their package under com.example.shop.",
				Subjects: []note.Subject{note.About("repo", rc.Repo.Name)}, ValidFrom: note.Always,
				Payload: map[string]any{"patterns": []any{map[string]any{"pattern": "server/src/main/java/com/example/shop/{module}/**"}}},
			}}
			for _, p := range [][2]string{
				{"cto", "What do I have to raise with my team?"}, {"engineer", "How does the system hang together?"},
			} {
				drafts = append(drafts, note.Draft{
					Kind: "persona", Summary: "Persona " + p[0] + " asks: " + p[1], Subjects: []note.Subject{note.About("persona", p[0])},
					ValidFrom: note.Always, Payload: map[string]any{"persona_id": p[0], "title": p[0], "implicit_question": p[1]},
				})
			}
			drafts = append(drafts, note.Draft{
				Kind: "adr", Summary: "Decision ADR-0001: modules talk to each other only through their api package.",
				Subjects: []note.Subject{note.About("adr", "ADR-0001")}, ValidFrom: "2024-03-01T00:00:00Z",
				Payload: map[string]any{
					"adr_id": "ADR-0001", "title": "Modules talk through api", "origin": "documented", "date": "2024-03-01",
					"decision": "Other modules use only api, domain and dto.", "path": "docs/adr/0001-modules-talk-through-api.md",
				},
			})
			for _, q := range s.Questions {
				drafts = append(drafts, q.Draft(rc.Repo.Name))
			}
			for _, draft := range drafts {
				if _, err := rc.Emit(draft); err != nil {
					return err
				}
			}
			return nil
		},
	}.Thinker()
}

// Thinkers returns all stubs, for a test that runs a catalogue of its own.
func (s Stubs) Thinkers() []thinker.Thinker { return []thinker.Thinker{s.Feed(), s.snapshot()} }

// snapshot writes per snapshot two metrics per module and two ranked findings with their candidates and one code span.
func (s Stubs) snapshot() thinker.Thinker {
	return thinkertest.Fake{
		Manifest: thinker.Manifest{
			ID: snapshotID, Type: thinker.Deterministic, Level: 2, Stage: 2, Frame: note.SnapshotFrame, Consumes: thinker.Needs("module.map"),
			Produces: []string{"metric.value", "finding.candidate", "code.span", "finding.ranked"},
		},
		OnFingerprint: func() any { return []float64{s.Score, s.Bump} },
		OnRun:         func(_ context.Context, rc *thinker.Run) error { return s.writeSnapshot(rc) },
	}.Thinker()
}

func (s Stubs) writeSnapshot(rc *thinker.Run) error {
	metrics, err := s.writeMetrics(rc)
	if err != nil {
		return err
	}
	cycle, err := rc.Emit(finding(rc, "Modules billing and orders depend on each other in a cycle.", "cycle.module:billing|orders", map[string]any{
		"detector": "cycle.module", "category": "architecture", "title": "Cycle between billing and orders",
		"measures":        map[string]any{"modules": 2, "weakest_edge": "billing->orders"},
		"locations":       []any{map[string]any{"path": InvoiceService, "start": 3, "end": 3, "role": "import that closes the cycle"}},
		"graph_selectors": []string{"billing->orders", "orders->billing"}, "modules": []string{"billing", "orders"}, "files": []string{InvoiceService},
	}, note.About("module", "billing"), note.About("module", "orders")), thinker.From(metrics...))
	if err != nil {
		return err
	}
	draft := rc.Draft("code.span", "Line 3 of InvoiceService.java imports the order service.", map[string]any{
		"path": InvoiceService, "start": 3, "end": 3, "text": "import com.example.shop.orders.service.OrderService;",
		"language": "java", "commit": rc.Frame.Commit, "role": "import that closes the cycle",
	}, note.About("file", InvoiceService))
	draft.Locator = &note.Locator{Commit: rc.Frame.Commit, Path: InvoiceService, Start: 3, End: 3}
	span, err := rc.Emit(draft)
	if err != nil {
		return err
	}
	rc.Relate(note.Relation{Src: cycle.ID, Dst: span.ID, Type: note.Evidence})
	hotspot, err := rc.Emit(finding(rc, "OrderService.java is complex and changes often.", "hotspot:"+OrderService, map[string]any{
		"detector": "hotspot", "category": "change_risk", "title": "Hotspot OrderService.java",
		"measures": map[string]any{"hotspot": 0.97}, "modules": []string{"orders"}, "files": []string{OrderService},
	}, note.About("file", OrderService), note.About("module", "orders")), thinker.From(metrics...))
	if err != nil {
		return err
	}
	for i, ranked := range []struct {
		of              *note.Note
		detector, title string
		score           float64
	}{
		{cycle, "cycle.module", "Cycle between billing and orders", s.Score}, {hotspot, "hotspot", "Hotspot OrderService.java", 0.2},
	} {
		if _, err := rc.Emit(rc.Draft("finding.ranked", "Fix "+textutil.Number(float64(i+1))+": "+ranked.title+".", map[string]any{
			"finding": ranked.of.ID, "finding_key": ranked.of.FindingKey, "detector": ranked.detector, "title": ranked.title,
			"rank": i + 1, "score": ranked.score,
			"factors": map[string]any{"severity": 0.9, "reach": 0.5, "activity": 0.5, "confidence": 1},
		}, ranked.of.Subjects...), thinker.From(ranked.of.ID)); err != nil {
			return err
		}
	}
	return nil
}

func (s Stubs) writeMetrics(rc *thinker.Run) (ids []string, err error) {
	rise, trend := 0.0, "flat"
	if rc.Frame.Label == "head" {
		rise, trend = 0.25, "up"
	}
	for _, module := range []struct {
		name        string
		instability float64
	}{{"billing", 0.5}, {"orders", 0.25}} {
		instability := module.instability + s.Bump + rise
		about := note.About("module", module.name)
		for _, draft := range []note.Draft{
			rc.Draft("metric.value", "Module "+module.name+" has an instability of "+textutil.Float(instability)+".", map[string]any{
				"metric": "module.instability", "scope": "module", "value": instability, "details": map[string]any{"ca": 1, "ce": 1}, "trend": trend,
			}, about),
			rc.Draft("metric.value", "Module "+module.name+" is used by 1 other module.", map[string]any{
				"metric": "module.fan_in", "scope": "module", "value": 1 + s.Bump,
			}, about),
		} {
			n, err := rc.Emit(draft)
			if err != nil {
				return nil, err
			}
			ids = append(ids, n.ID)
		}
	}
	return ids, nil
}

func finding(rc *thinker.Run, summary, key string, payload map[string]any, about ...note.Subject) note.Draft {
	draft := rc.Draft("finding.candidate", summary, payload, about...)
	draft.FindingKey = key
	return draft
}
