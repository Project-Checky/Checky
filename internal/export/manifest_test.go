package export

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

func TestSizeOfHead(t *testing.T) {
	t.Parallel()
	frames := []note.Frame{
		note.WholeRepo(),
		{Type: note.SnapshotFrame, Label: "head", Commit: "h", Date: "2026-02"},
		{Type: note.SnapshotFrame, Label: "t0", Commit: "t", Date: "2025-02"},
		{Type: note.SnapshotFrame, Label: "later", Commit: "l", Date: "2026-03", Light: true},
	}
	java := map[string]map[string]int{"java": {"files": 2, "bytes": 803, "test": 1}, "go": {"files": 1, "bytes": 4}}
	for _, tt := range []struct {
		name      string
		frames    []note.Frame
		snapshots []kind.RepoSnapshot
		want      *headSource
	}{
		{"no note", frames, nil, nil},
		{"no snapshot", frames[:1], []kind.RepoSnapshot{{Commit: "h"}}, nil},
		{"the last key snapshot", frames, []kind.RepoSnapshot{{Commit: "t"}, {Commit: "l"}, {Commit: "h", ByLanguage: java}}, &headSource{
			Label: "head", Commit: "h", codeSize: codeSize{Files: 3, Bytes: 807}, TokensEstimate: 201,
			Languages: map[string]codeSize{"java": {Files: 2, Bytes: 803}, "go": {Files: 1, Bytes: 4}},
		}},
		{"without languages", frames, []kind.RepoSnapshot{{Commit: "h"}}, &headSource{Label: "head", Commit: "h", Languages: map[string]codeSize{}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if diff := cmp.Diff(tt.want, sizeOfHead(tt.frames, tt.snapshots), cmp.AllowUnexported(headSource{})); diff != "" {
				t.Error(diff)
			}
		})
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		byFrame map[string]map[string]*int
		want    string
	}{
		{"no finding", map[string]map[string]*int{}, `{}`},
		{"the smallest", map[string]map[string]*int{"a": {"hub": new(100)}, "b": {"hub": new(2), "hotspot": new(40)}},
			`{"by_frame":{"a":{"hub":100},"b":{"hotspot":40,"hub":2}},"max_candidates_per_detector":2}`},
		{"one is not known", map[string]map[string]*int{"a": {"hub": new(100), "hotspot": nil}}, `{"by_frame":{"a":{"hotspot":null,"hub":100}}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			text, err := indented(limitsOf(tt.byFrame))
			if err != nil {
				t.Fatal(err)
			}
			if err := (*jsontext.Value)(&text).Compact(); err != nil || strings.TrimSpace(string(text)) != tt.want {
				t.Errorf("got %s, %v", text, err)
			}
		})
	}
}

func TestIdleThinkersNameTheInputTheyLack(t *testing.T) {
	t.Parallel()
	recorded := []string{"ask.cli", "detector.rules", "feed.config", "gone", "relate.adr", "feed.git"}
	idle := idleThinkers(recordedThinkers(t), recorded, set{"feed.git": true, "feed.docs": true}, map[string]int{dependencyGraph: 3})
	byID := make(map[string]idleThinker)
	for _, one := range idle {
		byID[one.Thinker] = one
	}
	if got := slices.Sorted(maps.Keys(byID)); !slices.Equal(got, []string{"detector.rules", "feed.config", "relate.adr"}) {
		t.Fatalf("got %v", got)
	}
	want := []missingKind{{Kind: "rule", Writers: []kindWriter{{Thinker: "feed.config"}}}}
	if diff := cmp.Diff(want, byID["detector.rules"].Missing); diff != "" {
		t.Error(diff)
	}
	adr := byID["relate.adr"].Missing[0]
	if adr.Kind != "adr" || !slices.Contains(adr.Writers, kindWriter{Thinker: "feed.docs", Ran: true}) ||
		!slices.Contains(adr.Writers, kindWriter{Thinker: "adr.retro"}) {
		t.Errorf("got %+v", adr)
	}
	if len(byID["feed.config"].Missing) != 0 { // it needs nothing and never ran yet
		t.Errorf("got %+v", byID["feed.config"])
	}
}

func TestRuns(t *testing.T) {
	t.Parallel()
	run := func(id, started string) board.Run {
		return board.Run{RunStart: board.RunStart{ID: id, Thinker: "t.a", StartedAt: started, Frame: note.WholeRepo()}, Status: board.Done}
	}
	paid, failed, open := run("paid", "2026-01-02"), run("failed", "2026-01-02"), run("open", "2026-01-09")
	paid.InputTokens, paid.OutputTokens, paid.CostUSD, paid.Model, paid.OutputIDs = 10, 5, 0.1234564, "m", []string{"n_1", "n_2"}
	failed.InputTokens, failed.CostUSD, failed.Model, failed.Status = 3, 0.0000006, "m", board.Failed
	failed.Error, failed.FinishedAt = "it broke\nat line 1", "2026-01-02"
	failed.Rejected = slices.Repeat([]note.Rejection{{What: "note"}}, 21)
	free := run("free", "2026-01-02")
	free.Thinker, free.Model = "t.b", "fake"
	runs := []board.Run{paid, failed, open, free}
	current := board.IDs{"paid": {}, "free": {}}
	rounds := []round{
		{ID: "watch", StartedAt: "2026-01-01", FinishedAt: "2026-01-03"},
		// a question takes no lock, so its round can enclose one of the watcher
		{ID: "ask", StartedAt: "2020-01-01", FinishedAt: "2030-01-01", Runs: []string{"free"}},
		{ID: "asked nothing", StartedAt: "2020-01-01", FinishedAt: "2030-01-01", Runs: []string{}},
	}

	shown := shownRuns(runs, current, rounds)
	for i, want := range []struct {
		round, model, err string
		notes, rejected   int
		current           bool
	}{
		{round: "watch", model: "m", notes: 2, current: true},
		{round: "watch", model: "m", err: "it broke", rejected: 21},
		{},
		{round: "ask", model: "fake", current: true},
	} {
		got := shown[i]
		if text(got.Round) != want.round || text(got.Model) != want.model || text(got.Error) != want.err || got.Notes != want.notes ||
			got.Rejected != want.rejected || len(got.Rejections) != min(want.rejected, 20) || got.Current != want.current {
			t.Errorf("run %d: got %+v, want %+v", i, got, want)
		}
	}
	if shown[2].Round != nil || shown[2].FinishedAt != nil || text(shown[1].FinishedAt) != "2026-01-02" {
		t.Errorf("got %+v", shown[1:3])
	}
	for _, r := range shownRounds(rounds) {
		if r.Runs != nil {
			t.Errorf("the round %s shows its runs", r.ID)
		}
	}
	if rounds[1].Runs == nil {
		t.Error("the rounds of the caller changed")
	}

	total, analysis := spendingOf(runs, current)
	// rounded after every run: 0.123456 + 0.0000006 gives 0.123457
	both := tally{tokens: tokens{Input: 13, Output: 5, CostUSD: 0.123457}, Runs: 2}
	want := spending{
		tokens:    both.tokens,
		ByThinker: map[string]*tally{"t.a": {tokens: both.tokens, Runs: 3}, "t.b": {Runs: 1}},
		ByModel:   map[string]*tally{"m": &both},
	}
	unexported := cmp.AllowUnexported(spending{}, tally{})
	if diff := cmp.Diff(want, total, unexported); diff != "" {
		t.Error(diff)
	}
	if diff := cmp.Diff(tally{tokens: tokens{Input: 10, Output: 5, CostUSD: 0.123456}, Runs: 2}, analysis, unexported); diff != "" {
		t.Error(diff)
	}
}

func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func TestWaitingReviews(t *testing.T) {
	t.Parallel()
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	verdict := func(line int, decision, at string) note.Draft {
		return note.Draft{
			Kind: "adr.review", Summary: "Verdict on " + decision, Subjects: []note.Subject{note.About("adr", decision)}, ValidFrom: at,
			Payload: kind.ADRReview{ADRID: decision, Verdict: kind.ReviewConfirmed, Reviewer: "ann", At: at, Line: line},
			Locator: &note.Locator{Path: "review-log.jsonl"},
		}
	}
	bench.Give("repo", verdict(1, "a", "2026-01-01T00:00:00Z"), verdict(2, "b", "2026-01-03T00:00:00Z"),
		verdict(3, "b", "2026-01-02T00:00:00Z"), verdict(4, "c", "2026-01-04T00:00:00Z"))
	bench.Run(t, thinkertest.Fake{Manifest: thinker.Manifest{
		ID: "t.reader", Type: thinker.Deterministic, Level: 2, Frame: note.RepoFrame, Consumes: thinker.Needs("adr.review"),
	}}.Thinker())
	for followed, want := range map[int]waiting{
		0: {Pending: 3, Since: new("2026-01-01T00:00:00Z")}, 1: {Pending: 2, Since: new("2026-01-02T00:00:00Z")}, 4: {},
	} {
		if err := bench.Board.SetMeta(t.Context(), "reviews_followed", followed); err != nil {
			t.Fatal(err)
		}
		got, err := waitingReviews(t.Context(), newSource(bench.Board.Reader))
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("followed up to %d:\n%s", followed, diff)
		}
	}
}
