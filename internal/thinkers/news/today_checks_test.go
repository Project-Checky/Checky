package news

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	gocmp "github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinker"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/modelrun"
)

func noteOf(t *testing.T, kindName, summary string, payload any) *note.Note {
	t.Helper()
	raw, err := canon.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return &note.Note{ID: "n_1", Kind: kindName, Summary: summary, Payload: raw}
}

func newsNote(t *testing.T, n *note.Note) thinker.Note[kind.NewsFacts] {
	t.Helper()
	facts, err := thinker.As[kind.NewsFacts](n)
	if err != nil {
		t.Fatal(err)
	}
	return facts
}

func TestProfileText(t *testing.T) {
	t.Parallel()
	const want = "This reader reads to decide: Whether to step in.\nThis reader thinks at this level: The whole project.\n" +
		"This reader wants the headline to open with: A verdict.\nThis reader wants:\n- Counts.\nThis reader leaves out:\n- Files.\n- Endpoints."
	if got := profileText(kind.Persona{
		ReadsFor: "Whether to step in.", Level: "The whole project.", OpensWith: "A verdict.", Wants: []string{"Counts."},
		Skips: []string{"Files.", "Endpoints."},
	}); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := profileText(kind.Persona{PersonaID: "cto"}); got != "" {
		t.Errorf("got %q without a profile", got)
	}
}

