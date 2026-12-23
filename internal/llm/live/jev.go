package live

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/internal/loose"
	"github.com/Project-Checky/Checky/internal/llm/models"
	"github.com/Project-Checky/Checky/internal/llm/usage"
)

// jevResponse is an answer of the service, read to its end.
type jevResponse struct {
	status int
	header http.Header
	body   []byte
}

// jevAnswer is the body of a good answer. The token counts are raw: a text or a fraction is no count.
type jevAnswer struct {
	Model   string         `json:"model"`
	Answers jsontext.Value `json:"answers"`
	Usage   struct {
		InputTokens  jsontext.Value `json:"input_tokens"`
		OutputTokens jsontext.Value `json:"output_tokens"`
	} `json:"usage"`
}

// Jev implements llm.Gateway.
func (g *Gateway) Jev(ctx context.Context, request llm.JevRequest) (llm.Result, error) {
	settings := &g.settings
	if settings.TypeSafeKey == "" {
		return llm.Result{}, llm.Errorf(llm.ErrUnavailable, "TYPESAFE_API_KEY is not set")
	}
	price, err := settings.Prices.For(llm.TypeSafe, settings.JevModel)
	if err != nil {
		return llm.Result{}, err
	}
	body, err := jevBody(settings.JevModel, request)
	if err != nil {
		return llm.Result{}, fmt.Errorf("request of %s: %w", request.Purpose, err)
	}
	if ctx.Err() != nil {
		return llm.Result{}, llm.Stopped(ctx)
	}
	worst := price.Cost(models.Tokens{Input: len(body) + framingTokens}) // a token is at least one byte
	result := llm.Result{Model: settings.JevModel, Provider: llm.TypeSafe}
	reserve := usage.Request{Provider: llm.TypeSafe, Model: settings.JevModel, Purpose: request.Purpose, WorstCaseUSD: worst}
	err = g.paid(reserve, func(entry *usage.Entry) error {
		response, err := g.sendJev(ctx, body)
		if err != nil {
			lost, ok := errors.AsType[*lostError](err)
			if !ok {
				return err
			}
			result.CostUSD = lost.note(entry, worst)
			if lost.stopped {
				return llm.Stopped(ctx)
			}
			return llm.Errorf(llm.ErrUnavailable, "typesafe could not be reached: %s", lost.reason)
		}
		if response.status != http.StatusOK { // an error answer is not billed
			entry.Status = "http_" + strconv.Itoa(response.status)
			if ctx.Err() != nil {
				return llm.Stopped(ctx)
			}
			return llm.Errorf(errorKind(response.status), "%s", g.errorText(llm.TypeSafe, response.status, string(response.body)))
		}
		var answer jevAnswer
		if !answer.read(response.body, &result) {
			// answered, so billed, and nobody knows for how much
			entry.Status, entry.CostUSD = usage.StatusUnreadable, worst
			result.CostUSD = worst
			return llm.Errorf(llm.ErrRefused, "typesafe answered without readable usage")
		}
		result.CostUSD = price.Cost(models.Tokens{Input: result.InputTokens, Output: result.OutputTokens})
		entry.InputTokens, entry.OutputTokens = result.InputTokens, result.OutputTokens
		entry.CostUSD, entry.Status = result.CostUSD, usage.StatusOK
		if answer.Model != "" {
			result.Model = answer.Model // the exact version. The log keeps the name that was asked for
		}
		if problem := llm.CheckAnswers(request.Questions, answer.Answers); problem != nil { // billed all the same
			return llm.Errorf(llm.ErrRefused, "typesafe gave no usable answer: %v", problem)
		}
		result.Data = answer.Answers
		return nil
	})
	if err != nil {
		return llm.Result{}, withPaid(err, result)
	}
	return result, nil
}

func jevBody(model string, request llm.JevRequest) ([]byte, error) {
	questions, err := llm.MarshalQuestions(request.Questions)
	if err != nil {
		return nil, err
	}
	return loose.Marshal(struct {
		Model     string         `json:"model"`
		State     any            `json:"state"`
		Questions jsontext.Value `json:"questions"`
	}{model, request.State, questions})
}

// read decodes the body and sets the tokens of result. It returns false when they cannot be trusted.
func (a *jevAnswer) read(body []byte, result *llm.Result) bool {
	if err := loose.Unmarshal(body, a); err != nil {
		return false
	}
	input, ok := wholeNumber(string(a.Usage.InputTokens))
	output, alsoOK := wholeNumber(string(a.Usage.OutputTokens))
	if !ok || !alsoOK {
		return false
	}
	result.InputTokens, result.OutputTokens = input, output
	return true
}

// sendJev posts the request. Rate limits and server errors are tried again under the same reservation, because they
// are not billed. The waits are bounded, so the reservation is never taken for an abandoned one.
func (g *Gateway) sendJev(ctx context.Context, body []byte) (response jevResponse, err error) {
	for attempt := range attempts {
		err = g.exchange(ctx, requestTimeout, func(ctx context.Context) error {
			response, err = g.postJev(ctx, body)
			return err
		})
		if err != nil {
			return jevResponse{}, err
		}
		busy := response.status == http.StatusTooManyRequests || response.status >= 500
		if !busy || attempt+1 == attempts || ctx.Err() != nil {
			break
		}
		if g.sleep(ctx, backoff(attempt, response.header)) != nil {
			break // the caller sees that ctx has ended
		}
	}
	return response, nil
}

func (g *Gateway) postJev(ctx context.Context, body []byte) (jevResponse, error) {
	address := strings.TrimRight(g.settings.TypeSafeBaseURL, "/") + g.settings.JevPath
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return jevResponse{}, err
	}
	request.Header.Set("Authorization", "Bearer "+g.settings.TypeSafeKey)
	request.Header.Set("Content-Type", "application/json")
	response, err := g.jev.Do(request)
	if err != nil {
		return jevResponse{}, err
	}
	defer func() { _ = response.Body.Close() }() // read to its end below
	text, err := io.ReadAll(response.Body)
	if err != nil {
		return jevResponse{}, err
	}
	return jevResponse{status: response.StatusCode, header: response.Header, body: text}, nil
}
