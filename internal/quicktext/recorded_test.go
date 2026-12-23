package quicktext

import (
	"compress/gzip"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/recordedtest"
)

// recording is what the reference said to the same input, with the exports of the example repositories.
type recording struct {
	Cases []recordedCase `json:"cases"`
	Lines []struct {
		In    string `json:"in"`
		Limit int    `json:"limit"`
		Out   string `json:"out"`
	} `json:"lines"`
	Questions []struct {
		In  jsontext.Value `json:"in"`
		Out []string       `json:"out"`
	} `json:"questions"`
	Texts []struct {
		In      string `json:"in"`
		Limit   int    `json:"limit"`
		KeepEnd bool   `json:"keepEnd"`
		Out     string `json:"out"`
	} `json:"texts"`
}

type recordedCase struct {
	Kind  string `json:"kind"`
	Input struct {
		Repo      string `json:"repo"`
		Title     string `json:"title"`
		Text      string `json:"text"`
		Page      string `json:"page"`
		Persona   string `json:"persona"`
		Mode      string `json:"mode"`
		Context   string `json:"context"`
		Said      string `json:"said"`
		Questions bool   `json:"questions"`
		History   string `json:"history"`
	} `json:"input"`
	LLM      string            `json:"llm"`
	Out      jsontext.Value    `json:"out"`
	Refusal  string            `json:"refusal"` // "--title: the title is empty"
	Requests []recordedRequest `json:"requests"`
}

type recordedRequest struct {
	Purpose   string             `json:"purpose"`
	System    string             `json:"system"`
	User      string             `json:"user"`
	Schema    *jsonschema.Schema `json:"schema"`
	MaxTokens int                `json:"max_tokens"`
	Effort    string             `json:"effort"`
	Answer    jsontext.Value     `json:"answer"`
}

func readRecording(t *testing.T) recording {
	t.Helper()
	file, err := os.Open("testdata/recorded.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // only read
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var out recording
	if err := json.UnmarshalRead(unzipped, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Cases) == 0 || len(out.Lines) == 0 || len(out.Questions) == 0 || len(out.Texts) == 0 {
		t.Fatal("the recording is not complete")
	}
	return out
}

// recorder passes the requests on and keeps them.
type recorder struct {
	llm.Gateway
	requests []recordedRequest
}

func (r *recorder) Claude(ctx context.Context, request llm.ClaudeRequest) (llm.Result, error) {
	result, err := r.Gateway.Claude(ctx, request)
	r.requests = append(r.requests, recordedRequest{
		Purpose: request.Purpose, System: request.System, User: request.User, Schema: request.Schema,
		MaxTokens: request.OutputLimit(), Effort: request.Effort, Answer: result.Data,
	})
	return result, err
}

// canonical shows a value as canonical JSON, one member a line.
func canonical(t *testing.T, value any) string {
	t.Helper()
	data, err := canon.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	shown := jsontext.Value(data)
	if err := shown.Indent(); err != nil {
		t.Fatal(err)
	}
	return string(shown)
}

// ordered shows a schema with its properties in the order they are sent in.
func ordered(t *testing.T, schema *jsonschema.Schema) string {
	t.Helper()
	data, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAsRecorded(t *testing.T) {
	results := t.TempDir()
	for _, example := range []string{"shop", "bazaar"} {
		files, err := recordedtest.ReadExport(example, recordedtest.Fake)
		if err != nil {
			t.Fatal(err)
		}
		for path, text := range files {
			if strings.HasSuffix(path, ".json") {
				write(t, filepath.Join(results, path), text)
			}
		}
	}
	for _, tt := range readRecording(t).Cases {
		gateway := &recorder{Gateway: llm.Fake{}}
		if tt.LLM == "off" {
			gateway.Gateway = llm.Off{}
		}
		w := newWriter(t, results, gateway)
		in := tt.Input
		var out any
		var spent *Spent
		var err error
		if tt.Kind == "explain" {
			explanation, failed := w.Explain(t.Context(), Box{
				Repo: in.Repo, Title: in.Title, Text: in.Text, Page: in.Page, Persona: in.Persona, Mode: Mode(in.Mode),
				Context: in.Context, Said: in.Said, Questions: in.Questions,
			})
			out, spent, err = &explanation, &explanation.Spent, failed
		} else {
			reply, failed := w.Chat(t.Context(), Question{Repo: in.Repo, Text: in.Text, Page: in.Page, History: in.History, Persona: in.Persona})
			out, spent, err = &reply, &reply.Spent, failed
		}
		if tt.Refusal != "" {
			refused, ok := errors.AsType[*InputError](err)
			if !ok || strings.TrimLeft(strings.ToLower(tt.Refusal), "-") != strings.ToLower(refused.Error()) {
				t.Errorf("%+v: %v, recorded is %q", in, err, tt.Refusal)
			}
			if len(gateway.requests) > 0 {
				t.Errorf("%+v: a model was asked", in)
			}
			continue
		}
		if err != nil {
			t.Errorf("%+v: %v", in, err)
			continue
		}
		spent.Seconds = 0
		if diff := cmp.Diff(canonical(t, tt.Out), canonical(t, out)); diff != "" {
			t.Errorf("%+v (-recorded +new):\n%s", in, diff)
		}
		if diff := cmp.Diff(canonical(t, tt.Requests), canonical(t, gateway.requests)); diff != "" {
			t.Errorf("request for %+v (-recorded +new):\n%s", in, diff)
		} else if diff := cmp.Diff(ordered(t, tt.Requests[0].Schema), ordered(t, gateway.requests[0].Schema)); diff != "" {
			t.Errorf("order of the schema:\n%s", diff)
		}
	}
}

func TestTextRulesAsRecorded(t *testing.T) {
	t.Parallel()
	rec := readRecording(t)
	for _, tt := range rec.Lines {
		if got := cleanLine(tt.In, tt.Limit); got != tt.Out {
			t.Errorf("cleanLine(%q, %d) = %q, recorded is %q", tt.In, tt.Limit, got, tt.Out)
		}
	}
	for _, tt := range rec.Questions {
		if diff := cmp.Diff(tt.Out, nextQuestions(tt.In)); diff != "" {
			t.Errorf("questions of %s (-recorded +new):\n%s", tt.In, diff)
		}
	}
	for _, tt := range rec.Texts {
		got := cutStart(tt.In, tt.Limit)
		if tt.KeepEnd {
			got = cutEnd(tt.In, tt.Limit)
		}
		if got != tt.Out {
			t.Errorf("%q cut to %d, keep the end %v: %q, recorded is %q", tt.In, tt.Limit, tt.KeepEnd, got, tt.Out)
		}
	}
}
