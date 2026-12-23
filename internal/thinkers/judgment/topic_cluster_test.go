package judgment

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
)

// judgmentsStub writes judgments per snapshot, two per module.
func judgmentsStub(count int) thinker.Thinker {
	return stub("t.judgments", note.SnapshotFrame, count, []string{"judgment"}, func(rc *thinker.Run, root string) error {
		for i := range count {
			module := moduleOf(i / 2)
			if _, err := rc.Emit(rc.Draft("judgment", fmt.Sprintf("Confirmed: finding %d in %s.", i, module), kind.Judgment{
				Finding: root, Verdict: kind.JudgmentConfirmed, Claim: fmt.Sprintf("Finding %d: the module %s depends on too many other modules.", i, module),
				Impact: "A change here reaches many other modules.", Action: "Split the module along its two responsibilities.", Confidence: "medium",
				Evidence: []kind.EvidenceRef{{Note: root}},
			}, note.About("module", module)), thinker.From(root)); err != nil {
				return err
			}
		}
		return nil
	}).Thinker()
}

// decisionsStub writes a decision about billing and orders per date, with the ids 0001, 0002 and so on.
func decisionsStub(dates ...string) thinker.Thinker {
	return stub("t.decisions", note.RepoFrame, dates, []string{"adr"}, func(rc *thinker.Run, _ string) error {
		for i, date := range dates {
			id := fmt.Sprintf("%04d", i+1)
			if _, err := rc.Emit(note.Draft{
				Kind: "adr", Summary: "Decision " + id + ".", ValidFrom: date + "T00:00:00Z", Level: new(0),
				Subjects: append([]note.Subject{note.About("adr", id)}, modulesAsSubjects([]string{"billing", "orders"})...),
				Payload: kind.ADR{
					ADRID: id, Title: "Billing reads orders only through the orders api", Origin: kind.OriginDocumented, ADRStatus: kind.ADRAccepted,
					Date: &date, Decision: "The module billing may read orders only through the api package of orders.",
				},
			}); err != nil {
				return err
			}
		}
		return nil
	}).Thinker()
}

const billingDate = "2024-09-01"

func topics(t *testing.T, b *board.Board) map[string]thinker.Note[kind.Topic] {
	t.Helper()
	notes := make(map[string]thinker.Note[kind.Topic])
	for _, n := range thinkertest.Notes[kind.Topic](t, b, "topic") {
		notes[n.Payload.Title] = n
	}
	return notes
}

func wantTopics(t *testing.T, b *board.Board, want ...string) map[string]thinker.Note[kind.Topic] {
	t.Helper()
	notes := topics(t, b)
	if got := slices.Sorted(maps.Keys(notes)); !slices.Equal(got, want) {
		t.Fatalf("got the topics %q, want %q", got, want)
	}
	return notes
}

func topicIDs(t *testing.T, b *board.Board, frame string) []string {
	t.Helper()
	ids, err := b.NoteIDs(t.Context(), "topic", []string{frame})
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

// sentNotes returns the entries of a request.
func sentNotes(t *testing.T, c call) []map[string]any {
	t.Helper()
	return mustDecode[map[string][]map[string]any](t, c.text)["notes"]
}

// clustering lets change edit the answer.
func clustering(t *testing.T, change func(a *topicAnswer)) func(call, any) (any, error) {
	return func(_ call, fake any) (any, error) {
		t.Helper()
		answer, ok := fake.(topicAnswer)
		if !ok {
			t.Fatalf("got a fake answer of the type %T", fake)
		}
		change(&answer)
		return answer, nil
	}
}

func TestClusterWritesTopicsForTheJudgmentsAndDecisionsOfTheHead(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, judgmentsStub(4), decisionsStub(billingDate), topicCluster{})
	if len(g.calls) != 1 || !strings.Contains(g.calls[0].system, "At most 6 topics") { // one call, and none for t0
		t.Fatalf("got %d calls", len(g.calls))
	}
	head, sent := frameKey(t, bench.Board, "head"), sentNotes(t, g.calls[0])
	decision := thinkertest.Notes[kind.ADR](t, bench.Board, "adr")[0]
	var ids, want []string
	for _, entry := range sent {
		ids = append(ids, fmt.Sprint(entry["id"]))
	}
	for _, n := range thinkertest.Notes[kind.Judgment](t, bench.Board, "judgment") {
		if n.Frame == head {
			want = append(want, n.ID)
		}
	}
	if !slices.Equal(ids, append(want, decision.ID)) {
		t.Errorf("got the pack %v", ids)
	}
	schema, err := prompt.JSON(g.calls[0].schema)
	if err != nil || !strings.Contains(schema, `"items": {"type": "string", "enum": ["`+strings.Join(ids, `", "`)+`"]}, "minItems": 1`) {
		t.Errorf("got the schema %s, %v", schema, err)
	}
	for entry, want := range map[int][]string{
		0: {"claim", "id", "kind", "modules", "verdict"}, len(sent) - 1: {"decision", "id", "kind", "modules", "origin", "title"},
	} {
		if got := slices.Sorted(maps.Keys(sent[entry])); !slices.Equal(got, want) {
			t.Errorf("entry %d has the fields %v", entry, got)
		}
	}

	notes := wantTopics(t, bench.Board, "Architecture decisions", "Findings in billing", "Findings in orders")
	for title, n := range notes {
		if n.Level != 4 || n.Frame != head || n.Payload.Model != "fake-claude" || !slices.Equal(targets(t, bench.Board, n.ID, note.DerivedFrom), n.Payload.Members) ||
			!slices.Equal(targets(t, bench.Board, n.ID, note.RelatesTo), n.Payload.Members) {
			t.Errorf("%s: got %+v", title, n.Payload)
		}
	}
	billing, decisions := notes["Findings in billing"], notes["Architecture decisions"].Payload
	if billing.Payload.Dimension != "architecture" || len(billing.Payload.Members) != 2 || !slices.Equal(billing.Subjects, []note.Subject{note.About("module", "billing")}) {
		t.Errorf("got %+v", billing.Payload)
	}
	if !slices.Equal(decisions.Members, []string{decision.ID}) || decisions.Dimension != "decisions" {
		t.Errorf("got %+v", decisions)
	}
	if run := lastRun(t, bench.Board, "topic.cluster"); len(run.Rejected) != 0 {
		t.Errorf("got %+v", run.Rejected)
	}
}

