package llm_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"os"
	"regexp"
	"testing"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
)

// vectorQuestion reads a question of the reference. The order of the options does not matter for a check.
type vectorQuestion struct {
	Type     llm.QuestionType `json:"type"`
	Criteria jsontext.Value   `json:"criteria"`
}

func (v vectorQuestion) question(t *testing.T, name string) llm.Question {
	t.Helper()
	question := llm.Question{Name: name, Type: v.Type}
	if v.Criteria == nil {
		return question
	}
	var err error
	switch v.Type {
	case llm.Score:
		err = json.Unmarshal(v.Criteria, &question.Levels)
	case llm.Choice:
		var options map[string]string
		err = json.Unmarshal(v.Criteria, &options)
		for option := range options {
			question.Options = append(question.Options, llm.Option{Name: option})
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return question
}

func TestCheckAnswersAsInTheReference(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../testdata/vectors/answers.json")
	if err != nil {
		t.Fatal(err)
	}
	// NaN and Infinity, which some services write, are no JSON. As a text they are no number either
	data = regexp.MustCompile(`: (NaN|Infinity)`).ReplaceAll(data, []byte(`: "$1"`))
	var vectors struct {
		Checks []struct {
			Questions map[string]vectorQuestion `json:"questions"`
			Answers   jsontext.Value            `json:"answers"`
			Out       string                    `json:"out"`
		} `json:"check_answers"`
	}
	if err := json.Unmarshal(data, &vectors); err != nil {
		t.Fatal(err)
	}
	for _, tt := range vectors.Checks {
		var questions []llm.Question
		for name, question := range tt.Questions {
			questions = append(questions, question.question(t, name))
		}
		got := ""
		if err := llm.CheckAnswers(questions, tt.Answers); err != nil {
			got = err.Error()
		}
		if got != tt.Out {
			t.Errorf("%s: got %q, want %q", tt.Answers, got, tt.Out)
		}
	}
}

func TestCheckAnswersWithoutCriteria(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		question llm.Question
		answers  string
		want     string
	}{
		{llm.Question{Name: "q", Type: llm.Choice}, `{"q":{"choice":"any","confidence":0}}`, ""},
		{llm.Question{Name: "q", Type: llm.Score}, `{"q":{"score":900,"confidence":1}}`, ""},
		{llm.Question{Name: "q", Type: llm.Score}, `{"q":{"score":-1,"confidence":1}}`, "q.score is -1, outside the range 0 to the top level"},
		{llm.Question{Name: "q", Type: llm.Noul}, `[]`, "no answers"},
		{llm.Question{Name: "q", Type: llm.Noul}, `null`, "no answers"},
		{llm.Question{Name: "q", Type: llm.Noul}, ``, "no answers"},
	} {
		got := ""
		if err := llm.CheckAnswers([]llm.Question{tt.question}, jsontext.Value(tt.answers)); err != nil {
			got = err.Error()
		}
		if got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.answers, got, tt.want)
		}
	}
}

func TestMarshalQuestionsKeepsTheOrder(t *testing.T) {
	t.Parallel()
	got, err := llm.MarshalQuestions([]llm.Question{
		{Name: "z", Type: llm.Noul, Instructions: "true?", True: "yes", False: "no"},
		{Name: "a", Type: llm.Choice, Instructions: "which?", Options: []llm.Option{{"y", "Y <1>"}, {"b", ""}}},
		{Name: "m", Type: llm.Score, Instructions: "how?", Levels: []string{"low", "high"}},
		{Name: "n", Type: llm.Noul, Instructions: "bare?"},
		{Name: "c", Type: llm.Choice, Instructions: "after?", Options: []llm.Option{{"y", "Y"}}, CriteriaFirst: true},
	})
	want := `{"z":{"type":"noul","instructions":"true?","criteria":{"true":"yes","false":"no"}},` +
		`"a":{"type":"choice","instructions":"which?","criteria":{"y":"Y <1>","b":""}},` +
		`"m":{"type":"score","instructions":"how?","criteria":["low","high"]},` +
		`"n":{"type":"noul","instructions":"bare?"},` +
		`"c":{"type":"choice","criteria":{"y":"Y"},"instructions":"after?"}}`
	if err != nil || string(got) != want {
		t.Errorf("got  %s, %v\nwant %s", got, err, want)
	}
}

func TestKeyNamesTheRequest(t *testing.T) {
	t.Parallel()
	base := llm.ClaudeRequest{Purpose: "a", System: "s", User: "u", Schema: jsonschema.Object(), Fake: func() any { return nil }}
	key := func(request llm.ClaudeRequest, identity string) string {
		t.Helper()
		key, err := request.Key(identity)
		if err != nil || len(key) != 40 {
			t.Fatalf("key %q, %v", key, err)
		}
		return key
	}
	first := key(base, "live:x")
	same := base
	same.Purpose, same.Fake, same.MaxTokens = "b", nil, llm.DefaultMaxTokens
	if key(same, "live:x") != first {
		t.Error("the purpose, the fake answer and a stated default are not part of a request")
	}
	other := base
	other.User = "v"
	if key(other, "live:x") == first || key(base, "live:y") == first {
		t.Error("another request or another model has the same key")
	}
	jev := llm.JevRequest{State: map[string]any{"b": 1, "a": 2}, Questions: []llm.Question{{Name: "q", Type: llm.Noul}}}
	one, err := jev.Key("live:x")
	if err != nil {
		t.Fatal(err)
	}
	jev.Questions = nil
	if two, err := jev.Key("live:x"); err != nil || one == two {
		t.Errorf("%s and %s, %v", one, two, err)
	}
}

func TestOffAndFake(t *testing.T) {
	t.Parallel()
	var off, fake llm.Gateway = llm.Off{}, llm.Fake{}
	if off.Identity("x") != "off" || fake.Identity("x") != "fake" || off.Mode() != llm.ModeOff || fake.Mode() != llm.ModeFake {
		t.Error("the identity is the mode")
	}
	build := func() any { return map[string]any{"q": llm.NoulAnswer{Noul: 0}, "a": llm.ChoiceAnswer{Choice: "x"}} }
	if _, err := off.Jev(t.Context(), llm.JevRequest{Fake: build}); !errors.Is(err, llm.ErrUnavailable) || llm.PaidBy(err) != nil {
		t.Errorf("off: %v", err)
	}
	result, err := fake.Jev(t.Context(), llm.JevRequest{Fake: build})
	if err != nil || string(result.Data) != `{"a":{"choice":"x","confidence":0},"q":{"noul":0}}` {
		t.Errorf("fake: %s, %v", result.Data, err)
	}
	if result.Model != "fake-jev" || result.Provider != "fake" || result.CostUSD != 0 {
		t.Errorf("fake: %+v", result)
	}
	var answers map[string]llm.Answer
	if err := result.Decode(&answers); err != nil || answers["a"].Choice != "x" {
		t.Errorf("decoded %v, %v", answers, err)
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := fake.Claude(stopped, llm.ClaudeRequest{Fake: build}); !errors.Is(err, llm.ErrStopped) || !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
	if _, err := fake.Claude(t.Context(), llm.ClaudeRequest{}); err == nil {
		t.Error("a request without a fake answer was answered")
	}
}
