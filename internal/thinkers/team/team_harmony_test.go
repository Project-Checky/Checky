package team

import (
	"encoding/json/v2"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/recordedtest"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

// pull is a merged pull request with what the ledger counts.
type pull struct {
	number                                   int
	merged, author                           string
	reviewers                                []string
	approvals, asked, threads, comments      int
	lines, minutes, goodSigns, badSigns      int
	thin, selfMerge, bot, discussed, noLogin bool
	tones                                    []kind.CommentTone
}

// reviewed is a pull request with the usual numbers: everybody who reviewed approved. change may be nil.
func reviewed(number int, merged, author string, reviewers []string, change func(*pull)) pull {
	p := pull{
		number: number, merged: merged, author: author, reviewers: reviewers, approvals: len(reviewers), threads: 1, comments: 2,
		lines: 100, minutes: 60,
	}
	if change != nil {
		change(&p)
	}
	return p
}

func toned(tone string, confidence, thanks float64) kind.CommentTone {
	return kind.CommentTone{Tone: tone, Confidence: &confidence, Thanks: &thanks, Model: "fake-jev"}
}

// usualPulls: 2025-Q1 and Q3 have three active people, Q2 has two and states nothing, Q4 is the latest full quarter and
// 2026-Q1 is partial.
func usualPulls() []pull {
	return []pull{
		reviewed(1, "2025-02-01T10:00:00Z", "ada", []string{"ben"}, nil),
		reviewed(2, "2025-02-02T10:00:00Z", "ben", []string{"cem"}, nil),
		reviewed(3, "2025-05-01T10:00:00Z", "ada", []string{"ben"}, nil),
		reviewed(4, "2025-05-02T10:00:00Z", "ben", []string{"ada"}, nil),
		reviewed(5, "2025-08-01T10:00:00Z", "ada", []string{"ben", "cem"}, nil),
		reviewed(6, "2025-08-02T10:00:00Z", "ben", []string{"ada", "cem"}, nil),
		reviewed(7, "2025-11-01T10:00:00Z", "ada", []string{"ben", "cem"}, func(p *pull) {
			p.asked, p.threads, p.comments, p.minutes = 1, 2, 4, 30
			p.discussed, p.goodSigns, p.badSigns = true, 3, 1
			p.tones = []kind.CommentTone{toned("warm", 0.9, 0.9), toned("tense", 0.7, 0.1)}
		}),
		reviewed(8, "2025-11-02T10:00:00Z", "ben", []string{"ada"}, func(p *pull) {
			p.approvals, p.threads, p.comments, p.lines, p.minutes = 0, 0, 0, 50, 90
			p.thin, p.selfMerge, p.discussed, p.goodSigns = true, true, true, 1
			p.tones = []kind.CommentTone{toned("neutral", 0.8, 0.2), toned("unclear", 0.9, 0), toned("warm", 0.5, 0.8)}
		}),
		reviewed(9, "2025-11-03T10:00:00Z", "cem", []string{"ada"}, func(p *pull) { p.lines = 50 }),
		reviewed(98, "2025-11-04T10:00:00Z", "dependabot", []string{"ada"}, func(p *pull) {
			p.bot, p.discussed, p.goodSigns = true, true, 50
			p.tones = []kind.CommentTone{toned("tense", 0.9, 0)}
		}),
		reviewed(10, "2026-01-15T10:00:00Z", "ada", []string{"ben"}, nil),
	}
}

// anchorOf returns a note on the board of the bench. The tone of a comment must name one that exists.
func anchorOf(t *testing.T, bench *thinkertest.Bench) string {
	t.Helper()
	first := thinkertest.NewBench(t, bench.Repo)
	first.Board = bench.Board
	first.Give("repo", reviewed(1000, "2025-01-02T10:00:00Z", "ada", nil, nil).notes("")...)
	first.Run(t, teamHarmony{})
	notes := thinkertest.Notes[kind.Question](t, bench.Board, "question")
	if len(notes) == 0 {
		t.Fatal("no note to stand on")
	}
	return notes[0].ID
}

// notes returns what the feeders and other thinkers write about the pull request. comment is the note its tones name.
func (p pull) notes(comment string) []note.Draft {
	draft := func(kindName string, payload any, locator *note.Locator) note.Draft {
		return note.Draft{
			Kind: kindName, Summary: fmt.Sprintf("%s of #%d.", kindName, p.number), Payload: payload, ValidFrom: p.merged, Locator: locator,
			Subjects: []note.Subject{note.About("pr", fmt.Sprint(p.number))},
		}
	}
	at := &note.Locator{URL: new(fmt.Sprintf("https://github.com/example/shop/pull/%d", p.number))}
	author, mergedBy := kind.AuthorUser, "someone"
	if p.bot {
		author = kind.AuthorBot
	}
	if p.selfMerge {
		mergedBy = p.author
	}
	drafts := []note.Draft{draft("change.review", kind.ChangeReview{
		ChangeID: fmt.Sprintf("pr:%d", p.number), PRNumber: p.number, MergedAt: p.merged, Author: p.author, MergedBy: &mergedBy, Bot: p.bot,
		SelfMerge: p.selfMerge, Approvals: p.approvals, ChangesRequested: p.asked, Reviewers: len(p.reviewers), ReviewComments: p.comments,
		ReviewThreads: p.threads, ChangedLines: p.lines, LinesSource: "github", MinutesToMerge: &p.minutes, Thin: p.thin, ReviewsComplete: true,
	}, nil)}
	if !p.noLogin {
		drafts = append(drafts, draft("github.review", kind.PullReview{
			Number: p.number, Author: p.author, AuthorType: author, MergedAt: &p.merged, Reviewers: p.reviewers,
		}, at))
	}
	if p.discussed {
		drafts = append(drafts, draft("github.discussion", kind.PullDiscussion{
			Number: p.number, MergedAt: p.merged, AuthorType: author, Complete: true, CommentsPeople: len(p.tones) + 1, CommentsBots: 1,
			ReactionsPositive: p.goodSigns - 1, EmojiPositive: 1, ReactionsNegative: p.badSigns,
		}, at))
	}
	for i, tone := range p.tones {
		tone.Comment, tone.Number, tone.MergedAt = comment, p.number, p.merged
		d := draft("comment.tone", tone, nil)
		d.Summary = fmt.Sprintf("Tone %d of #%d.", i, p.number)
		drafts = append(drafts, d)
	}
	return drafts
}

type harmonyNote = thinker.Note[kind.TeamHarmony]

// harmonyOf runs team.harmony with small thresholds. change may be nil.
func harmonyOf(t *testing.T, pulls []pull, change func(*thinkertest.Bench)) (harmonyNote, *thinkertest.Bench) {
	t.Helper()
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	bench.Repo.HistorySince = "2025-01-01"
	rules := &bench.Repo.Ranking.Harmony
	rules.MinPeople, rules.MinPullRequests, rules.MinComments, rules.MinSigns = 3, 2, 2, 2
	if change != nil {
		change(bench)
	}
	comment := anchorOf(t, bench)
	for _, p := range pulls {
		bench.Give("repo", p.notes(comment)...)
	}
	return runHarmony(t, bench), bench
}

func runHarmony(t *testing.T, bench *thinkertest.Bench) harmonyNote {
	t.Helper()
	report := bench.Run(t, teamHarmony{})
	if len(report.Lines) != 1 || report.Lines[0].Status != board.Done || report.Lines[0].Rejected > 0 {
		t.Fatalf("runs %+v", report.Lines)
	}
	notes := thinkertest.Notes[kind.TeamHarmony](t, bench.Board, "team.harmony")
	if len(notes) != 1 {
		t.Fatalf("got %d notes", len(notes))
	}
	return notes[0]
}

func signalsOf(n harmonyNote) map[string]kind.HarmonySignal {
	signals := make(map[string]kind.HarmonySignal)
	for _, s := range n.Payload.Signals {
		signals[s.ID] = s
	}
	return signals
}

func TestTheLatestFullQuarterAgainstTheMedianOfTheEarlierOnes(t *testing.T) {
	t.Parallel()
	n, bench := harmonyOf(t, usualPulls(), nil)
	p := n.Payload
	var names []string
	for _, q := range p.Quarters {
		names = append(names, q.Quarter)
	}
	equal(t, "quarters", names, []string{"2025-Q1", "2025-Q2", "2025-Q3", "2025-Q4", "2026-Q1"})
	q4 := p.Quarters[3]
	equal(t, "range", [2]string{q4.From, q4.To}, [2]string{"2025-10-01T00:00:00Z", "2026-01-01T00:00:00Z"})
	equal(t, "partial, enough", [2]bool{q4.Partial, q4.EnoughPeople}, [2]bool{false, true})
	equal(t, "merged", q4.MergedPullRequests, 3) // the pull request of the bot is left out
	for id, want := range map[string]float64{
		reviewersPerPR: 4.0 / 3, sharePeopleReviewing: 1, effectiveReviewers: 1 / 0.375, shareChangesAsked: 1.0 / 3, threadsPerPR: 1,
		commentsPer100Lines: 3, shareSelfMerged: 1.0 / 3, shareWithoutApproval: 1.0 / 3, shareThin: 1.0 / 3, medianMinutes: 60,
		sharePositiveSigns: 0.8, shareWarm: 1.0 / 3, shareTense: 1.0 / 3, shareThanks: 1.0 / 3,
	} {
		if got := q4.Values[id]; got == nil || math.Abs(*got-want) > 1e-6 {
			t.Errorf("%s: got %v, want %v", id, got, want)
		}
	}
	equal(t, "values", len(q4.Values), 14)
	// Pairs: ben, cem, ada, ada. Judged: warm, tense and neutral with enough confidence, not the unclear one and not the
	// warm one below 0.6, which thanks too and must not count for the thanks either.
	for id, want := range map[string]int{
		effectiveReviewers: 4, shareWarm: 3, shareThanks: 3, sharePeopleReviewing: 3, sharePositiveSigns: 5, reviewersPerPR: 3,
	} {
		equal(t, "base of "+id, q4.N[id], want)
	}
	last := p.Quarters[4]
	equal(t, "last quarter", [2]any{last.Partial, last.To}, [2]any{true, "2026-01-15T10:00:00Z"})
	// two active people: the quarter states nothing, no count either
	q2 := p.Quarters[1]
	equal(t, "a quarter of two", [4]any{q2.Partial, q2.EnoughPeople, q2.MergedPullRequests, len(q2.N)}, [4]any{false, false, 0, 0})
	equal(t, "its signals", len(q2.Values), 14)
	for id, value := range q2.Values {
		if value != nil {
			t.Errorf("%s has the value %v in a quarter of two people", id, *value)
		}
	}

	signals := signalsOf(n)
	for i, d := range ledger.Signals {
		s := p.Signals[i]
		equal(t, d.ID, [4]string{s.ID, s.Label, s.Group, s.Unit}, [4]string{d.ID, d.Label, d.Group, d.Unit})
	}
	rpp := signals[reviewersPerPR]
	equal(t, "latest", [3]any{*rpp.Latest.Quarter, *rpp.Latest.Value, rpp.Latest.N}, [3]any{"2025-Q4", 1.333333, 3})
	equal(t, "movement", [3]any{*rpp.Baseline, rpp.Movement, rpp.Reason}, [3]any{1.5, down, ""}) // median of 1 (Q1) and 2 (Q3)
	asked := signals[shareChangesAsked]
	equal(t, "change requests", [2]any{*asked.Baseline, asked.Movement}, [2]any{0.0, up})
	equal(t, "threads", signals[threadsPerPR].Movement, level)
	equal(t, "minutes", signals[medianMinutes].Movement, level)
	warm := signals[shareWarm]
	equal(t, "warm", [2]string{warm.Movement, warm.Reason},
		[2]string{open, "No full quarter before 2025-Q4 states this value, so there is no baseline."})

	equal(t, "coverage", p.Coverage, kind.HarmonyCoverage{PullRequests: 10, WithDiscussion: 2, Comments: 7, CommentsJudged: 3, BotComments: 2})
	equal(t, "model", *p.ToneModel, "fake-jev")
	equal(t, "window", [2]string{p.WindowFrom, p.WindowTo}, [2]string{"2025-01-01", "2026-01-15T10:00:00Z"})
	equal(t, "thresholds", p.Thresholds, kind.HarmonyThresholds{
		MinPeople: 3, MinPullRequests: 2, MinComments: 2, MinSigns: 2, ToneMinConfidence: 0.6, LevelBand: 0.05, ToneSamplePerQuarter: 400,
		BaselineQuarters: 4,
	})
	if !strings.HasPrefix(p.Rule, "Calendar quarters by merge date") || !strings.Contains(p.Rule, "within 5% of it is level") {
		t.Errorf("rule %q", p.Rule)
	}
	if !strings.Contains(p.Caveats[0], "not how the team feels") ||
		!slices.Contains(p.Caveats, "The tone was judged for 3 of 7 comments, a sample of at most 400 per quarter.") {
		t.Errorf("caveats %q", p.Caveats)
	}
	equal(t, "summary", n.Summary, "Team harmony in 2025-Q4: 8 of 14 signals moved against the quarters before.")
	equal(t, "subject", n.Subjects, []note.Subject{note.About("repo", "shop")})
	equal(t, "level", n.Level, 2)
	sources, err := bench.Board.Outgoing(t.Context(), n.ID, board.RelationQuery{Type: note.DerivedFrom})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "sources", len(sources), 3)
	for _, r := range sources {
		if source, err := bench.Board.Get(t.Context(), r.Dst); err != nil || source.Kind != "change.review" {
			t.Errorf("source %+v, %v", source, err)
		}
	}
	checkThemes(t, n)
}

