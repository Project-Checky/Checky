package live

import (
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/llm"
)

const shortAnswerUSD = (120*0.10 + 30*0.50) / 1_000_000 // 120 tokens in and 30 out at the price of Haiku

func handlers(list ...http.HandlerFunc) []http.HandlerFunc { return list }

func times(n int, handler http.HandlerFunc) []http.HandlerFunc {
	return slices.Repeat(handlers(handler), n)
}

func TestAProxyGetsTheKeyAsBearerToken(t *testing.T) {
	t.Parallel()
	b := newBench(t, handlers(message{text: confirmed}.reply()), nil, func(s *Settings) { s.AnthropicBearer = true })
	if _, err := b.Claude(t.Context(), judge()); err != nil {
		t.Fatal(err)
	}
	header := b.claude.all()[0].header
	if header.Get("Authorization") != "Bearer "+claudeKey || header.Get("X-Api-Key") != "" {
		t.Errorf("sent %v", header)
	}
}

func TestClaudeAnswers(t *testing.T) {
	t.Parallel()
	b := newBench(t, handlers(message{text: confirmed, cached: 1000}.reply()), nil)
	result, err := b.Claude(t.Context(), judge())
	if err != nil {
		t.Fatal(err)
	}
	if string(result.Data) != confirmed || result.Model != "claude-haiku-5-5" || result.Provider != "anthropic" ||
		result.InputTokens != 1120 || result.OutputTokens != 30 {
		t.Errorf("got %+v", result)
	}
	cost := shortAnswerUSD + 1000*0.10*0.1/1_000_000
	wantNear(t, "cost", result.CostUSD, cost)

	request := b.claude.all()[0]
	if request.path != "/v1/messages" || request.header.Get("X-Api-Key") != claudeKey ||
		request.header.Get("Authorization") != "" || request.header.Get("Anthropic-Version") != apiVersion {
		t.Errorf("sent to %s with %v", request.path, request.header)
	}
	// the whole body: no sampling, no thinking, no tools, and the properties in their order
	want := `{"max_tokens":2000,"messages":[{"content":[{"text":"Finding: a cycle. SECRET-PROMPT","type":"text"}],"role":"user"}],` +
		`"model":"claude-haiku-5-5","output_config":{"format":{"schema":{"type":"object","properties":{` +
		`"verdict":{"enum":["confirmed","disputed"]},"confidence":{"type":"number","description":"{minimum: 0, maximum: 1}"}},` +
		`"additionalProperties":false,"required":["verdict","confidence"]},"type":"json_schema"}},` +
		`"system":[{"text":"You judge findings.","type":"text"}]}`
	if request.body != want {
		t.Errorf("sent %s\nwant %s", request.body, want)
	}

	data, err := os.ReadFile(b.log.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"SECRET-PROMPT", claudeKey, "judge findings"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("the usage log holds %q", secret)
		}
	}
	entries := b.entries(t)
	if len(entries) != 1 {
		t.Fatalf("%d lines", len(entries))
	}
	entry := entries[0]
	if entry.Provider != "anthropic" || entry.Model != "claude-haiku-5-5" || entry.Purpose != "judge.finding" ||
		entry.InputTokens != 1120 || entry.OutputTokens != 30 || entry.CacheReadTokens != 1000 || entry.Status != "end_turn" ||
		!strings.HasSuffix(entry.Timestamp, "Z") {
		t.Errorf("logged %+v", entry)
	}
	wantNear(t, "logged cost", entry.CostUSD, cost)
	b.settled(t)
}

func TestClaudeRequestOptions(t *testing.T) {
	t.Parallel()
	b := newBench(t, handlers(message{text: confirmed}.reply()), nil)
	_, err := b.Claude(t.Context(), judge(func(r *llm.ClaudeRequest) {
		r.Model, r.Effort, r.MaxTokens, r.System = "claude-sonnet-5-5", "low", 500, ""
	}))
	if err != nil {
		t.Fatal(err)
	}
	request := b.claude.all()[0]
	body := request.decode(t)
	if body.Model != "claude-sonnet-5-5" || body.OutputConfig.Effort != "low" || body.MaxTokens != 500 ||
		body.OutputConfig.Format.Type != "json_schema" || body.OutputConfig.Format.Schema == nil {
		t.Errorf("sent %s", request.body)
	}
	if strings.Contains(request.body, `"system"`) {
		t.Error("an empty system prompt was sent")
	}
}

