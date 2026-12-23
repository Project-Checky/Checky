package ask

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/filelock"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/round"
	"github.com/Project-Checky/Checky/internal/round/roundtest"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/thinkers/answer"
	"github.com/Project-Checky/Checky/internal/view/viewtest"
)

// desk is a board with the notes of the stubs, and what a question needs to be asked there.
type desk struct {
	*roundtest.Shop

	asker Asker
	stubs viewtest.Stubs
}

func newDesk(t *testing.T) *desk {
	t.Helper()
	d := &desk{Shop: roundtest.New(t), stubs: viewtest.Stubs{Score: 0.42}}
	d.Repo.QuarterlySince = ""
	d.Setup.Thinkers = func() ([]thinker.Registered, error) {
		var all []thinker.Registered
		for _, th := range append(d.stubs.Thinkers(), answer.Thinkers()...) {
			all = append(all, thinker.Register(th, "test"))
		}
		return all, nil
	}
	d.analyse(t)
	if err := os.RemoveAll(d.Setup.Dirs.Results); err != nil {
		t.Fatal(err)
	}
	d.Said()
	d.asker = Asker{Setup: d.Setup, Repo: d.Repo, Board: d.Board, Export: true}
	return d
}

// analyse runs a round of these thinkers. Without a name all of them run.
func (d *desk) analyse(t *testing.T, only ...string) {
	t.Helper()
	err := round.WithBoard(t.Context(), d.Board, nil, func(b *board.Board) error {
		if err := b.SetMeta(t.Context(), board.MetaRepo, d.Repo.Name); err != nil {
			return err
		}
		r, err := d.Setup.WithDefaults().Runner(t.Context(), runner.Options{Repo: d.Repo, Board: b, Gateway: llm.Fake{}, Only: only})
		if err != nil {
			return err
		}
		report, err := r.Run(t.Context())
		if report.NotDone() > 0 {
			t.Errorf("the round did not finish: %+v", report.Lines)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (d *desk) ask(t *testing.T, q Question) *Result {
	t.Helper()
	var result *Result
	if err := d.asker.Ask(t.Context(), q, func(r *Result) error { result = r; return nil }); err != nil {
		t.Fatal(err)
	}
	return result
}

func payloadOf[T any](t *testing.T, n *note.Exported) T {
	t.Helper()
	var payload T
	if n == nil {
		t.Fatal("there is no note")
	}
	if err := json.Unmarshal(n.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	return payload
}

// answers returns the current answers of the board by the id of their question.
func (d *desk) answers(t *testing.T) map[string]string {
	t.Helper()
	found := make(map[string]string)
	for _, n := range thinkertest.Notes[kind.Answer](t, d.Read(t), "answer") {
		found[n.Payload.Question] = n.ID
	}
	return found
}

func ids(notes []*note.Note) []string {
	var out []string
	for _, n := range notes {
		out = append(out, n.ID)
	}
	return out
}

const cycleQuestion = "Which modules depend on each other in a cycle?"

func TestAnAnswerHoldsEverythingTheDashboardShows(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	out := d.ask(t, Question{Text: "  Which modules depend\non each other in a cycle? ", Persona: "engineer"})
	if out.Error != nil || out.Usage != (round.Usage{}) {
		t.Fatalf("got %v, %+v", out.Error, out.Usage)
	}
	const payload = `{"as_of":null,"intent":"question","persona":"engineer","saved":false,"scope":"","text":"` + cycleQuestion + `"}`
	q := out.Question
	if string(q.Payload) != payload || q.Kind != "question" || q.Thinker != "ask.cli" || q.Level != 0 ||
		!slices.Equal(q.Subjects, []note.Subject{note.About("persona", "engineer"), note.About("repo", "shop")}) {
		t.Errorf("the question is %+v with %s", q, q.Payload)
	}
	given := payloadOf[kind.Answer](t, out.Answer)
	if out.Answer.Thinker != answer.AgentID || given.Question != q.ID || given.Persona != "engineer" || len(given.Blocks) == 0 {
		t.Errorf("the answer is %+v", given)
	}
	var shown []string
	answersIt := false
	for _, r := range out.Relations {
		if r.Type == note.RelatesTo {
			shown = append(shown, r.Dst)
		}
		answersIt = answersIt || r.Src == out.Answer.ID && r.Dst == q.ID && r.Type == note.Answers
	}
	var notes []string
	for _, n := range out.Notes {
		notes = append(notes, n.ID)
	}
	slices.Sort(shown)
	if !answersIt || len(shown) == 0 || !slices.Equal(notes, slices.Compact(shown)) {
		t.Errorf("shown %q, notes %q", shown, notes)
	}

	text, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(text), `{"question":{"id":`) || !strings.HasSuffix(string(text), `"error":null,"usage":{"input_tokens":0,"output_tokens":0,"cost_usd":0}}`) {
		t.Errorf("got %s", text)
	}
	exported := d.ExportedNotes(t, "answer")
	if len(exported) != 1 || exported[0].ID != out.Answer.ID || !exported[0].Current {
		t.Errorf("the export has %+v", exported)
	}

	b := d.Read(t)
	var rounds []runner.Round
	if _, err := b.Meta(t.Context(), board.MetaRounds, &rounds); err != nil {
		t.Fatal(err)
	}
	runs, err := b.Runs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range runs {
		switch run.Thinker {
		case "ask.cli":
			if run.Type != "feeder" || run.Status != board.Done || !slices.Equal(run.OutputIDs, []string{q.ID}) {
				t.Errorf("the run of the question is %+v", run)
			}
		case answer.AgentID:
			// it overlaps other rounds, so it names its runs
			if last := rounds[len(rounds)-1]; last.Source != "ask" || run.OutputIDs != nil && !slices.Contains(last.Runs, run.ID) {
				t.Errorf("the round is %+v without the run %s", last, run.ID)
			}
		}
	}
}

func TestTwoQuestionsInARowBothStayCurrent(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	first := d.ask(t, Question{Text: cycleQuestion})
	second := d.ask(t, Question{Text: "Where is the hotspot in orders?"})
	want := map[string]string{first.Question.ID: first.Answer.ID, second.Question.ID: second.Answer.ID}
	if got := d.answers(t); len(got) != 2 || got[first.Question.ID] != want[first.Question.ID] || got[second.Question.ID] != want[second.Question.ID] {
		t.Errorf("got %v, want %v", got, want)
	}
	b := d.Read(t)
	questions, err := b.Notes(t.Context(), board.Query{Kind: "question"})
	if err != nil || len(questions) != 2 {
		t.Errorf("got %q, %v", ids(questions), err)
	}
	// the relations of the kept answer belong to the current run of the agent, so every read still follows them
	kept, err := b.Outgoing(t.Context(), first.Answer.ID, board.RelationQuery{})
	if err != nil || !slices.Equal(kept, first.Relations) {
		t.Errorf("the kept answer has %v, %v", kept, err)
	}
	if got := d.ExportedNotes(t, "question"); len(got) != 2 {
		t.Errorf("the export has %d questions", len(got))
	}
}

func TestAQuestionAnswersOnlyItself(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	first := d.ask(t, Question{Text: cycleQuestion, Saved: true})
	// a finding the first answer shows is replaced, and a question is on the board whose command was stopped
	d.stubs.Score = 0.43
	d.analyse(t, "s.feed", "s.snapshot")
	b, err := board.Open(t.Context(), d.Board)
	if err != nil {
		t.Fatal(err)
	}
	open, _, err := write(t.Context(), b, "shop", "2026-12-01T10:00:00Z", Question{Text: "Where is the hotspot in orders?"})
	if err := errors.Join(err, b.Close()); err != nil {
		t.Fatal(err)
	}

	second := d.ask(t, Question{Text: "What changed since March?"})
	if second.Error != nil {
		t.Fatal(*second.Error)
	}
	// the stale answer stays as it is and the open question stays open: the question paid for itself only
	got := d.answers(t)
	if len(got) != 2 || got[first.Question.ID] != first.Answer.ID || got[second.Question.ID] != second.Answer.ID {
		t.Errorf("got %v", got)
	}
	d.analyse(t, answer.AgentID) // the next round of the analysis
	got = d.answers(t)
	if len(got) != 3 || got[open.ID] == "" || got[first.Question.ID] == first.Answer.ID || got[second.Question.ID] != second.Answer.ID {
		t.Errorf("after a round: %v", got)
	}
}

func TestTextOfAnAnswer(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.asker.Export = false
	var text string
	show := func(r *Result) (err error) { text, err = r.Text(t.Context()); return err }
	q := Question{Text: "How is orders doing?", Scope: "module:orders", AsOf: new("2025-06-01"), Saved: true}
	if err := d.asker.Ask(t.Context(), q, show); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{
		"Question: How is orders doing?\nAnswer: How is orders doing? (persona ", "\n1. FindingList\n   - Fix ", " notes of metric.value {\"", "\ntokens in 0 out 0, cost 0.0000 USD\n",
	} {
		if !strings.Contains(text, part) {
			t.Errorf("%q is not in:\n%s", part, text)
		}
	}
	if _, err := os.Stat(d.Setup.Dirs.Results); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an export was written: %v", err)
	}
	questions := thinkertest.Notes[kind.Question](t, d.Read(t), "question")
	if len(questions) != 1 || !questions[0].Payload.Saved || questions[0].Payload.Scope != "module:orders" || *questions[0].Payload.AsOf != "2025-06-01" {
		t.Errorf("got %+v", questions)
	}
}

// answering is a gateway with one answer for every request to Claude. It keeps what was sent.
type answering struct {
	llm.Fake

	view string // "": the fake answer

	mu    sync.Mutex
	users []string
}

func (g *answering) Claude(ctx context.Context, r llm.ClaudeRequest) (llm.Result, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.users = append(g.users, r.User)
	if g.view == "" {
		return g.Fake.Claude(ctx, r)
	}
	data, err := json.Marshal(map[string]string{"view": g.view})
	return llm.Result{Data: data, Model: "fake-claude", Provider: "fake", InputTokens: 100, OutputTokens: 20, CostUSD: 0.1}, err
}

func TestAQuestionWithoutAnAnswerIsNoErrorOfTheCommand(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		models func(llm.Env) (llm.Gateway, error)
		want   []string // parts of the error
		answer bool     // the note that remembers the failure
		usage  round.Usage
	}{
		{"the models are off", func(llm.Env) (llm.Gateway, error) { return llm.Off{}, nil }, []string{"answer.agent skipped", "switched off"}, false, round.Usage{}},
		{"there is no key", func(llm.Env) (llm.Gateway, error) { return nil, llm.Errorf(llm.ErrUnavailable, "no key") }, []string{"no key"}, false, round.Usage{}},
		{
			"no usable view", func(llm.Env) (llm.Gateway, error) { return &answering{view: "not json"}, nil },
			[]string{"the view spec failed the check twice"}, true, round.Usage{InputTokens: 200, OutputTokens: 40, CostUSD: 0.2},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d := newDesk(t)
			d.asker.Setup.Models = tt.models
			var text string
			var out *Result
			err := d.asker.Ask(t.Context(), Question{Text: "What should we fix first?"}, func(r *Result) (err error) {
				out = r
				text, err = r.Text(t.Context())
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			if out.Error == nil || out.Question == nil || (out.Answer != nil) != tt.answer || out.Usage != tt.usage {
				t.Fatalf("got %+v", out)
			}
			for _, part := range tt.want {
				if !strings.Contains(*out.Error, part) {
					t.Errorf("%q is not in %q", part, *out.Error)
				}
			}
			if want := "Question: What should we fix first?\nNo answer: " + *out.Error + "\n"; text != want {
				t.Errorf("got %q", text)
			}
		})
	}
}

func TestAQuestionThatCannotBeAskedWritesNothing(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	before := readFile(t, d.Board)
	const badDate = "--as-of must be a valid date, YYYY-MM-DD or YYYY-MM-DDTHH:MM:SSZ"
	for _, tt := range []struct {
		name string
		q    Question
		want string
	}{
		{"an unknown persona", Question{Text: "a", Persona: "pirate"}, "unknown persona pirate, known: "},
		{"no text", Question{Text: " \n"}, "the question is empty"},
		{"no date", Question{Text: "a", AsOf: new("last week")}, badDate},
		{"an empty date", Question{Text: "a", AsOf: new("")}, badDate},
		{"a day that does not exist", Question{Text: "a", AsOf: new("2026-11-31")}, badDate},
		{"an hour that does not exist", Question{Text: "a", AsOf: new("2026-11-30T24:00:00Z")}, badDate},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := d.asker.Ask(t.Context(), tt.q, func(*Result) error { t.Error("it was answered"); return nil })
			if _, ok := errors.AsType[*round.InputError](err); !ok || !strings.HasPrefix(err.Error(), tt.want) {
				t.Errorf("got %v", err)
			}
		})
	}
	if readFile(t, d.Board) != before {
		t.Error("the board has changed")
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAskRequiresAnAnalysisOfTheRepository(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		prepare func(t *testing.T, d *desk, b *board.Board)
	}{
		{"an empty board", func(*testing.T, *desk, *board.Board) {}},
		{"a board with questions only", func(t *testing.T, _ *desk, b *board.Board) {
			t.Helper()
			err := errors.Join(b.SetMeta(t.Context(), board.MetaRepo, "shop"), b.SetMeta(t.Context(), board.MetaFrames, []note.Frame{note.WholeRepo()}))
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := write(t.Context(), b, "shop", "2026-12-01T10:00:00Z", Question{Text: "An earlier question"}); err != nil {
				t.Fatal(err)
			}
		}},
		{"the board of another repository", func(t *testing.T, d *desk, b *board.Board) {
			t.Helper()
			r, err := d.Setup.WithDefaults().Runner(t.Context(), runner.Options{Repo: d.Repo, Board: b, Gateway: llm.Fake{}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := r.Run(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := b.SetMeta(t.Context(), board.MetaRepo, "someone-else"); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			d := newDesk(t)
			d.asker.Board = filepath.Join(t.TempDir(), "other.sqlite")
			b, err := board.Open(t.Context(), d.asker.Board)
			if err != nil {
				t.Fatal(err)
			}
			tt.prepare(t, d, b)
			if err := b.Close(); err != nil {
				t.Fatal(err)
			}
			before := readFile(t, d.asker.Board)
			d.refuses(t, "No completed analysis for shop at "+d.asker.Board+". Run checky run for this repository first.")
			if readFile(t, d.asker.Board) != before {
				t.Error("the board has changed")
			}
			for _, suffix := range []string{"-wal", "-shm", ".lock"} {
				if _, err := os.Stat(d.asker.Board + suffix); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("%s is there: %v", suffix, err)
				}
			}
		})
	}
	t.Run("no board", func(t *testing.T) {
		t.Parallel()
		d := newDesk(t)
		folder := filepath.Join(t.TempDir(), "missing")
		d.asker.Board = filepath.Join(folder, "board.sqlite")
		d.refuses(t, "No completed analysis for shop at "+d.asker.Board+". Run checky run for this repository first.")
		if _, err := os.Stat(folder); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("not even a lock file may be written: %v", err)
		}
	})
}

func (d *desk) refuses(t *testing.T, want string) {
	t.Helper()
	err := d.asker.Ask(t.Context(), Question{Text: "What should we fix?"}, func(*Result) error { t.Error("it was answered"); return nil })
	if _, ok := errors.AsType[*round.NoAnalysisError](err); !ok || err.Error() != want {
		t.Errorf("got %v, want %s", err, want)
	}
}

// A rebuild or a restore holds the open lock while it moves the files: the question leaves them alone.
func TestAQuestionWhileTheFilesAreMovedOpensNothing(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	before := readFile(t, d.Board)
	lock, err := board.LockFiles(t.Context(), d.Board, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.refuses(t, "No completed analysis for shop at "+d.Board+" right now: its board is being set aside or put back.")
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	if readFile(t, d.Board) != before {
		t.Error("the board has changed")
	}
}

func TestAQuestionTakesTheRecordedFramesAfterTheBranchHasMoved(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	frames, head := viewtest.Frames(t, d.Read(t)), d.Git(t, "rev-parse", "main")
	d.Git(t, "update-ref", "refs/heads/main", head+"^")
	if out := d.ask(t, Question{Text: "What should we fix first?"}); out.Error != nil {
		t.Fatal(*out.Error)
	}
	if got := viewtest.Frames(t, d.Read(t)); !slices.Equal(got, frames) || d.Manifest(t).Head() != head {
		t.Errorf("the head of the export is %s", d.Manifest(t).Head())
	}
}

// A round holds the board lock while its thinker works, as long as a model call takes. Four questions at once are answered
// beside it, and none of them writes the export of a round in its middle (docs/adr/0290).
func TestQuestionsDoNotWaitForARoundWhoseThinkerIsWorking(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	thinking, stop := make(chan struct{}), make(chan struct{})
	slow := thinkertest.Fake{
		Manifest: thinker.Manifest{ID: "t.slow", Type: thinker.Feeder, Frame: note.RepoFrame, Produces: []string{"module.map"}, Sources: []string{"a test"}},
		OnRun: func(context.Context, *thinker.Run) error {
			close(thinking)
			<-stop
			return nil
		},
	}.Thinker()
	done := make(chan error, 1)
	go func() {
		done <- round.WithBoard(t.Context(), d.Board, nil, func(b *board.Board) error {
			r, err := d.Setup.WithDefaults().Runner(t.Context(), runner.Options{
				Repo: d.Repo, Board: b, Gateway: llm.Fake{}, Thinkers: []thinker.Registered{thinker.Register(slow, "test")}, RecordedFrames: true,
			})
			if err != nil {
				return err
			}
			report, err := r.Run(t.Context())
			if len(report.Lines) != 1 || report.NotDone() > 0 {
				t.Errorf("the round reports %+v", report)
			}
			return err
		})
	}()
	<-thinking

	questions := []string{"What is wrong in billing?", "Where are the hotspots?", "What changed since March?", cycleQuestion}
	results := make([]*Result, len(questions))
	var asking sync.WaitGroup
	for i, text := range questions {
		asking.Go(func() {
			err := d.asker.Ask(t.Context(), Question{Text: text}, func(r *Result) error { results[i] = r; return nil })
			if err != nil {
				t.Errorf("%s: %v", text, err)
			}
		})
	}
	asking.Wait()
	select {
	case err := <-done:
		t.Errorf("the round has ended before the questions: %v", err)
	default:
	}
	close(stop)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	warnings := d.Warnings()
	const skipped = "Export skipped: another command works on shop now. checky watch writes the export with its next round, or run checky export shop."
	if want := slices.Repeat([]string{skipped}, len(questions)); !slices.Equal(warnings, want) {
		t.Errorf("warned %q", warnings)
	}
	if _, err := os.Stat(d.Exported("manifest.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an export was written: %v", err)
	}
	got := d.answers(t)
	for i, r := range results {
		if r == nil || r.Error != nil {
			t.Errorf("%s: got %+v", questions[i], r)
		} else if got[r.Question.ID] != r.Answer.ID {
			t.Errorf("%s: the current answer is %q, not %s", questions[i], got[r.Question.ID], r.Answer.ID)
		}
	}
	runs, err := d.Read(t).Runs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range runs {
		if run.Status == board.Running {
			t.Errorf("a run is left: %+v", run)
		}
	}
}

// The dashboard shows the answer when it is handed over and does not wait for the export (docs/adr/0299).
func TestTheAnswerComesBeforeTheExport(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	path, err := filelock.ExportPath(d.Setup.Dirs.Results, "shop")
	if err != nil {
		t.Fatal(err)
	}
	lock, err := filelock.Try(path)
	if err != nil || lock == nil {
		t.Fatalf("got %v, %v", lock, err)
	}
	shown, done := make(chan *Result, 1), make(chan error, 1)
	go func() {
		done <- d.asker.Ask(t.Context(), Question{Text: "Where are the hotspots?"}, func(r *Result) error { shown <- r; return nil })
	}()
	out := <-shown
	select {
	case err := <-done:
		t.Fatalf("the export did not wait for its lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := d.ExportedNotes(t, "answer"); len(got) != 1 || got[0].ID != out.Answer.ID {
		t.Errorf("the export has %+v", got)
	}
}

func TestTheAgentIsRegisteredOnABoardWithoutIt(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	b, err := board.Open(t.Context(), d.Board)
	if err != nil {
		t.Fatal(err)
	}
	earlier := []string{"ask.cli", "existing.thinker", "s.feed", "s.snapshot"}
	if err := errors.Join(b.SetMeta(t.Context(), board.MetaThinkers, earlier), b.Close()); err != nil {
		t.Fatal(err)
	}
	if out := d.ask(t, Question{Text: "What should we fix first?"}); out.Error != nil {
		t.Fatal(*out.Error)
	}
	var thinkers []string
	if _, err := d.Read(t).Meta(t.Context(), board.MetaThinkers, &thinkers); err != nil {
		t.Fatal(err)
	}
	if want := slices.Concat(earlier, []string{answer.AgentID}); !slices.Equal(thinkers, want) {
		t.Errorf("got %q, want %q", thinkers, want)
	}
}

func TestOwnerAndPageAreStoredWithTheQuestion(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	models := &answering{}
	d.asker.Setup.Models = func(llm.Env) (llm.Gateway, error) { return models, nil }
	const page = "Page \"briefing\" at /shop\nIn view:\n- Ranked findings: orders cycle | 3 modules"
	out := d.ask(t, Question{Text: "What does this chart show?", Owner: "-abc_123", Context: "\x00\t" + page + "\r\n"})
	if got := payloadOf[kind.Question](t, out.Question); got.Owner != "-abc_123" || got.Context != page {
		t.Errorf("got %+v", got)
	}
	if len(models.users) != 1 || !strings.HasSuffix(models.users[0], page) || !strings.Contains(models.users[0], "\n\n## What the user sees on the page\n\n") {
		t.Errorf("the prompt is %q", models.users)
	}
}

func TestCleanContext(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, page, want string }{
		{"lines stay", "a\nb", "a\nb"},
		{"control characters", "a\x00\x01\tb\x7f\r\nc", "a b \nc"},
		{"cut in characters, no blank at the end", "\u00e9" + strings.Repeat("x", 3998) + " " + strings.Repeat("y", 1000), "\u00e9" + strings.Repeat("x", 3998)},
		{"nothing", " \n ", ""},
	} {
		if got := cleanContext(tt.page); got != tt.want {
			t.Errorf("%s: got %q", tt.name, got)
		}
	}
}

// A date the check of the command refuses today can be on the board. It does not stop later questions.
func TestAnInvalidDateOnTheBoardDoesNotStopLaterQuestions(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	b, err := board.Open(t.Context(), d.Board)
	if err != nil {
		t.Fatal(err)
	}
	asked, refused, err := write(t.Context(), b, "shop", "2026-12-01T10:00:00Z", Question{Text: "What is wrong in billing?", AsOf: new("2026-11-31")})
	if err := errors.Join(err, b.Close()); err != nil || asked == nil || refused != "" {
		t.Fatalf("got %v, %q, %v", asked, refused, err)
	}
	if out := d.ask(t, Question{Text: "Which files are hotspots?"}); out.Error != nil || out.Answer == nil {
		t.Errorf("got %+v", out)
	}
}

// A ranked finding is replaced and the agent does not run, as with --only: the export still holds the finding the answer
// shows, marked as no longer current.
func TestTheExportMarksWhatAStaleAnswerStillShows(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	asked := d.ask(t, Question{Text: cycleQuestion})
	d.stubs.Score = 0.43
	d.analyse(t, "s.feed", "s.snapshot")
	exporter, err := d.Setup.Exporter()
	if err != nil {
		t.Fatal(err)
	}
	err = round.WithBoard(t.Context(), d.Board, nil, func(b *board.Board) error {
		_, err := exporter.Export(t.Context(), d.Repo, b, nil)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var stale []roundtest.ExportedNote
	ranked := d.ExportedNotes(t, "finding.ranked")
	for _, n := range ranked {
		if !n.Current {
			stale = append(stale, n)
		}
	}
	if len(ranked) != 5 || len(stale) != 1 || payloadOf[kind.FindingRanked](t, &stale[0].Exported).Score != 0.42 {
		t.Fatalf("%d ranked findings, %d of them stale", len(ranked), len(stale))
	}
	answers := d.ExportedNotes(t, "answer")
	if len(answers) != 1 || !answers[0].Current || answers[0].ID != asked.Answer.ID || !strings.Contains(string(answers[0].Payload), stale[0].ID) {
		t.Errorf("got %+v", answers)
	}
}