// checkThemes checks what holds for the themes of every note.
func checkThemes(t *testing.T, n harmonyNote) {
	t.Helper()
	equal(t, "themes", n.Payload.Themes, readThemes(n.Payload.Signals))
	equal(t, "headline", n.Payload.Headline, headline(n.Payload.Themes))
	// the tone shares of the test have a latest value and no earlier quarter
	equal(t, "tone", n.Payload.Themes[3].Reading, "First reading")
	for i, th := range n.Payload.Themes {
		equal(t, th.ID, th.Signals, ledger.Themes[i].Signals)
		if !strings.HasSuffix(th.Sentence, ".") || (th.Question != "") != (th.Flag == look) || strings.Contains(strings.ToLower(th.Sentence), "mood") {
			t.Errorf("theme %+v", th)
		}
	}
}

func TestEachThresholdGivesNoValueAndAReason(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		change func(*thinkertest.Bench)
		signal string
		reason string
	}{
		{"pull requests", func(b *thinkertest.Bench) { b.Repo.Ranking.Harmony.MinPullRequests = 4 }, reviewersPerPR,
			"Only 3 pull requests of people were merged in 2025-Q4, fewer than 4."},
		{"pull requests, people", func(b *thinkertest.Bench) { b.Repo.Ranking.Harmony.MinPullRequests = 4 }, effectiveReviewers,
			"Only 3 pull requests of people were merged in 2025-Q4, fewer than 4."},
		{"signs", func(b *thinkertest.Bench) { b.Repo.Ranking.Harmony.MinSigns = 6 }, sharePositiveSigns,
			"Only 5 positive or negative reactions and emoji in 2025-Q4, fewer than 6."},
		{"comments", func(b *thinkertest.Bench) { b.Repo.Ranking.Harmony.MinComments = 4 }, shareWarm,
			"Only 3 judged comments in 2025-Q4, fewer than 4."},
		{"comments, thanks", func(b *thinkertest.Bench) { b.Repo.Ranking.Harmony.MinComments = 4 }, shareThanks,
			"Only 3 judged comments in 2025-Q4, fewer than 4."},
		{"confidence", func(b *thinkertest.Bench) { b.Repo.Ranking.Harmony.ToneMinConfidence = 0.95 }, shareTense,
			"Only 0 judged comments in 2025-Q4, fewer than 2."},
		{"people", func(b *thinkertest.Bench) { b.Repo.Ranking.Harmony.MinPeople = 4 }, threadsPerPR,
			"Fewer than 4 people opened or reviewed a pull request in 2025-Q4, so the quarter states nothing."},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			n, _ := harmonyOf(t, usualPulls(), test.change)
			got := signalsOf(n)[test.signal]
			if got.Latest.Value != nil || got.Baseline != nil {
				t.Errorf("got %+v", got)
			}
			equal(t, "reason", [2]string{got.Movement, got.Reason}, [2]string{open, test.reason})
		})
	}
}