func TestClaudeIsNotCalledWithoutKeyOrPrice(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil, nil)
	_, err := b.Claude(t.Context(), judge(func(r *llm.ClaudeRequest) { r.Model = "claude-unknown-9" }))
	wantError(t, err, llm.ErrUnavailable, "no price for anthropic model 'claude-unknown-9' in config/models.yaml, so it is not called")
	b = newBench(t, nil, nil, func(s *Settings) { s.AnthropicKey, s.TypeSafeKey = "", "" })
	_, err = b.Claude(t.Context(), judge())
	wantError(t, err, llm.ErrUnavailable, "ANTHROPIC_API_KEY is not set")
	_, err = b.Jev(t.Context(), triage())
	wantError(t, err, llm.ErrUnavailable, "TYPESAFE_API_KEY is not set")
	if len(b.claude.all())+len(b.jev.all()) != 0 {
		t.Error("a request was sent")
	}
	if _, err := os.Stat(b.log.Path()); !os.IsNotExist(err) {
		t.Errorf("the usage log was made: %v", err)
	}
}

// Without a usage log nobody could count the request, so it is not sent.
func TestUnwritableUsageLogStopsRequests(t *testing.T) {
	t.Parallel()
	b := newBench(t, nil, nil, func(s *Settings) { s.UsageLog = t.TempDir() })
	if _, err := b.Claude(t.Context(), judge()); err == nil || len(b.claude.all()) != 0 {
		t.Errorf("sent %d requests, %v", len(b.claude.all()), err)
	}
}

// A thinker goes on after a refusal. When the cost of the refused request cannot be written down, it must not.
func TestUnsettledRequestIsNoRefusal(t *testing.T) {
	t.Parallel()
	var b *bench
	b = newBench(t, handlers(func(w http.ResponseWriter, r *http.Request) {
		if err := os.Mkdir(b.log.Path()+".broken", 0o755); err != nil {
			t.Error(err)
		}
		if err := errors.Join(os.Remove(b.log.Path()), os.Rename(b.log.Path()+".broken", b.log.Path())); err != nil {
			t.Error(err)
		}
		message{stop: "refusal"}.reply()(w, r)
	}), nil)
	_, err := b.Claude(t.Context(), judge())
	if err == nil || errors.Is(err, llm.ErrRefused) {
		t.Errorf("got %v", err)
	}
	wantNear(t, "paid", paid(t, err).CostUSD, shortAnswerUSD)
}

func TestBudgetStopsRequests(t *testing.T) {
	t.Parallel()
	b := newBench(t, handlers(message{text: confirmed}.reply()), nil)
	b.alreadySpent(t, llm.TypeSafe, 9)
	_, err := b.Jev(t.Context(), triage())
	wantError(t, err, llm.ErrBudgetExceeded, "typesafe: 9.0000 USD are spent or reserved")
	if _, err := b.Claude(t.Context(), judge()); err != nil { // a budget of its own
		t.Error(err)
	}
	if len(b.jev.all()) != 0 {
		t.Error("a request over the limit was sent")
	}
	b = newBench(t, nil, nil)
	b.alreadySpent(t, llm.Anthropic, 44.9)
	_, err = b.Claude(t.Context(), judge(func(r *llm.ClaudeRequest) { // 10,000 output tokens are 0.20 USD
		r.Model, r.MaxTokens = "claude-opus-5-5", 10_000
	}))
	wantError(t, err, llm.ErrBudgetExceeded, "could cost up to")
	if len(b.claude.all()) != 0 || len(b.entries(t)) != 1 {
		t.Error("a request over the limit was sent or logged")
	}
}