func TestClusterWritesTopicsWithoutAnyDecision(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, judgmentsStub(4), topicCluster{})
	wantCalls(t, g, "topic.cluster", 1)
	for _, entry := range sentNotes(t, g.calls[0]) {
		if entry["kind"] != "judgment" {
			t.Errorf("got %v", entry)
		}
	}
	wantTopics(t, bench.Board, "Findings in billing", "Findings in orders")
	if run := lastRun(t, bench.Board, "topic.cluster"); run.Status != board.Done {
		t.Errorf("got %+v", run)
	}
}

func TestClusterWritesNothingForFewerThanTwoJudgments(t *testing.T) {
	t.Parallel()
	bench, g := newBench(t, repository(t), nil)
	bench.Run(t, judgmentsStub(1), decisionsStub(billingDate), topicCluster{})
	wantCalls(t, g, "topic.cluster", 0)
	wantTopics(t, bench.Board)
}

func TestTopicsThatAreRefused(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		change  func(a *topicAnswer)
		reasons []string
	}{
		{
			"a foreign member, an unknown name and an unknown dimension", func(a *topicAnswer) {
				a.Topics[0].Members = append(slices.Clone(a.Topics[0].Members), "n_0000000000000000")
				a.Topics[1].Description = "The class `InvoiceMailer` is at the centre. It needs a new owner."
				a.Topics = append(a.Topics, topicEntry{Title: "No dimension", Description: "One. Two.", Members: a.Topics[2].Members, Dimension: "style"})
			},
			[]string{
				"member n_0000000000000000 is not in the evidence pack", "names `InvoiceMailer`, which is not in the evidence pack", "unknown dimension",
			},
		},
		{
			"an invented code place in plain prose", func(a *topicAnswer) {
				a.Topics[0].Description = "InvoiceMailer fails at src/ghost.py:99. Fix it first."
				a.Topics[1].Description = "The orders module calls send_invoice. It needs an owner."
			},
			[]string{
				"cites src/ghost.py:99, and no note of the evidence pack shows that line", "names send_invoice, which is not in the evidence pack",
			},
		},
		{
			"no members", func(a *topicAnswer) {
				a.Topics[0].Members = nil
				a.Topics = append(a.Topics[:1], a.Topics[2])
			}, []string{"the topic has no members"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			bench, g := newBench(t, repository(t), clustering(t, tt.change))
			bench.Run(t, judgmentsStub(4), decisionsStub(billingDate), topicCluster{})
			wantTopics(t, bench.Board, "Architecture decisions")
			var want []string
			for _, reason := range tt.reasons {
				want = append(want, refusedTwice+reason)
			}
			run := lastRun(t, bench.Board, "topic.cluster")
			if got := reasons(run); !slices.Equal(got, want) || run.Rejected[0].What != "note" {
				t.Errorf("got %q", got)
			}
			// the second request names every problem with its topic
			if len(g.calls) != 2 || !strings.Contains(g.calls[1].text, `Your previous answer was refused: topic "Findings in billing": `+tt.reasons[0]) {
				t.Errorf("got %d calls", len(g.calls))
			}
		})
	}
}

