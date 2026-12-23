package thinkertest

import (
	"slices"
	"testing"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/recordedtest"
	"github.com/Project-Checky/Checky/internal/runner"
	"github.com/Project-Checky/Checky/internal/thinker"
)

// Replay runs a thinker on both example repositories, as Checky does with the fake models, and reports everything it
// writes that differs from the recorded round: notes, attachments, relations, refused items, the status of its runs
// and the requests to the models. Its input is the recorded output of all other thinkers, so it needs none of them.
//
// Every other note of the round is on the board when it runs, also what later thinkers wrote. That is what a thinker
// sees that looks up notes it does not declare, once the round has settled.
func Replay(t *testing.T, th thinker.Thinker) {
	t.Helper()
	replayBoth(t, th, false)
}

// ReplayInOrder is Replay without the runs that came after the thinker in the recorded round. It is for a thinker that
// looks up notes of a kind it does not declare and that a later thinker writes: its recorded output is that of a board
// without them.
func ReplayInOrder(t *testing.T, th thinker.Thinker) {
	t.Helper()
	replayBoth(t, th, true)
}

func replayBoth(t *testing.T, th thinker.Thinker, inOrder bool) {
	t.Helper()
	_, holds := th.(thinker.RoundEnder)
	for _, example := range []string{"shop", "bazaar"} {
		t.Run(example, func(t *testing.T) {
			if !holds { // what a thinker holds serves one round at a time: the end of one would clear it for the other
				t.Parallel()
			}
			replay(t, th, example, inOrder)
		})
	}
}

// differencesShown is how many differences one replay reports.
const differencesShown = 30

func replay(t *testing.T, th thinker.Thinker, example string, inOrder bool) {
	t.Helper()
	recorded, b, one := Golden(t, example), NewBoard(t), thinker.Register(th, "test")
	id, repo := one.Manifest.ID, Repo(t, example)
	if err := fill(t.Context(), b, recorded, id, repo.Limits.MaxCandidatesPerDetector, inOrder); err != nil {
		t.Fatal(err)
	}
	gateway := &recordedtest.Recorder{Gateway: llm.Fake{}}
	r, err := runner.New(t.Context(), runner.Options{
		Repo: repo, Board: b, Thinkers: []thinker.Registered{one, recordedtest.WriterOf(one)}, Gateway: gateway,
		Env: NoEnv, DataDir: t.TempDir(), Only: []string{id}, RecordedFrames: true, Now: recordedtest.Clock(recordedtest.Fake),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	played, err := recordedtest.ReadBoard(t.Context(), b)
	if err != nil {
		t.Fatal(err)
	}
	want := recorded.Of(id)
	differences := slices.Concat(recordedtest.DiffRuns(want, played.Of(id)), recordedtest.DiffRequests(want.Requests, gateway.Requests()))
	if len(differences) > 0 {
		t.Errorf("- is recorded, + is new\n%s", recordedtest.Report(differences, differencesShown))
	}
}
