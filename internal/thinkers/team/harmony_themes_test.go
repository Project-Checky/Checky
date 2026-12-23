package team

import (
	"encoding/json/v2"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/recordedtest"
)

const (
	up    = kind.MovementUp
	down  = kind.MovementDown
	level = kind.MovementLevel
	open  = kind.MovementNotEnoughData

	look = kind.FlagLook
	good = kind.FlagGood
	none = kind.FlagNone
)

func readFile[T any](t *testing.T, path string) T {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func equal[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %+v\nwant %+v", what, got, want)
	}
}

// figures are the baseline and the latest value of some signals.
type figures map[string][2]float64

var usualFigures = figures{
	medianMinutes: {1140, 640}, reviewersPerPR: {1.6, 1.9}, shareWithoutApproval: {0.115, 0.17}, shareTense: {0.03, 0.05},
	sharePeopleReviewing: {0.615, 0.73}, threadsPerPR: {2.45, 1.9}, shareWarm: {0.24, 0.31}, shareThanks: {0.15, 0.1},
	commentsPer100Lines: {1.6, 1.2}, shareThin: {0.2, 0.25},
}

func (f figures) with(id string, before, now float64) figures {
	changed := maps.Clone(f)
	changed[id] = [2]float64{before, now}
	return changed
}

// moved gives the signals their movements, in order, with the figures of each. All others have not enough data.
func moved(f figures, ids []string, ways ...string) movements {
	moves := make(movements)
	for i, way := range ways {
		moves[ids[i]] = movement{way: way}
	}
	for id, values := range f {
		moves[id] = movement{way: moves[id].way, baseline: &values[0], now: &values[1]}
	}
	return moves
}

var (
	spreadIDs = []string{reviewersPerPR, sharePeopleReviewing, effectiveReviewers}
	toneIDs   = []string{shareWarm, shareTense, shareThanks, sharePositiveSigns}
)

func TestTheThemesCoverEverySignalInAFixedOrder(t *testing.T) {
	t.Parallel()
	var ids, labels, listed, signals []string
	for _, d := range ledger.Themes {
		ids, labels, listed = append(ids, d.ID), append(labels, d.Label), append(listed, d.Signals...)
		if d.Question == "" {
			t.Errorf("%s has no question", d.ID)
		}
	}
	for _, d := range ledger.Signals {
		signals = append(signals, d.ID)
		if d.Label == "" || d.Noun == "" || d.Unit == "" || (d.Group != "collaboration" && d.Group != "tone") {
			t.Errorf("signal %+v", d)
		}
	}
	equal(t, "themes", ids, []string{"spread", "depth", "flow", "tone"})
	equal(t, "labels", labels, []string{"Review spread", "Review depth", "Flow", "Tone"})
	slices.Sort(listed)
	equal(t, "signals of the themes", listed, slices.Sorted(slices.Values(signals)))
	equal(t, "signals", signals, []string{
		reviewersPerPR, sharePeopleReviewing, effectiveReviewers, shareChangesAsked, threadsPerPR, commentsPer100Lines, shareSelfMerged,
		shareWithoutApproval, shareThin, medianMinutes, sharePositiveSigns, shareWarm, shareTense, shareThanks,
	})
	equal(t, "depth", ledger.theme("depth").Signals, slices.Concat(discussionSignals, bypassSignals, []string{shareChangesAsked}))
}

// themeCases are the cases that dashboard/scripts/harmonyThemes.mjs must answer alike.
type themeCases struct {
	Movement []struct {
		Latest, Baseline *float64
		Band             float64
		Expect           string
	}
	Cases []struct {
		Name    string
		Signals map[string][4]any // movement, baseline, latest, reason
		Expect  struct {
			Themes   []themeAnswer
			Headline string
		}
	}
}

type themeAnswer struct {
	ID, Reading, Flag, Sentence, Question string
}

