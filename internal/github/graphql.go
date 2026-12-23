package github

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// budget is what a query says about the limit of the GraphQL API.
type budget struct {
	Cost      int    `json:"cost"`
	Remaining *int   `json:"remaining"`
	ResetAt   string `json:"resetAt"`

	spent bool // the next query would fail
}

func (b *budget) limitError() *RateLimitError {
	reset := b.ResetAt
	if reset == "" {
		reset = "unknown"
	}
	return &RateLimitError{"rate limit of the GraphQL API reached; reset at " + reset}
}

type queryError struct {
	Type    string  `json:"type"`
	Message *string `json:"message"`
	Path    []any   `json:"path"`
}

func (e queryError) message() string {
	if e.Message == nil {
		return noMessage
	}
	return textutil.Truncate(*e.Message, messageLimit)
}

var pullAlias = regexp.MustCompile(`^p\d+$`)

// missingPull reports whether the error only says that one pull request asked under its alias, repository.p3, is gone.
// The rest of the answer holds.
func (e queryError) missingPull() bool {
	if e.Type != notFound || len(e.Path) != 2 || e.Path[0] != "repository" {
		return false
	}
	alias, ok := e.Path[1].(string)
	return ok && pullAlias.MatchString(alias)
}

const notFound = "NOT_FOUND"

// status returns the HTTP status that says the same. GraphQL answers 200 also for a query that failed.
func (e queryError) status(fallback int) int {
	switch e.Type {
	case notFound:
		return http.StatusNotFound
	case "FORBIDDEN":
		return http.StatusForbidden
	default:
		return fallback
	}
}

// query sends one GraphQL query and decodes its "repository", which has to be there. Errors are those of get. A pull
// request that was asked by alias and is gone is no error, its value is null.
func query[T any](ctx context.Context, s *source, text string, variables map[string]any) (T, *budget, error) {
	var none T
	reply, err := s.transport.GraphQL(ctx, text, variables)
	if err != nil {
		return none, nil, err
	}
	if err := reply.checkLimit(); err != nil {
		return none, nil, err
	}
	var answer struct {
		Data   jsontext.Value `json:"data"`
		Errors []queryError   `json:"errors"`
	}
	unreadable := json.Unmarshal(reply.Body, &answer, lenient)
	errs := slices.DeleteFunc(answer.Errors, queryError.missingPull)
	if slices.ContainsFunc(errs, func(e queryError) bool { return e.Type == "RATE_LIMITED" }) {
		return none, nil, &RateLimitError{fmt.Sprintf("rate limit reached (%s); reset at %s", errs[0].message(), reply.reset())}
	}
	switch {
	case reply.Status != http.StatusOK:
		return none, nil, &APIError{Status: reply.Status, Message: reply.message()}
	case len(errs) > 0:
		return none, nil, &APIError{Status: errs[0].status(reply.Status), Message: errs[0].message()}
	case unreadable != nil || answer.Data.Kind() != jsontext.KindBeginObject:
		return none, nil, &APIError{Status: reply.Status, Message: reply.message()}
	}

	var data struct {
		RateLimit  budget `json:"rateLimit"`
		Repository *T     `json:"repository"`
	}
	if err := json.Unmarshal(answer.Data, &data, lenient); err != nil {
		return none, nil, fmt.Errorf("answer of the GraphQL API: %w", err)
	}
	if data.Repository == nil {
		return none, nil, &APIError{Status: http.StatusNotFound, Message: "no repository " + s.repo}
	}
	left := &data.RateLimit
	left.spent = reply.exhausted() || (left.Remaining != nil && *left.Remaining < max(1, left.Cost))
	return *data.Repository, left, nil
}

func (s *source) ownerAndName() (owner, name string, err error) {
	owner, name, found := strings.Cut(s.repo, "/")
	if !found {
		return "", "", fmt.Errorf("the 'github' name %q has not the form owner/name", s.repo)
	}
	return owner, name, nil
}

// actor is an account in the answers of the GraphQL API. It is null for an account that was deleted.
type actor struct {
	TypeName string `json:"__typename"`
	Login    string `json:"login"`
}

func (a *actor) isBot() bool { return a != nil && a.TypeName == bot }

func (a *actor) login() string {
	if a == nil {
		return ""
	}
	return a.Login
}

// connection is a list of which a query reads only the first or the last entries.
type connection[T any] struct {
	TotalCount int `json:"totalCount"`
	Nodes      []T `json:"nodes"`
}

// cut reports whether GitHub holds more than came back.
func (c connection[T]) cut() bool { return c.TotalCount > len(c.Nodes) }
