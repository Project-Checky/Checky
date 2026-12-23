package round_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/reviews"
	"github.com/Project-Checky/Checky/internal/round"
	"github.com/Project-Checky/Checky/internal/round/roundtest"
	"github.com/Project-Checky/Checky/internal/runner"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestARoundDoesOnlyWhatHasNewInput(t *testing.T) {
	t.Parallel()
	shop := roundtest.New(t)
	if !shop.Round(t) {
		t.Fatal("the first round fills the board and writes the export")
	}
	said := shop.Said()
	if last := said[len(said)-1]; !strings.Contains(last, " runs, 0 failed, cost 0.0000 USD, exported to ") || !strings.HasSuffix(last, "/results/shop") {
		t.Errorf("got %q", last)
	}
	manifest := readFile(t, shop.Exported("manifest.json"))

	exported := shop.Round(t)
	said = shop.Said()
	if exported || len(said) != 0 || readFile(t, shop.Exported("manifest.json")) != manifest {
		t.Errorf("a round without new input: exported %v, said %q", exported, said)
	}

	if err := os.Remove(shop.Exported("manifest.json")); err != nil {
		t.Fatal(err)
	}
	if !shop.Round(t) {
		t.Error("a missing export is written again")
	}

	// new export code, as after a deploy
	text := readFile(t, shop.Exported("manifest.json"))
	text = strings.Replace(text, `"export_code": "`, `"export_code": "other`, 1)
	if err := os.WriteFile(shop.Exported("manifest.json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if !shop.Round(t) || strings.Contains(readFile(t, shop.Exported("manifest.json")), `"other`) {
		t.Error("an export of other code is written again")
	}
	shop.Said()

	issues := shop.Repo.GitHubCache + "/issues.jsonl"
	row := `{"number": 999, "title": "A new issue", "state": "open", "created_at": "2026-11-28T11:00:00Z", "labels": [], ` +
		`"user": "ada", "body": "text", "url": "https://github.com/example/shop/issues/999"}` + "\n"
	if err := os.WriteFile(issues, []byte(readFile(t, issues)+row), 0o600); err != nil {
		t.Fatal(err)
	}
	if !shop.Round(t) {
		t.Error("a new line in a cache file is new input")
	}
	ran := strings.Join(shop.Said(), "\n")
	if !strings.Contains(ran, "feed.github") || strings.Contains(ran, "judge.finding") {
		t.Errorf("the head is the same, so no finding is judged again:\n%s", ran)
	}

	before := shop.Manifest(t).Head()
	shop.Commit(t, "2026-11-28", "one more line")
	if !shop.Round(t) {
		t.Error("a new commit is new input")
	}
	if head := shop.Manifest(t).Head(); head == before || head != shop.Git(t, "rev-parse", "main") {
		t.Errorf("the head of the export is %s", head)
	}
}

func TestAnUnfinishedRunIsNotTriedAgainInEveryRound(t *testing.T) {
	t.Parallel()
	shop := roundtest.New(t)
	shop.Round(t)
	retries := runner.NewRetries()
	shop.RoundWith(t, llm.Off{}, retries) // the model thinkers run once with the models off and do not finish
	manifest := readFile(t, shop.Exported("manifest.json"))
	if shop.RoundWith(t, llm.Off{}, retries) || readFile(t, shop.Exported("manifest.json")) != manifest {
		t.Error("the next round tried them again")
	}
}

func waiting(t *testing.T, shop *roundtest.Shop) int {
	t.Helper()
	pending, err := reviews.Waiting(t.Context(), shop.Read(t))
	if err != nil {
		t.Fatal(err)
	}
	return pending.Decisions
}

// giveVerdict writes a verdict into the review log. A line without a draft takes no decision over, which is enough here.
func giveVerdict(t *testing.T, shop *roundtest.Shop) {
	t.Helper()
	entry := reviews.Entry{ADRID: "derived-pr-1", Verdict: "rejected", Reviewer: "Ada", At: "2026-12-01T09:00:00Z"}
	if err := reviews.Append(shop.Repo.ReviewLog, entry); err != nil {
		t.Fatal(err)
	}
	r, err := shop.Setup.WithDefaults().Runner(t.Context(), runner.Options{
		Repo: shop.Repo, Board: openBoard(t, shop), Gateway: llm.Fake{}, Only: round.ShowVerdict(), RecordedFrames: true, Source: "review",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func openBoard(t *testing.T, shop *roundtest.Shop) *board.Board {
	t.Helper()
	b, err := board.Open(t.Context(), shop.Board)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return b
}

func TestWhileVerdictsWaitARoundFollowsThemOnlyAfterANewCommit(t *testing.T) {
	t.Parallel()
	shop := roundtest.New(t)
	shop.Round(t)
	giveVerdict(t, shop)
	if got := waiting(t, shop); got != 1 {
		t.Fatalf("%d decisions wait", got)
	}
	shop.Said()

	shop.Round(t)
	said := shop.Said()
	const held = "1 reviewed decisions wait: the thinkers behind them run with the next commit, or with checky apply-reviews"
	if !slices.Contains(said, held) || waiting(t, shop) != 1 {
		t.Errorf("the round did not hold back: %q", said)
	}
	for _, line := range said {
		for _, id := range []string{"classify.drift", "relate.adr", "judge.finding", "detector.rules"} {
			if strings.HasPrefix(line, id) {
				t.Errorf("a thinker behind the decisions ran: %s", line)
			}
		}
	}

	shop.Commit(t, "2026-11-28", "one more line")
	if !shop.Round(t) || waiting(t, shop) != 0 {
		t.Error("after a new commit everything runs and nothing waits")
	}
}

// In the mode now no thinker is held for the verdicts. With the models off those behind them stop, and a later round that
// waits for their retry time does not follow the verdict either.
func TestARunThatWaitsForItsRetryDoesNotFollowTheVerdicts(t *testing.T) {
	t.Parallel()
	shop := roundtest.New(t)
	shop.Round(t)
	giveVerdict(t, shop)
	shop.WithEnv("CHECKY_REVIEW_APPLY=now")
	retries := runner.NewRetries()
	for range 2 {
		shop.RoundWith(t, llm.Off{}, retries)
		if got := waiting(t, shop); got != 1 {
			t.Errorf("%d decisions wait", got)
		}
	}
}

func TestApplyModeOf(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, limit, variable string
		want                  round.ApplyMode
		err                   string
	}{
		{name: "nothing stated", want: round.Later},
		{name: "the limit of the repository", limit: "now", want: round.Now},
		{name: "the variable wins", limit: "now", variable: "later", want: round.Later},
		{name: "blanks and case", variable: " NOW ", want: round.Now},
		{name: "unknown", variable: "cheap", err: "CHECKY_REVIEW_APPLY and the limit review_apply are one of: later, now, not 'cheap'"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			shop := roundtest.New(t)
			shop.Repo.Limits.ReviewApply = tt.limit
			got, err := round.ApplyModeOf(shop.Repo, func(string) string { return tt.variable })
			if got != tt.want || tt.err == "" && err != nil || tt.err != "" && (err == nil || err.Error() != tt.err) {
				t.Errorf("got %q, %v", got, err)
			}
		})
	}
}