func TestBudgetPerDayCountsOnlyToday(t *testing.T) {
	t.Parallel()
	b := newBench(t, handlers(message{text: confirmed}.reply()), nil, func(s *Settings) {
		s.Limits.PerDay = map[string]float64{llm.Anthropic: 1}
	})
	today := isotime.Format(time.Now())
	lines := `{"timestamp":"2020-01-01T00:00:00Z","provider":"anthropic","cost_usd":5}` + "\n" +
		`{"timestamp":"` + today + `","provider":"anthropic","cost_usd":0.4}` + "\n"
	if err := os.WriteFile(b.log.Path(), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Claude(t.Context(), judge()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.log.Path(), []byte(`{"timestamp":"`+today+`","provider":"anthropic","cost_usd":1}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := b.Claude(t.Context(), judge())
	wantError(t, err, llm.ErrBudgetExceeded, "limit per day is 1.00 USD")
	if len(b.claude.all()) != 1 {
		t.Error("the second request was sent")
	}
}

func TestClaudeRefusals(t *testing.T) {
	t.Parallel()
	refusal := reply(http.StatusOK, `{"id":"m","type":"message","role":"assistant","model":"m","content":[],"stop_reason":"refusal",`+
		`"stop_details":{"type":"refusal","category":"cyber","explanation":null},"usage":{"input_tokens":120,"output_tokens":4}}`)
	for _, tt := range []struct {
		name     string
		replies  []http.HandlerFunc
		want     string
		statuses string
		in, out  int // paid for, 0: nothing
	}{
		{"refusal", handlers(message{stop: "refusal", out: 4}.reply()), "claude-haiku-5-5 refused the request", "refusal paid", 120, 4},
		{"refusal with a category", handlers(refusal), "refused the request (category cyber)", "refusal paid", 120, 4},
		{"max_tokens", handlers(message{text: `{"verdict": "conf`, stop: "max_tokens", out: 2000}.reply()),
			"stopped at max_tokens=2000 before the answer was complete", "max_tokens paid", 120, 2000},
		{"no valid JSON twice", handlers(message{text: `{"verdict": "maybe", "confidence": 0.8}`}.reply(), message{text: `{"verdict": "confirmed", "confidence": 3}`}.reply()),
			"claude-haiku-5-5 gave no valid JSON for the schema after one retry: $.confidence is above 1", "end_turn paid, end_turn paid", 240, 60},
		{"bad request", handlers(claudeError(400, "prompt is too long")), "anthropic answered HTTP 400: ", "http_400", 0, 0},
		{"retry ends in an error answer", handlers(message{text: "not json"}.reply(), claudeError(413, "the request is too large")),
			"HTTP 413", "end_turn paid, http_413", 120, 30},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := newBench(t, tt.replies, nil)
			_, err := b.Claude(t.Context(), judge())
			wantError(t, err, llm.ErrRefused, tt.want)
			entries := b.entries(t)
			if got := statuses(entries); got != tt.statuses {
				t.Errorf("logged %s, want %s", got, tt.statuses)
			}
			if len(b.claude.all()) != len(tt.replies) || len(b.sleeps) != 0 {
				t.Errorf("%d requests, slept %v", len(b.claude.all()), b.sleeps)
			}
			if tt.in == 0 {
				if llm.PaidBy(err) != nil {
					t.Error("an error answer is not billed")
				}
				return
			}
			cost := paid(t, err)
			if cost.InputTokens != tt.in || cost.OutputTokens != tt.out || cost.Model != "claude-haiku-5-5" || cost.Provider != "anthropic" || cost.Data != nil {
				t.Errorf("paid %+v", cost)
			}
			wantNear(t, "paid", cost.CostUSD, b.spent(t, llm.Anthropic))
		})
	}
}

func TestInvalidAnswerIsAskedAgainOnce(t *testing.T) {
	t.Parallel()
	b := newBench(t, handlers(message{text: `{"verdict": "maybe", "confidence": 1}`}.reply(), message{text: "```json\n" + confirmed + "\n```"}.reply()), nil)
	result, err := b.Claude(t.Context(), judge())
	if err != nil {
		t.Fatal(err)
	}
	if string(result.Data) != confirmed || result.InputTokens != 240 || result.OutputTokens != 60 { // both are paid
		t.Errorf("got %+v", result)
	}
	wantNear(t, "cost", result.CostUSD, 2*shortAnswerUSD)
	want := "Finding: a cycle. SECRET-PROMPT\n\nYour previous answer was not accepted: $.verdict must be one of ['confirmed', 'disputed']. " +
		"Answer again with JSON that matches the schema."
	if got := b.claude.all()[1].decode(t).prompt(); got != want {
		t.Errorf("asked again with %q", got)
	}
	if len(b.entries(t)) != 2 {
		t.Error("every attempt has a line")
	}
}