func TestWithoutToneAnswersTheToneIsNotMeasured(t *testing.T) {
	t.Parallel()
	pulls := usualPulls()
	comments := 0
	for i := range pulls {
		comments += len(pulls[i].tones)
		pulls[i].tones = nil
	}
	n, _ := harmonyOf(t, pulls, nil)
	signals := signalsOf(n)
	for _, id := range []string{shareWarm, shareTense, shareThanks} {
		if signals[id].Latest.Value != nil {
			t.Errorf("%s has a value", id)
		}
		equal(t, id, signals[id].Reason, toneNotMeasured)
	}
	equal(t, "signs", *signals[sharePositiveSigns].Latest.Value, 0.8) // reactions and emoji are counted, not judged
	if signals[reviewersPerPR].Latest.Value == nil || n.Payload.ToneModel != nil || comments == 0 {
		t.Errorf("note %+v", n.Payload)
	}
	equal(t, "judged", n.Payload.Coverage.CommentsJudged, 0)
	equal(t, "caveat", n.Payload.Caveats[2], toneNotMeasured)
}

func TestWithoutLoginsNobodyIsCounted(t *testing.T) {
	t.Parallel()
	for reason, missing := range map[string][]int{
		"Not every pull request of 2025-Q4 has a review record with its reviewers.":                        {9},
		"Fewer than 3 people opened or reviewed a pull request in 2025-Q4, so the quarter states nothing.": {7, 8, 9},
	} {
		pulls := usualPulls()
		for i := range pulls {
			pulls[i].noLogin = slices.Contains(missing, pulls[i].number)
			if len(missing) > 1 && pulls[i].number == 9 {
				pulls[i].author = "ada"
			}
		}
		n, _ := harmonyOf(t, pulls, nil)
		got := signalsOf(n)[sharePeopleReviewing]
		if got.Latest.Value != nil || got.Latest.N != 0 {
			t.Errorf("got %+v", got)
		}
		equal(t, "reason", got.Reason, reason)
	}
}