func TestNumbersAreComparedByValue(t *testing.T) {
	t.Parallel()
	known := knownFigures{numbers: map[float64]bool{42: true, 99: true, 100: true, -12: true}}
	for text, want := range map[string]string{
		"42% of 100 files, #99, and 7 more.": "", // one digit is not checked
		"It changed 43 files.":               "states the number 43, which is not in the request",
		"A change of -12 and of 12.":         "",
		"A change of +12.":                   "states the number +12, which is not in the request",
		"There were \u0664\u0662 merges.":    "", // 42 in Arabic digits
		"There were \u0664\u0663 merges.":    "states the number \u0664\u0663, which is not in the request",
		"It changed 4\u0663 files.":          "states the number 4\u0663, which is not in the request",
	} {
		if got := known.problem([]string{text}); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

func TestNumbersAndDatesAreReadApart(t *testing.T) {
	t.Parallel()
	known := figuresOf([]*note.Note{noteOf(t, "github.issue", "Issue #100: 3 invoices are wrong since 27 Nov 2026.", map[string]any{
		"number": 100, "created_at": "2026-11-27T09:41:13Z", "body": "Seen in Feb 2025 too.",
	})})
	want := []date{{2026, 11, 27}, {2025, 2, 0}}
	byYear := func(a, b date) int { return b.year - a.year }
	slices.SortFunc(known.dates, byYear)
	if !slices.Equal(known.dates, want) || !known.numbers[100] || !known.numbers[3] || known.numbers[27] || known.numbers[9] || known.numbers[41] {
		t.Errorf("got the numbers %v and the dates %v", known.numbers, known.dates)
	}
	for text, want := range map[string]string{
		"On 27 Nov 2026, in February 2025 and in 2026: #100.": "",
		"The 27th of it.":         "states the number 27, which is not in the request",
		"It was 28 Nov.":          "states the date 28 Nov, which is not in the request",
		"It was in Mar 2025.":     "states the date Mar 2025, which is not in the request",
		"It may change 41 files.": "states the number 41, which is not in the request",
	} {
		if got := known.problem([]string{text}); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

// The checks do not know what the request leaves out: the data of the charts and the lines.
func TestTheChartDataIsNotKnown(t *testing.T) {
	t.Parallel()
	facts := kind.NewsFacts{
		Compare: "t0", Window: kind.NewsWindow{Changes: 635},
		Lines:  map[string][]kind.LinePoint{"repo.files": {{Value: 543210}}},
		Landed: []kind.LandedModule{{Module: "orders", LOC: 987654, Changes: 876543}},
		Files:  []kind.ChartFile{{Path: chartOnly, Commits: 765432, Complexity: 654321}},
	}
	n := noteOf(t, "news.facts", "Facts", facts)
	sent, err := asSent([]*note.Note{n})
	if err != nil {
		t.Fatal(err)
	}
	text := []string{"I looked at " + chartOnly + " too."}
	if problem := modelrun.GateProblem([]*note.Note{n}, text, nil); problem != "" { // the whole note names the file
		t.Errorf("got %q", problem)
	}
	if want := "names the file " + chartOnly + ", which is not in the evidence pack"; modelrun.GateProblem(sent, text, nil) != want {
		t.Errorf("got %q, want %q", modelrun.GateProblem(sent, text, nil), want)
	}
	known := figuresOf(sent)
	for _, number := range []float64{987654, 876543, 765432, 654321, 543210} {
		if known.numbers[number] {
			t.Errorf("the number %v of the charts is known", number)
		}
	}
	if !known.numbers[635] {
		t.Error("the number of the window is not known")
	}
	request, err := newRequest(kind.Persona{PersonaID: "cto"}, newsNote(t, n), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if text, err := json.Marshal(request); err != nil || strings.Contains(string(text), "987654") || strings.Contains(string(text), chartOnly) {
		t.Errorf("the request holds chart data: %s, %v", text, err)
	}
}

func TestCauseWords(t *testing.T) {
	t.Parallel()
	links := []changeLink{{PRNumber: 10, IssueNumbers: []int{100}}}
	for _, text := range []string{
		"It rose due to one change.", "The cycle is a result of the merge.", "It broke after #10.", "Bugs came after pull request #10.",
		"It grew after the merge.", "That led to 3 bugs.", "Thanks to the split it fell.", "The change triggered it.", "AI caused 2 breaks.",
		"Pull request #10 is the cause of the new rule break.", "The large change is causing the bug report.",
		"The rule break stems from the large change.", "The large change resulted in 1 new bug report.", "It results in 2 breaks.",
		"The bug is a consequence of the change.", "The rule break was introduced by pull request #10.", "The rule broke, therefore 1 bug came in.",
		"It broke, hence the bug.", "It broke, which is why 1 bug came in.", "Following the merge of #10, 1 bug was reported.",
		"Since #10 was merged, 1 bug was reported.", "1 bug was reported after pull request 10 was merged.", "1 bug was reported after merging #10.",
		"Once #10 was merged, 1 bug came in.", "1 bug came in since the change.", "#10 was merged because of #101.",
		// the pair in one sentence does not open the next one
		"See #10 and #100; the bug came because of the 42 files.",
	} {
		if causeProblem([]string{text}, links) == "" {
			t.Errorf("%q states a cause", text)
		}
	}
	for _, text := range []string{
		"Both happened: #10 was merged and 3 bugs were opened.", "Look after the module.", "1 new rule break since 10 Feb 2025.",
		"3 issues opened since 26 Nov 2026.", "#10 was merged because of #100.",
		"I compared two days. #10 names #100 because it fixes it. 1 bug is new.",
	} {
		if problem := causeProblem([]string{text}, links); problem != "" {
			t.Errorf("%q: got %q", text, problem)
		}
	}
	const want = "states a cause (\"caused\") that no change of the request names: say that both things happened"
	if got := causeProblem([]string{"AI caused the rule break. See #10 and #100."}, links); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLabelsAreWholeWords(t *testing.T) {
	t.Parallel()
	var frames []note.Frame
	for _, label := range []string{"t0", "2026-11-13", "prev", "head", "pre-13013", "post-13013"} {
		frames = append(frames, note.Frame{Label: label})
	}
	labels := labelsOf(frames, kind.NewsWindow{FromLabel: "d30", ToLabel: "head"})
	same(t, "labels", labels, []string{"d30", "post-13013", "pre-13013", "prev", "t0"}) // no date, and "head" is an English word
	for text, want := range map[string]string{
		"Since prev, 3 bugs came in.": "prev", "I compared D30 with now.": "D30", "T0 had fewer.": "T0", "It broke before pre-13013.": "pre-13013",
		"post-13013 is newer.": "post-13013", "Between t0..head.": "t0",
		"The previous day.": "", "At the head of the list.": "", "Since Thursday 26 Nov.": "", "t00, d300 and prevent are words.": "",
	} {
		got := labelProblem([]string{text}, labels)
		if want == "" && got != "" || want != "" && !strings.HasPrefix(got, "names the snapshot label "+want+",") {
			t.Errorf("%q: got %q, want the label %q", text, got, want)
		}
	}
}

func TestLeadFirst(t *testing.T) {
	t.Parallel()
	lead := kind.NewsCandidate{Type: "rule-break", Title: "t"}
	second := kind.NewsCandidate{Type: "structure", Title: "s", Facts: []string{"f"}}
	tilesWith := func(lists ...[]string) []kind.BriefingTile {
		tiles := make([]kind.BriefingTile, len(lists))
		for i, list := range lists {
			tiles[i].Candidates = list
		}
		return tiles
	}
	for _, tt := range []struct {
		name  string
		tiles []kind.BriefingTile
		leads []kind.NewsCandidate
		want  [][]string
	}{
		{"nothing must lead", tilesWith([]string{"a"}), nil, [][]string{{"a"}}},
		{"it leads its tile and its tile moves", tilesWith([]string{"decision"}, []string{"structure", "rule-break"}), []kind.NewsCandidate{lead},
			[][]string{{"rule-break", "structure"}, {"decision"}}},
		{"a tile is added", tilesWith([]string{"a"}, []string{"b"}, []string{"c"}), []kind.NewsCandidate{lead}, [][]string{{"rule-break"}, {"a"}, {"b"}}},
		{"both are added", tilesWith([]string{"a"}, []string{"b"}), []kind.NewsCandidate{lead, second}, [][]string{{"rule-break"}, {"structure"}, {"a"}}},
		{"the tile that goes holds neither", tilesWith([]string{"a"}, []string{"b"}, []string{"structure"}), []kind.NewsCandidate{lead, second},
			[][]string{{"rule-break"}, {"a"}, {"structure"}}},
	} {
		var got [][]string
		for _, tile := range leadFirst(tt.tiles, tt.leads) {
			got = append(got, tile.Candidates)
		}
		if diff := gocmp.Diff(tt.want, got); diff != "" {
			t.Errorf("%s:\n%s", tt.name, diff)
		}
	}
	// without facts the title is the row
	if rows := measuredTile(lead).Rows; !slices.Equal(rows, []kind.TileRow{{Text: "t", Tag: "watch"}}) {
		t.Errorf("got %+v", rows)
	}

	answered := []answerTile{{Candidates: []string{"rule-break"}}, {Candidates: []string{"a"}}}
	const worse = " has tier 1 and the direction \"worse\", and it is "
	for want, leads := range map[string][]kind.NewsCandidate{
		"": {lead}, "the candidate structure" + worse + "in no tile": {lead, second},
		"the candidate structure" + worse + "not in the first tile": {second, lead},
	} {
		if got := leadProblem(leads, answered); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := leadProblem(nil, nil); got != "" {
		t.Errorf("got %q without a candidate that must lead", got)
	}
}

func TestMoodOfTheFirstTile(t *testing.T) {
	t.Parallel()
	one := func(typ string, tier int, direction string, unusual bool) kind.NewsCandidate {
		return kind.NewsCandidate{Type: typ, Tier: tier, Direction: direction, Unusual: unusual, Title: typ + "."}
	}
	draft := one("decision", 4, "neutral", true)
	for _, tt := range []struct {
		want       string
		candidates []kind.NewsCandidate // the first one leads
	}{
		{"alarmed", []kind.NewsCandidate{one("rule-break", 1, "worse", true)}},
		{"happy", []kind.NewsCandidate{one("rule-break", 2, "better", true), draft}},
		{"happy", []kind.NewsCandidate{one("structure", 4, "better", true)}},
		{"attentive", []kind.NewsCandidate{one("structure", 1, "worse", true)}},
		{"attentive", []kind.NewsCandidate{one("large-change", 2, "neutral", true)}},
		{"attentive", []kind.NewsCandidate{one("bug-reports", 3, "worse", true)}},
		{"calm", []kind.NewsCandidate{one("ai-marker", 3, "neutral", false)}},
		{"calm", []kind.NewsCandidate{draft}},
		{"calm", []kind.NewsCandidate{draft, one("rule-break", 1, "worse", true)}}, // not a later one
	} {
		lead := tt.candidates[0]
		mood, reason := moodOf([]kind.BriefingTile{{Candidates: []string{lead.Type}}}, tt.candidates)
		if mood != tt.want || reason != lead.Title {
			t.Errorf("%+v: got %s, %q, want %s", lead, mood, reason, tt.want)
		}
	}
	if mood, reason := moodOf(nil, []kind.NewsCandidate{draft}); mood != "calm" || reason != "No tile leads this briefing." {
		t.Errorf("got %s, %q without a tile", mood, reason)
	}
}

func TestTheFakeAnswer(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("word ", 40)
	sent := todayRequest{Window: sentWindow{fromDay: "26 Nov 2026", toDay: "27 Nov 2026"}, Candidates: []sentCandidate{
		{Type: "structure", Direction: "better", Title: long}, {Type: "structure", Direction: "worse", Title: "Second of the type.", Facts: []string{"x"}},
	}}
	for _, typ := range []string{"t0", "t1", "t2", "t3"} {
		sent.Candidates = append(sent.Candidates, sentCandidate{Type: typ, Title: "Title.", Facts: []string{"a", "b", "c", "d", "e"}})
	}
	answer := fakeToday(sent)
	if len(answer.Headline) > headlineLength || !strings.HasSuffix(answer.Headline, "word") || answer.Detail != "I compared 26 Nov 2026 with 27 Nov 2026." {
		t.Errorf("got %q and %q", answer.Headline, answer.Detail)
	}
	var types []string
	for _, tile := range answer.Tiles {
		types = append(types, tile.Candidates...)
	}
	same(t, "tiles", types, []string{"structure", "t0", "t1"}) // each type once
	same(t, "usual", answer.Usual, []string{"t2", "t3"})
	if rows := answer.Tiles[0].Rows; !slices.Equal(rows, []kind.TileRow{{Text: long, Tag: "better"}}) || len(answer.Tiles[1].Rows) != 4 {
		t.Errorf("got the rows %+v and %+v", rows, answer.Tiles[1].Rows)
	}
}

func TestTextOfEntry(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		kind    string
		payload map[string]string
		want    string
	}{
		{"github.issue", map[string]string{"title": "A title", "body": strings.Repeat("b", 5000)}, "A title\n" + strings.Repeat("b", 1192)},
		{"github.pull_request", map[string]string{"title": "A title", "body": ""}, "A title"},
		{"change", map[string]string{"title": "T", "intent": "What it was for."}, "What it was for."},
		{"change", map[string]string{"title": "T", "intent": ""}, "T"},
		{"finding.ranked", map[string]string{"title": "Module cycle between billing and orders"}, "Module cycle between billing and orders"},
		{"finding.candidate", map[string]string{"title": "A hub"}, "A hub"},
		{"adr", map[string]string{"context": "Why.", "decision": "What."}, "Why.\nWhat."},
		{"drift.item", map[string]string{"title": "x"}, "The summary."},
	} {
		if got, err := textOfEntry(noteOf(t, tt.kind, "The summary.", tt.payload)); err != nil || got != tt.want {
			t.Errorf("%s: got %q, %v, want %q", tt.kind, got, err, tt.want)
		}
	}
}

func TestTheProgramWritesTheTileAboutTheTeam(t *testing.T) {
	t.Parallel()
	const question = "Is a review still expected before a merge?"
	team := kind.NewsCandidate{
		Type: "team", Tier: 4, Direction: "neutral", Title: "How the team worked together in 2026-Q3.", Entries: []kind.NewsEntry{
			{Ref: "team:depth", Detail: "Merges without an approval rose from 12% to 31%.", Flag: "look", Question: new(question)},
			{Ref: "team:tone", Detail: "The share of warm comments rose from 20% to 34%.", Flag: "good", Question: new("")},
		},
	}
	answer := todayAnswer{Tiles: []answerTile{
		{Candidates: []string{"decision"}, Title: "Drafts", Rows: []kind.TileRow{{Text: "1 draft.", Tag: "same"}}, Why: "It is open."},
		{Candidates: []string{"review", "team"}, Title: "Your reviewers got lazy", Rows: []kind.TileRow{{Text: "Someone merges.", Tag: "watch"}}, Why: "People skip reviews."},
	}}
	other := kind.BriefingTile{Candidates: []string{"decision"}, Title: "Drafts", Rows: answer.Tiles[0].Rows, Why: "It is open."}
	tile := kind.BriefingTile{
		Candidates: []string{"team"}, Title: team.Title, Why: question, Measured: true, Rows: []kind.TileRow{
			{Text: "Merges without an approval rose from 12% to 31%.", Tag: "watch"}, {Text: "The share of warm comments rose from 20% to 34%.", Tag: "better"},
		},
	}
	if diff := gocmp.Diff([]kind.BriefingTile{other, tile}, tilesOf(answer, []kind.NewsCandidate{team})); diff != "" {
		t.Error(diff)
	}
	if mood, reason := moodOf([]kind.BriefingTile{tile}, []kind.NewsCandidate{team}); mood != "calm" || reason != team.Title {
		t.Errorf("the team sets the mood %s, %q", mood, reason)
	}
	// without a theme that needs a look there is no question to ask
	team.Entries = team.Entries[1:]
	if tile := teamTile(team); tile.Why != teamWhy || len(tile.Rows) != 1 || tile.Rows[0].Tag != "better" {
		t.Errorf("got %+v", tile)
	}
	answer.Tiles = answer.Tiles[:1]
	if diff := gocmp.Diff([]kind.BriefingTile{other}, tilesOf(answer, nil)); diff != "" {
		t.Error(diff)
	}
}

func TestTheWordsOfACause(t *testing.T) {
	t.Parallel()
	const refused = "states a cause (\"%s\") that no change of the request names: say that both things happened"
	links := []changeLink{{PRNumber: 12, IssueNumbers: []int{7}}}
	for text, cause := range map[string]string{
		"The share fell because of it.":        "because",
		"The share fell because\u00b2 of it.":  "", // the superscript belongs to the word
		"It fell after\nPR #13.":               "after\nPR #13",
		"It fell after\u00a0PR #13.":           "after\u00a0PR #13",
		"It fell since 26 Nov.":                "",
		"PR #12 caused it, see #7.":            "",
		"PR #12 caused it, see #\u0667.":       "",
		"PR #12 caused it, see #7\u00e9.":      "caused",
		"It fell once the changes were in.":    "",
		"It fell once the change\u00b2 was in": "",
	} {
		want := ""
		if cause != "" {
			want = strings.Replace(refused, "%s", cause, 1)
		}
		if got := causeProblem([]string{text}, links); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}
