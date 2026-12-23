package decisions

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/config"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

const (
	firstDraft    = "derived-pr-10" // the draft of the step, named after the first change it cites
	eventBusDraft = "derived-pr-30" // the draft of the change that reads like a decision
	stepMarker    = "step:commit:0a1b2c3d4e5f,pr:10,pr:20"
)

// request is the user text of adr.retro.
type request struct {
	Occasion     string                    `json:"occasion"`
	Pack         []prompt.Entry            `json:"pack"`
	PullRequests []string                  `json:"pull_requests"`
	Issues       []string                  `json:"issues"`
	Signals      map[string]map[string]any `json:"signals"`
	Known        []knownEntry              `json:"known"`
}

func requestOf(t *testing.T, c call) request {
	t.Helper()
	text, _, _ := strings.Cut(c.text, "\n\nYour previous answer was refused")
	return mustDecode[request](t, text)
}

func (r request) isStep() bool { return r.Occasion == stepOccasion }

func (r request) ids(kindName string) []string {
	var ids []string
	for _, entry := range r.Pack {
		if entry.Kind == kindName {
			ids = append(ids, entry.ID)
		}
	}
	return ids
}

func (r request) kinds() []string {
	var kinds []string
	for _, entry := range r.Pack {
		kinds = append(kinds, entry.Kind)
	}
	return kinds
}

// changeIDs returns the id of the note of every change in the pack, by change id.
func (r request) changeIDs(t *testing.T) map[string]string {
	t.Helper()
	ids := make(map[string]string)
	for _, entry := range r.Pack {
		if entry.Kind == "change" {
			ids[mustDecode[kind.Change](t, string(entry.Payload)).ChangeID] = entry.ID
		}
	}
	return ids
}

// answering sorts every change with sort and lets edit change the answers of adr.retro.
func answering(t *testing.T, sort func(text string) string, edit func(c call, r request, a retroAnswer) (any, error)) func(call, any) (any, error) {
	return func(c call, fake any) (any, error) {
		t.Helper()
		if c.purpose == "triage.change" {
			return map[string]llm.ChoiceAnswer{"sort": {Choice: sort(c.text), Confidence: 0.9}}, nil
		}
		answer, ok := fake.(retroAnswer)
		if !ok {
			t.Fatalf("got a fake answer of the type %T", fake)
		}
		if edit == nil {
			return answer, nil
		}
		return edit(c, requestOf(t, c), answer)
	}
}

func everything(string) string { return kind.SortArchitecture }

func nothing(string) string { return kind.SortNone }

func onlyTheMigration(text string) string {
	if strings.Contains(text, "Migrate") {
		return kind.SortArchitecture
	}
	return kind.SortNone
}

// onStep changes the first decision of the step.
func onStep(change func(r request, e *retroEntry)) func(call, request, retroAnswer) (any, error) {
	return func(_ call, r request, a retroAnswer) (any, error) {
		if r.isStep() {
			change(r, &a.Decisions[0])
		}
		return a, nil
	}
}

// retroBench is a bench that plays adr.retro behind triage.change.
type retroBench struct {
	*thinkertest.Bench

	g *gateway
}

func newRetroBench(t *testing.T, repo *config.Repo, sort func(string) string, edit func(call, request, retroAnswer) (any, error)) retroBench {
	t.Helper()
	bench, g := newBench(t, repo, answering(t, sort, edit))
	return retroBench{bench, g}
}

// play runs both thinkers behind the changes and the other stubs.
func (b retroBench) play(t *testing.T, changes []kind.Change, stubs ...thinker.Thinker) {
	t.Helper()
	b.Run(t, append(stubs, changesStub(decisionBody, changes...), triageChange{}, adrRetro{})...)
}

func step() thinker.Thinker { return driftStub(false, thinker.KeyFrames) }

func (b retroBench) calls() []call { return b.g.of(retroID) }

func (b retroBench) wantCalls(t *testing.T, want int) {
	t.Helper()
	if got := len(b.calls()); got != want {
		t.Errorf("got %d requests of adr.retro, want %d", got, want)
	}
}

func (b retroBench) wantDrafts(t *testing.T, want ...string) map[string]thinker.Note[kind.ADR] {
	t.Helper()
	notes := decisionNotes(t, b.Board)
	if got := slices.Sorted(maps.Keys(notes)); !slices.Equal(got, want) {
		t.Fatalf("got the decisions %q, want %q", got, want)
	}
	return notes
}

// markers returns the markers by their sort and their changes.
func (b retroBench) markers(t *testing.T) map[string]thinker.Note[kind.ADROccasion] {
	t.Helper()
	markers := make(map[string]thinker.Note[kind.ADROccasion])
	for _, n := range thinkertest.Notes[kind.ADROccasion](t, b.Board, "adr.occasion") {
		markers[n.Payload.Occasion+":"+strings.Join(n.Payload.Changes, ",")] = n
	}
	return markers
}

func (b retroBench) markerIDs(t *testing.T) []string {
	t.Helper()
	return thinker.IDs(thinkertest.Notes[kind.ADROccasion](t, b.Board, "adr.occasion"))
}

func (b retroBench) coverage(t *testing.T) kind.ADRCoverage {
	t.Helper()
	notes := thinkertest.Notes[kind.ADRCoverage](t, b.Board, "adr.coverage")
	if len(notes) != 1 {
		t.Fatalf("got %d notes about the coverage", len(notes))
	}
	return notes[0].Payload
}

// refusedNotes returns why entries of the last run were refused.
func (b retroBench) refusedNotes(t *testing.T) []string {
	t.Helper()
	var reasons []string
	for _, r := range lastRun(t, b.Board, retroID).Rejected {
		if r.What == "note" {
			reasons = append(reasons, r.Reason)
		}
	}
	slices.Sort(reasons)
	return reasons
}

func (b retroBench) wantStatus(t *testing.T, want board.RunStatus) board.Run {
	t.Helper()
	run := lastRun(t, b.Board, retroID)
	if run.Status != want {
		t.Errorf("the run is %s (%s), want %s", run.Status, run.Error, want)
	}
	return run
}

func containsAll(all, part []string) bool {
	return !slices.ContainsFunc(part, func(item string) bool { return !slices.Contains(all, item) })
}

func property(t *testing.T, c call, path ...string) map[string]any {
	t.Helper()
	data, err := prompt.JSON(c.schema)
	if err != nil {
		t.Fatal(err)
	}
	at := mustDecode[map[string]any](t, data)
	for _, name := range path {
		next, ok := at[name].(map[string]any)
		if !ok {
			t.Fatalf("the schema has no %s of %v", name, path)
		}
		at = next
	}
	return at
}

func enumOf(t *testing.T, c call, path ...string) []string {
	t.Helper()
	values, _ := property(t, c, path...)["enum"].([]any)
	var texts []string
	for _, value := range values {
		texts = append(texts, fmt.Sprint(value))
	}
	return texts
}