func TestAWindowWithoutAFullQuarter(t *testing.T) {
	t.Parallel()
	n, _ := harmonyOf(t, []pull{reviewed(1, "2025-02-01T10:00:00Z", "ada", []string{"ben"}, nil)}, nil)
	for _, s := range n.Payload.Signals {
		equal(t, s.ID, [2]any{s.Latest, s.Reason}, [2]any{kind.HarmonyLatest{}, "The window holds no full quarter yet."})
	}
	equal(t, "summary", n.Summary, "Team harmony has no full quarter yet, so no signal states a value.")
	equal(t, "headline", n.Payload.Headline, "Not enough data yet.")
	var readings []string
	for _, th := range n.Payload.Themes {
		readings = append(readings, th.Reading)
	}
	equal(t, "readings", readings, []string{"Not enough data", "Not enough data", "Not enough data", "Not measured"})
	equal(t, "flow", n.Payload.Themes[2].Sentence, "The window holds no full quarter yet.")
}

// A quarter without a value narrows the baseline. It does not reach back to an older quarter.
func TestTheBaselineIsTheFourQuartersRightBeforeTheLatest(t *testing.T) {
	t.Parallel()
	three, one := []string{"cem", "dan", "eve"}, []string{"cem"}
	var pulls []pull
	for i, q := range []struct {
		month     string
		reviewers []string
	}{{"2025-02", three}, {"2025-05", three}, {"2025-11", one}, {"2026-02", one}, {"2026-05", one}} {
		pulls = append(pulls, reviewed(20+2*i, q.month+"-01T10:00:00Z", "ada", q.reviewers, nil),
			reviewed(21+2*i, q.month+"-02T10:00:00Z", "ben", q.reviewers, nil))
	}
	pulls = append(pulls, reviewed(5, "2025-08-01T10:00:00Z", "ada", []string{"ben"}, nil),
		reviewed(6, "2025-08-02T10:00:00Z", "ben", []string{"ada"}, nil), reviewed(13, "2026-07-15T10:00:00Z", "ada", one, nil))
	n, _ := harmonyOf(t, pulls, nil)
	values := make(map[string]any)
	for _, q := range n.Payload.Quarters {
		values[q.Quarter] = nil
		if value := q.Values[reviewersPerPR]; value != nil {
			values[q.Quarter] = *value
		}
	}
	equal(t, "quarters", values, map[string]any{
		"2025-Q1": 3.0, "2025-Q2": 3.0, "2025-Q3": nil, "2025-Q4": 1.0, "2026-Q1": 1.0, "2026-Q2": 1.0, "2026-Q3": nil,
	})
	// 2025-Q2 to 2026-Q1, without the empty 2025-Q3: median of 3, 1 and 1. 2025-Q1 lies outside of the four
	rpp := signalsOf(n)[reviewersPerPR]
	equal(t, "signal", [3]any{*rpp.Latest.Quarter, *rpp.Baseline, rpp.Movement}, [3]any{"2026-Q2", 1.0, level})
}