func TestLimitBeforeTheRetryKeepsWhatTheFirstAttemptCost(t *testing.T) {
	t.Parallel()
	b := newBench(t, handlers(message{text: "not json", in: 4_000_000}.reply()), nil, func(s *Settings) {
		s.Limits.Budget = map[string]float64{llm.Anthropic: 1, llm.TypeSafe: 1}
	})
	_, err := b.Claude(t.Context(), judge())
	wantError(t, err, llm.ErrBudgetExceeded, "limit is 0.90 USD")
	cost := paid(t, err)
	if len(b.claude.all()) != 1 || cost.InputTokens != 4_000_000 || cost.OutputTokens != 30 || cost.CostUSD <= 0.9 {
		t.Errorf("paid %+v", cost)
	}
	wantNear(t, "paid", cost.CostUSD, b.spent(t, llm.Anthropic))
}

func TestEndpointWithoutOutputConfigGetsTheSchemaInThePrompt(t *testing.T) {
	t.Parallel()
	b := newBench(t, handlers(claudeError(400, "output_config: Extra inputs are not permitted"), message{text: confirmed}.reply()), nil)
	if _, err := b.Claude(t.Context(), judge(func(r *llm.ClaudeRequest) { r.Effort = "low" })); err != nil {
		t.Fatal(err)
	}
	second := b.claude.all()[1]
	if strings.Contains(second.body, `"output_config"`) {
		t.Error("output_config was sent again")
	}
	want := "SECRET-PROMPT\n\nAnswer with one JSON object and no other text. It must match this JSON schema:\n" +
		`{"properties": {"confidence": {"maximum": 1, "minimum": 0, "type": "number"}, "verdict": {"enum": ["confirmed", "disputed"], "type": "string"}}, ` +
		`"required": ["verdict", "confidence"], "type": "object"}`
	if got := second.decode(t).prompt(); !strings.HasSuffix(got, want) {
		t.Errorf("prompt %q", got)
	}
	if got := statuses(b.entries(t)); got != "end_turn paid" { // the rejected request cost nothing
		t.Errorf("logged %s", got)
	}
}

func TestProxyAddressWithAPath(t *testing.T) {
	t.Parallel()
	b := newBench(t, handlers(message{text: confirmed}.reply()), nil)
	settings := b.settings
	settings.AnthropicBaseURL += "/api/v1/proxy/anthropic/auto"
	if _, err := New(settings).Claude(t.Context(), judge()); err != nil {
		t.Fatal(err)
	}
	if got := b.claude.all()[0].path; got != "/api/v1/proxy/anthropic/auto/v1/messages" {
		t.Errorf("sent to %s", got)
	}
}

func TestClaudeErrorAnswersAreTriedAgain(t *testing.T) {
	t.Parallel()
	replies := handlers(claudeError(529, "overloaded"), claudeError(429, "slow down", "Retry-After", "3"), message{text: confirmed}.reply())
	b := newBench(t, append(replies, times(3, claudeError(503, "down"))...), nil)
	if _, err := b.Claude(t.Context(), judge()); err != nil {
		t.Fatal(err)
	}
	if len(b.claude.all()) != 3 || !slices.Equal(b.sleeps, []time.Duration{time.Second, 3 * time.Second}) {
		t.Errorf("%d requests, slept %v", len(b.claude.all()), b.sleeps)
	}
	if got := statuses(b.entries(t)); got != "http_529, http_429, end_turn paid" {
		t.Errorf("logged %s", got)
	}
	_, err := b.Claude(t.Context(), judge())
	wantError(t, err, llm.ErrUnavailable, "HTTP 503")
	if len(b.claude.all()) != 6 || llm.PaidBy(err) != nil { // three tries, nothing billed
		t.Errorf("%d requests, paid %v", len(b.claude.all()), llm.PaidBy(err))
	}
}