func readCases(t *testing.T) themeCases {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "harmony_themes_cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases themeCases
	if err := json.Unmarshal(data, &cases, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	if len(cases.Cases) == 0 || len(cases.Movement) == 0 {
		t.Fatal("no cases")
	}
	return cases
}

func caseSignals(given map[string][4]any) []kind.HarmonySignal {
	var signals []kind.HarmonySignal
	number := func(value any) *float64 {
		if x, ok := value.(float64); ok {
			return &x
		}
		return nil
	}
	for _, d := range ledger.Signals {
		s := kind.HarmonySignal{ID: d.ID, Movement: open}
		if g, found := given[d.ID]; found {
			s.Movement, s.Reason = fmt.Sprint(g[0]), fmt.Sprint(g[3])
			s.Baseline, s.Latest.Value = number(g[1]), number(g[2])
		}
		signals = append(signals, s)
	}
	return signals
}

func answersOf(themes []kind.HarmonyTheme) []themeAnswer {
	var answers []themeAnswer
	for _, th := range themes {
		answers = append(answers, themeAnswer{th.ID, th.Reading, th.Flag, th.Sentence, th.Question})
	}
	return answers
}

func TestTheSharedCases(t *testing.T) {
	t.Parallel()
	cases := readCases(t)
	readings, headlines, sentences := make(map[string]bool), make(map[string]bool), ""
	for _, test := range cases.Cases {
		t.Run(test.Name, func(t *testing.T) {
			themes := readThemes(caseSignals(test.Signals))
			equal(t, "themes", answersOf(themes), test.Expect.Themes)
			equal(t, "headline", headline(themes), test.Expect.Headline)
		})
		headlines[test.Expect.Headline] = true
		for _, th := range test.Expect.Themes {
			readings[th.ID+", "+th.Reading+", "+th.Flag] = true
			sentences += th.Sentence
		}
	}
	for _, m := range cases.Movement {
		equal(t, fmt.Sprintf("movement %+v", m), movementOf(m.Latest, m.Baseline, m.Band), m.Expect)
	}
	t.Run("they cover every reading", func(t *testing.T) {
		for _, want := range []string{
			"spread, Broadening, good", "spread, Narrowing, look", "spread, Steady, none", "spread, Mixed, none",
			"spread, Not enough data, none", "depth, Getting shallower, look", "depth, Getting deeper, good", "depth, Steady, none",
			"depth, Mixed, none", "depth, Not enough data, none", "flow, Faster, good", "flow, Faster, none", "flow, Slower, look",
			"flow, Slower, none", "flow, Steady, none", "flow, Not enough data, none", "tone, More tense, look", "tone, Warmer, good",
			"tone, Calmer, good", "tone, Cooler, none", "tone, Mixed, none", "tone, Steady, none", "tone, First reading, none",
			"tone, Not measured, none",
		} {
			if !readings[want] {
				t.Errorf("no case for %s", want)
			}
		}
		for _, want := range []string{
			"Steady.", "Nothing stands out.", "Steady, with one thing to look at.", "Two things to look at.", "One thing is going well.",
			"Two things are going well.", "Not enough data yet.",
		} {
			if !headlines[want] {
				t.Errorf("no case for the headline %q", want)
			}
		}
		if !strings.Contains(sentences, "0.4%") || strings.Contains(sentences, "<1%") {
			t.Error("the cases do not show a small share")
		}
	})
}

// themeTest is a row of movements with the theme it gives.
type themeTest struct {
	name          string
	ways          []string
	reading, flag string
}

func checkTheme(t *testing.T, test themeTest, got kind.HarmonyTheme) {
	t.Helper()
	what := fmt.Sprintf("%s %v", test.name, test.ways)
	equal(t, what, [2]string{got.Reading, got.Flag}, [2]string{test.reading, test.flag})
	equal(t, what+" has a question", got.Question != "", test.flag == look)
}

func TestReviewSpread(t *testing.T) {
	t.Parallel()
	for _, test := range []themeTest{
		{"", []string{up, up, level}, "Broadening", good},
		{"", []string{up, up, open}, "Broadening", good},
		{"", []string{down, down, level}, "Narrowing", look},
		{"one down is no narrowing", []string{down, level, level}, "Mixed", none},
		{"", []string{down, open, level}, "Mixed", none},
		{"", []string{level, level, level}, "Steady", none},
		{"", []string{level, level, open}, "Steady", none},
		{"", []string{up, down, level}, "Mixed", none},
		{"", []string{up, up, down}, "Mixed", none},
		{"", []string{up, open, open}, "Not enough data", none},
		{"", []string{open, open, open}, "Not enough data", none},
	} {
		got := readSpread(moved(usualFigures, spreadIDs, test.ways...))
		checkTheme(t, test, got)
		equal(t, "signals", got.Signals, spreadIDs)
	}
}

func TestLevelIsClaimedOnlyForSignalsThatAreLevel(t *testing.T) {
	t.Parallel()
	said := func(ways ...string) string { return readSpread(moved(usualFigures, spreadIDs, ways...)).Sentence }
	equal(t, "one open", said(up, open, level), "Reviewers per pull request rose from 1.60 to 1.90, while one other signal held level "+
		"and one has no comparison yet.")
	if text := said(up, up, open); !strings.HasSuffix(text, ", while one other signal has no comparison yet.") ||
		strings.Contains(text, "held level") {
		t.Errorf("got %q", text)
	}
	equal(t, "steady", said(level, level, open), "Two of the three signals the reading uses held level with the quarters before, and "+
		"one has no comparison yet.")
}

func TestReviewDepth(t *testing.T) {
	t.Parallel()
	// comments, threads, thin, without approval, self merged
	for _, test := range []themeTest{
		{"", []string{down, level, level, up, level}, "Getting shallower", look},
		{"", []string{level, level, up, up, level}, "Getting shallower", look},
		{"three shallow, one deep", []string{down, down, level, up, down}, "Getting shallower", look},
		{"fewer comments alone can mean cleaner changes", []string{down, down, level, level, level}, "Mixed", none},
		{"as many deep as shallow", []string{down, up, level, up, down}, "Mixed", none},
		{"", []string{up, level, level, down, level}, "Getting deeper", good},
		{"", []string{level, level, down, down, level}, "Getting deeper", good},
		{"more comments alone is not deeper either", []string{up, up, level, level, level}, "Mixed", none},
		{"", []string{level, level, level, level, level}, "Steady", none},
		{"", []string{level, open, open, level, open}, "Steady", none},
		{"", []string{level, level, level, up, level}, "Mixed", none},
		{"", []string{down, open, open, open, open}, "Not enough data", none},
	} {
		got := readDepth(moved(usualFigures, depthSignals, test.ways...))
		checkTheme(t, test, got)
		if !slices.Contains(got.Signals, shareChangesAsked) {
			t.Errorf("signals %v", got.Signals)
		}
	}
	t.Run("the change requests belong to no rule", func(t *testing.T) {
		for _, way := range []string{up, down} {
			moves := moved(usualFigures, depthSignals, level, level, level, level, level)
			moves[shareChangesAsked] = movement{way: way}
			equal(t, way, readDepth(moves).Reading, "Steady")
		}
	})
}

func TestReviewDepthSentences(t *testing.T) {
	t.Parallel()
	said := func(ways ...string) string { return readDepth(moved(usualFigures, depthSignals, ways...)).Sentence }
	equal(t, "two signs", said(level, down, level, up, level), "The share merged without an approval rose from 12% to 17%, and review "+
		"threads per pull request fell from 2.45 to 1.90.")
	for want, text := range map[string]string{
		// a third sign is counted by what it means, not by its direction
		", and one more signal also points to shallower review.": said(down, down, level, up, level),
		", with no rise in merges around review.":                said(down, down, level, level, level),
		"; merges around review have no comparison yet.":         said(down, down, open, open, open),
	} {
		if !strings.HasSuffix(text, want) {
			t.Errorf("got %q, want the end %q", text, want)
		}
	}
	if text := said(down, open, open, open, open); !strings.HasPrefix(text,
		"Only one of the five signals the reading uses (comments, threads, thin reviews") {
		t.Errorf("got %q", text)
	}
}

func TestFlow(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ way, depth, reading, flag string }{
		{down, "Steady", "Faster", good}, {down, "Getting deeper", "Faster", good}, {down, "Getting shallower", "Faster", none},
		{down, "Mixed", "Faster", none}, {down, "Not enough data", "Faster", none}, {up, "Steady", "Slower", look},
		{up, "Getting shallower", "Slower", look}, {up, "Mixed", "Slower", look}, {up, "Getting deeper", "Slower", none},
		{level, "Steady", "Steady", none}, {open, "Steady", "Not enough data", none},
	} {
		got := readFlow(moved(usualFigures, []string{medianMinutes}, test.way), test.depth, "")
		checkTheme(t, themeTest{test.depth, []string{test.way}, test.reading, test.flag}, got)
	}
	said := func(way, depth, reason string) string {
		return readFlow(moved(usualFigures, []string{medianMinutes}, way), depth, reason).Sentence
	}
	const fell = "The median time to merge fell from 19.0 h to 10.7 h"
	equal(t, "steady", said(down, "Steady", ""), fell+".")
	equal(t, "shallower", said(down, "Getting shallower", ""), fell+", together with shallower reviews.")
	equal(t, "mixed", said(down, "Mixed", ""), fell+".")
	if text := said(up, "Getting deeper", ""); !strings.HasSuffix(text, ", with the time going into deeper reviews.") {
		t.Errorf("got %q", text)
	}
	equal(t, "a reason", said(open, "Steady", "Only 3 pull requests."), "Only 3 pull requests.")
}

