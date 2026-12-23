package live

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/packages/param"
	"github.com/anthropics/anthropic-sdk-go/packages/respjson"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/internal/loose"
	"github.com/Project-Checky/Checky/internal/llm/models"
	"github.com/Project-Checky/Checky/internal/llm/usage"
)

// At the efforts xhigh and max the model thinks long, and thinking counts as output. A request gets this much room
// for its output and this much time, whatever the thinker asked for (docs/adr/0226).
const (
	deepMaxTokens = 32000
	deepTimeout   = 15 * time.Minute
)

// apiVersion is newer than the one this release of the SDK sends by itself.
const apiVersion = "2026-10-21"

func newClaudeClient(settings Settings, client *http.Client) anthropic.Client {
	key := option.WithAPIKey(settings.AnthropicKey)
	if settings.AnthropicBearer {
		key = option.WithAuthToken(settings.AnthropicKey)
	}
	return anthropic.NewClient(
		option.WithoutEnvironmentDefaults(), // the settings are the only source of the key and the address
		option.WithBaseURL(settings.AnthropicBaseURL),
		key,
		option.WithHeader("anthropic-version", apiVersion),
		option.WithHTTPClient(client),
		// The SDK must not send a request again by itself. After a timeout the first request may have been processed,
		// and a silent second one would be paid for without a reservation.
		option.WithMaxRetries(0),
	)
}

// claudeCall is one request of a thinker with all its attempts.
type claudeCall struct {
	gateway *Gateway
	request llm.ClaudeRequest
	format  jsontext.Value // the output format
	timeout time.Duration
	price   models.Price
	spent   llm.Result // the sum of the attempts so far
}

// Claude implements llm.Gateway.
func (g *Gateway) Claude(ctx context.Context, request llm.ClaudeRequest) (llm.Result, error) {
	call, err := g.newClaudeCall(request)
	if err != nil {
		return llm.Result{}, err
	}
	data, err := call.answer(ctx)
	if err != nil {
		return llm.Result{}, withPaid(err, call.spent)
	}
	call.spent.Data = data
	return call.spent, nil
}

func (g *Gateway) newClaudeCall(request llm.ClaudeRequest) (*claudeCall, error) {
	settings := &g.settings
	if settings.AnthropicKey == "" {
		return nil, llm.Errorf(llm.ErrUnavailable, "ANTHROPIC_API_KEY is not set")
	}
	if request.Model == "" {
		request.Model = settings.claudeModel(request.Purpose)
	}
	request.Effort = settings.claudeEffort(request.Purpose, request.Effort)
	request.MaxTokens = request.OutputLimit()
	timeout := requestTimeout
	if request.Effort == "xhigh" || request.Effort == "max" {
		request.MaxTokens, timeout = max(request.MaxTokens, deepMaxTokens), deepTimeout
	}
	price, err := settings.Prices.For(llm.Anthropic, request.Model)
	if err != nil {
		return nil, err
	}
	schema, err := request.Schema.ForClaude()
	if err != nil {
		return nil, fmt.Errorf("schema of %s: %w", request.Purpose, err)
	}
	format, err := loose.Marshal(map[string]any{"type": "json_schema", "schema": schema})
	if err != nil {
		return nil, fmt.Errorf("schema of %s: %w", request.Purpose, err)
	}
	return &claudeCall{gateway: g, request: request, format: format, timeout: timeout, price: price,
		spent: llm.Result{Model: request.Model, Provider: llm.Anthropic}}, nil
}

// answer asks, and asks once more when the answer is not valid JSON for the schema.
func (c *claudeCall) answer(ctx context.Context) (jsontext.Value, error) {
	model, prompt := c.request.Model, c.request.User
	var problem error
	for range 2 {
		message, err := c.send(ctx, prompt)
		if err != nil {
			return nil, err
		}
		switch message.StopReason {
		case anthropic.StopReasonRefusal:
			category := ""
			if named := message.StopDetails.Category; named != "" {
				category = fmt.Sprintf(" (category %s)", named)
			}
			return nil, llm.Errorf(llm.ErrRefused, "%s refused the request%s", model, category)
		case anthropic.StopReasonMaxTokens:
			return nil, llm.Errorf(llm.ErrRefused, "%s stopped at max_tokens=%d before the answer was complete. "+
				"Thinking counts as output: raise max_tokens or lower the effort", model, c.request.MaxTokens)
		}
		data := findJSON(textOf(message))
		if problem = c.request.Schema.Validate(data); problem == nil {
			return data, nil
		}
		prompt = fmt.Sprintf("%s\n\nYour previous answer was not accepted: %v. Answer again with JSON that matches the schema.",
			c.request.User, problem)
	}
	return nil, llm.Errorf(llm.ErrRefused, "%s gave no valid JSON for the schema after one retry: %v", model, problem)
}

