// Package live calls the paid models: Claude through the Anthropic SDK, Jev through HTTP, both under a spending limit.
//
// Every request reserves its worst-case cost in the usage log before it is sent and writes one line with the real cost
// afterwards (see the package usage). A request is never sent twice under one reservation without an answer in
// between: the SDK makes no retries of its own, and every retry here is a new request with a new reservation. A
// request whose outcome nobody knows (a timeout, an answer without readable usage) keeps its worst case as spent.
// Keys never reach a log line or an error text.
//
// When the context of a call ends, no new request goes out, and an open one gets settleWithin to finish. It is paid
// for either way: an answer that still comes in is returned, and its real cost is logged instead of the worst case.
package live

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/anthropics/anthropic-sdk-go"

	"github.com/Project-Checky/Checky/internal/isotime"
	"github.com/Project-Checky/Checky/internal/llm"
	"github.com/Project-Checky/Checky/internal/llm/usage"
	"github.com/Project-Checky/Checky/internal/textutil"
)

const (
	requestTimeout = 2 * time.Minute
	// settleWithin leaves half of the 60 s that a container gets to stop for writing the results of the run.
	settleWithin  = 30 * time.Second
	attempts      = 3 // of one request that the service does not answer
	maxWait       = time.Minute
	framingTokens = 1000 // allowance for what the service adds around a prompt
	maxErrorText  = 400
	maxIdleConns  = 16 // more than the requests of one run that are open at once by default
)

// Gateway is the gateway of the mode live.
type Gateway struct {
	settings Settings
	log      *usage.Log
	claude   anthropic.Client
	jev      *http.Client
	sleep    func(context.Context, time.Duration) error
	grace    time.Duration
}

var _ llm.Gateway = (*Gateway)(nil)

// New returns a gateway. Nothing is sent before the first request.
func New(settings Settings) *Gateway {
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		MaxIdleConnsPerHost:   maxIdleConns,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse // the key goes to the configured address only
	}}
	return &Gateway{
		settings: settings,
		log:      usage.New(settings.UsageLog, settings.Limits),
		claude:   newClaudeClient(settings, client),
		jev:      client,
		sleep:    sleep,
		grace:    settleWithin,
	}
}

// Mode returns ModeLive.
func (g *Gateway) Mode() llm.Mode { return llm.ModeLive }

// Identity returns the mode, the Claude model of the thinker with its effort, and the Jev model, for example
// "live:claude-haiku-5-5:low:jev-latest". "default" stands for an effort that is not sent. An effort that only the
// request names is not part of it.
func (g *Gateway) Identity(purpose string) string {
	effort := g.settings.claudeEffort(purpose, "")
	if effort == "" {
		effort = "default"
	}
	return strings.Join([]string{string(llm.ModeLive), g.settings.claudeModel(purpose), effort, g.settings.JevModel}, ":")
}

// Log returns the usage log the gateway writes to.
func (g *Gateway) Log() *usage.Log { return g.log }

// paid runs one request under a reservation. send fills in what the entry says about it; an entry it leaves alone
// counts as never sent.
func (g *Gateway) paid(request usage.Request, send func(entry *usage.Entry) error) error {
	id, err := g.log.Reserve(request)
	if err != nil {
		return err
	}
	entry := usage.Entry{Timestamp: isotime.Format(time.Now()), Provider: request.Provider, Model: request.Model,
		Purpose: request.Purpose, Status: usage.StatusNoConnection}
	started := time.Now()
	failed := send(&entry)
	entry.Seconds = textutil.Round(time.Since(started).Seconds(), 3)
	if err := g.log.Settle(id, entry); err != nil {
		if failed != nil {
			// as text only: a caller goes on after a refusal, but spending that cannot be written down has to end its run
			return fmt.Errorf("%w (the request ended with: %v)", err, failed) //nolint:errorlint // see above
		}
		return err
	}
	return failed
}