func TestFlowFollowsDepth(t *testing.T) {
	t.Parallel()
	changed := map[string]string{shareWithoutApproval: up, threadsPerPR: down, medianMinutes: down}
	var signals []kind.HarmonySignal
	for _, d := range ledger.Signals {
		way := changed[d.ID]
		if way == "" {
			way = level
		}
		signals = append(signals, kind.HarmonySignal{ID: d.ID, Movement: way, Baseline: new(1.0), Latest: kind.HarmonyLatest{Value: new(1.0)}})
	}
	var got [][3]string
	for _, th := range readThemes(signals) {
		got = append(got, [3]string{th.ID, th.Reading, th.Flag})
	}
	equal(t, "themes", got, [][3]string{
		{"spread", "Steady", none}, {"depth", "Getting shallower", look}, {"flow", "Faster", none}, {"tone", "Steady", none},
	})
}

const notMeasuredReason = "The tone of comments was not measured."

func TestTone(t *testing.T) {
	t.Parallel()
	// warm, tense, thanks, positive signs
	for _, test := range []themeTest{
		{"", []string{level, up, level, level}, "More tense", look},
		{"tense wins over warmer", []string{up, up, up, level}, "More tense", look},
		{"", []string{up, level, level, level}, "Warmer", good},
		{"", []string{open, level, up, level}, "Warmer", good},
		{"warmer wins over calmer", []string{up, down, level, level}, "Warmer", good},
		{"warm up and thanks down", []string{up, level, down, level}, "Mixed", none},
		{"", []string{down, down, up, level}, "Mixed", none},
		{"", []string{open, down, open, level}, "Calmer", good},
		{"", []string{level, down, level, up}, "Calmer", good},
		{"calmer needs neither warm nor thanks down", []string{down, down, level, level}, "Cooler", none},
		{"", []string{down, level, level, level}, "Cooler", none},
		{"", []string{down, open, down, open}, "Cooler", none},
		{"", []string{level, level, level, down}, "Steady", none},
		{"", []string{level, open, open, up}, "Steady", none},
		{"reactions and emoji alone decide no reading", []string{open, open, open, up}, "Not measured", none},
		{"", []string{open, open, open, open}, "Not measured", none},
	} {
		// a signal without data has no value here: one with a value and no baseline is the first reading, tested below
		given := maps.Clone(usualFigures)
		for i, way := range test.ways {
			if way == open {
				delete(given, toneIDs[i])
			}
		}
		checkTheme(t, test, readTone(moved(given, toneIDs, test.ways...), notMeasuredReason))
	}
}

