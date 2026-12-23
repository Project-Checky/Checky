package github

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// Transport sends requests to the API of GitHub. A request without an answer is an *APIError with the status 0, unless
// ctx has ended.
type Transport interface {
	// Name says in the output which way the requests go.
	Name() string
	// Get asks the REST API. path has no slash in front.
	Get(ctx context.Context, path string, params url.Values) (*Response, error)
	GraphQL(ctx context.Context, query string, variables map[string]any) (*Response, error)
}

// Response is an answer with any status.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// APIError is a request that failed. The other endpoints can still work.
type APIError struct {
	Status  int // 0: there was no answer
	Message string
	// NeedsLogin is set when nothing was sent because the endpoint answers only with a login. That is "not available",
	// unlike a 401 for a token GitHub rejects, which is a failure the caller has to see.
	NeedsLogin bool
}

func (e *APIError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Status, e.Message) }

func (e *APIError) unavailable() bool {
	return e.NeedsLogin || e.Status == http.StatusForbidden || e.Status == http.StatusNotFound || e.Status == http.StatusGone
}

// timedOut reports whether GitHub stopped a slow query. A smaller one can work.
func (e *APIError) timedOut() bool {
	return e.Status == http.StatusBadGateway || e.Status == http.StatusGatewayTimeout
}

// RateLimitError means that the API takes no more requests for now. The fetch stops instead of waiting.
type RateLimitError struct {
	Message string
}

func (e *RateLimitError) Error() string { return e.Message }

const messageLimit = 300

// lenient reads what GitHub sends also with broken UTF-8, which is replaced.
var lenient = json.JoinOptions(jsontext.AllowInvalidUTF8(true), jsontext.AllowDuplicateNames(true))

const noMessage = "no message"

// message returns why GitHub refused a request, in its words.
func (r *Response) message() string {
	var answer struct {
		Message *string `json:"message"`
	}
	text := strings.TrimSpace(string(r.Body))
	switch err := json.Unmarshal([]byte(text), &answer, lenient); {
	case text == "", err == nil && answer.Message == nil:
		return noMessage
	case err == nil:
		text = *answer.Message
	}
	return textutil.Truncate(strings.ToValidUTF8(text, "\uFFFD"), messageLimit)
}

// checkLimit returns a *RateLimitError when the answer says that the limit is reached.
func (r *Response) checkLimit() error {
	limited := r.Status == http.StatusTooManyRequests
	if r.Status == http.StatusForbidden {
		limited = r.Header.Get("X-Ratelimit-Remaining") == "0" || len(r.Header.Values("Retry-After")) > 0 ||
			strings.Contains(strings.ToLower(r.message()), "rate limit")
	}
	if !limited {
		return nil
	}
	return &RateLimitError{fmt.Sprintf("rate limit reached (%s); reset at %s", r.message(), r.reset())}
}

// exhausted reports whether the answer is good but the next request would fail.
func (r *Response) exhausted() bool {
	remaining, err := strconv.ParseUint(r.Header.Get("X-Ratelimit-Remaining"), 10, 64)
	return err == nil && remaining <= 1
}

// reset says when the API takes requests again.
func (r *Response) reset() string {
	seconds, err := strconv.ParseUint(r.Header.Get("X-Ratelimit-Reset"), 10, 40)
	if err != nil {
		return "unknown"
	}
	date, clock, _ := strings.Cut(isotime.FromUnix(int64(seconds)), "T")
	return date + " " + strings.TrimSuffix(clock, "Z") + " UTC"
}
