package github

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/Project-Checky/Checky/internal/textutil"
)

const (
	ghTimeout    = 3 * time.Minute
	loginTimeout = time.Minute
	// killDelay ends the wait for a gh that was killed, when a process it started keeps its output open.
	killDelay = 5 * time.Second
)

// GH asks through the gh command line tool, with the login of the person who runs it.
type GH struct {
	program string
	timeout time.Duration
}

var _ Transport = (*GH)(nil)

// NewGH returns a transport through the program at the given path.
func NewGH(program string) *GH { return &GH{program: program, timeout: ghTimeout} }

// Connect returns gh when it is installed and logged in, otherwise plain HTTPS with the token, which may be empty.
func Connect(ctx context.Context, token string) Transport {
	if program, err := exec.LookPath("gh"); err == nil && loggedIn(ctx, program, loginTimeout) {
		return NewGH(program)
	}
	return NewHTTPS(API, token)
}

// loggedIn is false also when gh cannot be started or gives no answer in time.
func loggedIn(ctx context.Context, program string, timeout time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "auth", "status")
	cmd.WaitDelay = killDelay
	return cmd.Run() == nil
}

// Name returns "gh api".
func (*GH) Name() string { return "gh api" }

// Get asks the REST API.
func (t *GH) Get(ctx context.Context, path string, params url.Values) (*Response, error) {
	if len(params) > 0 {
		path += "?" + params.Encode()
	}
	return t.run(ctx, nil, path)
}

// GraphQL sends a query on the standard input of gh, because a query can be longer than an argument may be.
func (t *GH) GraphQL(ctx context.Context, query string, variables map[string]any) (*Response, error) {
	body, err := graphQLBody(query, variables)
	if err != nil {
		return nil, err
	}
	return t.run(ctx, body, "graphql", "--input", "-")
}

func (t *GH) run(ctx context.Context, input []byte, args ...string) (*Response, error) {
	limited, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	cmd := exec.CommandContext(limited, t.program, append([]string{"api", "-i"}, args...)...)
	cmd.WaitDelay = killDelay
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(input), &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	if limited.Err() != nil {
		return nil, &APIError{Message: fmt.Sprintf("gh api timed out after %.0f seconds", t.timeout.Seconds())}
	}
	// gh ends with an error code for every answer that is an error, and prints the answer all the same
	if _, ended := errors.AsType[*exec.ExitError](err); err != nil && !ended {
		return nil, fmt.Errorf("start gh: %w", err)
	}
	return parseGH(stdout.String(), stderr.String())
}

// parseGH reads what "gh api -i" prints: the status line, the headers, an empty line and the body, also for errors.
func parseGH(stdout, stderr string) (*Response, error) {
	text := strings.ReplaceAll(stdout, "\r\n", "\n")
	head, body, _ := strings.Cut(text, "\n\n")
	first, lines, _ := strings.Cut(head, "\n")
	fields := strings.Fields(first)
	if !strings.HasPrefix(text, "HTTP/") || len(fields) < 2 {
		return nil, noAnswer(cmp.Or(stderr, text, "no answer from gh"))
	}
	status, err := strconv.Atoi(fields[1])
	if err != nil {
		return nil, noAnswer(first)
	}
	header := make(http.Header)
	for line := range strings.SplitSeq(lines, "\n") {
		name, value, _ := strings.Cut(line, ":")
		header.Set(strings.TrimSpace(name), strings.TrimSpace(value))
	}
	return &Response{Status: status, Header: header, Body: []byte(body)}, nil
}

func noAnswer(reason string) *APIError {
	return &APIError{Message: textutil.Truncate(strings.TrimSpace(strings.ToValidUTF8(reason, "\uFFFD")), messageLimit)}
}