func TestToneSentences(t *testing.T) {
	t.Parallel()
	calmer := usualFigures.with(shareTense, 0.05, 0.03)
	for _, test := range []struct {
		name    string
		figures figures
		ways    []string
		want    string
	}{
		{"nothing", nil, []string{open, open, open, open}, "The tone of comments was not measured."},
		{"only signs", figures{sharePositiveSigns: {0.9, 0.95}}, []string{open, open, open, up},
			"The tone of comments was not measured; the positive share of reactions and emoji rose from 90% to 95%."},
		{"tense", usualFigures, []string{level, up, level, level}, "The share of comments read as tense rose from 3% to 5%."},
		{"mixed", usualFigures, []string{up, level, down, level}, "The share of comments read as warm rose from 24% to 31%, while the " +
			"share of comments that thank or praise fell from 15% to 10%."},
		{"warmer and calmer", calmer, []string{up, down, level, level}, "The share of comments read as warm rose from 24% to 31%, and " +
			"the share of comments read as tense fell from 5% to 3%."},
		// only one comment signal has a sign: the others are not said to be level
		{"calmer", figures{shareTense: {0.05, 0.03}}, []string{open, down, open, open}, "The share of comments read as tense fell from " +
			"5% to 3%, while two other signals have no comparison yet."},
	} {
		equal(t, test.name, readTone(moved(test.figures, toneIDs, test.ways...), notMeasuredReason).Sentence, test.want)
	}
	missing := readTone(movements{}, "Only 3 judged comments in 2025-Q4, fewer than 4.").Sentence
	equal(t, "a reason", missing, "The tone of comments was not measured: only 3 judged comments in 2025-Q4, fewer than 4.")
}