func TestClusterRecordsARefusedAnswer(t *testing.T) {
	t.Parallel()
	bench, _ := newBench(t, repository(t), func(call, any) (any, error) { return nil, llm.Errorf(llm.ErrRefused, "declined") })
	bench.Run(t, judgmentsStub(4), topicCluster{})
	run := lastRun(t, bench.Board, "topic.cluster")
	if run.Status != board.Partial || !slices.Equal(run.Rejected, []note.Rejection{{What: "answer", Reason: "declined", Kind: "topic"}}) {
		t.Errorf("got %+v", run)
	}
}

func TestAnEarlierSnapshotLeavesOutLaterDecisions(t *testing.T) {
	t.Parallel()
	repo := repository(t)
	repo.Limits.ModelSnapshots = []string{"t0", "head"}
	bench, g := newBench(t, repo, nil)
	bench.Run(t, judgmentsStub(4), decisionsStub(billingDate, "2099-01-01"), topicCluster{})
	wantCalls(t, g, "topic.cluster", 2)
	later := ""
	for _, n := range thinkertest.Notes[kind.ADR](t, bench.Board, "adr") {
		if n.Payload.ADRID == "0002" {
			later = n.ID
		}
	}
	members := make(map[string][]string)
	for _, n := range thinkertest.Notes[kind.Topic](t, bench.Board, "topic") {
		members[n.Frame] = append(members[n.Frame], n.Payload.Members...)
	}
	if !slices.Contains(members[frameKey(t, bench.Board, "head")], later) || slices.Contains(members[frameKey(t, bench.Board, "t0")], later) {
		t.Errorf("got %v", members)
	}
}

func TestADecisionLaterOnTheDayOfTheSnapshotIsLater(t *testing.T) {
	t.Parallel()
	const snapshot = "2026-06-28T19:18:44Z"
	for when, want := range map[string]bool{
		"2026-06-28T19:21:06Z": true, "2026-06-28T19:18:44Z": false,
		"2026-06-28T21:00:00+02:00": false, "2026-06-28T19:00:00-02:00": true, // 19:00 and 21:00 UTC
		"2026-06-28": false, "2026-06-29": true, // a date without a time counts by the day
		"2026-06-28T23:00:00": false, "2026-06-29T01:00:00": true, // so does a time without a zone
		"2026-06-28 in the evening": false, "2026-07 or later": true,
	} {
		if got := isLater(when, snapshot); got != want {
			t.Errorf("%s: got %v", when, got)
		}
	}
}

func TestThePromptKeepsSeparateThingsApart(t *testing.T) {
	t.Parallel()
	if !strings.Contains(clusterSystem, "Two cycles are two cycles") || !strings.Contains(clusterSystem, "draft decision") {
		t.Error("the prompt misses a rule")
	}
}

func TestClusterTakesAtMostSixTopics(t *testing.T) {
	t.Parallel()
	bench, _ := newBench(t, repository(t), clustering(t, func(a *topicAnswer) {
		member := a.Topics[0].Members[:1]
		a.Topics = nil
		for i := range 8 {
			a.Topics = append(a.Topics, topicEntry{Title: fmt.Sprintf("Topic %d", i), Description: "One. Two.", Members: member, Dimension: "testing"})
		}
	}))
	bench.Run(t, judgmentsStub(2), decisionsStub(billingDate), topicCluster{})
	wantTopics(t, bench.Board, "Topic 0", "Topic 1", "Topic 2", "Topic 3", "Topic 4", "Topic 5")
}

func TestClusterKeepsItsTopicsWhileThePackIsTheSame(t *testing.T) {
	t.Parallel()
	repo := repository(t)
	bench, g := newBench(t, repo, nil)
	bench.Run(t, judgmentsStub(4), decisionsStub(billingDate), topicCluster{})
	head, t0 := frameKey(t, bench.Board, "head"), frameKey(t, bench.Board, "t0")
	first := topicIDs(t, bench.Board, head)
	if len(g.calls) != 1 || len(first) != 3 {
		t.Fatalf("got %d calls, %d topics", len(g.calls), len(first))
	}
	// the limit now names both snapshots: head runs again and keeps its topics, t0 is new
	repo.Limits.ModelSnapshots = []string{"t0", "head"}
	bench.Run(t, judgmentsStub(4), decisionsStub(billingDate), topicCluster{})
	wantCalls(t, g, "topic.cluster", 2)
	if !slices.Equal(topicIDs(t, bench.Board, head), first) || len(topicIDs(t, bench.Board, t0)) != 3 {
		t.Errorf("got %v and %v", topicIDs(t, bench.Board, head), topicIDs(t, bench.Board, t0))
	}
	// a new judgment changes the pack: both snapshots are asked again
	bench.Run(t, judgmentsStub(5), decisionsStub(billingDate), topicCluster{})
	wantCalls(t, g, "topic.cluster", 4)
}
