package answer

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/internal/board"
	"github.com/Project-Checky/Checky/internal/kind"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/note"
	"github.com/Project-Checky/Checky/internal/thinkers/shared/prompt"
	"github.com/Project-Checky/Checky/internal/view"
	"github.com/Project-Checky/Checky/internal/view/viewtest"
)

func TestPullRequestsIn(t *testing.T) {
	t.Parallel()
	for text, want := range map[string][]string{
		"What did #12 and #345 touch?":       {"12", "345"},
		"#12 #13 #12 #14 #15":                {"12", "13", "14"},
		"PR #1, #12345678":                   nil,
		"a#12, x/#13, &#14; #15a #16ü #17_b": nil,
		"(#21), \"#22\".":                    {"21", "22"},
		"#23#24":                             {"23"},
	} {
		if got := pullRequestsIn(text); !slices.Equal(got, want) {
			t.Errorf("%q names %v, want %v", text, got, want)
		}
	}
}

func TestSourcesOf(t *testing.T) {
	t.Parallel()
	page := "The user asks about the box X (n_00000000).\n\nNotes behind the box: n_0123456789abcdef, n_12345678 (n_123) xn_12345678 n_ABCDEF01\n\nPage n_99999999"
	equal(t, []string{"n_0123456789abcdef", "n_12345678"}, sourcesOf(page))
	if got := sourcesOf(""); len(got) > 0 {
		t.Errorf("no page names %v", got)
	}
}

func TestTheBoxAndTheHeadOfThePage(t *testing.T) {
	t.Parallel()
	long := boxMark + " " + strings.Repeat("ü", 700)
	for _, test := range []struct {
		context, box, brief string
	}{
		{"", "", ""},
		{boxMark + " Findings.\nTwo.\n\nPage /x", boxMark + " Findings.\nTwo.", boxMark + " Findings. Two. Page /x"},
		{ // the last turns of the chat stand behind the box: the search does not read them
			boxMark + " Findings.\n\nEarlier in this chat, newest last:\nUser: Which modules are riskiest?\n\nPage /x", boxMark + " Findings.",
			boxMark + " Findings. Earlier in this chat, newest last: User: Which modules are riskiest? Page /x",
		},
		{"Page /findings\n\n" + boxMark, "", "Page /findings " + boxMark},
		{long, string([]rune(long)[:600]), string([]rune(long)[:300])},
	} {
		asked := kind.Question{Context: test.context}
		if box, brief := boxOf(asked), textOr(pageBrief(asked), ""); box != test.box || brief != test.brief {
			t.Errorf("%.40q has the box %q and starts with %q", test.context, box, brief)
		}
	}
}

func TestOutline(t *testing.T) {
	t.Parallel()
	var rows, kinds []string
	for i := range 20 {
		rows = append(rows, fmt.Sprintf(`{"name":"row %02d","n":%d,"latest":{"value":%d},"tags":["x"]}`, i, i, i*2))
	}
	for i := range 9 {
		kinds = append(kinds, fmt.Sprintf(`"k%d":%d`, i, i))
	}
	long := strings.Repeat("a", 90)
	for _, test := range []struct {
		name, payload string
		room          int
		want          string
	}{
		{"nothing", `{}`, 100, "null"},
		{
			"single values", `{"a":1,"b":{"c":"x","d":null},"e":"` + long + `","f":[1,2,3,4,5],"g":{}}`, 1000,
			`{"values": {"a": 1, "b.c": "x", "b.d": null, "e": "` + long[:77] + `...", "f": [1, 2, 3, 4, "... 5 in all"]}}`,
		},
		{
			"a list", `{"rows":[` + strings.Join(rows[:2], ",") + `,3]}`, 1000,
			`{"lists": {"rows": {"entries": 2, "fields": {"name": ["row 00", "row 01"], "n": 0, "latest.value": 0}}}}`,
		},
		{"objects by name", `{"by":{"x":{"n":1},"y":{"n":2}}}`, 1000, `{"lists": {"by": {"entries": 2, "fields": {"key": ["x", "y"], "n": 1}}}}`},
		{
			"many values by name", `{"by":{` + strings.Join(kinds, ",") + `}}`, 1000,
			`{"lists": {"by": {"entries": 9, "fields": {"key": ["k0", "k1", "k2", "k3", "k4", "k5", "k6", "k7", "k8"], "value": 0}}}}`,
		},
		{
			"fewer texts when there is no room", `{"rows":[` + strings.Join(rows, ",") + `]}`, 140,
			`{"lists": {"rows": {"entries": 20, "fields": {"name": ["row 00", "row 01", "row 02", "..."], "n": 0, "latest.value": 0}}}}`,
		},
		{
			"only names when there is less", `{"a":1,"rows":[` + strings.Join(rows, ",") + `]}`, 20,
			`{"lists": {"rows": {"entries": 20, "fields": ["latest.value", "n", "name"]}}}`,
		},
		{"no list and no room", `{"a":"` + long + `"}`, 20, "null"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			payload, err := view.Decode([]byte(test.payload))
			if err != nil {
				t.Fatal(err)
			}
			object, ok := payload.(*view.Object)
			if !ok {
				t.Fatalf("read a %T", payload)
			}
			out, err := outline(object, test.room)
			if err != nil {
				t.Fatal(err)
			}
			got := "null"
			if out != nil {
				if got, err = prompt.JSON(out); err != nil {
					t.Fatal(err)
				}
			}
			equal(t, test.want, got)
		})
	}
}

func TestReadView(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, answer, last string
		ok                 bool
	}{
		{"text", `{"view": "{\"title\": \"A\"}"}`, `{"title": "A"}`, true},
		{"an object where a text was asked for", `{"view": {"title": "A"}}`, `{"title": "A"}`, true},
		{"nothing", `{}`, "null", true}, // the check of the view says what is missing
		{"no JSON", `{"view": "Here is the view"}`, "Here is the view", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, last, problems := readView(llm.Result{Data: []byte(test.answer)})
			if last != test.last || (len(problems) == 0) != test.ok {
				t.Errorf("read %q with the problems %q", last, problems)
			}
		})
	}
}

// TestTheNotesAQuestionPointsAtComeFirst is about docs/adr/0351 and docs/adr/0324.
func TestTheNotesAQuestionPointsAtComeFirst(t *testing.T) {
	t.Parallel()
	d := newDesk(t)
	d.ask(t, nil, questions(cycleQuestion()))
	notes, err := d.Board.Notes(t.Context(), board.Query{Kind: "code.span"})
	if err != nil {
		t.Fatal(err)
	}
	spans := []string{}
	for _, n := range notes {
		spans = append(spans, n.ID)
	}
	private := d.questionOf(t, d.only(t)).ID
	q := viewtest.Ask("What is this about?", "2026-11-05T09:00:00Z", "engineer")
	q.Context = boxMark + " Code\n\n" + sourcesMark + ": " + strings.Join(append(slices.Clone(spans), private), " ") + "\n\nPage /code"
	_, g := d.ask(t, nil, questions(cycleQuestion(), q))
	input := readSent(t, g.claude[0])
	equal(t, spans, input.candidateIDs()[:len(spans)])
	if slices.Contains(input.candidateIDs(), private) {
		t.Error("a question is a candidate")
	}
	if !strings.HasSuffix(g.claude[0].User, "look there first.\n\n"+q.Context) {
		t.Error("the prompt does not end with the page")
	}
	if len(d.related(t, d.byText(t)[*q.Text].ID, note.RelatesTo)) == 0 {
		t.Error("the answer shows nothing")
	}
}