func TestTheKeyDoesNotFollowARedirectOfClaude(t *testing.T) {
	t.Parallel()
	elsewhere := newService(t)
	for _, body := range []http.HandlerFunc{
		reply(307, "", "Location", elsewhere.url),
		reply(308, "<html>moved</html>", "Location", elsewhere.url, "Content-Type", "text/html"),
	} {
		b := newBench(t, handlers(body), nil)
		_, err := b.Claude(t.Context(), judge())
		wantError(t, err, llm.ErrUnavailable, "anthropic answered HTTP 30")
		if len(b.claude.all()) != 1 || len(elsewhere.all()) != 0 || llm.PaidBy(err) != nil {
			t.Errorf("%d requests, %d elsewhere, paid %v", len(b.claude.all()), len(elsewhere.all()), llm.PaidBy(err))
		}
		if got := statuses(b.entries(t)); !strings.HasPrefix(got, "http_30") || strings.Contains(got, "paid") {
			t.Errorf("logged %s", got)
		}
	}
}

func TestLostRequestAndItsRetryAreBothPaid(t *testing.T) {
	t.Parallel()
	b := newBench(t, handlers(hangUp, message{text: confirmed}.reply()), nil)
	result, err := b.Claude(t.Context(), judge())
	if err != nil {
		t.Fatal(err)
	}
	entries := b.entries(t)
	if got := statuses(entries); got != "unknown paid, end_turn paid" || len(b.claude.all()) != 2 {
		t.Fatalf("logged %s after %d requests", got, len(b.claude.all()))
	}
	if entries[0].CostUSD <= 2000*0.50/1_000_000 { // at least max_tokens at the output price
		t.Errorf("the lost request counts %v", entries[0].CostUSD)
	}
	if entries[0].Reservation == entries[1].Reservation || !slices.Equal(b.sleeps, []time.Duration{time.Second}) {
		t.Errorf("reservations %v, slept %v", entries, b.sleeps)
	}
	// the log and the result both hold the lost request: spending cannot pass what is counted
	if result.InputTokens != 120 || result.OutputTokens != 30 {
		t.Errorf("got %+v", result)
	}
	wantNear(t, "cost", result.CostUSD, entries[0].CostUSD+shortAnswerUSD)
	wantNear(t, "spent", b.spent(t, llm.Anthropic), result.CostUSD)
	b.settled(t)
}

func TestClaudeCannotBeReached(t *testing.T) {
	t.Parallel()
	b := newBench(t, times(3, hangUp), nil)
	_, err := b.Claude(t.Context(), judge())
	wantError(t, err, llm.ErrUnavailable, "anthropic could not be reached: ")
	if got := statuses(b.entries(t)); got != "unknown paid, unknown paid, unknown paid" {
		t.Errorf("logged %s", got)
	}
	wantNear(t, "paid", paid(t, err).CostUSD, b.spent(t, llm.Anthropic))

	b = newBench(t, nil, nil, func(s *Settings) { s.AnthropicBaseURL = closedAddress(t) })
	_, err = b.Claude(t.Context(), judge())
	wantError(t, err, llm.ErrUnavailable, "anthropic could not be reached: ")
	if got := statuses(b.entries(t)); got != "no_connection, no_connection, no_connection" || llm.PaidBy(err) != nil {
		t.Errorf("logged %s, paid %v", got, llm.PaidBy(err))
	}
	if !slices.Equal(b.sleeps, []time.Duration{time.Second, 2 * time.Second}) {
		t.Errorf("slept %v", b.sleeps)
	}
	b.settled(t)
}

// closedAddress returns an address nobody listens at.
func closedAddress(t *testing.T) string {
	t.Helper()
	return "http://" + freePort(t)
}