func TestMovement(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		latest, baseline float64
		want             string
	}{
		{1.05, 1, level}, {1.06, 1, up}, {0.9, 1, down}, {0, 0, level}, {0.1, 0, up},
		// on a zero baseline the band is an absolute step: one tense comment in thirty is no rise
		{1.0 / 30, 0, level}, {0.05, 0, level}, {0.06, 0, up}, {-0.06, 0, down},
	} {
		equal(t, fmt.Sprint(test), movementOf(&test.latest, &test.baseline, 0.05), test.want)
	}
	equal(t, "no value", movementOf(nil, new(1.0), 0.05), open)
	equal(t, "no baseline", movementOf(new(1.0), nil, 0.05), open)
}

func TestEffectiveCount(t *testing.T) {
	t.Parallel()
	equal(t, "even", *effectiveCount(map[string]int{"a": 1, "b": 1, "c": 1, "d": 1}), 4)
	equal(t, "one", *effectiveCount(map[string]int{"a": 2}), 1)
	if got := effectiveCount(nil); got != nil {
		t.Errorf("nobody: %v", *got)
	}
}

// namesNobody fails the test when the note holds one of the names.
func namesNobody(t *testing.T, n harmonyNote, names []string) {
	t.Helper()
	payload, err := json.Marshal(n.Payload)
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload) + " " + n.Summary + " " + fmt.Sprint(n.Subjects)
	for _, name := range names {
		if regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(name) + `\b`).MatchString(text) {
			t.Errorf("the note names %s", name)
		}
	}
	for _, about := range n.Subjects {
		if about.Type == "person" {
			t.Errorf("the note is about %v", about)
		}
	}
}