// unanswered is a request the service did not answer, but may answer a moment later.
type unanswered struct {
	failure *llm.Error
	header  http.Header // of the error answer, nil without one
}

func (e *unanswered) Error() string { return e.failure.Message }

// send sends a prompt, and sends it again when the service does not answer it. Every try is reserved and logged by itself.
func (c *claudeCall) send(ctx context.Context, prompt string) (*anthropic.Message, error) {
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return nil, llm.Stopped(ctx)
		}
		message, err := c.try(ctx, prompt)
		again, ok := errors.AsType[*unanswered](err)
		if !ok {
			return message, err
		}
		if attempt+1 == attempts {
			return nil, again.failure
		}
		if c.gateway.sleep(ctx, backoff(attempt, again.header)) != nil {
			return nil, llm.Stopped(ctx)
		}
	}
}

// try is one paid request: reserve, send once, log. It adds tokens and cost to spent.
func (c *claudeCall) try(ctx context.Context, prompt string) (message *anthropic.Message, err error) {
	params := c.params(prompt)
	size, err := params.MarshalJSON()
	if err != nil {
		return nil, fmt.Errorf("request of %s: %w", c.request.Purpose, err)
	}
	// a token is at least one byte
	worst := c.price.Cost(models.Tokens{Input: len(size) + framingTokens, Output: c.request.MaxTokens})
	reserve := usage.Request{Provider: llm.Anthropic, Model: c.request.Model, Purpose: c.request.Purpose, WorstCaseUSD: worst}
	err = c.gateway.paid(reserve, func(entry *usage.Entry) error {
		body, err := c.post(ctx, params, prompt)
		if err != nil {
			return c.failed(ctx, err, entry, worst)
		}
		message = new(anthropic.Message)
		tokens, ok := models.Tokens{}, false
		if message.UnmarshalJSON(body) == nil {
			tokens, ok = tokensOf(message)
		}
		if !ok {
			// answered, so billed, and nobody knows for how much: the reserved amount stays charged
			entry.Status, entry.CostUSD = usage.StatusUnreadable, worst
			c.spent.CostUSD += worst
			return llm.Errorf(llm.ErrRefused, "anthropic answered without readable usage")
		}
		entry.InputTokens, entry.OutputTokens = tokens.Prompt(), tokens.Output
		entry.CacheReadTokens, entry.CacheWriteTokens = tokens.CacheRead, tokens.CacheWrite
		entry.CostUSD = c.price.Cost(tokens)
		entry.Status = string(message.StopReason)
		if entry.Status == "" {
			entry.Status = usage.StatusNoStopReason
		}
		c.spent.InputTokens += entry.InputTokens
		c.spent.OutputTokens += entry.OutputTokens
		c.spent.CostUSD += entry.CostUSD
		return nil
	})
	if err != nil {
		return nil, err
	}
	return message, nil
}

// failed notes a request without a usable answer and says what it means for the call.
func (c *claudeCall) failed(ctx context.Context, err error, entry *usage.Entry, worst float64) error {
	if answer, ok := errors.AsType[*anthropic.Error](err); ok { // an error answer is not billed
		status := answer.StatusCode
		entry.Status = "http_" + strconv.Itoa(status)
		if ctx.Err() != nil { // whatever would come next, another attempt or another form of the request, is not sent
			return llm.Stopped(ctx)
		}
		failure := llm.Errorf(errorKind(status), "%s", c.gateway.errorText(llm.Anthropic, status, answer.RawJSON()))
		retry := status >= 500 || slices.Contains([]int{http.StatusRequestTimeout, http.StatusConflict, http.StatusTooManyRequests}, status)
		if retry {
			return &unanswered{failure: failure, header: answer.Response.Header}
		}
		return failure
	}
	lost, ok := errors.AsType[*lostError](err)
	if !ok {
		return err
	}
	c.spent.CostUSD += lost.note(entry, worst)
	if lost.stopped {
		return llm.Stopped(ctx)
	}
	return &unanswered{failure: llm.Errorf(llm.ErrUnavailable, "anthropic could not be reached: %s", lost.reason)}
}

