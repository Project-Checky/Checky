package review

import (
	"context"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/evidence"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/reviews"
	"github.com/Project-Checky/Checky/internal/round"
	"github.com/Project-Checky/Checky/internal/round/roundtest"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// office is an analysed board with a reviewer in front of it.
type office struct {
	*roundtest.Shop

	reviewer Reviewer
	draft    thinker.Note[kind.ADR] // the one derived decision of the example
}

func newOffice(t *testing.T, env ...string) *office {
	t.Helper()
	o := &office{Shop: roundtest.New(t)}
	o.Round(t)
	o.WithEnv(env...)
	o.reviewer = Reviewer{Setup: o.Setup, Repo: o.Repo, Board: o.Board, Export: true}
	for _, adr := range thinkertest.Notes[kind.ADR](t, o.Read(t), "adr") {
		if adr.Payload.Origin == kind.OriginDerived {
			o.draft = adr
		}
	}
	if o.draft.Note == nil {
		t.Fatal("the example has no derived decision")
	}
	return o
}

func (o *office) give(t *testing.T, v Verdict) []Step {
	t.Helper()
	v.ADRID, v.Reviewer = o.draft.Payload.ADRID, "Ada"
	var steps []Step
	last, err := o.reviewer.Review(t.Context(), v, func(s Step) { steps = append(steps, s) })
	if err != nil {
		t.Fatal(err)
	}
	if last.Error != nil {
		t.Fatal(*last.Error)
	}
	return steps
}

// decision returns the decision as the board shows it, nil when it has none.
func (o *office) decision(t *testing.T) *thinker.Note[kind.ADR] {
	t.Helper()
	for _, adr := range thinkertest.Notes[kind.ADR](t, o.Read(t), "adr") {
		if adr.Payload.ADRID == o.draft.Payload.ADRID {
			return &adr
		}
	}
	return nil
}

func (o *office) log(t *testing.T) []reviews.Logged {
	t.Helper()
	entries, err := reviews.Read(o.Repo.ReviewLog)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func thinkersOf(runs []Run) []string {
	var ids []string
	for _, run := range runs {
		ids = append(ids, run.Thinker)
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func onlyShows(runs []Run) bool {
	return !slices.ContainsFunc(runs, func(r Run) bool { return !slices.Contains(round.ShowVerdict(), r.Thinker) })
}

func TestVerdictsChangeTheDecisionOnTheBoardAndInTheExport(t *testing.T) {
	t.Parallel()
	o := newOffice(t, "CHECKY_REVIEW_APPLY=now")
	steps := o.give(t, Verdict{Verdict: "corrected", Reason: " The old layout slowed every release. ", Comment: "I decided it."})
	ran := thinkersOf(steps[len(steps)-1].Runs)
	if !slices.Contains(ran, "feed.reviews") || !slices.Contains(ran, "adr.retro") || slices.Contains(ran, "feed.git") {
		t.Errorf("ran %q", ran)
	}
	got := o.decision(t)
	if got.Payload.Origin != kind.OriginConfirmed || got.Payload.ADRStatus != kind.ADRAccepted || got.Payload.Review.Reviewer != "Ada" ||
		got.Payload.Decision != o.draft.Payload.Decision || got.Payload.ReviewReason != "The old layout slowed every release." {
		t.Errorf("the decision is %+v", got.Payload)
	}
	if shown := o.ExportedNotes(t, "adr.review"); len(shown) != 1 {
		t.Errorf("the export has %d verdicts", len(shown))
	}

	// a rejection takes the decision off the board, and the ground says the sorting was wrong here
	o.give(t, Verdict{Verdict: "rejected", Comment: "A feature.", Ground: "not_architecture"})
	if o.decision(t) != nil {
		t.Error("the rejected decision is still there")
	}
	if entries := o.log(t); len(entries) != 2 || entries[1].Ground != "not_architecture" || entries[1].Reason != nil {
		t.Errorf("the log has %+v", entries)
	}
	if coverage := thinkertest.Notes[kind.ADRCoverage](t, o.Read(t), "adr.coverage"); len(coverage) != 1 || coverage[0].Payload.NotArchitecture != 1 {
		t.Errorf("the coverage is %+v", coverage)
	}

	// the rejected decision has no note any more: a later verdict takes its text from the log
	o.give(t, Verdict{Verdict: "confirmed"})
	got = o.decision(t)
	if got == nil || got.Payload.Origin != kind.OriginConfirmed || got.Payload.Decision != o.draft.Payload.Decision || got.Payload.ReviewReason != "" {
		t.Errorf("the decision is %+v", got)
	}
	entries := o.log(t)
	if holds := reviews.InForce(entries); len(entries) != 3 || holds[o.draft.Payload.ADRID] != 2 {
		t.Errorf("in force: %v of %d", holds, len(entries))
	}

	// withdrawn: the draft of the model is back, kept from the first run
	o.give(t, Verdict{Verdict: "withdrawn"})
	if got := o.decision(t); got == nil || got.ID != o.draft.ID {
		t.Errorf("the draft is %+v, want %s", got, o.draft.ID)
	}
}

func TestTheStepsOfAVerdict(t *testing.T) {
	t.Parallel()
	o := newOffice(t, "CHECKY_REVIEW_APPLY=now")
	steps := o.give(t, Verdict{Verdict: "confirmed"})
	var phases []Phase
	for _, step := range steps {
		phases = append(phases, step.Phase)
	}
	if want := []Phase{Recorded, Applied, Done}; !slices.Equal(phases, want) {
		t.Fatalf("got %q", phases)
	}
	line, err := json.Marshal(steps[0])
	if want := `{"phase":"recorded","adr_id":"` + o.draft.Payload.ADRID + `","verdict":"confirmed","error":null}`; err != nil || string(line) != want {
		t.Errorf("got %s, %v", line, err)
	}
	// the first step makes the verdict visible with the two thinkers that need no model for it
	if !onlyShows(steps[1].Runs) || *steps[1].Usage != (round.Usage{}) || len(steps[1].Runs) >= len(steps[2].Runs) {
		t.Errorf("applied with %+v, done with %+v", steps[1], steps[2])
	}
}

func TestByDefaultTheRestWaitsUntilItIsAskedFor(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	steps := o.give(t, Verdict{Verdict: "confirmed"})
	if last := steps[len(steps)-1]; !onlyShows(last.Runs) || *last.Usage != (round.Usage{}) {
		t.Errorf("ran %+v", last)
	}
	if got := o.decision(t); got.Payload.Origin != kind.OriginConfirmed {
		t.Errorf("the decision is %s", got.Payload.Origin)
	}
	if got := o.Manifest(t).Reviews; got.Pending != 1 || got.Since == nil {
		t.Errorf("the export says %+v", got)
	}
	// the export still holds the draft too, marked as replaced: notes that have not followed yet point to it
	for _, n := range o.ExportedNotes(t, "adr") {
		if origin := payload(t, n).Origin; !n.Current && origin != kind.OriginDerived {
			t.Errorf("a replaced note is %s", origin)
		}
	}
	o.give(t, Verdict{Verdict: "withdrawn"}) // a second verdict on the same decision is still one decision that waits
	if got := o.Manifest(t).Reviews; got.Pending != 1 {
		t.Errorf("the export says %+v", got)
	}

	out, err := o.reviewer.Follow(t.Context())
	if err != nil || out.Error != nil || out.Phase != Done || out.Reviews.Decisions != 0 || o.Manifest(t).Reviews.Pending != 0 {
		t.Errorf("got %+v, %v", out, err)
	}
	text, err := json.Marshal(out)
	if err != nil || !strings.HasPrefix(string(text), `{"phase":"done","error":null,"runs":[`) || !strings.HasSuffix(string(text), `"reviews":{"pending":0,"since":null}}`) {
		t.Errorf("got %s, %v", text, err)
	}
}

func payload(t *testing.T, n roundtest.ExportedNote) kind.ADR {
	t.Helper()
	var adr kind.ADR
	if err := json.Unmarshal(n.Payload, &adr); err != nil {
		t.Fatal(err)
	}
	return adr
}

func TestTheNextRegularRoundFollowsAVerdictAndAPartOfItDoesNot(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	o.give(t, Verdict{Verdict: "confirmed"})
	for _, tt := range []struct {
		only []string
		want int
	}{{round.ShowVerdict(), 1}, {nil, 0}} {
		err := round.WithBoard(t.Context(), o.Board, nil, func(b *board.Board) error {
			r, err := o.Setup.WithDefaults().Runner(t.Context(), runner.Options{Repo: o.Repo, Board: b, Gateway: llm.Fake{}, Only: tt.only})
			if err != nil {
				return err
			}
			_, err = r.Run(t.Context())
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := reviews.Waiting(t.Context(), o.Read(t)); err != nil || got.Decisions != tt.want {
			t.Errorf("only %q: %d wait, %v", tt.only, got.Decisions, err)
		}
	}
}

func TestAVerdictThatCannotBeGivenIsNotRecorded(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	valid := Verdict{ADRID: "derived-pr-1", Verdict: "confirmed", Reviewer: "Ada"}
	for _, tt := range []struct {
		name   string
		change func(*Verdict)
		env    string
		want   string
	}{
		{"unknown", func(v *Verdict) { v.Verdict = "maybe" }, "", "unknown verdict maybe, known: confirmed, corrected, rejected, withdrawn"},
		{"nobody", func(v *Verdict) { v.Reviewer = " " }, "", "the reviewer has no name"},
		{"a ground without a rejection", func(v *Verdict) { v.Ground = "not_architecture" }, "", "--ground goes with rejected and is one of: not_architecture"},
		{"an unknown ground", func(v *Verdict) { v.Verdict, v.Ground = "rejected", "mood" }, "", "--ground goes with rejected and is one of: not_architecture"},
		{"nothing corrected", func(v *Verdict) { v.Verdict, v.Reason = "corrected", " " }, "", "a correction needs --reason or --alternatives"},
		{"a wrong setting", func(*Verdict) {}, "cheap", "CHECKY_REVIEW_APPLY and the limit review_apply are one of: later, now, not 'cheap'"},
	} {
		v, reviewer := valid, o.reviewer
		tt.change(&v)
		reviewer.Setup.Env = func(name string) string {
			if name == "CHECKY_REVIEW_APPLY" {
				return tt.env
			}
			return ""
		}
		_, err := reviewer.Review(t.Context(), v, func(s Step) { t.Errorf("%s: reached %+v", tt.name, s) })
		if _, ok := errors.AsType[*round.InputError](err); !ok || err.Error() != tt.want {
			t.Errorf("%s: got %v", tt.name, err)
		}
	}

	var steps []Step
	valid.ADRID = "derived-pr-99999"
	last, err := o.reviewer.Review(t.Context(), valid, func(s Step) { steps = append(steps, s) })
	const want = "no derived decision derived-pr-99999 on the board and none in the review log"
	if err != nil || len(steps) != 1 || last.Phase != Recorded || last.Error == nil || *last.Error != want || last.Text("Ada") != "Not recorded: "+want {
		t.Errorf("got %+v, %v", last, err)
	}

	missing := o.reviewer
	missing.Board = filepath.Join(t.TempDir(), "board.sqlite")
	_, err = missing.Review(t.Context(), valid, func(Step) {})
	_, followErr := missing.Follow(t.Context())
	for _, err := range []error{err, followErr} {
		if _, ok := errors.AsType[*round.NoAnalysisError](err); !ok {
			t.Errorf("got %v", err)
		}
	}
	if _, err := os.Stat(o.Repo.ReviewLog); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the log was written: %v", err)
	}
}

// Recording needs no lock: a verdict is taken at once, also while another command works on the board.
func TestAVerdictIsRecordedWhileAnotherCommandHoldsTheBoard(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	lock, err := board.TryLock(o.Board)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Release() }()
	ctx, stop := context.WithCancel(t.Context())
	o.reviewer.Setup.Warn = func(line string) {
		if line != "Waiting for another command on shop." || len(o.log(t)) != 1 {
			t.Errorf("warned %q with %d verdicts in the log", line, len(o.log(t)))
		}
		stop()
	}
	v := Verdict{ADRID: o.draft.Payload.ADRID, Verdict: "confirmed", Reviewer: "Ada"}
	var steps []Step
	if _, err := o.reviewer.Review(ctx, v, func(s Step) { steps = append(steps, s) }); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
	if len(steps) != 1 || steps[0].Phase != Recorded || steps[0].Error != nil {
		t.Errorf("got %+v", steps)
	}
}

func TestWhatTheBoardDoesNotShowIsReported(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	b, id := o.Read(t), o.draft.Payload.ADRID
	const start = "the verdict is in the review log, but the board does not show it yet. "
	failed := []runner.Line{{Thinker: "adr.retro", Status: board.Failed, Error: "boom\nstack"}}
	for _, tt := range []struct {
		verdict string
		lines   []runner.Line
		want    string
	}{
		{"confirmed", nil, start}, {"corrected", failed, start + "adr.retro failed: boom"}, {"rejected", nil, start},
		{"withdrawn", nil, ""}, // a draft is what a withdrawn verdict leaves
	} {
		got, err := notApplied(t.Context(), b, id, tt.verdict, tt.lines)
		if err != nil || (got == nil) != (tt.want == "") || got != nil && !strings.HasPrefix(*got, tt.want) {
			t.Errorf("%s: got %v, %v", tt.verdict, got, err)
		}
	}
}

func TestWithoutModelsAVerdictIsRecordedAndNotApplied(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	o.reviewer.Setup.Models = func(llm.Env) (llm.Gateway, error) { return nil, llm.Errorf(llm.ErrUnavailable, "no key") }
	v := Verdict{ADRID: o.draft.Payload.ADRID, Verdict: "confirmed", Reviewer: "Ada"}
	var steps []Step
	last, err := o.reviewer.Review(t.Context(), v, func(s Step) { steps = append(steps, s) })
	if err != nil || len(steps) != 2 || last.Phase != Done || last.Error == nil || last.Text("Ada") != "Not applied: no key" || last.Runs == nil {
		t.Errorf("got %+v, %v", steps, err)
	}
	if out, err := o.reviewer.Follow(t.Context()); err != nil || out.Error == nil || *out.Error != "no key" || out.Text() != "Not finished: no key" {
		t.Errorf("got %+v, %v", out, err)
	}
}

// The references a frozen decision may cite come from the whole pack, not only from the cited sources.
func TestTheDraftInTheLog(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	b := o.Read(t)
	draft, refs, found, err := draftOf(t.Context(), b, o.draft.Payload.ADRID, nil)
	if err != nil || !found {
		t.Fatalf("got %v, %v", found, err)
	}
	text, err := kind.DecodeObject[kind.ADRDraft](draft)
	if err != nil || text.Title != o.draft.Payload.Title || !slices.IsSorted(text.Modules) {
		t.Errorf("got %+v, %v", text, err)
	}
	known, err := kind.DecodeObject[kind.ADRRefs](refs)
	if err != nil {
		t.Fatal(err)
	}
	relations, err := b.Outgoing(t.Context(), o.draft.ID, board.RelationQuery{Type: "derived_from"})
	if err != nil {
		t.Fatal(err)
	}
	var pack []string
	for _, r := range relations {
		pack = append(pack, r.Dst)
	}
	notes, err := b.GetMany(t.Context(), pack)
	if err != nil {
		t.Fatal(err)
	}
	numbers := evidence.NewPack(notes).PullRequests
	if len(numbers) == 0 {
		t.Error("the pack names no pull request")
	}
	for number := range numbers {
		if !slices.Contains(known.PRs, number) {
			t.Errorf("#%d is not in %v", number, known.PRs)
		}
	}
	// what an earlier review vouched for is kept
	earlier := []reviews.Logged{{Entry: reviews.Entry{ADRID: o.draft.Payload.ADRID, Draft: draft, Refs: kind.ObjectOf(kind.ADRRefs{PRs: []int{4711}})}}}
	if _, refs, _, err = draftOf(t.Context(), b, o.draft.Payload.ADRID, earlier); err != nil {
		t.Fatal(err)
	}
	if known, err = kind.DecodeObject[kind.ADRRefs](refs); err != nil || !slices.Contains(known.PRs, 4711) || !slices.IsSorted(known.PRs) {
		t.Errorf("got %v, %v", known.PRs, err)
	}
}

func TestAVerdictWorksOnABoardThatIsOlderThanFeedReviews(t *testing.T) {
	t.Parallel()
	o := newOffice(t)
	b, err := board.Open(t.Context(), o.Board)
	if err != nil {
		t.Fatal(err)
	}
	var thinkers []string
	_, err = b.Meta(t.Context(), board.MetaThinkers, &thinkers)
	thinkers = slices.DeleteFunc(thinkers, func(id string) bool { return id == "feed.reviews" })
	if err := errors.Join(err, b.SetMeta(t.Context(), board.MetaThinkers, thinkers), b.Close()); err != nil {
		t.Fatal(err)
	}
	o.give(t, Verdict{Verdict: "confirmed"})
	if got := o.decision(t); got.Payload.Origin != kind.OriginConfirmed {
		t.Errorf("the decision is %s", got.Payload.Origin)
	}
}

// asking notes whether adr.retro may ask the occasions that are open.
type asking struct {
	thinker.Thinker

	asked *[]bool
}

func (a asking) Fingerprint(ctx context.Context, rc *thinker.Run) (any, error) {
	if n := len(*a.asked); n == 0 || (*a.asked)[n-1] != rc.Repo.Limits.ADRAsk {
		*a.asked = append(*a.asked, rc.Repo.Limits.ADRAsk)
	}
	if f, ok := a.Thinker.(thinker.Fingerprinter); ok {
		return f.Fingerprint(ctx, rc)
	}
	return nil, nil
}

func TestOnlyTheQuickStepForbidsNewQuestions(t *testing.T) {
	t.Parallel()
	o := newOffice(t, "CHECKY_REVIEW_APPLY=now")
	var asked []bool
	all := o.reviewer.Setup.Thinkers
	o.reviewer.Setup.Thinkers = func() ([]thinker.Registered, error) {
		list, err := all()
		for i, th := range list {
			if th.Manifest.ID == "adr.retro" {
				list[i].Thinker = asking{Thinker: th.Thinker, asked: &asked}
			}
		}
		return list, err
	}
	o.give(t, Verdict{Verdict: "confirmed"})
	if want := []bool{false, true}; !slices.Equal(asked, want) {
		t.Errorf("a verdict: got %v", asked)
	}
	asked = nil
	if _, err := o.reviewer.Follow(t.Context()); err != nil {
		t.Fatal(err)
	}
	if want := []bool{true}; !slices.Equal(asked, want) {
		t.Errorf("the follow-up: got %v", asked)
	}
	if !o.Repo.Limits.ADRAsk {
		t.Error("the configuration of the caller has changed")
	}
}

func TestVerdictsCanHaveABudgetOfTheirOwn(t *testing.T) {
	t.Parallel()
	values := map[string]string{
		"CHECKY_USAGE_LOG": "/data/llm-usage.jsonl", "CHECKY_BUDGET_ANTHROPIC_PER_DAY_USD": "20", "CHECKY_BUDGET_ANTHROPIC_USD": "50",
		"CHECKY_REVIEW_USAGE_LOG": "/data/review-usage.jsonl", "CHECKY_REVIEW_BUDGET_ANTHROPIC_PER_DAY_USD": "2",
	}
	env := ownBudget(func(name string) string { return values[name] })
	for name, want := range map[string]string{
		"CHECKY_USAGE_LOG": "/data/review-usage.jsonl", "CHECKY_BUDGET_ANTHROPIC_PER_DAY_USD": "2", "CHECKY_BUDGET_ANTHROPIC_USD": "50",
		"CHECKY_BUDGET_TYPESAFE_PER_DAY_USD": "", // no own budget for Jev: its general one, here none
	} {
		if got := env(name); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	delete(values, "CHECKY_REVIEW_USAGE_LOG")
	if got := env("CHECKY_USAGE_LOG"); got != "/data/llm-usage.jsonl" {
		t.Errorf("got %q", got)
	}
}