func TestNoLoginInTheNote(t *testing.T) {
	t.Parallel()
	n, _ := harmonyOf(t, usualPulls(), nil)
	namesNobody(t, n, []string{"ada", "ben", "cem", "dependabot", "someone"})
}

// The recorded notes of the example, with thresholds small enough for its few pull requests.
func TestTheExampleNamesNoPerson(t *testing.T) {
	t.Parallel()
	bench := thinkertest.NewBench(t, thinkertest.Repo(t, "shop"))
	rules := &bench.Repo.Ranking.Harmony
	rules.MinPeople, rules.MinPullRequests, rules.MinComments, rules.MinSigns = 2, 1, 1, 1
	recorded, err := recordedtest.ReadGolden("shop", recordedtest.Fake)
	if err != nil {
		t.Fatal(err)
	}
	names, comment := map[string]bool{"coderabbitai": true}, anchorOf(t, bench)
	for _, n := range recorded.Notes {
		switch n.Kind {
		case "github.review":
			review, err := thinker.As[kind.PullReview](n)
			if err != nil {
				t.Fatal(err)
			}
			for _, login := range append(review.Payload.Reviewers, review.Payload.Author) {
				names[login] = true
			}
		case "git.commit":
			commit, err := thinker.As[kind.GitCommit](n)
			if err != nil {
				t.Fatal(err)
			}
			first, _, _ := strings.Cut(commit.Payload.AuthorName, " ")
			names[commit.Payload.AuthorName], names[first] = true, true
		}
		draft := note.Draft{
			Kind: n.Kind, Summary: n.Summary, Subjects: n.Subjects, Payload: n.Payload, ValidFrom: n.ValidFrom, Locator: n.Locator,
		}
		switch n.Kind {
		case "comment.tone":
			tone, err := thinker.As[kind.CommentTone](n)
			if err != nil {
				t.Fatal(err)
			}
			draft.Summary += " " + tone.Payload.Comment // one note per comment, also with the same comment id
			tone.Payload.Comment = comment
			draft.Payload = tone.Payload
			bench.Give("repo", draft)
		case "github.review", "change.review", "github.discussion":
			bench.Give("repo", draft)
		}
	}
	delete(names, "")
	n := runHarmony(t, bench)
	stated := 0
	for _, q := range n.Payload.Quarters {
		for _, value := range q.Values {
			if value != nil {
				stated++
			}
		}
	}
	if stated == 0 || n.Payload.Coverage.CommentsJudged == 0 || len(names) < 4 || n.Payload.Headline == "" {
		t.Errorf("%d values, names %v, note %+v", stated, names, n.Payload)
	}
	var list []string
	for name := range names {
		list = append(list, name)
	}
	namesNobody(t, n, list)
}
