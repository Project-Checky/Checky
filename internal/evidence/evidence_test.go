package evidence

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Project-Checky/Checky/internal/note"
)

// vectors is testdata/vectors/claims.json: what the first version of Checky said about 1900 texts.
type vectors struct {
	Packs map[string][]packed `json:"packs"`
	Text  []struct {
		Skip []string `json:"skip"`
		Pack string   `json:"pack"`
		Out  string   `json:"out"`
	} `json:"note_text"`
	References []claim `json:"check_references"`
	Code       []claim `json:"check_code_mentions"`
	Pulls      []struct {
		Text string   `json:"text"`
		Out  [][2]int `json:"out"`
	} `json:"named_pull_requests"`
	Quantities []struct {
		Text string             `json:"text"`
		Out  [][]jsontext.Value `json:"out"`
	} `json:"quantities"`
	Directions []claim `json:"direction_problem"`
	Claims     []claim `json:"check_text"`
}

type packed struct {
	ID       string         `json:"id"`
	Kind     string         `json:"kind"`
	Summary  string         `json:"summary"`
	Subjects []note.Subject `json:"subject"`
	Payload  jsontext.Value `json:"payload"`
	Locator  *note.Locator  `json:"locator"`
}

type claim struct {
	Texts   []string `json:"texts"`
	Text    string   `json:"text"`
	Names   bool     `json:"names"`
	Pack    string   `json:"pack"`
	Context *string  `json:"context"`
	Out     *string  `json:"out"`
}

func (c claim) want() string {
	if c.Out == nil {
		return ""
	}
	return *c.Out
}

var loadVectors = sync.OnceValues(func() (*vectors, error) {
	data, err := os.ReadFile("../../testdata/vectors/claims.json")
	if err != nil {
		return nil, err
	}
	var v vectors
	return &v, json.Unmarshal(data, &v)
})

func reference(t *testing.T) *vectors {
	t.Helper()
	v, err := loadVectors()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (v *vectors) notes(name string) []*note.Note {
	var out []*note.Note
	for _, p := range v.Packs[name] {
		out = append(out, &note.Note{ID: p.ID, Kind: p.Kind, Summary: p.Summary, Subjects: p.Subjects, Payload: p.Payload, Locator: p.Locator})
	}
	return out
}

func sortedLines(text string) []string {
	return slices.Sorted(strings.SplitSeq(text, "\n"))
}

func TestText(t *testing.T) {
	t.Parallel()
	v := reference(t)
	for _, row := range v.Text {
		var texts []string
		for _, n := range v.notes(row.Pack) {
			texts = append(texts, Text(n, row.Skip...))
		}
		got := strings.Join(texts, "\n---\n")
		// the order of the lines is that of the keys, and the recorded notes were not all read from a board
		if !slices.Equal(sortedLines(got), sortedLines(row.Out)) {
			t.Errorf("%s without %v:\n got %q\nwant %q", row.Pack, row.Skip, got, row.Out)
		}
	}
}

func TestLabelledPulls(t *testing.T) {
	t.Parallel()
	for _, row := range reference(t).Pulls {
		var got [][2]int
		for _, pull := range labelledPulls([]rune(row.Text)) {
			got = append(got, [2]int{pull.position, pull.number})
		}
		if !slices.Equal(got, row.Out) {
			t.Errorf("%q: got %v, want %v", row.Text, got, row.Out)
		}
	}
}

func TestReferences(t *testing.T) {
	t.Parallel()
	v := reference(t)
	for _, row := range v.References {
		if got := NewPack(v.notes(row.Pack)).CheckReferences(row.Texts...); got != row.want() {
			t.Errorf("%q against %s:\n got %q\nwant %q", row.Texts, row.Pack, got, row.want())
		}
	}
}

func TestCodeMentions(t *testing.T) {
	t.Parallel()
	v := reference(t)
	for _, row := range v.Code {
		pack := NewPack(v.notes(row.Pack))
		check := pack.CheckCode
		if row.Names {
			check = pack.CheckCodeAndNames
		}
		if got := check(row.Texts...); got != row.want() {
			t.Errorf("%q against %s:\n got %q\nwant %q", row.Texts, row.Pack, got, row.want())
		}
	}
}

func TestADecisionMayNameWhatPeopleWroteAboutTheChange(t *testing.T) {
	t.Parallel()
	notes := []*note.Note{
		{Kind: "github.pull_request", Payload: jsontext.Value(`{"number":1,"body":"Uses GhostMailer."}`)},
		{Kind: "git.commit", Payload: jsontext.Value(`{"body":"Touches ShadowJob."}`)},
	}
	for _, tt := range []struct {
		name  string
		pack  *Pack
		text  string
		found bool
	}{
		{"a pull request in a judgment", NewPack(notes), "GhostMailer", false},
		{"a pull request in a decision", NewDecisionPack(notes), "GhostMailer", true},
		{"a commit in a decision", NewDecisionPack(notes), "ShadowJob", false},
	} {
		if problem := tt.pack.CheckCodeAndNames(tt.text); (problem == "") != tt.found {
			t.Errorf("%s: %q", tt.name, problem)
		}
	}
}

func TestQuantities(t *testing.T) {
	t.Parallel()
	for _, row := range reference(t).Quantities {
		got := Quantities(row.Text)
		want := make([]Quantity, len(row.Out))
		for i, raw := range row.Out {
			for j, field := range []any{&want[i].Start, &want[i].Value, &want[i].Unit, &want[i].End} {
				if err := json.Unmarshal(raw[j], field); err != nil {
					t.Fatal(err)
				}
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q:\n got %+v\nwant %+v", row.Text, got, want)
		}
	}
}

func TestDirection(t *testing.T) {
	t.Parallel()
	v := reference(t)
	for _, row := range v.Directions {
		if got := CheckDirection(row.Text, v.notes(row.Pack)); got != row.want() {
			t.Errorf("%q against %s:\n got %q\nwant %q", row.Text, row.Pack, got, row.want())
		}
	}
}

func TestClaims(t *testing.T) {
	t.Parallel()
	v := reference(t)
	for _, row := range v.Claims {
		var context []*note.Note
		if row.Context != nil {
			context = v.notes(*row.Context)
		}
		if got := CheckText(row.Text, v.notes(row.Pack), context); got != row.want() {
			t.Errorf("%q against %s:\n got %q\nwant %q", row.Text, row.Pack, got, row.want())
		}
	}
}

func TestDigitsOfOtherScripts(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"42": "42", "\uff10\uff11\uff19": "019", "\u0660\u0665\u0669": "059", "\U0001d7ce\U0001d7d9\U0001d7ff": "019",
	} {
		if got := asciiDigits(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}
