package live

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/jsonschema"
	"github.com/Project-Checky/Checky/internal/llm/models"
	"github.com/Project-Checky/Checky/internal/llm/usage"
)

const (
	claudeKey = "sk-ant-test-0123456789"
	jevKey    = "ts-test-9876543210"
	confirmed = `{"verdict": "confirmed", "confidence": 0.8}`
	goodJev   = `{"plausible":{"type":"noul","noul":0.91},` +
		`"area":{"type":"choice","choice":"structure","confidence":0.8,"probabilities":{"structure":0.9,"change":0.1}},` +
		`"severity":{"type":"score","score":1.4,"confidence":0.6,"legend":{},"probabilities":{}}}`
)

// received is a request as the service saw it.
type received struct {
	path   string
	header http.Header
	body   string
}

func (r received) decode(t *testing.T) (body wireBody) {
	t.Helper()
	if err := json.Unmarshal([]byte(r.body), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

type wireBody struct {
	Model     string `json:"model"`
	MaxTokens int    `json:"max_tokens"`
	System    []struct {
		Text string `json:"text"`
	} `json:"system"`
	Messages []struct {
		Role    string `json:"role"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	} `json:"messages"`
	OutputConfig struct {
		Effort string `json:"effort"`
		Format struct {
			Type   string             `json:"type"`
			Schema *jsonschema.Schema `json:"schema"`
		} `json:"format"`
	} `json:"output_config"`
}

func (b wireBody) prompt() string { return b.Messages[0].Content[0].Text }

// service answers with the queued handlers, one per request, and records what it got.
type service struct {
	mu       sync.Mutex
	replies  []http.HandlerFunc
	requests []received
	url      string
}

func newService(t *testing.T, replies ...http.HandlerFunc) *service {
	t.Helper()
	s := &service{replies: replies}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	s.url = server.URL
	return s
}

func (s *service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.requests = append(s.requests, received{path: r.URL.Path, header: r.Header, body: string(body)})
	reply := reply(http.StatusTeapot, "no answer is queued")
	if len(s.replies) > 0 {
		reply, s.replies = s.replies[0], s.replies[1:]
	}
	s.mu.Unlock()
	reply(w, r)
}

func (s *service) all() []received {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// reply answers with a status and a body. headers are names and values.
func reply(status int, body string, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		for i := 0; i+1 < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// hangUp takes the request and closes the connection without an answer.
func hangUp(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }

type message struct {
	text   string
	stop   string // default end_turn
	in     int    // default 120
	out    int    // default 30
	cached int
}

func (m message) reply() http.HandlerFunc {
	if m.stop == "" {
		m.stop = "end_turn"
	}
	if m.in == 0 {
		m.in = 120
	}
	if m.out == 0 {
		m.out = 30
	}
	return claudeReply(m.text, m.stop, fmt.Sprintf(`{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d}`, m.in, m.out, m.cached))
}

func claudeReply(text, stop, tokens string) http.HandlerFunc {
	quoted, _ := json.Marshal(text)
	member := ""
	if tokens != "" {
		member = `,"usage":` + tokens
	}
	return reply(http.StatusOK, fmt.Sprintf(`{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5",`+
		`"content":[{"type":"text","text":%s}],"stop_reason":%q,"stop_sequence":null%s}`, quoted, stop, member))
}

func claudeError(status int, text string, headers ...string) http.HandlerFunc {
	return reply(status, fmt.Sprintf(`{"type":"error","error":{"type":"some_error","message":%q}}`, text), headers...)
}

func jevReply(answers, inputTokens string) http.HandlerFunc {
	return reply(http.StatusOK, fmt.Sprintf(`{"model":"jev-1.14.0","answers":%s,"usage":{"input_tokens":%s,"output_tokens":9}}`, answers, inputTokens))
}

// bench is a gateway in front of two test services.
type bench struct {
	*Gateway
	claude, jev *service
	mu          sync.Mutex
	sleeps      []time.Duration
}

func newBench(t *testing.T, claude, jev []http.HandlerFunc, change ...func(*Settings)) *bench {
	t.Helper()
	b := &bench{claude: newService(t, claude...), jev: newService(t, jev...)}
	settings := Settings{
		AnthropicKey: claudeKey, AnthropicBaseURL: b.claude.url, ClaudeModel: models.DefaultClaude,
		TypeSafeKey: jevKey, TypeSafeBaseURL: b.jev.url, JevPath: "/v1/systemone", JevModel: "jev-latest",
		UsageLog: filepath.Join(t.TempDir(), "usage.jsonl"),
		Limits:   usage.Limits{Budget: map[string]float64{llm.Anthropic: 50, llm.TypeSafe: 10}},
		Prices:   directPrices(t),
	}
	for _, apply := range change {
		apply(&settings)
	}
	b.Gateway = New(settings)
	b.sleep = func(ctx context.Context, wait time.Duration) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.sleeps = append(b.sleeps, wait)
		return ctx.Err()
	}
	return b
}

func directPrices(t *testing.T) models.Prices {
	t.Helper()
	config, err := models.Load("../../../testdata/config/models.yaml")
	if err != nil {
		t.Fatal(err)
	}
	prices, err := config.Prices(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	return prices
}

func (b *bench) entries(t *testing.T) []usage.Entry {
	t.Helper()
	entries, err := b.log.Entries()
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// settled checks that no reservation is open any more.
func (b *bench) settled(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(b.log.Path() + ".open"); !os.IsNotExist(err) {
		t.Errorf("a reservation is still open: %v", err)
	}
}

func (b *bench) spent(t *testing.T, provider string) float64 {
	t.Helper()
	spent, err := b.log.Spent(provider)
	if err != nil {
		t.Fatal(err)
	}
	return spent
}

func (b *bench) alreadySpent(t *testing.T, provider string, cost float64) {
	t.Helper()
	line := fmt.Sprintf(`{"provider":%q,"cost_usd":%v}`+"\n", provider, cost)
	if err := os.WriteFile(b.log.Path(), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
}

func statuses(entries []usage.Entry) string {
	var out []string
	for _, entry := range entries {
		status := entry.Status
		if entry.CostUSD > 0 {
			status += " paid"
		}
		out = append(out, status)
	}
	return strings.Join(out, ", ")
}

func answerSchema() *jsonschema.Schema {
	zero, one := 0.0, 1.0
	return &jsonschema.Schema{
		Type: jsonschema.Types{"object"},
		Properties: jsonschema.Properties{
			jsonschema.Prop("verdict", jsonschema.Enum("confirmed", "disputed")),
			jsonschema.Prop("confidence", &jsonschema.Schema{Type: jsonschema.Types{"number"}, Minimum: &zero, Maximum: &one}),
		},
		Required: []string{"verdict", "confidence"},
	}
}

func noFake() any { panic("the live gateway must not use the fake answer") }

func judge(change ...func(*llm.ClaudeRequest)) llm.ClaudeRequest {
	request := llm.ClaudeRequest{Purpose: "judge.finding", System: "You judge findings.",
		User: "Finding: a cycle. SECRET-PROMPT", Schema: answerSchema(), Fake: noFake}
	for _, apply := range change {
		apply(&request)
	}
	return request
}

func triage() llm.JevRequest {
	return llm.JevRequest{Purpose: "triage.finding", State: map[string]string{"finding": "a cycle, SECRET-STATE"}, Fake: noFake,
		Questions: []llm.Question{
			{Name: "plausible", Type: llm.Noul, Instructions: "Is this finding plausible?"},
			{Name: "area", Type: llm.Choice, Instructions: "Which area?", Options: []llm.Option{{Name: "structure"}, {Name: "change"}}},
			{Name: "severity", Type: llm.Score, Instructions: "How severe?", Levels: []string{"low", "medium", "high"}},
		}}
}

func wantNear(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("%s is %v, want %v", name, got, want)
	}
}

func wantError(t *testing.T, err, kind error, text string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want %v", kind)
	}
	if !errors.Is(err, kind) || !strings.Contains(err.Error(), text) {
		t.Errorf("got %v (%T), want %v with %q", err, err, kind, text)
	}
	for _, key := range []string{claudeKey, jevKey} {
		if strings.Contains(fmt.Sprintf("%v %+v", err, err), key) {
			t.Error("the error holds a key")
		}
	}
}

// paid returns what an error says its attempts cost.
func paid(t *testing.T, err error) llm.Result {
	t.Helper()
	result := llm.PaidBy(err)
	if result == nil {
		t.Fatalf("%v carries no cost", err)
	}
	return *result
}