// post sends the request with the schema as output format. An endpoint that rejects output_config gets the schema in the
// prompt instead: the rejected request was not billed, so both share a reservation.
func (c *claudeCall) post(ctx context.Context, params anthropic.MessageNewParams, prompt string) ([]byte, error) {
	body, err := c.postOnce(ctx, params)
	answer, ok := errors.AsType[*anthropic.Error](err)
	if !ok || answer.StatusCode != http.StatusBadRequest || !strings.Contains(answer.RawJSON(), "output_config") || ctx.Err() != nil {
		return body, err
	}
	schema, err := canon.Marshal(c.request.Schema)
	if err != nil {
		return nil, err
	}
	spaced := jsontext.Value(schema)
	if err := spaced.Format(jsontext.SpaceAfterColon(true), jsontext.SpaceAfterComma(true)); err != nil {
		return nil, err
	}
	params.OutputConfig = anthropic.OutputConfigParam{}
	params.Messages = userMessage(prompt + "\n\nAnswer with one JSON object and no other text. It must match this JSON schema:\n" + string(spaced))
	return c.postOnce(ctx, params)
}

func (c *claudeCall) postOnce(ctx context.Context, params anthropic.MessageNewParams) (body []byte, err error) {
	err = c.gateway.exchange(ctx, c.timeout, func(ctx context.Context) error {
		// The raw answer, because the types of the SDK read a missing or malformed token count as 0. The timeout is
		// that of ctx; the SDK refuses a large max_tokens when it is given none.
		var response *http.Response
		_, err := c.gateway.claude.Messages.New(ctx, params, option.WithRequestTimeout(c.timeout), option.WithResponseBodyInto(&body),
			option.WithResponseInto(&response))
		// the SDK takes a redirect for an answer
		if response != nil && response.StatusCode >= http.StatusMultipleChoices && response.StatusCode < http.StatusBadRequest {
			return &anthropic.Error{StatusCode: response.StatusCode, Request: response.Request, Response: response}
		}
		return err
	})
	return body, err
}

func (c *claudeCall) params(prompt string) anthropic.MessageNewParams {
	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(c.request.Model),
		MaxTokens: int64(c.request.MaxTokens),
		Messages:  userMessage(prompt),
	}
	if c.request.System != "" {
		params.System = []anthropic.TextBlockParam{{Text: c.request.System}}
	}
	// as JSON text: the map of the typed field would lose the order of the properties
	param.SetJSON(c.format, &params.OutputConfig.Format)
	params.OutputConfig.Effort = anthropic.OutputConfigEffort(c.request.Effort)
	return params
}

func userMessage(prompt string) []anthropic.MessageParam {
	return []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(prompt))}
}

func textOf(message *anthropic.Message) string {
	var text strings.Builder
	for _, block := range message.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	return text.String()
}

// tokensOf returns the billed tokens of an answer. ok is false when a count is missing or no whole number of zero or
// more: "-1000" would be a credit against the limit.
func tokensOf(message *anthropic.Message) (tokens models.Tokens, ok bool) {
	counts := message.Usage.JSON
	ok = true
	read := func(field respjson.Field, optional bool) int {
		raw := field.Raw()
		if optional && (raw == "" || raw == "null") {
			return 0
		}
		count, valid := wholeNumber(raw)
		ok = ok && valid
		return count
	}
	tokens = models.Tokens{
		Input: read(counts.InputTokens, false), Output: read(counts.OutputTokens, false),
		CacheRead: read(counts.CacheReadInputTokens, true), CacheWrite: read(counts.CacheCreationInputTokens, true),
	}
	return tokens, ok
}

func wholeNumber(raw string) (int, bool) {
	count, err := strconv.Atoi(raw)
	return count, err == nil && count >= 0
}

// findJSON returns the JSON value in the text of an answer. It tolerates text around one JSON object. Without one the
// result is empty, which Validate refuses.
func findJSON(text string) jsontext.Value {
	if value, err := loose.Clean([]byte(text)); err == nil {
		return value
	}
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end < start {
		return nil
	}
	value, err := loose.Clean([]byte(text[start : end+1]))
	if err != nil {
		return nil
	}
	return value
}