func TestAnswerWithoutReadableUsageKeepsItsWorstCase(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]http.HandlerFunc{
		"no usage":         claudeReply(confirmed, "end_turn", ""),
		"null":             claudeReply(confirmed, "end_turn", "null"),
		"a text":           claudeReply(confirmed, "end_turn", `{"input_tokens":"many","output_tokens":30}`),
		"a quoted number":  claudeReply(confirmed, "end_turn", `{"input_tokens":"120","output_tokens":30}`),
		"below zero":       claudeReply(confirmed, "end_turn", `{"input_tokens":120,"output_tokens":-1}`),
		"a fraction":       claudeReply(confirmed, "end_turn", `{"input_tokens":0.5,"output_tokens":1}`),
		"a boolean":        claudeReply(confirmed, "end_turn", `{"input_tokens":true,"output_tokens":1}`),
		"cache below zero": claudeReply(confirmed, "end_turn", `{"input_tokens":1,"output_tokens":1,"cache_read_input_tokens":-5}`),
		"no message":       reply(http.StatusOK, "<html>", "Content-Type", "text/html"),
		"broken JSON":      reply(http.StatusOK, "{"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := newBench(t, handlers(answer), nil)
			_, err := b.Claude(t.Context(), judge())
			wantError(t, err, llm.ErrRefused, "anthropic answered without readable usage")
			entries := b.entries(t)
			if got := statuses(entries); got != "usage_unreadable paid" || entries[0].CostUSD <= 0.001 {
				t.Errorf("logged %+v", entries)
			}
			wantNear(t, "paid", paid(t, err).CostUSD, entries[0].CostUSD)
			b.settled(t)
		})
	}
}

func TestErrorsDoNotHoldTheKey(t *testing.T) {
	t.Parallel()
	b := newBench(t, handlers(claudeError(401, "invalid key "+claudeKey)), handlers(reply(401, `{"detail":"bad token `+jevKey+`"}`)))
	_, err := b.Claude(t.Context(), judge())
	wantError(t, err, llm.ErrUnavailable, "HTTP 401")
	_, jevErr := b.Jev(t.Context(), triage())
	wantError(t, jevErr, llm.ErrUnavailable, `typesafe answered HTTP 401: {"detail":"bad token ***"}`)
	if !strings.Contains(err.Error(), "***") {
		t.Errorf("got %v", err)
	}
}

func TestModelAndEffortOfAThinker(t *testing.T) {
	t.Parallel()
	b := newBench(t, times(3, message{text: confirmed}.reply()), nil, func(s *Settings) {
		s.ClaudeModels = map[string]string{"judge.finding": "claude-opus-5-5"}
		s.ClaudeEfforts = map[string]string{"judge.finding": "xhigh"}
	})
	retro := func(r *llm.ClaudeRequest) { r.Purpose, r.Effort = "adr.retro", "low" }
	for _, request := range []llm.ClaudeRequest{
		judge(func(r *llm.ClaudeRequest) { r.Effort, r.MaxTokens = "low", 4000 }), // the configuration wins
		judge(retro),
		judge(retro, func(r *llm.ClaudeRequest) { r.Model = "claude-sonnet-5-5" }),
	} {
		if _, err := b.Claude(t.Context(), request); err != nil {
			t.Fatal(err)
		}
	}
	type sent struct {
		model, effort string
		tokens        int
	}
	var got []sent
	for _, request := range b.claude.all() {
		body := request.decode(t)
		got = append(got, sent{body.Model, body.OutputConfig.Effort, body.MaxTokens})
	}
	want := []sent{{"claude-opus-5-5", "xhigh", 32000}, {"claude-haiku-5-5", "low", 2000}, {"claude-sonnet-5-5", "low", 2000}}
	if !slices.Equal(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}
	for i, entry := range b.entries(t) {
		if entry.Model != want[i].model {
			t.Errorf("logged %s, want %s", entry.Model, want[i].model)
		}
	}
	wantNear(t, "cost at the price of its model", b.entries(t)[0].CostUSD, (120*4.00+30*20.00)/1_000_000)
	for purpose, want := range map[string]string{
		"judge.finding": "live:claude-opus-5-5:xhigh:jev-latest", "adr.retro": "live:claude-haiku-5-5:default:jev-latest",
	} {
		if got := b.Identity(purpose); got != want {
			t.Errorf("identity of %s is %s", purpose, got)
		}
	}
}