func TestToneFirstReading(t *testing.T) {
	t.Parallel()
	moves := movements{shareWarm: {now: new(0.31)}, shareTense: {now: new(0.004)}}
	got := readTone(moves, "No full quarter before 2025-Q4 states this value.")
	checkTheme(t, themeTest{"", nil, "First reading", none}, got)
	equal(t, "sentence", got.Sentence, "31% of judged comments read as warm and 0.4% as tense, and there is no earlier quarter to compare with.")
	equal(t, "headline", headline([]kind.HarmonyTheme{got, reads("Not enough data"), reads("Not enough data")}), "Not enough data yet.")
}

func reads(reading string) kind.HarmonyTheme { return kind.HarmonyTheme{Flag: none, Reading: reading} }

func flagged(flag string) kind.HarmonyTheme { return kind.HarmonyTheme{Flag: flag, Reading: "Warmer"} }

func TestHeadline(t *testing.T) {
	t.Parallel()
	calm, unknown := reads("Steady"), reads("Not enough data")
	for _, test := range []struct {
		want   string
		themes []kind.HarmonyTheme
	}{
		{"Steady.", []kind.HarmonyTheme{calm, calm, calm, calm}},
		{"Steady.", []kind.HarmonyTheme{calm, unknown, unknown, reads("Not measured")}},
		{"Nothing stands out.", []kind.HarmonyTheme{calm, calm, reads("Mixed"), calm}},
		{"Nothing stands out.", []kind.HarmonyTheme{calm, reads("Faster"), calm, reads("Cooler")}},
		{"Steady, with one thing to look at.", []kind.HarmonyTheme{flagged(look), calm, calm, calm}},
		{"Two things to look at.", []kind.HarmonyTheme{flagged(look), flagged(look), calm, calm}},
		{"One thing is going well.", []kind.HarmonyTheme{flagged(good), calm, calm, calm}},
		{"Three things are going well.", []kind.HarmonyTheme{flagged(good), flagged(good), flagged(good), calm}},
		{"One thing going well, one to look at.", []kind.HarmonyTheme{flagged(good), flagged(look), calm, calm}},
		{"Two things going well, one to look at.", []kind.HarmonyTheme{flagged(good), flagged(look), flagged(good), calm}},
		{"Not enough data yet.", []kind.HarmonyTheme{unknown, unknown, unknown, reads("Not measured")}},
		{"Not enough data yet.", []kind.HarmonyTheme{unknown, unknown, unknown, reads("First reading")}},
	} {
		equal(t, test.want, headline(test.themes), test.want)
	}
}

func TestValuesInSentences(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		id     string
		values []float64
		want   []string
	}{
		{shareThin, []float64{0.195}, []string{"20%"}},
		{shareThin, []float64{0.004}, []string{"0.4%"}},
		{shareTense, []float64{0.004, 0.012}, []string{"0.4%", "1.2%"}}, // one precision for the pair
		{shareThin, []float64{0.125}, []string{"13%"}},                  // half up, as toFixed of JavaScript
		{medianMinutes, []float64{640}, []string{"10.7 h"}},
		{medianMinutes, []float64{45}, []string{"45 min"}},
		{medianMinutes, []float64{59.6}, []string{"1.0 h"}}, // the unit follows the rounded value
		{medianMinutes, []float64{2879.9}, []string{"2.0 d"}},
		{medianMinutes, []float64{3000}, []string{"2.1 d"}},
		{reviewersPerPR, []float64{2, 2.4}, []string{"2.00", "2.40"}},
		{reviewersPerPR, []float64{12, 12.45}, []string{"12.0", "12.4"}},
		{effectiveReviewers, []float64{3}, []string{"3"}},
	} {
		equal(t, fmt.Sprint(test.id, test.values), formatValues(test.id, test.values...), test.want)
	}
}

// The sample note is generated by the port in JavaScript. On its own signals the thinker must write the same themes.
func TestTheSampleOfTheDashboardReadsAsTheThinkerWould(t *testing.T) {
	t.Parallel()
	file := readFile[struct {
		Notes []struct {
			Payload kind.TeamHarmony `json:"payload"`
		} `json:"notes"`
	}](t, filepath.Join(recordedtest.Root(), "dashboard", "sample-results", "sample", "notes", "team.harmony.json"))
	if len(file.Notes) != 1 {
		t.Fatalf("%d notes", len(file.Notes))
	}
	payload := file.Notes[0].Payload
	equal(t, "themes", payload.Themes, readThemes(payload.Signals))
	equal(t, "headline", payload.Headline, headline(payload.Themes))
	flags := make(map[string]bool)
	for _, th := range payload.Themes {
		flags[th.Flag] = true
	}
	equal(t, "flags", flags, map[string]bool{look: true, good: true, none: true})
}