// lostError is a request without an answer.
type lostError struct {
	sent    bool // it may have been processed, so it may be billed
	stopped bool // the caller's context ended and the time to settle is over
	reason  string
}

func (e *lostError) Error() string { return e.reason }

// exchange sends one HTTP request with send. The context of send outlives ctx by the time to settle, so a stop does
// not throw away an answer that is paid for. The error is a *lostError when no answer came back.
func (g *Gateway) exchange(ctx context.Context, timeout time.Duration, send func(context.Context) error) error {
	// Without a connection nothing was sent. With one nobody knows, whatever the error says.
	var connected atomic.Bool
	traced := httptrace.WithClientTrace(context.WithoutCancel(ctx), &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	})
	open, cancel := context.WithTimeout(traced, timeout)
	defer cancel()
	var stopped atomic.Bool
	unwatch := context.AfterFunc(ctx, func() {
		select {
		case <-open.Done():
		case <-time.After(g.grace):
			stopped.Store(true)
			cancel()
		}
	})
	defer unwatch()

	err := send(open)
	if _, answered := errors.AsType[*anthropic.Error](err); err == nil || answered {
		return err
	}
	reason := err.Error()
	if wrapped, ok := errors.AsType[*url.Error](err); ok {
		reason = wrapped.Err.Error() // without the address
	}
	if errors.Is(err, context.DeadlineExceeded) {
		reason = fmt.Sprintf("no answer within %.0f s", timeout.Seconds())
	}
	return &lostError{sent: connected.Load(), stopped: stopped.Load(), reason: g.scrub(reason)}
}

// note writes a request without an answer into its entry. It returns what the request counts for.
func (e *lostError) note(entry *usage.Entry, worst float64) float64 {
	if !e.sent {
		entry.Status, entry.CostUSD = usage.StatusNoConnection, 0
		return 0
	}
	// the request went out and may have been processed: its worst case stays spent, in the log and in the run
	entry.Status, entry.CostUSD = usage.StatusUnknown, worst
	return worst
}

// refused reports whether an error answer means that this request is not usable. Every other one means that the
// service is not.
func refused(status int) bool {
	return status == http.StatusBadRequest || status == http.StatusRequestEntityTooLarge || status == http.StatusUnprocessableEntity
}

func errorKind(status int) error {
	if refused(status) {
		return llm.ErrRefused
	}
	return llm.ErrUnavailable
}

// backoff returns how long to wait before the attempt after the given one, counted from 0: what the service asked for,
// else 1 s, 2 s, ...
func backoff(attempt int, header http.Header) time.Duration {
	wait := time.Second << attempt
	asked := header.Get("Retry-After")
	if asked != "" && strings.Trim(asked, "0123456789") == "" {
		wait = maxWait // also for a number too large to read
		if seconds, err := strconv.Atoi(asked); err == nil && seconds < int(maxWait/time.Second) {
			wait = time.Duration(seconds) * time.Second
		}
	}
	return min(wait, maxWait)
}

func sleep(ctx context.Context, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// scrub removes the keys from a text, in case a service echoes one.
func (g *Gateway) scrub(text string) string {
	for _, key := range []string{g.settings.AnthropicKey, g.settings.TypeSafeKey} {
		if key != "" {
			text = strings.ReplaceAll(text, key, "***")
		}
	}
	return text
}

func (g *Gateway) errorText(provider string, status int, body string) string {
	return textutil.Truncate(g.scrub(fmt.Sprintf("%s answered HTTP %d: %s", provider, status, body)), maxErrorText)
}

// withPaid adds what the attempts of a call have cost to the error that ended it.
func withPaid(err error, spent llm.Result) error {
	if spent.InputTokens == 0 && spent.OutputTokens == 0 && spent.CostUSD == 0 {
		return err
	}
	if failed, ok := errors.AsType[*llm.Error](err); ok {
		failed.Paid = &spent
		return err
	}
	return &llm.Error{Message: err.Error(), Cause: err, Paid: &spent}
}
