package github

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/canon"
	"github.com/Project-Checky/Checky/internal/textutil"
)

// API is the address of GitHub.
const API = "https://api.github.com"

const httpTimeout = time.Minute

// HTTPS asks the API directly.
type HTTPS struct {
	base   string
	token  string
	client *http.Client
}

var _ Transport = (*HTTPS)(nil)

// NewHTTPS returns a transport to the address base. Without a token the limit for anonymous requests applies, and
// GraphQL is not available.
func NewHTTPS(base, token string) *HTTPS {
	return &HTTPS{base: base, token: token, client: &http.Client{
		Timeout: httpTimeout,
		// a renamed repository answers with a redirect: the configuration has to be corrected, so it is shown
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Name returns "https".
func (*HTTPS) Name() string { return "https" }

// Get sends a GET request.
func (t *HTTPS) Get(ctx context.Context, path string, params url.Values) (*Response, error) {
	address := t.base + "/" + strings.TrimLeft(path, "/")
	if len(params) > 0 {
		address += "?" + params.Encode()
	}
	return t.send(ctx, http.MethodGet, address, nil)
}

// GraphQL posts a query.
func (t *HTTPS) GraphQL(ctx context.Context, query string, variables map[string]any) (*Response, error) {
	if t.token == "" { // GitHub refuses every anonymous query, so none is sent
		return nil, &APIError{
			Status: http.StatusUnauthorized, NeedsLogin: true,
			Message: "the GraphQL API needs a login: `gh auth login` or GITHUB_TOKEN",
		}
	}
	body, err := graphQLBody(query, variables)
	if err != nil {
		return nil, err
	}
	return t.send(ctx, http.MethodPost, t.base+"/graphql", body)
}

func graphQLBody(query string, variables map[string]any) ([]byte, error) {
	body, err := canon.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return nil, fmt.Errorf("GraphQL query: %w", err)
	}
	return body, nil
}

func (t *HTTPS) send(ctx context.Context, method, address string, body []byte) (*Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("request to GitHub: %w", err)
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-Github-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "checky-fetch")
	if t.token != "" {
		request.Header.Set("Authorization", "Bearer "+t.token)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	reply, err := t.client.Do(request)
	if err != nil {
		return nil, lost(ctx, err)
	}
	defer reply.Body.Close() //nolint:errcheck // the body was read to its end or is of no use
	content, err := io.ReadAll(reply.Body)
	if err != nil {
		return nil, lost(ctx, err)
	}
	return &Response{Status: reply.StatusCode, Header: reply.Header, Body: content}, nil
}

// lost is a request without an answer.
func lost(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if wrapped, ok := errors.AsType[*url.Error](err); ok {
		err = wrapped.Err // without the address
	}
	return &APIError{Message: textutil.Truncate(err.Error(), messageLimit)}
}
